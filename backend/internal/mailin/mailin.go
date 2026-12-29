// Package mailin ingests e-mails forwarded to users' personal inbound addresses
// (<local>+<token>@<domain>, see documents.Inbox). It polls an IMAP mailbox that
// receives every such address — a catch-all / sub-addressing mailbox at any
// provider — and turns each unread message into document-inbox drafts: one per
// PDF or image attachment, or the message text itself when there is none (order
// confirmations are often plain HTML e-mails). Messages are marked \Seen (and
// optionally moved) once handled; a message whose token matches no user is
// skipped without effect.
package mailin

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/invoiceai"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	_ "github.com/emersion/go-message/charset" // decode non-UTF-8 parts (ISO-8859-1, Windows-1252…)
	"github.com/emersion/go-message/mail"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// Limits.
const (
	maxAttachmentBytes = 15 << 20
	maxMessagesPerPoll = 50
	maxBodyChars       = 20_000
)

// tokenPattern finds the per-user token in a sub-address ("…+<token>@…").
var tokenPattern = regexp.MustCompile(`(?i)\+([0-9a-f]{32})@`)

// Config is the mail_inbox.* configuration.
type Config struct {
	Host             string
	Port             int
	Security         string // tls (default) | starttls | none
	Username         string
	Password         string
	Mailbox          string
	ProcessedMailbox string
	Interval         time.Duration
}

func configFromViper() Config {
	c := Config{
		Host:             viper.GetString("mail_inbox.imap.host"),
		Port:             viper.GetInt("mail_inbox.imap.port"),
		Security:         strings.ToLower(viper.GetString("mail_inbox.imap.security")),
		Username:         viper.GetString("mail_inbox.imap.username"),
		Password:         viper.GetString("mail_inbox.imap.password"),
		Mailbox:          viper.GetString("mail_inbox.imap.mailbox"),
		ProcessedMailbox: viper.GetString("mail_inbox.imap.processed_mailbox"),
		Interval:         time.Duration(viper.GetInt("mail_inbox.poll_seconds")) * time.Second,
	}
	if c.Port == 0 {
		c.Port = 993
	}
	if c.Security == "" {
		c.Security = "tls"
	}
	if c.Mailbox == "" {
		c.Mailbox = "INBOX"
	}
	if c.Interval <= 0 {
		c.Interval = time.Minute
	}
	return c
}

// Start launches the poller when mail_inbox.enabled is set and an IMAP host is configured.
func Start() {
	if !viper.GetBool("mail_inbox.enabled") {
		return
	}
	cfg := configFromViper()
	if cfg.Host == "" || cfg.Username == "" {
		zap.L().Warn("mailin: mail_inbox.enabled but no IMAP host / username configured — not polling")
		return
	}
	zap.L().Info("mailin: polling inbound mailbox", zap.String("host", cfg.Host), zap.String("mailbox", cfg.Mailbox),
		zap.Duration("interval", cfg.Interval))
	go func() {
		for {
			utils.Safely("mailin", func() {
				if n, err := Poll(cfg); err != nil {
					zap.L().Warn("mailin: poll failed", zap.Error(err))
				} else if n > 0 {
					zap.L().Info("mailin: messages processed", zap.Int("count", n))
				}
			})
			time.Sleep(cfg.Interval)
		}
	}()
}

func dial(cfg Config) (*imapclient.Client, error) {
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	switch cfg.Security {
	case "none":
		return imapclient.DialInsecure(addr, nil)
	case "starttls":
		return imapclient.DialStartTLS(addr, nil)
	default:
		return imapclient.DialTLS(addr, nil)
	}
}

// Poll handles the unread messages of the mailbox once and returns how many were processed.
func Poll(cfg Config) (int, error) {
	c, err := dial(cfg)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	if err := c.Login(cfg.Username, cfg.Password).Wait(); err != nil {
		return 0, err
	}
	defer func() { _ = c.Logout().Wait() }()
	if _, err := c.Select(cfg.Mailbox, nil).Wait(); err != nil {
		return 0, err
	}

	search, err := c.UIDSearch(&imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagSeen}}, nil).Wait()
	if err != nil {
		return 0, err
	}
	uids := search.AllUIDs()
	if len(uids) > maxMessagesPerPoll {
		uids = uids[:maxMessagesPerPoll]
	}

	processed := 0
	for _, uid := range uids {
		set := imap.UIDSetNum(uid)
		section := &imap.FetchItemBodySection{Peek: true}
		msgs, err := c.Fetch(set, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if err != nil || len(msgs) == 0 {
			zap.L().Warn("mailin: cannot fetch message", zap.Uint32("uid", uint32(uid)), zap.Error(err))
			continue
		}
		raw := msgs[0].FindBodySection(section)
		// One that panics is left unread too, without holding back the next ones.
		if !utils.Safely("mailin message", func() { err = Handle(raw) }) {
			continue
		}
		if err != nil {
			// Transient (storage / database): leave unread so the next poll retries.
			zap.L().Warn("mailin: message not handled, will retry", zap.Uint32("uid", uint32(uid)), zap.Error(err))
			continue
		}
		if err := c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close(); err != nil {
			zap.L().Warn("mailin: cannot flag message as seen", zap.Error(err))
		}
		if cfg.ProcessedMailbox != "" {
			if _, err := c.Move(set, cfg.ProcessedMailbox).Wait(); err != nil {
				zap.L().Warn("mailin: cannot move message", zap.String("to", cfg.ProcessedMailbox), zap.Error(err))
			}
		}
		processed++
	}
	return processed, nil
}

// parsed is the useful content of one e-mail.
type parsed struct {
	from, subject string
	date          *time.Time
	recipients    []string
	text          string
	forwarded     []string // text of forwarded messages, appended after the body
	files         []file
}

type file struct {
	name, mime string
	data       []byte
}

// Handle turns one raw message into drafts. It returns an error only for
// transient failures; unusable messages (no token, unknown user, nothing to
// read) are logged and reported as handled.
func Handle(raw []byte) error {
	p, err := parse(bytes.NewReader(raw), 0)
	if err != nil {
		zap.L().Info("mailin: unparsable message skipped", zap.Error(err))
		return nil
	}
	userID, ok, err := findUser(p.recipients)
	if err != nil {
		return err
	}
	if !ok {
		zap.L().Info("mailin: no matching inbound address, message skipped", zap.String("subject", p.subject))
		return nil
	}

	body := strings.TrimSpace(p.text)
	if len(body) > maxBodyChars {
		body = body[:maxBodyChars]
	}
	base := documents.NewDraft{Source: documents.SourceEmail, EmailFrom: p.from, EmailSubject: p.subject, EmailDate: p.date, EmailText: body}

	created := 0
	for _, f := range p.files {
		nd := base
		nd.FileName, nd.MimeType, nd.Data = f.name, f.mime, f.data
		if _, err := documents.CreateDraft(userID, nd); err != nil {
			if errors.Is(err, documents.ErrUnsupportedFile) {
				continue
			}
			return err
		}
		created++
	}
	if created == 0 && body != "" {
		nd := base
		nd.FileName = fileNameFor(p.subject) + ".txt"
		nd.MimeType = "text/plain"
		nd.Data = []byte(fmt.Sprintf("From: %s\nSubject: %s\n\n%s", p.from, p.subject, body))
		nd.EmailText = ""
		if _, err := documents.CreateDraft(userID, nd); err != nil {
			return err
		}
		created++
	}
	zap.L().Info("mailin: drafts created from e-mail", zap.String("user", userID.String()), zap.Int("drafts", created))
	return nil
}

// parse reads a message, recursing into forwarded messages (message/rfc822).
func parse(r io.Reader, depth int) (parsed, error) {
	mr, err := mail.CreateReader(r)
	if err != nil {
		return parsed{}, err
	}
	var p parsed
	h := mr.Header
	if addrs, err := h.AddressList("From"); err == nil && len(addrs) > 0 {
		p.from = addrs[0].Address
		if addrs[0].Name != "" {
			p.from = addrs[0].Name + " <" + addrs[0].Address + ">"
		}
	}
	p.subject, _ = h.Subject()
	if d, err := h.Date(); err == nil && !d.IsZero() {
		p.date = &d
	}
	for _, k := range []string{"To", "Cc", "Delivered-To", "X-Original-To", "Envelope-To", "X-Forwarded-To"} {
		for _, v := range h.Values(k) {
			p.recipients = append(p.recipients, v)
		}
	}

	var plain, htmlText string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break // keep what was read so far
		}
		switch ph := part.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := ph.ContentType()
			data, _ := io.ReadAll(io.LimitReader(part.Body, maxAttachmentBytes+1))
			switch {
			case ct == "text/plain" && plain == "":
				plain = string(data)
			case ct == "text/html" && htmlText == "":
				htmlText = htmlToText(string(data))
			case ct == "message/rfc822" && depth < 3:
				mergeForwarded(&p, data, depth)
			case isReadableFile(ct) && len(data) <= maxAttachmentBytes:
				p.files = append(p.files, file{name: "document" + extFor(ct), mime: ct, data: data})
			}
		case *mail.AttachmentHeader:
			ct, _, _ := ph.ContentType()
			name, _ := ph.Filename()
			data, _ := io.ReadAll(io.LimitReader(part.Body, maxAttachmentBytes+1))
			if len(data) > maxAttachmentBytes {
				continue
			}
			if ct == "message/rfc822" && depth < 3 {
				mergeForwarded(&p, data, depth)
				continue
			}
			mime := documents.SniffMime(data, ct)
			if isReadableFile(mime) {
				if name == "" {
					name = "document" + extFor(mime)
				}
				p.files = append(p.files, file{name: name, mime: mime, data: data})
			}
		}
	}
	p.text = strings.TrimSpace(plain)
	if p.text == "" {
		p.text = htmlText
	}
	if len(p.forwarded) > 0 {
		p.text = strings.TrimSpace(p.text + "\n\n" + strings.Join(p.forwarded, "\n\n"))
	}
	return p, nil
}

// mergeForwarded folds an attached forwarded message into the outer one: its
// files and text are what the user meant to send.
func mergeForwarded(p *parsed, data []byte, depth int) {
	inner, err := parse(bytes.NewReader(data), depth+1)
	if err != nil {
		return
	}
	p.files = append(p.files, inner.files...)
	if inner.text != "" {
		p.forwarded = append(p.forwarded, "--- Forwarded message ("+inner.subject+", "+inner.from+") ---\n"+inner.text)
	}
}

// findUser resolves the first recipient carrying a known inbound token.
func findUser(recipients []string) (uuid.UUID, bool, error) {
	for _, r := range recipients {
		for _, m := range tokenPattern.FindAllStringSubmatch(r, -1) {
			id, ok, err := documents.R().UserByInboxToken(strings.ToLower(m[1]))
			if err != nil {
				return uuid.Nil, false, err
			}
			if ok {
				return id, true, nil
			}
		}
	}
	return uuid.Nil, false, nil
}

func isReadableFile(mime string) bool {
	return invoiceai.IsSupported(mime) && !strings.HasPrefix(mime, "text/")
}

func extFor(mime string) string {
	switch mime {
	case "application/pdf":
		return ".pdf"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ""
}

var (
	reScriptStyle  = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>`)
	reBreaks       = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/li|/h[1-6])[^>]*>`)
	reCells        = regexp.MustCompile(`(?i)</t[dh]>`)
	reTrailingCell = regexp.MustCompile(`(?m)[ \t]*\|[ \t]*$`)
	reTags         = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpaces       = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reBlankLines   = regexp.MustCompile(`\n\s*\n+`)
)

// htmlToText keeps the readable text of an HTML e-mail (tables become lines).
func htmlToText(s string) string {
	s = reScriptStyle.ReplaceAllString(s, "")
	s = reBreaks.ReplaceAllString(s, "\n")
	s = reCells.ReplaceAllString(s, " | ")
	s = reTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	s = reTrailingCell.ReplaceAllString(s, "")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var reUnsafe = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)

func fileNameFor(subject string) string {
	s := strings.TrimSpace(reUnsafe.ReplaceAllString(subject, " "))
	if s == "" {
		s = "e-mail"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}
