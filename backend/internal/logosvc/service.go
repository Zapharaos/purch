// Package logosvc centralises the orchestration of shared-reference logos —
// validating the uploaded bytes, writing the blob to storage and recording the
// metadata on the reference as one logical unit (with rollback on failure), and
// serving the bytes back. Logos are manually provided (no web fetch): any user may
// supply one for a reference that has none, and admins may replace or remove them.
package logosvc

import (
	"bytes"
	"encoding/xml"
	"errors"
	_ "golang.org/x/image/webp"
	"image"
	// Register the raster decoders so DecodeConfig can validate uploaded bytes.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// ErrStorageUnavailable is returned when the storage backend is not configured.
var ErrStorageUnavailable = errors.New("storage backend not configured")

// defaultMaxLogoKB caps an uploaded logo when storage.max_logo_kb is unset.
const defaultMaxLogoKB = 2048

// maxLogoBytes returns the configured per-logo upload limit in bytes.
func maxLogoBytes() int64 {
	kb := viper.GetInt64("storage.max_logo_kb")
	if kb <= 0 {
		kb = defaultMaxLogoKB
	}
	return kb << 10
}

// Upload validates the bytes, stores the blob and records its metadata on the
// reference, replacing any previous logo. Rolls back the blob if the metadata
// write fails, and removes the superseded blob when the storage key changes.
// Callers (handlers) enforce the lock / already-has-logo policy beforehand.
func Upload(refID uuid.UUID, src io.Reader) (purchases.SharedReference, error) {
	if storage.R() == nil {
		return purchases.SharedReference{}, ErrStorageUnavailable
	}

	ref, found, err := purchases.R().GetSharedReference(refID)
	if err != nil {
		return purchases.SharedReference{}, err
	}
	if !found {
		return purchases.SharedReference{}, purchases.ErrSharedReferenceNotFound
	}

	// Read under the cap (+1 byte to detect an over-limit body).
	max := maxLogoBytes()
	data, err := io.ReadAll(io.LimitReader(src, max+1))
	if err != nil {
		return purchases.SharedReference{}, err
	}
	if int64(len(data)) > max {
		return purchases.SharedReference{}, purchases.ErrLogoTooLarge
	}

	mimeType, ext, err := detectLogoType(data)
	if err != nil {
		return purchases.SharedReference{}, err
	}

	key := "logos/" + refID.String() + ext
	if _, err := storage.R().Save(key, bytes.NewReader(data)); err != nil {
		return purchases.SharedReference{}, err
	}

	if err := purchases.R().SetSharedReferenceLogo(refID, key, mimeType, int64(len(data))); err != nil {
		cleanupBlob(key)
		return purchases.SharedReference{}, err
	}

	// Drop the previous blob if the extension (hence key) changed.
	if ref.LogoStorageKey != "" && ref.LogoStorageKey != key {
		cleanupBlob(ref.LogoStorageKey)
	}

	ref.LogoStorageKey = key
	ref.LogoMimeType = mimeType
	ref.LogoSizeBytes = int64(len(data))
	ref.HasLogo = true
	return ref, nil
}

// Open returns a reference's logo metadata together with a reader over its bytes.
// The caller must Close the returned reader. Returns ErrSharedReferenceLogoNotFound
// when the reference has no logo.
func Open(refID uuid.UUID) (purchases.SharedReference, io.ReadCloser, error) {
	if storage.R() == nil {
		return purchases.SharedReference{}, nil, ErrStorageUnavailable
	}
	ref, found, err := purchases.R().GetSharedReference(refID)
	if err != nil {
		return purchases.SharedReference{}, nil, err
	}
	if !found {
		return purchases.SharedReference{}, nil, purchases.ErrSharedReferenceNotFound
	}
	if ref.LogoStorageKey == "" {
		return purchases.SharedReference{}, nil, purchases.ErrSharedReferenceLogoNotFound
	}
	rc, err := storage.R().Open(ref.LogoStorageKey)
	if err != nil {
		return purchases.SharedReference{}, nil, err
	}
	return ref, rc, nil
}

// Delete removes a reference's logo (metadata + blob). Returns
// ErrSharedReferenceLogoNotFound when there is nothing to delete.
func Delete(refID uuid.UUID) error {
	if storage.R() == nil {
		return ErrStorageUnavailable
	}
	key, err := purchases.R().ClearSharedReferenceLogo(refID)
	if err != nil {
		return err
	}
	if key == "" {
		return purchases.ErrSharedReferenceLogoNotFound
	}
	cleanupBlob(key)
	return nil
}

// detectLogoType validates the uploaded bytes and returns the resolved MIME type
// and file extension. SVG is recognised by a light XML sniff (Go's image package
// cannot decode it); raster images are validated by a real decode.
func detectLogoType(data []byte) (mimeType, ext string, err error) {
	if isSVG(data) {
		return "image/svg+xml", ".svg", nil
	}
	_, format, derr := image.DecodeConfig(bytes.NewReader(data))
	if derr != nil {
		return "", "", purchases.ErrLogoUnsupportedType
	}
	switch format {
	case "png":
		return "image/png", ".png", nil
	case "jpeg":
		return "image/jpeg", ".jpg", nil
	case "gif":
		return "image/gif", ".gif", nil
	case "webp":
		return "image/webp", ".webp", nil
	default:
		return "", "", purchases.ErrLogoUnsupportedType
	}
}

// isSVG reports whether data is a well-formed XML document whose root element is
// <svg>. It scans tokens until the first start element, so a leading XML prolog,
// BOM or whitespace is tolerated.
func isSVG(data []byte) bool {
	// Strip a UTF-8 BOM (0xEF 0xBB 0xBF) and surrounding whitespace before sniffing.
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return false
	}
	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok {
			return strings.EqualFold(se.Name.Local, "svg")
		}
	}
}

// cleanupBlob best-effort removes a stored blob after a failed metadata write or a
// superseded/deleted logo.
func cleanupBlob(key string) {
	if err := storage.R().Delete(key); err != nil {
		zap.L().Warn("logosvc: failed to clean up logo blob", zap.String("key", key), zap.Error(err))
	}
}

// ReadValidated reads an uploaded logo under the configured size cap and checks
// its type. Shared with other logo owners (e.g. the user's payment accounts).
func ReadValidated(src io.Reader) (data []byte, mimeType, ext string, err error) {
	max := maxLogoBytes()
	data, err = io.ReadAll(io.LimitReader(src, max+1))
	if err != nil {
		return nil, "", "", err
	}
	if int64(len(data)) > max {
		return nil, "", "", purchases.ErrLogoTooLarge
	}
	mimeType, ext, err = detectLogoType(data)
	return data, mimeType, ext, err
}

// CleanupBlob best-effort removes a stored blob.
func CleanupBlob(key string) { cleanupBlob(key) }
