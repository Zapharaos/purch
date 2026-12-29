// Package linkpreview fetches a web page on behalf of a user and extracts what
// a wishlist item needs from it: title, site name, price and main image (Open
// Graph / product meta tags, schema.org JSON-LD).
//
// Fetching arbitrary user-supplied URLs from the server is an SSRF vector, so
// every connection goes through a dialer that refuses non-public addresses
// *after* DNS resolution (which also defeats DNS rebinding), redirects are
// capped and re-checked, no proxy is used, and bodies are size- and
// time-limited.
package linkpreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
)

var (
	ErrInvalidURL = errors.New("link-preview-url-invalid")
	ErrBlocked    = errors.New("link-preview-address-blocked")
	ErrFetch      = errors.New("link-preview-fetch-failed")
	ErrTooLarge   = errors.New("link-preview-too-large")
	ErrNotHTML    = errors.New("link-preview-not-html")
)

const (
	defaultTimeout  = 5 * time.Second
	defaultMaxBody  = 4 << 20 // big shops (Amazon) put the price/image deep in the body
	defaultMaxImage = 5 << 20
	maxRedirects    = 3
	userAgent       = "Mozilla/5.0 (compatible; PurchLinkPreview/1.0)"
)

// Result is what was found on the page. Empty fields were not found.
type Result struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	SiteName   string `json:"siteName"`
	Domain     string `json:"domain"`
	PriceCents *int64 `json:"priceCents,omitempty"`
	Currency   string `json:"currency,omitempty"`
	ImageURL   string `json:"-"`
	IconURL    string `json:"-"`
}

// Fetcher fetches pages and images with SSRF protection.
type Fetcher struct {
	client   *http.Client
	maxBody  int64
	maxImage int64
}

// Options tunes a Fetcher. AllowPrivate disables the address filter and only
// exists for tests against httptest servers.
type Options struct {
	Timeout      time.Duration
	MaxBody      int64
	MaxImage     int64
	AllowPrivate bool
}

// New returns a Fetcher with safe defaults.
func New(opts Options) *Fetcher {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxBody <= 0 {
		opts.MaxBody = defaultMaxBody
	}
	if opts.MaxImage <= 0 {
		opts.MaxImage = defaultMaxImage
	}
	dialer := &net.Dialer{Timeout: opts.Timeout}
	if !opts.AllowPrivate {
		dialer.Control = controlPublicOnly
	}
	transport := &http.Transport{
		Proxy:                 nil, // never route through an environment proxy
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   opts.Timeout,
		ResponseHeaderTimeout: opts.Timeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}
	return &Fetcher{
		client: &http.Client{
			Transport: transport,
			Timeout:   opts.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return ErrFetch
				}
				if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
					return ErrInvalidURL
				}
				return nil
			},
		},
		maxBody:  opts.MaxBody,
		maxImage: opts.MaxImage,
	}
}

// controlPublicOnly runs on every connection attempt, with the resolved IP.
func controlPublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlocked
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !IsPublic(addr) {
		return ErrBlocked
	}
	return nil
}

// IsPublic reports whether addr is a globally routable unicast address.
func IsPublic(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() || addr.IsMulticast() ||
		addr.IsUnspecified() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// Ranges not covered by the netip predicates (CGNAT, benchmarking, reserved, …).
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// ValidateURL checks a user-supplied URL before fetching it.
func ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(raw) > 2000 {
		return nil, ErrInvalidURL
	}
	return u, nil
}

func (f *Fetcher) get(ctx context.Context, u string, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, ErrInvalidURL
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "fr,en;q=0.8")
	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlocked) {
			return nil, ErrBlocked
		}
		if errors.Is(err, ErrInvalidURL) {
			return nil, ErrInvalidURL
		}
		return nil, fmt.Errorf("%w: %v", ErrFetch, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%w: status %d", ErrFetch, resp.StatusCode)
	}
	return resp, nil
}

// Fetch downloads the page at raw and extracts its preview data.
func (f *Fetcher) Fetch(ctx context.Context, raw string) (Result, error) {
	u, err := ValidateURL(raw)
	if err != nil {
		return Result{}, err
	}
	resp, err := f.get(ctx, u.String(), "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "" && mt != "text/html" && mt != "application/xhtml+xml" {
		return Result{}, ErrNotHTML
	}
	res := Parse(io.LimitReader(resp.Body, f.maxBody), resp.Request.URL)
	res.URL = u.String()
	res.Domain = strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if res.SiteName == "" {
		res.SiteName = res.Domain
	}
	res.Title = TrimSiteSuffix(res.Title, res.Domain)
	return res, nil
}

// FetchImage downloads an image (same protections, size-capped). The caller
// still validates the bytes (type sniffing).
func (f *Fetcher) FetchImage(ctx context.Context, raw string) ([]byte, error) {
	return f.Download(ctx, raw, "image/avif,image/webp,image/png,image/jpeg,image/*;q=0.8", f.maxImage)
}

// Download returns the file at raw (same protections), or ErrTooLarge over maxBytes. The
// caller still validates the bytes.
func (f *Fetcher) Download(ctx context.Context, raw, accept string, maxBytes int64) ([]byte, error) {
	u, err := ValidateURL(raw)
	if err != nil {
		return nil, err
	}
	resp, err := f.get(ctx, u.String(), accept)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFetch, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrTooLarge
	}
	return data, nil
}

// TrimSiteSuffix drops a trailing "… : Amazon.fr: Informatique" / "… | Fnac"
// from a page title: the part from the first separator followed by the site's
// name (the domain's first label).
func TrimSiteSuffix(title, domain string) string {
	site := strings.ToLower(strings.SplitN(domain, ".", 2)[0])
	if len(site) < 3 {
		return title
	}
	lower := strings.ToLower(title)
	for _, sep := range []string{" : ", " | ", " - ", " – ", " — ", ": "} {
		for from := 0; ; {
			i := strings.Index(lower[from:], sep)
			if i < 0 {
				break
			}
			i += from
			if i > 0 && strings.HasPrefix(strings.TrimSpace(lower[i+len(sep):]), site) {
				return strings.TrimSpace(title[:i])
			}
			from = i + len(sep)
		}
	}
	return title
}

// ── Parsing ──────────────────────────────────────────────────────────────────

// Parse extracts the preview data from an HTML document (base resolves
// relative image URLs).
func Parse(r io.Reader, base *url.URL) Result {
	var res Result
	meta := map[string]string{}
	var title string
	var jsonLD []string
	var hint pageHints

	z := html.NewTokenizer(r)
	inTitle, inJSONLD, inOffscreen := false, false, false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return finish(res, meta, title, jsonLD, hint, base)
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "meta":
				var key, content string
				for _, a := range t.Attr {
					switch strings.ToLower(a.Key) {
					case "property", "name", "itemprop":
						if key == "" {
							key = strings.ToLower(strings.TrimSpace(a.Val))
						}
					case "content":
						content = strings.TrimSpace(a.Val)
					}
				}
				if key != "" && content != "" {
					if _, seen := meta[key]; !seen {
						meta[key] = content
					}
				}
			case "title":
				inTitle = title == ""
			case "link":
				hint.link(t)
			case "img":
				hint.img(t)
			case "span":
				if hint.offscreen == "" && strings.Contains(" "+attr(t, "class")+" ", " a-offscreen ") {
					inOffscreen = true
				}
			case "script":
				for _, a := range t.Attr {
					if strings.EqualFold(a.Key, "type") && strings.EqualFold(strings.TrimSpace(a.Val), "application/ld+json") {
						inJSONLD = true
					}
				}
			}
		case html.TextToken:
			if inOffscreen {
				hint.offscreen = strings.TrimSpace(string(z.Text()))
				inOffscreen = false
			} else if inTitle {
				title += string(z.Text())
			} else if inJSONLD {
				jsonLD = append(jsonLD, string(z.Text()))
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "title":
				inTitle = false
			case "span":
				inOffscreen = false
			case "script":
				inJSONLD = false
			}
		}
	}
}

func finish(res Result, meta map[string]string, title string, jsonLD []string, hint pageHints, base *url.URL) Result {
	ld := scanJSONLD(jsonLD)
	res.Title = firstNonEmpty(meta["og:title"], meta["twitter:title"], ld.name, meta["title"], strings.TrimSpace(title))
	res.SiteName = firstNonEmpty(meta["og:site_name"], meta["application-name"])
	price := firstNonEmpty(meta["product:price:amount"], meta["og:price:amount"], meta["price"], ld.price)
	res.Currency = strings.ToUpper(firstNonEmpty(meta["product:price:currency"], meta["og:price:currency"],
		meta["pricecurrency"], ld.currency))
	if len(res.Currency) != 3 {
		res.Currency = ""
	}
	if price == "" && hint.offscreen != "" {
		// Amazon-style visible price ("69,99 €"): currency from its symbol.
		price = hint.offscreen
		if res.Currency == "" {
			res.Currency = currencyFromSymbol(hint.offscreen)
		}
	}
	if c, ok := ParsePriceCents(price); ok {
		res.PriceCents = &c
	}
	res.ImageURL = absolute(base, firstNonEmpty(meta["og:image:secure_url"], meta["og:image"], meta["og:image:url"],
		meta["twitter:image"], ld.image, meta["image"], hint.image, hint.imageSrc))
	res.IconURL = absolute(base, firstNonEmpty(hint.icon, "/favicon.ico"))
	res.Title = clip(res.Title, 300)
	res.SiteName = clip(res.SiteName, 120)
	return res
}

func absolute(base *url.URL, ref string) string {
	if ref == "" || base == nil {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(u)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

// pageHints collects fallbacks for pages without Open Graph tags.
type pageHints struct {
	icon, iconRank  string
	image, imageSrc string
	offscreen       string
}

func attr(t html.Token, key string) string {
	for _, a := range t.Attr {
		if strings.EqualFold(a.Key, key) {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func (h *pageHints) link(t html.Token) {
	rel := " " + strings.ToLower(attr(t, "rel")) + " "
	href := attr(t, "href")
	if href == "" {
		return
	}
	switch {
	case strings.Contains(rel, " image_src "):
		if h.imageSrc == "" {
			h.imageSrc = href
		}
	case strings.Contains(rel, " icon ") || strings.Contains(rel, " apple-touch-icon "):
		// Prefer apple-touch-icon (bigger), then any icon.
		rank := "1"
		if strings.Contains(rel, "apple-touch-icon") {
			rank = "2"
		}
		if strings.HasSuffix(strings.ToLower(strings.SplitN(href, "?", 2)[0]), ".svg") {
			return // SVG is not an allowed image type
		}
		if rank > h.iconRank {
			h.icon, h.iconRank = href, rank
		}
	}
}

// img picks a shop's main product image (Amazon #landingImage, itemprop=image).
func (h *pageHints) img(t html.Token) {
	if h.image != "" {
		return
	}
	id := attr(t, "id")
	if id == "landingImage" || id == "imgBlkFront" || strings.EqualFold(attr(t, "itemprop"), "image") {
		h.image = firstNonEmpty(attr(t, "data-old-hires"), attr(t, "src"))
		if strings.HasPrefix(h.image, "data:") {
			h.image = ""
		}
	}
}

func currencyFromSymbol(s string) string {
	switch {
	case strings.Contains(s, "€"):
		return "EUR"
	case strings.Contains(s, "£"):
		return "GBP"
	case strings.Contains(s, "CHF"):
		return "CHF"
	case strings.Contains(s, "$"):
		return "USD"
	}
	return ""
}

type ldData struct{ name, price, currency, image string }

// scanJSONLD walks the JSON-LD blocks for a Product (or any node) with offers.
func scanJSONLD(blocks []string) ldData {
	var out ldData
	for _, b := range blocks {
		var v any
		if json.Unmarshal([]byte(strings.TrimSpace(b)), &v) != nil {
			continue
		}
		walkLD(v, &out, 0)
	}
	return out
}

func walkLD(v any, out *ldData, depth int) {
	if depth > 8 {
		return
	}
	switch n := v.(type) {
	case []any:
		for _, e := range n {
			walkLD(e, out, depth+1)
		}
	case map[string]any:
		if isType(n["@type"], "Product") {
			if out.name == "" {
				out.name = asString(n["name"])
			}
			if out.image == "" {
				out.image = firstImage(n["image"])
			}
		}
		if isType(n["@type"], "Offer") || isType(n["@type"], "AggregateOffer") {
			if out.price == "" {
				out.price = firstNonEmpty(asString(n["price"]), asString(n["lowPrice"]))
			}
			if out.currency == "" {
				out.currency = asString(n["priceCurrency"])
			}
		}
		for k, e := range n {
			if k == "offers" || k == "@graph" || k == "mainEntity" {
				walkLD(e, out, depth+1)
			}
		}
	}
}

func isType(v any, want string) bool {
	switch t := v.(type) {
	case string:
		return strings.EqualFold(t, want)
	case []any:
		for _, e := range t {
			if isType(e, want) {
				return true
			}
		}
	}
	return false
}

func firstImage(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		for _, e := range t {
			if s := firstImage(e); s != "" {
				return s
			}
		}
	case map[string]any:
		return asString(t["url"])
	}
	return ""
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// ParsePriceCents parses "1 299,99", "1,299.99", "1299.9", "€ 12" into cents.
func ParsePriceCents(s string) (int64, bool) {
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' {
			b.WriteRune(r)
		}
	}
	n := b.String()
	if n == "" {
		return 0, false
	}
	lastDot, lastComma := strings.LastIndex(n, "."), strings.LastIndex(n, ",")
	switch {
	case lastDot >= 0 && lastComma >= 0:
		// The rightmost separator is the decimal one.
		if lastComma > lastDot {
			n = strings.ReplaceAll(n, ".", "")
			n = strings.Replace(n, ",", ".", 1)
		} else {
			n = strings.ReplaceAll(n, ",", "")
		}
	case lastComma >= 0:
		// "1,299" (thousands) vs "12,99" (decimals): 3 trailing digits = thousands.
		if strings.Count(n, ",") == 1 && len(n)-lastComma-1 != 3 {
			n = strings.Replace(n, ",", ".", 1)
		} else {
			n = strings.ReplaceAll(n, ",", "")
		}
	case strings.Count(n, ".") > 1:
		n = strings.ReplaceAll(n, ".", "")
	}
	f, err := strconv.ParseFloat(n, 64)
	if err != nil || f < 0 || f > 1e9 {
		return 0, false
	}
	return int64(math.Round(f * 100)), true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
