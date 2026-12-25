package storage_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/storage"
)

func TestStores(t *testing.T) {
	dir, err := storage.OpenDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	for name, store := range map[string]building.Store{"dir": dir, "memory": storage.NewMemory(nil)} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			if _, err := store.Open(ctx, "a.txt"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("missing file: %v", err)
			}
			if names, err := store.List(ctx, "none"); err != nil || len(names) != 0 {
				t.Errorf("missing directory: %v %v", names, err)
			}
			for _, step := range []error{
				store.Write(ctx, "b/c/two.txt", []byte("old")), store.Write(ctx, "b/c/two.txt", []byte("2")),
				store.Append(ctx, "b/one.txt", []byte("1")), store.Append(ctx, "b/one.txt", []byte("1")),
				store.Write(ctx, "bc.txt", nil),
			} {
				if step != nil {
					t.Fatal(step)
				}
			}
			if names, err := store.List(ctx, "b"); err != nil || !slices.Equal(names, []string{"b/c/two.txt", "b/one.txt"}) {
				t.Errorf("list: %v %v", names, err)
			}
			for file, want := range map[string]string{"b/c/two.txt": "2", "b/one.txt": "11"} {
				in, err := store.Open(ctx, file)
				if err != nil {
					t.Fatal(err)
				}
				if data, err := io.ReadAll(in); err != nil || string(data) != want {
					t.Errorf("%s: %q %v", file, data, err)
				}
				_ = in.Close()
			}
		})
	}
}

func TestDirDoesNotLeaveItsRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "building")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../secret", filepath.Join(root, "link")); err != nil {
		t.Skip("no symbolic links here")
	}
	dir, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	for _, name := range []string{"../secret", "link"} {
		if _, err := dir.Open(t.Context(), name); err == nil {
			t.Errorf("%s was opened", name)
		}
	}
	if err := dir.Write(t.Context(), "../secret", nil); err == nil {
		t.Error("wrote outside of the root")
	}
}

func TestAFileIsTakenAway(t *testing.T) {
	dir, err := storage.OpenDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	for name, store := range map[string]building.Store{"dir": dir, "memory": storage.NewMemory(nil)} {
		remover := store.(building.Remover)
		if err := store.Write(t.Context(), "model/a.yaml", []byte("a")); err != nil {
			t.Fatal(err)
		}
		if err := remover.Remove(t.Context(), "model/a.yaml"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := store.Open(t.Context(), "model/a.yaml"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: still there: %v", name, err)
		}
		if err := remover.Remove(t.Context(), "model/a.yaml"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := dir.Remove(t.Context(), "../outside"); err == nil {
		t.Error("a file outside the building was taken away")
	}
}

// A file that cannot be written leaves nothing half done beside it.
func TestAFailedWriteLeavesNoTemporaryFile(t *testing.T) {
	root := t.TempDir()
	dir, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("a.yaml.%d.tmp", os.Getpid())), 0o755); err != nil { // in the way
		t.Fatal(err)
	}
	if err := dir.Write(t.Context(), "a.yaml", []byte("a")); err == nil {
		t.Fatal("written over a directory")
	}
	if left, err := os.ReadDir(root); err != nil || len(left) != 0 {
		t.Errorf("%v %v", left, err)
	}
}
