package building

import (
	"path"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/object"
)

const (
	findingsPath = "findings.yaml"
	plotPath     = "model/plot.yaml"
	// DerivedDir holds what the program computes from the files of a building. It is never read as an input.
	DerivedDir = "derived/"
)

// fileKinds is the one definition of what a building consists of: Load, ReadFile, the archives of the server and its
// versions all go by it. A new kind of file needs an entry here, otherwise ReadFile refuses it. Files with a schema
// part belong to the model and are loaded in this order. "**" stands for any depth.
var fileKinds = []struct{ pattern, part string }{
	{nosquare.ConfigFile, "nosquare"},
	{"model/building.yaml", "building_file"},
	{"model/storeys/*.yaml", "storey_file"},
	{"model/elements/*.yaml", "elements_file"},
	{"model/systems/*.yaml", "system_file"},
	{plotPath, "plot_file"},
	{fittingsPath, "fittings_file"},
	{"model/bindings/*.yaml", "bindings_file"},
	{object.Dir + "*.yaml", "object_file"},
	{"observations/*.jsonl", ""},
	{findingsPath, ""},
	{entriesPath, ""},
	{boardsPath, ""},
	{foundPath, ""},
	{heatPath, ""},
	{radioPath, ""},
	{"types/**.yaml", ""},
	{"sheets/*.json", ""}, // which number of a printed sheet stands for which value
	{"sheets/latest", ""},
}

// IsFile reports whether a path, relative to the root of a building, is one of its files. Derived files are not.
func IsFile(name string) bool {
	if slices.Contains(nosquare.ConfigFiles(), name) {
		return true
	}
	for _, kind := range fileKinds {
		if match(kind.pattern, name) {
			return true
		}
	}
	return false
}

func match(pattern, name string) bool {
	if before, after, deep := strings.Cut(pattern, "**"); deep {
		return strings.HasPrefix(name, before) && strings.HasSuffix(name, after)
	}
	ok, err := path.Match(pattern, name)
	return ok && err == nil
}
