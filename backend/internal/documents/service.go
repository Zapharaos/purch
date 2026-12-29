package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/attachmentsvc"
	"github.com/Zapharaos/purch-backend/internal/invoiceai"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// Worker tuning.
const (
	queueCapacity  = 256
	extractTimeout = 5 * time.Minute
	backfillLimit  = 500
)

var (
	queue     chan Draft
	extractor invoiceai.Extractor

	// OnRead, when set (before Start), is called once a draft has been read,
	// successfully or not. The app uses it to notify forwarded e-mails at once
	// instead of at the next reminder run.
	OnRead func(Draft)
)

// Start launches the draft-reading workers and re-queues drafts left in
// "processing" by a restart. Without an AI configuration drafts are still
// accepted: they become "ready" with the "ai-disabled" code and are completed by
// hand from the file.
func Start() {
	ex, err := invoiceai.NewFromConfig()
	if err != nil {
		zap.L().Info("documents: automatic reading disabled (no ai.api_key / ANTHROPIC_API_KEY)")
	} else {
		extractor = ex
		zap.L().Info("documents: automatic reading enabled", zap.String("model", ex.Model()))
	}
	workers := viper.GetInt("ai.workers")
	if workers < 1 {
		workers = 2
	}
	queue = make(chan Draft, queueCapacity)
	for i := 0; i < workers; i++ {
		go func() {
			for d := range queue {
				if !utils.Safely("document reading", func() { process(d) }) {
					save(d.ID, StatusFailed, nil, "", "ai-failed")
				}
			}
		}()
	}
	go utils.Safely("documents backfill", func() {
		pending, err := R().ListProcessing(backfillLimit)
		if err != nil {
			zap.L().Warn("documents: backfill query failed", zap.Error(err))
			return
		}
		for _, d := range pending {
			enqueue(d)
		}
	})
}

// AIEnabled reports whether documents are read automatically.
func AIEnabled() bool { return extractor != nil }

func enqueue(d Draft) {
	if queue == nil {
		return
	}
	select {
	case queue <- d:
	default:
		zap.L().Warn("documents: queue full, draft left for the next restart", zap.String("draft", d.ID.String()))
	}
}

// NewDraft describes a document entering the inbox.
type NewDraft struct {
	Source       string
	FileName     string
	MimeType     string
	Data         []byte
	EmailFrom    string
	EmailSubject string
	EmailDate    *time.Time
	EmailText    string
}

// SniffMime returns the content type of data, trusting the declared type only
// when sniffing is inconclusive (plain text, e-mail bodies).
func SniffMime(data []byte, declared string) string {
	detected := http.DetectContentType(data)
	if detected != "application/octet-stream" && !strings.HasPrefix(detected, "text/plain") {
		return strings.Split(detected, ";")[0]
	}
	if d := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0])); d != "" {
		return d
	}
	return strings.Split(detected, ";")[0]
}

// CreateDraft stores the file and queues it for reading.
func CreateDraft(userID uuid.UUID, nd NewDraft) (Draft, error) {
	if storage.R() == nil {
		return Draft{}, ErrStorageUnavailable
	}
	if !invoiceai.IsSupported(nd.MimeType) {
		return Draft{}, ErrUnsupportedFile
	}
	id := uuid.New()
	name := attachmentsvc.SanitizeFileName(nd.FileName)
	if name == "" {
		name = "document"
	}
	key := "drafts/" + userID.String() + "/" + id.String() + strings.ToLower(filepath.Ext(name))
	size, err := storage.R().Save(key, bytes.NewReader(nd.Data))
	if err != nil {
		return Draft{}, err
	}
	d := Draft{
		ID: id, UserID: userID, Source: nd.Source, Status: StatusProcessing,
		FileName: name, MimeType: nd.MimeType, SizeBytes: size, StorageKey: key,
		EmailFrom: nd.EmailFrom, EmailSubject: nd.EmailSubject, EmailDate: nd.EmailDate, EmailText: nd.EmailText,
	}
	if err := R().CreateDraft(d); err != nil {
		removeBlob(key)
		return Draft{}, err
	}
	enqueue(d)
	return d, nil
}

// process reads one draft and stores the suggestion (or the failure code).
func process(d Draft) {
	if OnRead != nil {
		defer OnRead(d)
	}
	if extractor == nil {
		save(d.ID, StatusReady, nil, "", invoiceai.ErrDisabled.Error())
		return
	}
	data, err := readBlob(d.StorageKey)
	if err != nil {
		zap.L().Warn("documents: cannot read draft file", zap.String("draft", d.ID.String()), zap.Error(err))
		save(d.ID, StatusFailed, nil, "", "draft-file-missing")
		return
	}

	in := invoiceai.Input{Data: data, MimeType: d.MimeType, Context: draftContext(d)}
	if d.EmailText != "" && !strings.HasPrefix(d.MimeType, "text/") {
		in.Text = d.EmailText // the e-mail body around an attached invoice
	}
	ctx, cancel := context.WithTimeout(context.Background(), extractTimeout)
	defer cancel()
	x, err := extractor.Extract(ctx, in)
	if err != nil {
		code := errorCode(err)
		zap.L().Warn("documents: reading failed", zap.String("draft", d.ID.String()), zap.String("code", code), zap.Error(err))
		save(d.ID, StatusFailed, nil, extractor.Model(), code)
		return
	}
	sug, _ := json.Marshal(ToSuggestion(x))
	save(d.ID, StatusReady, sug, extractor.Model(), "")
}

func save(id uuid.UUID, status string, sug json.RawMessage, model, code string) {
	if err := R().SaveResult(id, status, sug, model, code); err != nil {
		zap.L().Error("documents: cannot save draft result", zap.String("draft", id.String()), zap.Error(err))
	}
}

// draftContext gives the model the metadata it cannot see in the file itself.
func draftContext(d Draft) string {
	var b strings.Builder
	fmt.Fprintf(&b, "File name: %s\n", d.FileName)
	if d.Source == SourceEmail {
		fmt.Fprintf(&b, "Received by e-mail from: %s\nSubject: %s\n", d.EmailFrom, d.EmailSubject)
		if d.EmailDate != nil {
			fmt.Fprintf(&b, "E-mail date: %s\n", d.EmailDate.Format("2006-01-02"))
		}
	} else {
		fmt.Fprintf(&b, "Uploaded on: %s\n", d.CreatedAt.Format("2006-01-02"))
	}
	return b.String()
}

// errorCode maps extraction errors to the stable codes shown to the user.
func errorCode(err error) string {
	var retry invoiceai.RetryableError
	switch {
	case errors.As(err, &retry):
		return "ai-unavailable"
	case errors.Is(err, invoiceai.ErrRefused):
		return "ai-refused"
	case errors.Is(err, invoiceai.ErrTooLarge):
		return "ai-file-too-large"
	case errors.Is(err, invoiceai.ErrUnsupportedType):
		return "ai-unsupported-type"
	case errors.Is(err, invoiceai.ErrNoResult):
		return "ai-no-result"
	default:
		return "ai-failed"
	}
}

// Retry puts a ready / failed draft back in the reading queue.
func Retry(userID, id uuid.UUID) (Draft, error) {
	if err := R().MarkProcessing(userID, id); err != nil {
		return Draft{}, err
	}
	d, found, err := R().GetDraft(userID, id)
	if err != nil {
		return Draft{}, err
	}
	if !found {
		return Draft{}, ErrDraftNotFound
	}
	enqueue(d)
	return d, nil
}

// Complete attaches the draft's file to the purchase created from it (as an
// invoice, which also makes it searchable) and closes the draft.
func Complete(userID, id, purchaseID uuid.UUID) (Draft, error) {
	d, found, err := R().GetDraft(userID, id)
	if err != nil {
		return Draft{}, err
	}
	if !found {
		return Draft{}, ErrDraftNotFound
	}
	if d.Status == StatusDone {
		return Draft{}, ErrDraftNotOpen
	}
	if _, found, err := purchases.R().Get(userID, purchaseID); err != nil {
		return Draft{}, err
	} else if !found {
		return Draft{}, purchases.ErrNotFound
	}

	data, err := readBlob(d.StorageKey)
	if err != nil {
		return Draft{}, err
	}
	if _, err := attachmentsvc.Upload(userID, purchaseID, purchases.AttachmentInvoice, d.FileName, d.MimeType, bytes.NewReader(data)); err != nil {
		return Draft{}, err
	}
	if err := R().MarkDone(userID, id, purchaseID); err != nil {
		return Draft{}, err
	}
	removeBlob(d.StorageKey)
	d.Status, d.PurchaseID = StatusDone, &purchaseID
	return d, nil
}

// Discard deletes a draft and its file.
func Discard(userID, id uuid.UUID) error {
	d, err := R().DeleteDraft(userID, id)
	if err != nil {
		return err
	}
	if d.Status != StatusDone {
		removeBlob(d.StorageKey)
	}
	return nil
}

// OpenFile streams a draft's file.
func OpenFile(userID, id uuid.UUID) (Draft, io.ReadCloser, error) {
	d, found, err := R().GetDraft(userID, id)
	if err != nil {
		return Draft{}, nil, err
	}
	if !found || d.Status == StatusDone {
		return Draft{}, nil, ErrDraftNotFound
	}
	if storage.R() == nil {
		return Draft{}, nil, ErrStorageUnavailable
	}
	rc, err := storage.R().Open(d.StorageKey)
	return d, rc, err
}

func readBlob(key string) ([]byte, error) {
	if storage.R() == nil {
		return nil, ErrStorageUnavailable
	}
	rc, err := storage.R().Open(key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func removeBlob(key string) {
	if storage.R() == nil {
		return
	}
	if err := storage.R().Delete(key); err != nil {
		zap.L().Warn("documents: cannot remove draft file", zap.String("key", key), zap.Error(err))
	}
}

// Inbox returns the user's inbound address (ingestion enabled) or Enabled=false.
func Inbox(userID uuid.UUID) (InboxInfo, error) {
	template := strings.TrimSpace(viper.GetString("mail_inbox.address"))
	if !viper.GetBool("mail_inbox.enabled") || !strings.Contains(template, "{token}") {
		return InboxInfo{Enabled: false}, nil
	}
	token, err := R().InboxToken(userID)
	if err != nil {
		return InboxInfo{}, err
	}
	return InboxInfo{Enabled: true, Address: strings.ReplaceAll(template, "{token}", token)}, nil
}

// RotateInbox issues a new inbound address, revoking the previous one.
func RotateInbox(userID uuid.UUID) (InboxInfo, error) {
	if _, err := R().RotateInboxToken(userID); err != nil {
		return InboxInfo{}, err
	}
	return Inbox(userID)
}
