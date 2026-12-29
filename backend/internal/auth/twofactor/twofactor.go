// Package twofactor implements two-factor authentication with an authenticator app (TOTP)
// and single-use recovery codes. The login itself lives in the auth package.
package twofactor

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/Zapharaos/purch-backend/internal/secrets"
	"github.com/Zapharaos/purch-backend/internal/totp"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

const (
	issuer = "Purch"
	// A user gets this many wrong codes per window, whatever the endpoint checking them.
	maxFailures   = 10
	failureWindow = 15 * time.Minute
)

var (
	ErrCodeInvalid     = errors.New("two-factor-code-invalid")
	ErrCodeRequired    = errors.New("two-factor-code-required")
	ErrNotEnabled      = errors.New("two-factor-not-enabled")
	ErrAlreadyEnabled  = errors.New("two-factor-already-enabled")
	ErrTooManyAttempts = errors.New("two-factor-too-many-attempts")
)

// Status is what a user (or an administrator) sees of the configuration.
type Status struct {
	Enabled                bool       `json:"enabled"`
	EnabledAt              *time.Time `json:"enabledAt,omitempty"`
	RecoveryCodesRemaining int        `json:"recoveryCodesRemaining"`
}

// Setup is the pending secret to add to an authenticator app.
type Setup struct {
	Secret     string `json:"secret"`
	OtpauthURI string `json:"otpauthUri"`
	QRCode     string `json:"qrCode"` // PNG as a data: URI, rendered here: the secret is sent to no third party
}

// aad binds an encrypted secret to its user, so that a row copied to another user is useless.
func aad(userID uuid.UUID) string { return "totp:" + userID.String() }

func failuresKey(userID uuid.UUID) string { return "2fa-failures:" + userID.String() }

// hashRecoveryCode is keyed with the JWT key, not the encryption key: recovery codes
// still work when the encryption key is lost.
func hashRecoveryCode(userID uuid.UUID, code string) string {
	mac := hmac.New(sha256.New, []byte(viper.GetString("auth.jwt_signing_key")))
	mac.Write([]byte("recovery-code:" + userID.String() + ":" + totp.NormalizeRecoveryCode(code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func newRecoveryCodes(userID uuid.UUID) (codes, hashes []string, err error) {
	codes, err = totp.GenerateRecoveryCodes(totp.RecoveryCodeCount)
	for _, code := range codes {
		hashes = append(hashes, hashRecoveryCode(userID, code))
	}
	return codes, hashes, err
}

// Enabled reports whether the user logs in with a second factor.
func Enabled(userID uuid.UUID) (bool, error) {
	config, found, err := R().Get(userID)
	return found && config.EnabledAt != nil, err
}

// GetStatus returns the configuration status of a user.
func GetStatus(userID uuid.UUID) (Status, error) {
	config, found, err := R().Get(userID)
	if err != nil || !found || config.EnabledAt == nil {
		return Status{}, err
	}
	remaining, err := R().CountRecoveryCodes(userID)
	return Status{Enabled: true, EnabledAt: config.EnabledAt, RecoveryCodesRemaining: remaining}, err
}

// BeginSetup generates a secret, unused until ConfirmSetup.
func BeginSetup(userID uuid.UUID, account string) (Setup, error) {
	secret, err := totp.GenerateSecret()
	if err != nil {
		return Setup{}, err
	}
	encrypted, err := secrets.Encrypt(secret, aad(userID))
	if err != nil {
		return Setup{}, err
	}
	if err := R().SavePending(userID, encrypted); err != nil {
		return Setup{}, err
	}
	uri := totp.URI(issuer, account, secret)
	qrCode, err := totp.QRCodeDataURI(uri)
	return Setup{Secret: secret, OtpauthURI: uri, QRCode: qrCode}, err
}

// ConfirmSetup enables two-factor authentication once the app proved it has the secret.
// It returns the recovery codes, which cannot be read again.
func ConfirmSetup(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	config, found, err := R().Get(userID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotEnabled
	}
	if config.EnabledAt != nil {
		return nil, ErrAlreadyEnabled
	}
	if err := countAttempt(ctx, userID); err != nil {
		return nil, err
	}
	step, err := matchStep(config, code)
	if err != nil {
		return nil, err
	}
	codes, hashes, err := newRecoveryCodes(userID)
	if err != nil {
		return nil, err
	}
	if err := R().Enable(userID, config.Secret, step, hashes); err != nil {
		return nil, err
	}
	_ = kvstore.R().Del(ctx, failuresKey(userID))
	return codes, nil
}

// RegenerateRecoveryCodes replaces every recovery code of a user.
func RegenerateRecoveryCodes(userID uuid.UUID) ([]string, error) {
	codes, hashes, err := newRecoveryCodes(userID)
	if err != nil {
		return nil, err
	}
	return codes, R().ReplaceRecoveryCodes(userID, hashes)
}

// Verify checks and consumes the second factor of a user: a code of the authenticator app,
// or a recovery code when allowRecovery is set. A code is accepted once.
func Verify(ctx context.Context, userID uuid.UUID, code string, allowRecovery bool) error {
	config, found, err := R().Get(userID)
	if err != nil {
		return err
	}
	if !found || config.EnabledAt == nil {
		return ErrNotEnabled
	}
	if code == "" {
		return ErrCodeRequired
	}
	if err := countAttempt(ctx, userID); err != nil {
		return err
	}

	var accepted bool
	if allowRecovery && totp.LooksLikeRecoveryCode(code) {
		accepted, err = R().ConsumeRecoveryCode(userID, hashRecoveryCode(userID, code))
	} else {
		var step int64
		if step, err = matchStep(config, code); err != nil {
			return err
		}
		accepted, err = R().ConsumeStep(userID, step)
	}
	if err != nil {
		return err
	}
	if !accepted {
		return ErrCodeInvalid
	}
	_ = kvstore.R().Del(ctx, failuresKey(userID))
	return nil
}

func matchStep(config Config, code string) (int64, error) {
	secret, err := secrets.Decrypt(config.Secret, aad(config.UserID))
	if err != nil {
		return 0, err
	}
	step, ok := totp.Validate(secret, code, time.Now(), config.LastUsedStep)
	if !ok {
		return 0, ErrCodeInvalid
	}
	return step, nil
}

func countAttempt(ctx context.Context, userID uuid.UUID) error {
	allowed, err := kvstore.AllowAttempt(ctx, failuresKey(userID), maxFailures, failureWindow)
	if err == nil && !allowed {
		return ErrTooManyAttempts
	}
	return err
}

// RenderError answers an error of this package with its status and code.
func RenderError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrCodeInvalid), errors.Is(err, ErrCodeRequired):
		render.BadRequest(w, r, err)
	case errors.Is(err, ErrNotEnabled), errors.Is(err, ErrAlreadyEnabled):
		render.Conflict(w, r, err)
	case errors.Is(err, ErrTooManyAttempts):
		render.TooManyRequests(w, r, err, failureWindow)
	case errors.Is(err, secrets.ErrUnavailable):
		render.ServiceUnavailable(w, r, err)
	default:
		render.Error(w, r, err, "two-factor authentication")
	}
}
