package wishlists

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/Zapharaos/purch-backend/internal/storage"
)

// Site favicons are shared by every wishlist (one blob per domain). They are
// only ever fetched server-side during a link preview or an item save, never
// on demand from the public route, so that route cannot be used to make the
// server fetch arbitrary hosts.

// ErrFaviconNotFound is returned when no favicon is stored for a domain.
var ErrFaviconNotFound = errors.New("wishlist-favicon-not-found")

const maxFaviconBytes = 256 << 10

var (
	domainRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	faviconMIMEs = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/x-icon": true, "image/vnd.microsoft.icon": true}
)

// ValidDomain reports whether d is a plausible lower-case host name.
func ValidDomain(d string) bool {
	return len(d) <= 253 && domainRe.MatchString(d)
}

func faviconKey(domain string) string {
	return "wishlists/favicons/" + domain
}

// HasFavicon reports whether a favicon is already stored for domain.
func HasFavicon(domain string) bool {
	if !ValidDomain(domain) || storage.R() == nil {
		return false
	}
	rc, err := storage.R().Open(faviconKey(domain))
	if err != nil {
		return false
	}
	_ = rc.Close()
	return true
}

// StoreFavicon validates and stores a favicon for domain.
func StoreFavicon(domain string, data []byte) error {
	if !ValidDomain(domain) {
		return ErrFaviconNotFound
	}
	if storage.R() == nil {
		return ErrStorageUnavailable
	}
	if len(data) == 0 || len(data) > maxFaviconBytes || !faviconMIMEs[http.DetectContentType(data)] {
		return ErrImageType
	}
	_, err := storage.R().Save(faviconKey(domain), bytes.NewReader(data))
	return err
}

// OpenFavicon returns the stored favicon of domain and its sniffed type.
func OpenFavicon(domain string) ([]byte, string, error) {
	if !ValidDomain(domain) || storage.R() == nil {
		return nil, "", ErrFaviconNotFound
	}
	rc, err := storage.R().Open(faviconKey(domain))
	if err != nil {
		return nil, "", ErrFaviconNotFound
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxFaviconBytes+1))
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}
