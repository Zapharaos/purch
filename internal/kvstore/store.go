package kvstore

import (
	"context"
	"sync"
	"time"
)

// Store is a minimal key-value interface used for JWT revocation, SSO flow
// state, and login throttling. Two implementations are provided: MemoryStore
// (default, zero external deps) and RedisStore (multi-instance deployments).
type Store interface {
	// Set stores a key-value pair with an optional TTL (0 = no expiry).
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	// Get retrieves a value. The bool is false on a miss; error is non-nil only
	// on a storage fault (not on a miss).
	Get(ctx context.Context, key string) (string, bool, error)
	// GetDel atomically fetches and deletes a key (single-use retrieve).
	GetDel(ctx context.Context, key string) (string, bool, error)
	// Incr atomically increments an integer key (created at 0 if absent) and
	// resets its TTL. Returns the value after increment.
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	// Del removes a key (no-op if absent).
	Del(ctx context.Context, key string) error
	// Exists reports whether a key is present.
	Exists(ctx context.Context, key string) (bool, error)
}

var (
	_globalMu sync.RWMutex
	_global   Store
)

// R returns the global Store, lazily initializing a MemoryStore if none has been
// set. Safe for concurrent use.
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

// ReplaceGlobals swaps the global Store and returns a function that restores
// the previous value — useful for tests.
func ReplaceGlobals(s Store) func() {
	_globalMu.Lock()
	defer _globalMu.Unlock()
	prev := _global
	_global = s
	return func() { ReplaceGlobals(prev) }
}
