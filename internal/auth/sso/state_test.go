package sso

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/kvstore"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// setupMiniredis starts an in-memory Redis and points the global kvstore at a
// Redis-backed store over it, so the SSO flow-state helpers are exercised through
// the real Redis backend (and miniredis' FastForward can drive TTL expiry).
func setupMiniredis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(kvstore.ReplaceGlobals(kvstore.NewRedisStore(func() *redis.Client { return client })))
	return mr
}

var urlSafe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// TestRandomToken checks the CSRF/state/nonce tokens are unique, long enough and
// URL-safe.
func TestRandomToken(t *testing.T) {
	a, err := RandomToken()
	if err != nil {
		t.Fatalf("RandomToken: %v", err)
	}
	b, _ := RandomToken()
	if a == b {
		t.Fatal("random tokens must be unique")
	}
	if len(a) < 40 {
		t.Fatalf("token too short (%d chars) — insufficient entropy", len(a))
	}
	if !urlSafe.MatchString(a) {
		t.Fatalf("token must be URL-safe, got %q", a)
	}
}

// TestStateSingleUse is the core CSRF/replay defense: a stored flow state can be
// consumed exactly once, and unknown states are never accepted.
func TestStateSingleUse(t *testing.T) {
	setupMiniredis(t)
	ctx := context.Background()
	state := "state-token-123"
	fs := FlowState{Provider: "mock", Nonce: "nonce-x", Verifier: "verifier-y"}

	if err := StoreState(ctx, state, fs); err != nil {
		t.Fatalf("StoreState: %v", err)
	}

	got, ok, err := PopState(ctx, state)
	if err != nil || !ok {
		t.Fatalf("state must be found on first pop (ok=%v err=%v)", ok, err)
	}
	if got != fs {
		t.Fatalf("state round-trip mismatch: got %+v want %+v", got, fs)
	}

	if _, ok, _ := PopState(ctx, state); ok {
		t.Fatal("state must be single-use (replay/CSRF defense)")
	}
	if _, ok, _ := PopState(ctx, "never-stored"); ok {
		t.Fatal("unknown state must not be accepted")
	}
}

// TestStateExpiry ensures a stale state cannot be used after its TTL.
func TestStateExpiry(t *testing.T) {
	mr := setupMiniredis(t)
	ctx := context.Background()
	if err := StoreState(ctx, "s", FlowState{Provider: "mock"}); err != nil {
		t.Fatalf("StoreState: %v", err)
	}
	mr.FastForward(stateTTL + time.Second)
	if _, ok, _ := PopState(ctx, "s"); ok {
		t.Fatal("state must expire after stateTTL")
	}
}

// TestTicketSingleUse ensures the JWT handoff code cannot be replayed.
func TestTicketSingleUse(t *testing.T) {
	setupMiniredis(t)
	ctx := context.Background()

	if err := StoreTicket(ctx, "code-1", "the.jwt.token"); err != nil {
		t.Fatalf("StoreTicket: %v", err)
	}

	tok, ok, err := PopTicket(ctx, "code-1")
	if err != nil || !ok || tok != "the.jwt.token" {
		t.Fatalf("ticket must be retrievable once (tok=%q ok=%v err=%v)", tok, ok, err)
	}

	if _, ok, _ := PopTicket(ctx, "code-1"); ok {
		t.Fatal("handoff ticket must be single-use")
	}
}
