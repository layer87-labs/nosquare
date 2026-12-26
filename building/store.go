package building

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
)

// Reader gives access to the files of one building. Paths are relative to its root and separated by slashes. A
// directory on disk and a database are both possible; package storage has the first.
type Reader interface {
	// List returns all files below a directory in lexical order; a missing directory is empty.
	List(ctx context.Context, dir string) ([]string, error)
	// Open fails with fs.ErrNotExist when there is no such file.
	Open(ctx context.Context, path string) (io.ReadCloser, error)
}

// Store can also change a building.
type Store interface {
	Reader
	// Write replaces a file as a whole or not at all.
	Write(ctx context.Context, path string, data []byte) error
	// Append adds to the end of a file and creates it when it is missing.
	Append(ctx context.Context, path string, data []byte) error
}

// Remover is a store that can also take a file away, so that a change that fails leaves none behind.
type Remover interface {
	// Remove takes a file away.
	Remove(ctx context.Context, path string) error
}

// Limits protect against input that is too large to work on. Zero means the default.
type Limits struct {
	FileBytes    int64 // one file
	TotalBytes   int64 // all files that are read
	Files        int
	Objects      int
	Observations int

	// The rest is for buildings of strangers; 0 means no limit.
	Rooms    int
	Corners  int     // of one ring, or entries of any other list of plain values
	Keys     int     // of one object
	Problems int     // reported in one pass; the pass ends there
	Number   float64 // largest absolute value; 1e300 is six bytes in a file and 301 in the canonical form

	// Stored is for a building that was taken in before: what is refused only since then does not keep it closed, so that
	// its owner can repair it. See Misplaced.
	Stored bool
}

// DefaultLimits leave room for a building ten times the size of the office example.
var DefaultLimits = Limits{
	FileBytes: 32 << 20, TotalBytes: 64 << 20, Files: 10_000, Objects: 200_000, Observations: 200_000,
}

func (l Limits) withDefaults() Limits {
	if l.FileBytes <= 0 {
		l.FileBytes = DefaultLimits.FileBytes
	}
	if l.TotalBytes <= 0 {
		l.TotalBytes = DefaultLimits.TotalBytes
	}
	if l.Files <= 0 {
		l.Files = DefaultLimits.Files
	}
	if l.Objects <= 0 {
		l.Objects = DefaultLimits.Objects
	}
	if l.Observations <= 0 {
		l.Observations = DefaultLimits.Observations
	}
	return l
}

// ReadFile returns a file of at most limit bytes; missing files give fs.ErrNotExist. What is
// neither a file of a building nor derived is refused: an archive would lose it.
func ReadFile(ctx context.Context, r Reader, path string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !IsFile(path) && !strings.HasPrefix(path, DerivedDir) {
		return nil, fmt.Errorf("%s is no file of a building, see fileKinds", path)
	}
	file, err := r.Open(ctx, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, fault.Wrap(fault.IO, path, err)
	}
	defer func() { _ = file.Close() }() // nothing was written
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fault.Wrap(fault.IO, path, err)
	}
	if int64(len(data)) > limit {
		return nil, fault.New(fault.Limit, path, "file is larger than %d bytes", limit)
	}
	return data, nil
}
