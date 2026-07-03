package sso

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/Zapharaos/purch-backend/internal/database"
	"github.com/redis/go-redis/v9"
)

const (
	statePrefix  = "sso-state:"
	ticketPrefix = "sso-ticket:"
	stateTTL     = 10 * time.Minute
	ticketTTL    = 60 * time.Second
)

// FlowState is the per-login data bound to a CSRF state token and held in Redis
// for the duration of the authorization round-trip.
type FlowState struct {
	Provider string `json:"p"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
}

// RandomToken returns a URL-safe, cryptographically random token.
func RandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func client() *redis.Client { return database.DB().Redis().Client }

// StoreState persists the flow state under a CSRF state token (single-use).
func StoreState(ctx context.Context, state string, fs FlowState) error {
	data, err := json.Marshal(fs)
	if err != nil {
		return err
	}
	return client().Set(ctx, statePrefix+state, data, stateTTL).Err()
}

// PopState atomically fetches and deletes the flow state for a CSRF state token.
// The bool is false when the state is unknown or expired.
func PopState(ctx context.Context, state string) (FlowState, bool, error) {
	val, err := client().GetDel(ctx, statePrefix+state).Result()
	if err == redis.Nil {
		return FlowState{}, false, nil
	}
	if err != nil {
		return FlowState{}, false, err
	}
	var fs FlowState
	if err := json.Unmarshal([]byte(val), &fs); err != nil {
		return FlowState{}, false, err
	}
	return fs, true, nil
}

// StoreTicket holds an issued JWT under a one-time handoff code so the front-end
// can exchange it without exposing the token in a redirect URL.
func StoreTicket(ctx context.Context, code, token string) error {
	return client().Set(ctx, ticketPrefix+code, token, ticketTTL).Err()
}

// PopTicket atomically fetches and deletes the JWT bound to a handoff code.
func PopTicket(ctx context.Context, code string) (string, bool, error) {
	val, err := client().GetDel(ctx, ticketPrefix+code).Result()
	if err == redis.Nil {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}
