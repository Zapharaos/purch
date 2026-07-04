package kvstore

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// runStoreSuite exercises the full Store contract; it is run against every backend
// so both implementations are guaranteed to behave identically.
func runStoreSuite(t *testing.T, s Store) {
	t.Helper()
	ctx := context.Background()

	// Set / Get round-trip.
	if err := s.Set(ctx, "k", "v", 0); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if v, ok, err := s.Get(ctx, "k"); err != nil || !ok || v != "v" {
		t.Fatalf("Get: got %q ok=%v err=%v", v, ok, err)
	}

	// Missing key.
	if _, ok, _ := s.Get(ctx, "absent"); ok {
		t.Fatal("missing key must not be found")
	}
	if ok, _ := s.Exists(ctx, "k"); !ok {
		t.Fatal("k must exist")
	}

	// GetDel is single-use.
	if v, ok, _ := s.GetDel(ctx, "k"); !ok || v != "v" {
		t.Fatalf("GetDel: got %q ok=%v", v, ok)
	}
	if ok, _ := s.Exists(ctx, "k"); ok {
		t.Fatal("k must be gone after GetDel")
	}

	// Incr treats a missing key as 0 and returns the new value.
	if n, _ := s.Incr(ctx, "c", time.Minute); n != 1 {
		t.Fatalf("first Incr = %d, want 1", n)
	}
	if n, _ := s.Incr(ctx, "c", time.Minute); n != 2 {
		t.Fatalf("second Incr = %d, want 2", n)
	}

	// Del removes a key.
	_ = s.Set(ctx, "d", "x", 0)
	_ = s.Del(ctx, "d")
	if ok, _ := s.Exists(ctx, "d"); ok {
		t.Fatal("d must be deleted")
	}
}

func newMiniredisStore(t *testing.T) (*RedisStore, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	return NewRedisStore(func() *redis.Client { return client }), mr
}

func TestMemoryStore(t *testing.T) { runStoreSuite(t, NewMemoryStore()) }
func TestRedisStore(t *testing.T)  { s, _ := newMiniredisStore(t); runStoreSuite(t, s) }

// TestMemoryStoreTTL verifies keys expire after their TTL.
func TestMemoryStoreTTL(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	if err := s.Set(ctx, "k", "v", 20*time.Millisecond); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, ok, _ := s.Get(ctx, "k"); !ok {
		t.Fatal("key must exist before its TTL")
	}
	time.Sleep(40 * time.Millisecond)
	if _, ok, _ := s.Get(ctx, "k"); ok {
		t.Fatal("key must expire after its TTL")
	}
}

// TestRedisStoreTTL uses miniredis' clock control to verify TTL expiry.
func TestRedisStoreTTL(t *testing.T) {
	s, mr := newMiniredisStore(t)
	ctx := context.Background()
	if err := s.Set(ctx, "k", "v", time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	mr.FastForward(2 * time.Minute)
	if _, ok, _ := s.Get(ctx, "k"); ok {
		t.Fatal("key must expire after its TTL")
	}
}

// TestRedisStoreNilClient checks the fail-open behaviour when Redis is unavailable:
// reads report a clean miss, writes return an error.
func TestRedisStoreNilClient(t *testing.T) {
	s := NewRedisStore(func() *redis.Client { return nil })
	ctx := context.Background()
	if _, ok, err := s.Get(ctx, "k"); ok || err != nil {
		t.Fatalf("nil-client Get should be a clean miss, got ok=%v err=%v", ok, err)
	}
	if ok, err := s.Exists(ctx, "k"); ok || err != nil {
		t.Fatalf("nil-client Exists should be false, got ok=%v err=%v", ok, err)
	}
	if err := s.Set(ctx, "k", "v", 0); err == nil {
		t.Fatal("nil-client Set should return an error")
	}
}
