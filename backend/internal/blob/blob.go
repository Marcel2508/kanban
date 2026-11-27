// Package blob stores binary objects (issue attachments, the branding logo) behind a small
// interface so handlers don't touch the file system directly and tests can use memory.
package blob

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrTooLarge is returned when a write exceeds its byte limit. Nothing is stored in that case.
var ErrTooLarge = errors.New("blob: too large")

// ErrNotFound is returned by Open for unknown names.
var ErrNotFound = fs.ErrNotExist

// File is an opened blob: seekable (for HTTP range requests) and stat-able (size, mtime).
type File interface {
	io.ReadSeekCloser
	Stat() (fs.FileInfo, error)
}

// Store keeps blobs under flat names (no path separators).
type Store interface {
	// Create stores r under a new name. It fails if name already exists. When r yields more
	// than limit bytes (limit > 0) it returns ErrTooLarge and stores nothing.
	Create(name string, r io.Reader, limit int64) (int64, error)
	// Replace atomically writes r under name, replacing an existing blob.
	Replace(name string, r io.Reader, limit int64) (int64, error)
	// Open opens a blob for reading.
	Open(name string) (File, error)
	// Remove deletes a blob; removing a missing blob is not an error.
	Remove(name string) error
}

// ValidName reports whether name is a flat blob name (no separators, not "." or "..").
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && !strings.ContainsRune(name, 0)
}

func checkName(name string) error {
	if !ValidName(name) {
		return fmt.Errorf("blob: invalid name %q", name)
	}
	return nil
}

// copyLimited copies at most limit bytes (limit <= 0: unlimited) and reports ErrTooLarge
// when r has more.
func copyLimited(w io.Writer, r io.Reader, limit int64) (int64, error) {
	if limit <= 0 {
		return io.Copy(w, r)
	}
	n, err := io.Copy(w, io.LimitReader(r, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, ErrTooLarge
	}
	return n, nil
}

// ---------- file system ----------

// Dir stores blobs as files in a directory (created on first write).
type Dir struct {
	Root string
}

func (d Dir) path(name string) string { return filepath.Join(d.Root, name) }

// Create implements Store.
func (d Dir) Create(name string, r io.Reader, limit int64) (int64, error) {
	if err := checkName(name); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(d.Root, 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(d.path(name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := copyLimited(f, r, limit)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(d.path(name))
		return n, err
	}
	return n, nil
}

// Replace implements Store (write to a temp file, then rename).
func (d Dir) Replace(name string, r io.Reader, limit int64) (int64, error) {
	if err := checkName(name); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(d.Root, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(d.Root, "."+name+"-*")
	if err != nil {
		return 0, err
	}
	n, err := copyLimited(tmp, r, limit)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), d.path(name))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return n, err
	}
	return n, nil
}

// Open implements Store.
func (d Dir) Open(name string) (File, error) {
	if err := checkName(name); err != nil {
		return nil, ErrNotFound
	}
	return os.Open(d.path(name))
}

// Remove implements Store.
func (d Dir) Remove(name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	if err := os.Remove(d.path(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ---------- memory (tests) ----------

// Memory is an in-memory Store for tests.
type Memory struct {
	mu    sync.Mutex
	blobs map[string][]byte
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory { return &Memory{blobs: map[string][]byte{}} }

// Create implements Store.
func (m *Memory) Create(name string, r io.Reader, limit int64) (int64, error) {
	return m.put(name, r, limit, false)
}

// Replace implements Store.
func (m *Memory) Replace(name string, r io.Reader, limit int64) (int64, error) {
	return m.put(name, r, limit, true)
}

func (m *Memory) put(name string, r io.Reader, limit int64, replace bool) (int64, error) {
	if err := checkName(name); err != nil {
		return 0, err
	}
	var buf bytes.Buffer
	n, err := copyLimited(&buf, r, limit)
	if err != nil {
		return n, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blobs[name]; ok && !replace {
		return 0, fs.ErrExist
	}
	m.blobs[name] = buf.Bytes()
	return n, nil
}

// Open implements Store.
func (m *Memory) Open(name string) (File, error) {
	m.mu.Lock()
	b, ok := m.blobs[name]
	m.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	return &memFile{Reader: bytes.NewReader(b), name: name, size: int64(len(b))}, nil
}

// Remove implements Store.
func (m *Memory) Remove(name string) error {
	m.mu.Lock()
	delete(m.blobs, name)
	m.mu.Unlock()
	return nil
}

// Names returns the stored names (for test assertions).
func (m *Memory) Names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.blobs))
	for k := range m.blobs {
		out = append(out, k)
	}
	return out
}

type memFile struct {
	*bytes.Reader
	name string
	size int64
}

func (f *memFile) Close() error { return nil }

func (f *memFile) Stat() (fs.FileInfo, error) { return memInfo{name: f.name, size: f.size}, nil }

type memInfo struct {
	name string
	size int64
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o644 }
func (i memInfo) ModTime() time.Time { return time.Time{} }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }
