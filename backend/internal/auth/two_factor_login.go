package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/sso"
	"github.com/Zapharaos/purch-backend/internal/auth/twofactor"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/google/uuid"
)

const (
	challengeTTL         = 5 * time.Minute
	challengeMaxAttempts = 5
	challengePrefix      = "2fa-challenge:"
	challengeTriesPrefix = "2fa-challenge-tries:"
)

// ErrChallengeExpired is returned when the first login step must be done again.
var ErrChallengeExpired = errors.New("two-factor-challenge-expired")

// loginChallenge is a login waiting for its second factor. The store holds it under the
// hash of the token given to the client.
type loginChallenge struct {
	UserID   uuid.UUID `json:"userId"`
	IssuedAt time.Time `json:"issuedAt"`
	// SSO is set when the first factor was an identity provider not linked to the account yet.
	SSO *ssoGrant `json:"sso,omitempty"`
}

// newLoginChallenge starts the second step of a login. required is false when the user
// has no second factor. See GenerateToken for start.
func newLoginChallenge(ctx context.Context, userID uuid.UUID, start time.Time, grant *ssoGrant) (answer JwtToken, required bool, err error) {
	enabled, err := twofactor.Enabled(userID)
	if err != nil || !enabled {
		return JwtToken{}, false, err
	}
	token, err := sso.RandomToken()
	if err != nil {
		return JwtToken{}, false, err
	}
	data, err := json.Marshal(loginChallenge{UserID: userID, IssuedAt: start, SSO: grant})
	if err != nil {
		return JwtToken{}, false, err
	}
	if err := kvstore.R().Set(ctx, challengePrefix+hashKey(token), string(data), challengeTTL); err != nil {
		return JwtToken{}, false, err
	}
	return JwtToken{TwoFactorRequired: true, ChallengeToken: token}, true, nil
}

type twoFactorTokenRequest struct {
	ChallengeToken string `json:"challengeToken"`
	Code           string `json:"code"`
}

// GetTokenTwoFactor godoc
//
//	@ID				GetTokenTwoFactor
//	@Summary		Complete a login with the second factor
//	@Description	Exchanges the challengeToken of POST /auth/token (or of an SSO exchange) and a code for a JWT, delivered as by POST /auth/token. The code comes from the authenticator app or is a recovery code; each is accepted once. A challenge lasts 5 minutes and 5 attempts.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			request	body		auth.twoFactorTokenRequest	true	"challenge token and code"
//	@Success		200		{object}	auth.JwtToken				"JWT token issued"
//	@Failure		400		{object}	render.ErrorResponse		"two-factor-code-invalid"
//	@Failure		401		{object}	render.ErrorResponse		"two-factor-challenge-expired"
//	@Failure		403		{object}	render.ErrorResponse		"account-blocked"
//	@Failure		429		{object}	render.ErrorResponse		"two-factor-too-many-attempts"
//	@Failure		500		{object}	render.ErrorResponse		"Internal Server Error"
//	@Failure		503		{object}	render.ErrorResponse		"encryption-key-missing"
//	@Router			/api/v1/auth/token/2fa [post]
func (a *Auth) GetTokenTwoFactor(w http.ResponseWriter, r *http.Request) {
	var req twoFactorTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ChallengeToken == "" {
		render.BadRequest(w, r, nil)
		return
	}
	ctx := r.Context()
	key := hashKey(req.ChallengeToken)

	start := time.Now()
	data, found, err := kvstore.R().Get(ctx, challengePrefix+key)
	if err != nil {
		render.Error(w, r, err, "GetTokenTwoFactor")
		return
	}
	var challenge loginChallenge
	if !found || json.Unmarshal([]byte(data), &challenge) != nil ||
		isTokenInvalidated(ctx, challenge.UserID.String(), challenge.IssuedAt) {
		challengeExpired(w, r)
		return
	}
	user, found, err := users.R().Get(challenge.UserID)
	if err != nil {
		render.Error(w, r, err, "GetTokenTwoFactor")
		return
	}
	if !found {
		challengeExpired(w, r)
		return
	}
	if refuseBlocked(w, r, user) {
		return
	}

	allowed, err := kvstore.AllowAttempt(ctx, challengeTriesPrefix+key, challengeMaxAttempts, challengeTTL)
	if err != nil {
		render.Error(w, r, err, "GetTokenTwoFactor")
		return
	}
	if !allowed {
		_ = kvstore.R().Del(ctx, challengePrefix+key)
		challengeExpired(w, r)
		return
	}

	if err := twofactor.Verify(ctx, user.ID, req.Code, true); err != nil {
		if errors.Is(err, twofactor.ErrCodeInvalid) {
			background.Go(func() { events.LogFailure(r, user.Email, &user.ID) })
			background.Go(func() { handleFailedLoginAttempt(r, user.Email) })
		}
		twofactor.RenderError(w, r, err)
		return
	}
	// Single use, even for two requests holding two valid codes.
	if _, found, err := kvstore.R().GetDel(ctx, challengePrefix+key); err != nil || !found {
		challengeExpired(w, r)
		return
	}

	if challenge.SSO != nil {
		if err := challenge.SSO.link(ctx, user.ID); err != nil {
			render.Error(w, r, err, "GetTokenTwoFactor.sso")
			return
		}
		start = time.Now() // the link signed everyone out
	}
	background.Go(func() { clearFailedLoginCounter(r, user.Email) })
	token, err := a.CompleteLogin(r, user, start)
	if err != nil {
		render.Error(w, r, err, "GetTokenTwoFactor")
		return
	}
	renderLogin(w, r, token)
}

func challengeExpired(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusUnauthorized)
	render.JSON(w, r, render.ErrorResponse{Title: "Unauthorized", Message: ErrChallengeExpired.Error()})
}
