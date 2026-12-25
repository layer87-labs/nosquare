// Package storage keeps the files of a building in a directory or in memory.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/layer87-labs/nosquare/building"
)

var (
	_ building.Store = (*Dir)(nil)
	_ building.Store = (*Memory)(nil)

	_ building.Remover = (*Dir)(nil)
	_ building.Remover = (*Memory)(nil)
)

// Dir is a building directory on disk. Links that lead out of it are not followed.
type Dir struct{ root *os.Root }

// OpenDir opens an existing directory; Close releases it.
func OpenDir(dir string) (*Dir, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Dir{root}, nil
}

// Close releases the directory.
func (d *Dir) Close() error { return d.root.Close() }

// List returns all files below a directory in lexical order.
func (d *Dir) List(ctx context.Context, dir string) ([]string, error) {
	var names []string
	err := fs.WalkDir(d.root.FS(), dir, func(name string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if name == dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if !entry.IsDir() {
			names = append(names, name)
		}
		return nil
	})
	slices.Sort(names)
	return names, err
}

// Open opens a file for reading.
func (d *Dir) Open(_ context.Context, name string) (io.ReadCloser, error) {
	return d.root.Open(filepath.FromSlash(name))
}

// Write replaces a file; readers see the old or the new content, never a part.
func (d *Dir) Write(_ context.Context, name string, data []byte) error {
	name = filepath.FromSlash(name)
	if err := d.root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	temporary := fmt.Sprintf("%s.%d.tmp", name, os.Getpid())
	if err := d.root.WriteFile(temporary, data, 0o644); err != nil { // the part that was written before the disk was full
		if left := d.root.Remove(temporary); !errors.Is(left, fs.ErrNotExist) {
			err = errors.Join(err, left)
		}
		return err
	}
	if err := d.root.Rename(temporary, name); err != nil {
		return errors.Join(err, d.root.Remove(temporary))
	}
	return nil
}

// Remove implements building.Remover. The directory stays.
func (d *Dir) Remove(_ context.Context, name string) error {
	return d.root.Remove(filepath.FromSlash(name))
}

// Append adds to the end of a file.
func (d *Dir) Append(_ context.Context, name string, data []byte) (err error) {
	name = filepath.FromSlash(name)
	if err := d.root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	file, err := d.root.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.Write(data)
	return err
}

// Memory keeps a building in memory, for tests and for uploads that are not stored yet.
type Memory struct {
	mu    sync.RWMutex
	files map[string][]byte
}

// NewMemory takes the initial files by path.
func NewMemory(files map[string][]byte) *Memory {
	m := &Memory{files: make(map[string][]byte, len(files))}
	for name, data := range files {
		m.files[path.Clean(name)] = bytes.Clone(data)
	}
	return m
}

// List returns all files below a directory in lexical order.
func (m *Memory) List(_ context.Context, dir string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var names []string
	for name := range m.files {
		if dir == "." || strings.HasPrefix(name, dir+"/") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// Open returns a copy of the file as it is now.
func (m *Memory) Open(_ context.Context, name string) (io.ReadCloser, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.files[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return io.NopCloser(bytes.NewReader(bytes.Clone(data))), nil
}

// Write replaces a file.
func (m *Memory) Write(_ context.Context, name string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = bytes.Clone(data)
	return nil
}

// Remove implements building.Remover.
func (m *Memory) Remove(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[name]; !ok {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
	}
	delete(m.files, name)
	return nil
}

// Append adds to the end of a file.
func (m *Memory) Append(_ context.Context, name string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = append(bytes.Clone(m.files[name]), data...)
	return nil
}
