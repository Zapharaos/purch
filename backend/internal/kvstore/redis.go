package kvstore

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// errNoRedis is returned by write operations when the Redis client is unavailable
// (not yet connected or currently down). Reads fail open (treated as a miss) to
// mirror the previous behaviour where a lookup error meant "not revoked".
var errNoRedis = errors.New("redis client unavailable")

// RedisStore is a Store backed by Redis. It resolves the client lazily through a
// provider so that a reconnect (which swaps the underlying client) is picked up
// transparently without re-pointing the global store.
type RedisStore struct {
	clientFn func() *redis.Client
}

// NewRedisStore returns a Redis-backed store. clientFn must return the current
// client (or nil when Redis is unavailable).
func NewRedisStore(clientFn func() *redis.Client) *RedisStore {
	return &RedisStore{clientFn: clientFn}
}

func (s *RedisStore) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	c := s.clientFn()
	if c == nil {
		return errNoRedis
	}
	return c.Set(ctx, key, value, ttl).Err()
}

func (s *RedisStore) Get(ctx context.Context, key string) (string, bool, error) {
	c := s.clientFn()
	if c == nil {
		return "", false, nil
	}
	val, err := c.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *RedisStore) GetDel(ctx context.Context, key string) (string, bool, error) {
	c := s.clientFn()
	if c == nil {
		return "", false, nil
	}
	val, err := c.GetDel(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *RedisStore) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	c := s.clientFn()
	if c == nil {
		return 0, errNoRedis
	}
	pipe := c.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return incr.Val(), nil
}

func (s *RedisStore) Del(ctx context.Context, key string) error {
	c := s.clientFn()
	if c == nil {
		return errNoRedis
	}
	return c.Del(ctx, key).Err()
}

func (s *RedisStore) Exists(ctx context.Context, key string) (bool, error) {
	c := s.clientFn()
	if c == nil {
		return false, nil
	}
	n, err := c.Exists(ctx, key).Result()
	return n > 0, err
}
