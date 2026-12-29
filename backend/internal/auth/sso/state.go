package sso

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/Zapharaos/purch-backend/internal/kvstore"
)

const (
	statePrefix  = "sso-state:"
	ticketPrefix = "sso-ticket:"

	// StateTTL is the time left to log in at the provider.
	StateTTL = 10 * time.Minute
	// TicketTTL is the time left to the front-end to exchange the handoff code.
	TicketTTL = time.Minute
)

// FlowState is the per-login data bound to a CSRF state token and held in the
// key-value store for the duration of the authorization round-trip.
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

// StoreState persists the flow state under a CSRF state token (single-use).
func StoreState(ctx context.Context, state string, fs FlowState) error {
	data, err := json.Marshal(fs)
	if err != nil {
		return err
	}
	return kvstore.R().Set(ctx, statePrefix+state, string(data), StateTTL)
}

// PopState atomically fetches and deletes the flow state for a CSRF state token.
// The bool is false when the state is unknown or expired.
func PopState(ctx context.Context, state string) (FlowState, bool, error) {
	val, found, err := kvstore.R().GetDel(ctx, statePrefix+state)
	if err != nil || !found {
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
	return kvstore.R().Set(ctx, ticketPrefix+code, token, TicketTTL)
}

// PopTicket atomically fetches and deletes the JWT bound to a handoff code.
func PopTicket(ctx context.Context, code string) (string, bool, error) {
	return kvstore.R().GetDel(ctx, ticketPrefix+code)
}
