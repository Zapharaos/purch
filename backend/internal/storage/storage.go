// Package storage provides a small abstraction over a blob/file store used for
// user uploads (purchase attachments, …). A local disk implementation backs it
// today; the interface leaves room for an object-store (S3/MinIO) backend later.
package storage

import (
	"io"
	"sync"
)

// Storage persists opaque file blobs keyed by an application-controlled string.
// Keys are never derived from user input, so implementations may treat them as
// safe relative paths.
type Storage interface {
	// Save writes r under key and returns the number of bytes written.
	Save(key string, r io.Reader) (int64, error)
	// Open returns a reader over the blob at key. The caller must Close it.
	Open(key string) (io.ReadCloser, error)
	// Delete removes the blob at key. Removing a missing key is not an error.
	Delete(key string) error
}

var (
	_globalMu sync.RWMutex
	_global   Storage
)

// R returns the global storage singleton.
func R() Storage {
	_globalMu.RLock()
	defer _globalMu.RUnlock()
	return _global
}

// ReplaceGlobals sets the global storage singleton and returns a restore func.
func ReplaceGlobals(s Storage) func() {
	_globalMu.Lock()
	defer _globalMu.Unlock()

	prev := _global
	_global = s
	return func() { ReplaceGlobals(prev) }
}
