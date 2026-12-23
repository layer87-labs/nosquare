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

const maxEntries = 20_000

// patterns are the files a building consists of (docs/data-model.md, section 3). Everything else is left out, above
// all derived files: the server computes those itself.
var patterns = []string{
	"findings.yaml", "model/building.yaml", "model/storeys/*.yaml", "model/elements/*.yaml",
	"model/objects/*.yaml",
	"model/systems/*.yaml", "model/bindings/*.yaml", "observations/*.jsonl", "types/*.yaml", "types/*/*.yaml",
	"sheets/*.json", "sheets/latest", // which number of a printed sheet stands for which value
}

func belongs(name string) bool {
	if slices.Contains(nosquare.ConfigFiles(), name) {
		return true
	}
	for _, p := range patterns {
		if ok, err := path.Match(p, name); ok && err == nil {
			return true
		}
	}
	return false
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
	for part := range strings.SplitSeq(name, "/") {
		if part == ".." {
			return refuse(name, "the path leads out of the archive")
		}
	}
	return nil
}

// Unpack reads the files of a building from a zip or tar.gz archive. The building may lie in a directory of the
// archive. ignored counts the files that do not belong to it.
func Unpack(data []byte, limits ArchiveLimits) (files map[string][]byte, ignored int, err error) {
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
		return nil, 0, err
	}
	root, found := "", false
	for _, e := range all {
		if dir, base := path.Split(e.name); slices.Contains(nosquare.ConfigFiles(), base) && (!found || len(dir) < len(root)) {
			root, found = dir, true
		}
	}
	if !found {
		return nil, 0, fault.New(fault.NoBuilding, "", "there is no %s in the archive", nosquare.ConfigFile)
	}
	files = map[string][]byte{}
	var total int64
	for _, e := range all {
		name, inside := strings.CutPrefix(e.name, root)
		if !inside || !belongs(name) {
			ignored++
			continue
		}
		if _, twice := files[name]; twice {
			return nil, 0, refuse(name, "the file is in the archive twice")
		}
		if len(files) >= limits.Files {
			return nil, 0, fault.New(fault.Limit, "", "more than %d files", limits.Files)
		}
		content, err := e.read(limits.Bytes - total + 1)
		if err != nil {
			return nil, 0, refuse(name, "the archive is damaged")
		}
		if total += int64(len(content)); total > limits.Bytes {
			return nil, 0, fault.New(fault.Limit, name, "the files are larger than %d bytes", limits.Bytes)
		}
		files[name] = content
	}
	return files, ignored, nil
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
		if ext := path.Ext(name); ext == ".yaml" || ext == ".jsonl" {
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
