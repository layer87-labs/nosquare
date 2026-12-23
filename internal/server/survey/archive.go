// Package survey turns an uploaded building into a checked result: it unpacks archives and runs the core within
// limits. Everything it gets comes from a stranger.
package survey

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
)

// ArchiveLimits bound what an upload may unpack to.
type ArchiveLimits struct {
	Bytes int64 // of the files of the building
	Files int
}

// skippable is how much a tar archive may hold besides the building, e.g. derived files. Zip archives are not
// unpacked where they are not needed, but in a tar archive one has to read past everything.
const skippable = 40 << 20

const (
	maxEntries = 20_000
	maxDepth   = 20 // of directories
)

// maxLeftOut is how many files an answer names.
const maxLeftOut = 20

// LeftOut names files of an archive that are not kept because a building does not consist of them.
type LeftOut struct {
	Count int      `json:"count"`
	Files []string `json:"files"` // the first ones by name
}

func leftOut(names []string) *LeftOut {
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	left := &LeftOut{Count: len(names)}
	for _, name := range names[:min(len(names), maxLeftOut)] {
		left.Files = append(left.Files, harmlessText(name))
	}
	return left
}

// expected reports whether nobody misses a file that is not kept: the server computes derived files itself, and hidden
// files come from the system or the editor.
func expected(name, root string) bool {
	return strings.HasPrefix(name, root+building.DerivedDir) || strings.HasPrefix(name, ".") || strings.Contains(name, "/.")
}

// mayBelong is belonging to a building whose place in the archive is not known yet.
func mayBelong(name string) bool {
	for {
		if building.IsFile(name) {
			return true
		}
		_, rest, below := strings.Cut(name, "/")
		if !below {
			return false
		}
		name = rest
	}
}

func refuse(place, format string, args ...any) error {
	return fault.New("E_ARCHIVE", place, format, args...)
}

func checkName(name string) error {
	if len(name) > 512 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return refuse("", "a file name is too long or has characters that are not allowed")
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, ":") {
		return refuse(name, "absolute paths are not allowed")
	}
	if strings.Count(name, "/") > maxDepth {
		return refuse("", "directories are nested deeper than %d", maxDepth)
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == ".." {
			return refuse(name, "the path leads out of the archive")
		}
	}
	return nil
}

// Unpack reads the files of a building from a zip or tar.gz archive. The building may lie in a directory of the
// archive. left names the files that are not kept, except for those nobody expects to be kept.
func Unpack(data []byte, limits ArchiveLimits) (files map[string][]byte, left *LeftOut, err error) {
	var all []entry
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		all, err = zipEntries(data)
	case bytes.HasPrefix(data, []byte("\x1f\x8b")):
		all, err = tarEntries(data, limits)
	default:
		err = refuse("", "this is neither a zip nor a tar.gz archive")
	}
	if err != nil {
		return nil, nil, err
	}
	root, found := "", false
	for _, e := range all {
		if dir, base := path.Split(e.name); slices.Contains(nosquare.ConfigFiles(), base) && (!found || len(dir) < len(root)) {
			root, found = dir, true
		}
	}
	if !found {
		return nil, nil, fault.New(fault.NoBuilding, "", "there is no %s in the archive", nosquare.ConfigFile)
	}
	files = map[string][]byte{}
	var total int64
	var others []string
	for _, e := range all {
		name, inside := strings.CutPrefix(e.name, root)
		if !inside || !building.IsFile(name) {
			if !expected(e.name, root) {
				others = append(others, e.name)
			}
			continue
		}
		if _, twice := files[name]; twice {
			return nil, nil, refuse(name, "the file is in the archive twice")
		}
		if len(files) >= limits.Files {
			return nil, nil, fault.New(fault.Limit, "", "more than %d files", limits.Files)
		}
		content, err := e.read(limits.Bytes - total + 1)
		if err != nil {
			return nil, nil, refuse(name, "the archive is damaged")
		}
		if total += int64(len(content)); total > limits.Bytes {
			return nil, nil, fault.New(fault.Limit, name, "the files are larger than %d bytes", limits.Bytes)
		}
		files[name] = content
	}
	return files, leftOut(others), nil
}

type entry struct {
	name string
	read func(limit int64) ([]byte, error)
}

func zipEntries(data []byte) ([]entry, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, refuse("", "the archive is damaged")
	}
	if len(archive.File) > maxEntries {
		return nil, fault.New(fault.Limit, "", "more than %d entries", maxEntries)
	}
	var all []entry
	for _, f := range archive.File {
		if !f.Mode().IsRegular() { // directories and links; nothing is ever written to a disk
			continue
		}
		if err := checkName(f.Name); err != nil {
			return nil, err
		}
		all = append(all, entry{path.Clean(f.Name), func(limit int64) ([]byte, error) {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer func() { _ = r.Close() }()            // only read
			return io.ReadAll(io.LimitReader(r, limit)) // the size in the archive may be a lie
		}})
	}
	return all, nil
}

func tarEntries(data []byte, limits ArchiveLimits) ([]entry, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, refuse("", "the archive is damaged")
	}
	budget := &io.LimitedReader{R: unzipped, N: limits.Bytes + skippable}
	archive := tar.NewReader(budget)
	var all []entry
	var kept int64
	for count := 0; ; count++ {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) && budget.N > 0 {
			return all, nil
		}
		if budget.N <= 0 {
			return nil, fault.New(fault.Limit, "", "the archive unpacks to more than %d bytes", limits.Bytes+skippable)
		}
		if err != nil {
			return nil, refuse("", "the archive is damaged")
		}
		if count >= maxEntries {
			return nil, fault.New(fault.Limit, "", "more than %d entries", maxEntries)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if err := checkName(header.Name); err != nil {
			return nil, err
		}
		name := path.Clean(header.Name)
		var content []byte
		if mayBelong(name) {
			// one byte more than allowed is enough to notice it later
			if content, err = io.ReadAll(io.LimitReader(archive, limits.Bytes-kept+1)); err != nil {
				return nil, refuse(name, "the archive is damaged")
			}
			kept += int64(len(content))
			if kept > limits.Bytes {
				return nil, fault.New(fault.Limit, name, "the files are larger than %d bytes", limits.Bytes)
			}
		}
		all = append(all, entry{name, func(int64) ([]byte, error) { return content, nil }})
	}
}

// unpack returns the content of one compressed text.
func unpack(packed []byte, limit int) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err == nil && len(data) > limit {
		err = fault.New(fault.Limit, "", "more than %d bytes", limit)
	}
	return data, err
}
