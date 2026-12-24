// Package schema validates the files of a building against the published JSON Schemas next to this file.
package schema

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

//go:embed *.schema.json
var files embed.FS

// Name of a schema file.
type Name string

const (
	Model       Name = "model"
	Observation Name = "observation"
	Findings    Name = "findings"
	Types       Name = "types"
	Geometry    Name = "geometry"
	Draft       Name = "draft"
	Device      Name = "device"
)

// Source returns the text of a schema.
func Source(name Name) []byte {
	data, err := files.ReadFile(string(name) + ".schema.json")
	if err != nil {
		panic(err) // the names are constants of this package
	}
	return data
}

type key struct {
	name Name
	part string
}

type compiled struct {
	once   sync.Once
	schema *jsonschema.Schema
}

var validators sync.Map // key -> *compiled

// part is a $defs entry; for observations it is the kind, which picks the one branch that applies to it: sessions
// have thousands of lines, and the published schema tries every kind on each of them.
func validator(k key) *jsonschema.Schema {
	entry, _ := validators.LoadOrStore(k, &compiled{})
	c := entry.(*compiled)
	c.once.Do(func() {
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(Source(k.name)))
		if err != nil {
			panic(err)
		}
		whole := document.(map[string]any)
		url := whole["$id"].(string)
		location := url
		if k.part != "" {
			if k.name == Observation {
				whole["allOf"] = []any{branch(whole, k.part)}
			} else {
				location += "#/$defs/" + k.part
			}
		}
		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource(url, document); err != nil {
			panic(err)
		}
		c.schema = compiler.MustCompile(location)
	})
	return c.schema
}

func branch(whole map[string]any, observationKind string) any {
	for _, b := range whole["allOf"].([]any) {
		condition := b.(map[string]any)["if"].(map[string]any)["properties"].(map[string]any)["kind"].(map[string]any)
		if condition["const"] == observationKind {
			return b.(map[string]any)["then"]
		}
	}
	return map[string]any{}
}

var observationKinds = sync.OnceValue(func() []string {
	document, err := canon.ParseJSON(Source(Observation), "")
	if err != nil {
		panic(err)
	}
	var kinds []string
	for _, k := range document.Get("properties").Get("kind").Get("enum").Items {
		kinds = append(kinds, k.Text)
	}
	return kinds
})

// Check validates a value; part names a $defs entry of the schema or is empty. Every problem names the file, the
// path in it and the innermost object with an id.
func Check(name Name, part string, value *canon.Node, where string) fault.List {
	if name == Observation {
		if k := value.Get("kind"); k != nil && k.Kind == canon.String && slices.Contains(observationKinds(), k.Text) {
			part = k.Text
		}
	}
	err := validator(key{name, part}).Validate(value.Any())
	if err == nil {
		return nil
	}
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return fault.List{fault.Wrap(fault.Schema, where, err)}
	}
	var result fault.List
	problems := flatten(invalid)
	for _, problem := range problems[:min(len(problems), maxProblems)] {
		result = append(result, fault.New(fault.Schema, place(where, value, problem.path), "%s", problem.message))
	}
	slices.SortStableFunc(result, func(a, b *fault.Error) int {
		return strings.Compare(a.Place+a.Message, b.Place+b.Message)
	})
	return slices.CompactFunc(result, func(a, b *fault.Error) bool { return a.Error() == b.Error() })
}

// maxProblems bounds the work for one value: naming the place of a problem means a walk from the top.
const maxProblems = 1000

type problem struct {
	path    []string
	message i18n.Text
}

var english = message.NewPrinter(language.English)

func flatten(e *jsonschema.ValidationError) []problem {
	switch k := e.ErrorKind.(type) {
	case *kind.OneOf, *kind.AnyOf:
		// the branch that comes closest says what is wrong; the others only repeat that they do not fit
		var closest []problem
		for _, cause := range e.Causes {
			if found := flatten(cause); closest == nil || len(found) < len(closest) {
				closest = found
			}
		}
		if len(closest) == 0 {
			return []problem{{e.InstanceLocation, i18n.M("matches more than one of the allowed forms")}}
		}
		return closest
	case *kind.Required:
		result := make([]problem, len(k.Missing))
		for i, property := range k.Missing {
			result[i] = problem{e.InstanceLocation, i18n.M("'%s' is a required property", property)}
		}
		return result
	case *kind.AdditionalProperties:
		result := make([]problem, len(k.Properties))
		for i, property := range k.Properties {
			result[i] = problem{e.InstanceLocation, i18n.M("'%s' was unexpected", property)}
		}
		return result
	}
	if len(e.Causes) == 0 {
		return []problem{{e.InstanceLocation, describe(e.ErrorKind)}}
	}
	var result []problem
	for _, cause := range e.Causes {
		result = append(result, flatten(cause)...)
	}
	return result
}

// describe words the common violations itself, so that they can be translated; the rest is the library's English.
func describe(k jsonschema.ErrorKind) i18n.Text {
	switch k := k.(type) {
	case *kind.Enum:
		allowed := make([]string, len(k.Want))
		for i, w := range k.Want {
			allowed[i] = fmt.Sprint(w)
		}
		return i18n.M("value must be one of %s", strings.Join(allowed, ", "))
	case *kind.Const:
		return i18n.M("value must be %s", fmt.Sprint(k.Want))
	case *kind.Type:
		return i18n.M("got %s, want %s", k.Got, strings.Join(k.Want, " / "))
	case *kind.Pattern:
		return i18n.M("'%s' does not match the pattern '%s'", k.Got, k.Want)
	case *kind.MinItems:
		return i18n.M("needs at least %d entries, has %d", k.Want, k.Got)
	case *kind.MaxItems:
		return i18n.M("takes at most %d entries, has %d", k.Want, k.Got)
	}
	return i18n.M("%s", k.LocalizedString(english))
}

// place writes `file: /rooms/3/boundary (r-kitchen)`.
func place(where string, value *canon.Node, path []string) string {
	owner := ""
	for i := 0; ; i++ {
		if id := value.Get("id"); id != nil && id.Kind == canon.String {
			owner = " (" + id.Text + ")"
		}
		if i == len(path) {
			break
		}
		if value.Kind == canon.List {
			n, err := strconv.Atoi(path[i])
			if err != nil || n >= len(value.Items) {
				break
			}
			value = value.Items[n]
		} else if value = value.Get(path[i]); value == nil {
			break
		}
	}
	return where + ": /" + strings.Join(path, "/") + owner
}
