// Package kvstore is a small ephemeral key-value store with per-key TTLs. It backs
// the JWT revocation blocklist, the SSO login flow state and the failed-login
// throttle counter — none of which need durability.
//
// Two interchangeable backends are provided:
//
//   - memory: an in-process map. Zero external dependencies, ideal for a single
//     instance on a constrained host. State is lost on restart (a revoked-but-
//     unexpired JWT could work again until it expires; in-flight SSO logins must be
//     retried; soft-lock counters reset) and is not shared across replicas.
//   - redis: shared, survives restarts and works across multiple backend replicas.
//
// The backend is selected at startup (see app.initKVStore, driven by redis.enabled).
package kvstore

import (
	"context"
	"strconv"
	"sync"
	"time"
)

// Store is the ephemeral key-value contract. All values are strings; a ttl of 0
// means "no expiry". Implementations must be safe for concurrent use.
type Store interface {
	// Set stores value under key with the given TTL (0 = no expiry).
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	// Get returns the value and whether the key exists (and has not expired).
	Get(ctx context.Context, key string) (value string, found bool, err error)
	// GetDel atomically returns and deletes the value bound to key.
	GetDel(ctx context.Context, key string) (value string, found bool, err error)
	// Incr increments the integer stored at key (treating a missing key as 0) and
	// (re)sets its TTL, returning the new value. Used for the rolling failure window.
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	// Del removes a key (no error if absent).
	Del(ctx context.Context, key string) error
	// Exists reports whether key exists (and has not expired).
	Exists(ctx context.Context, key string) (bool, error)
}

var (
	_globalMu sync.RWMutex
	_global   Store
)

// R returns the global key-value store. It is never nil once app initialization has
// run; as a defensive fallback it lazily initializes an in-memory store.
func R() Store {
	_globalMu.RLock()
	s := _global
	_globalMu.RUnlock()
	if s != nil {
		return s
	}

	_globalMu.Lock()
	defer _globalMu.Unlock()
	if _global == nil {
		_global = NewMemoryStore()
	}
	return _global
}

// ReplaceGlobals sets the global store and returns a function restoring the previous
// one (handy in tests).
func ReplaceGlobals(store Store) func() {
	_globalMu.Lock()
	defer _globalMu.Unlock()
	prev := _global
	_global = store
	return func() { ReplaceGlobals(prev) }
}

// AllowAttempt counts an attempt under key and reports whether it is within limit. The
// window restarts at each counted attempt; clear the key (Del) after a success. The count
// happens before the caller checks anything, so parallel guesses cannot exceed the limit,
// and a store failure is an error: callers must refuse the attempt.
func AllowAttempt(ctx context.Context, key string, limit int64, window time.Duration) (bool, error) {
	// Refused attempts are not counted, or retrying would extend the lock forever.
	if val, found, err := R().Get(ctx, key); err != nil {
		return false, err
	} else if n, _ := strconv.ParseInt(val, 10, 64); found && n >= limit {
		return false, nil
	}
	n, err := R().Incr(ctx, key, window)
	return err == nil && n <= limit, err
}
