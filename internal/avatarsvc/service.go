// Package avatarsvc centralises the orchestration of user profile pictures —
// validating the uploaded bytes, writing the blob to storage and recording the
// key/MIME on the user row as one logical unit (with rollback on failure), and
// serving the bytes back. Single-image model: a new upload replaces any previous
// avatar (old blob removed best-effort).
package avatarsvc

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var (
	// ErrStorageUnavailable is returned when the storage backend is not configured.
	ErrStorageUnavailable = errors.New("storage backend not configured")
	// ErrNotFound is returned when the user has no avatar.
	ErrNotFound = errors.New("avatar not found")
	// ErrTooLarge is returned when the uploaded file exceeds the size limit.
	ErrTooLarge = errors.New("avatar too large")
	// ErrUnsupportedType is returned when the uploaded bytes are not an accepted image.
	ErrUnsupportedType = errors.New("avatar type not allowed")
)

// defaultMaxAvatarMB caps an uploaded avatar when storage.max_avatar_mb is unset.
const defaultMaxAvatarMB = 5

// allowedMIMEs maps the accepted (sniffed) image types to their file extension.
var allowedMIMEs = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// MaxBytes returns the configured per-avatar upload limit in bytes.
func MaxBytes() int64 {
	mb := viper.GetInt64("storage.max_avatar_mb")
	if mb <= 0 {
		mb = defaultMaxAvatarMB
	}
	return mb << 20
}

// Upload validates the bytes, stores the blob and records it as the user's
// avatar, replacing (and removing) any previous one. Returns the updated user.
func Upload(userID uuid.UUID, src io.Reader) (users.User, error) {
	if storage.R() == nil {
		return users.User{}, ErrStorageUnavailable
	}

	// Read under the cap (+1 byte to detect an over-limit body).
	max := MaxBytes()
	data, err := io.ReadAll(io.LimitReader(src, max+1))
	if err != nil {
		return users.User{}, err
	}
	if int64(len(data)) > max {
		return users.User{}, ErrTooLarge
	}

	// Server-side MIME sniffing: the client-supplied type is never trusted.
	mimeType := http.DetectContentType(data)
	ext, ok := allowedMIMEs[mimeType]
	if !ok {
		return users.User{}, ErrUnsupportedType
	}

	// Capture the previous avatar so we can drop its blob once the swap succeeds.
	prev, found, err := users.R().Get(userID)
	if err != nil {
		return users.User{}, err
	}
	if !found {
		return users.User{}, ErrNotFound
	}

	key := "avatars/" + userID.String() + "/" + uuid.New().String() + ext
	if _, err := storage.R().Save(key, bytes.NewReader(data)); err != nil {
		return users.User{}, err
	}

	if err := users.R().SetAvatar(userID, key, mimeType); err != nil {
		cleanupBlob(key)
		return users.User{}, err
	}

	if prev.AvatarKey != nil && *prev.AvatarKey != "" && *prev.AvatarKey != key {
		cleanupBlob(*prev.AvatarKey)
	}

	prev.AvatarKey = &key
	prev.AvatarMime = &mimeType
	prev.HasAvatar = true
	return prev, nil
}

// Open returns the user's avatar metadata and a reader over its bytes. The caller
// must Close the returned reader. Returns ErrNotFound when the user has no avatar.
func Open(userID uuid.UUID) (users.User, io.ReadCloser, error) {
	if storage.R() == nil {
		return users.User{}, nil, ErrStorageUnavailable
	}
	u, found, err := users.R().Get(userID)
	if err != nil {
		return users.User{}, nil, err
	}
	if !found || u.AvatarKey == nil || *u.AvatarKey == "" {
		return users.User{}, nil, ErrNotFound
	}
	rc, err := storage.R().Open(*u.AvatarKey)
	if err != nil {
		return users.User{}, nil, err
	}
	return u, rc, nil
}

// Delete removes the user's avatar reference and its blob (best-effort).
// Idempotent: deleting a missing avatar is a no-op.
func Delete(userID uuid.UUID) error {
	u, found, err := users.R().Get(userID)
	if err != nil {
		return err
	}
	if !found || u.AvatarKey == nil || *u.AvatarKey == "" {
		return nil
	}
	if err := users.R().ClearAvatar(userID); err != nil {
		return err
	}
	if storage.R() != nil {
		cleanupBlob(*u.AvatarKey)
	}
	return nil
}

// cleanupBlob best-effort removes a stored blob after a failed metadata write or a
// superseded/deleted avatar.
func cleanupBlob(key string) {
	if err := storage.R().Delete(key); err != nil {
		zap.L().Warn("avatarsvc: failed to clean up avatar blob", zap.String("key", key), zap.Error(err))
	}
}
