package storage

import (
	"io"
	"os"
	"path/filepath"
)

// LocalStorage stores blobs on the local filesystem under a base directory. Keys
// are interpreted as slash-separated relative paths beneath basePath.
type LocalStorage struct {
	basePath string
}

// NewLocalStorage returns a LocalStorage rooted at basePath.
func NewLocalStorage(basePath string) *LocalStorage {
	return &LocalStorage{basePath: basePath}
}

// path resolves a storage key to an absolute filesystem path within basePath.
func (l *LocalStorage) path(key string) string {
	return filepath.Join(l.basePath, filepath.FromSlash(key))
}

// Save writes r to the file at key, creating parent directories as needed.
func (l *LocalStorage) Save(key string, r io.Reader) (int64, error) {
	p := l.path(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return 0, err
	}
	f, err := os.Create(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	n, err := io.Copy(f, r)
	if err != nil {
		// Best-effort cleanup of the partial file.
		_ = os.Remove(p)
		return 0, err
	}
	return n, nil
}

// Open opens the file at key for reading.
func (l *LocalStorage) Open(key string) (io.ReadCloser, error) {
	return os.Open(l.path(key))
}

// Delete removes the file at key, treating a missing file as success.
func (l *LocalStorage) Delete(key string) error {
	err := os.Remove(l.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
