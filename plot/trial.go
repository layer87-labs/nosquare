package plot

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
)

// Trial is a store that keeps what is written to itself, so that a change can be tried without making it.
type Trial struct {
	building.Reader
	files map[string][]byte
}

// NewTrial tries changes on top of a building.
func NewTrial(r building.Reader) *Trial { return &Trial{r, map[string][]byte{}} }

// List implements building.Reader.
func (t *Trial) List(ctx context.Context, dir string) ([]string, error) {
	found, err := t.Reader.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	all := map[string]bool{}
	for _, path := range found {
		all[path] = true
	}
	for path := range t.files {
		if dir == "" || dir == "." || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/") {
			all[path] = true
		}
	}
	return slices.Sorted(maps.Keys(all)), nil
}

// Open implements building.Reader.
func (t *Trial) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	if data, ok := t.files[path]; ok {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	return t.Reader.Open(ctx, path)
}

// Write implements building.Store.
func (t *Trial) Write(_ context.Context, path string, data []byte) error {
	t.files[path] = bytes.Clone(data)
	return nil
}

// Remove implements building.Remover for what was written to the trial.
func (t *Trial) Remove(_ context.Context, path string) error {
	delete(t.files, path)
	return nil
}

// Append implements building.Store.
func (t *Trial) Append(ctx context.Context, path string, data []byte) error {
	if _, ok := t.files[path]; !ok {
		before, err := building.ReadFile(ctx, t.Reader, path, building.DefaultLimits.FileBytes)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		t.files[path] = before
	}
	t.files[path] = append(bytes.Clone(t.files[path]), data...)
	return nil
}
