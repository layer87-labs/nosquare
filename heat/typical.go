package heat

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// The folder and not the file is named here, so that the file can be taken out.
//
//go:embed data
var data embed.FS

// Text is something in several languages.
type Text map[string]string

// In is the text in a language.
func (t Text) In(lang string) string { return cmp.Or(t[i18n.Language(lang)], t["en"]) }

// Class is a time in which a house was built.
type Class struct {
	ID    string `json:"id"`
	Names Text   `json:"names"`
}

// Row is a construction with its U-values, one per class; nil where the source has none.
type Row struct {
	Row   int        `json:"row"`
	Page  int        `json:"page"`
	Kinds []string   `json:"kinds"`
	Names Text       `json:"names"`
	U     []*float64 `json:"u"`
}

// Table is a table of the source.
type Table struct {
	Table   int     `json:"table"`
	Classes []Class `json:"classes"`
	Rows    []Row   `json:"rows"`
}

// Typical are values to choose from. Nothing of them is ever used unless a person has chosen it.
type Typical struct {
	Source struct {
		ID      string `json:"id"`
		Short   string `json:"short,omitempty"`
		Names   Text   `json:"names"`
		About   Text   `json:"about"`
		Link    string `json:"link"`
		Licence string `json:"licence"`
	} `json:"source"`
	Tables []Table `json:"tables"`
}

func readTypical(files fs.FS) (*Typical, error) {
	const file = "data/typical.yaml"
	t := &Typical{}
	content, err := fs.ReadFile(files, file)
	if errors.Is(err, fs.ErrNotExist) {
		return t, nil
	} else if err != nil {
		return nil, err
	}
	node, err := canon.ParseYAML(content, file)
	if err != nil {
		return nil, err
	}
	if err := node.DecodeKnown(t); err != nil {
		return nil, err
	}
	for _, table := range t.Tables {
		for _, r := range table.Rows {
			if len(r.U) != len(table.Classes) {
				return nil, fmt.Errorf("%s: table %d, row %d has %d values for %d classes", file, table.Table, r.Row, len(r.U), len(table.Classes))
			}
		}
	}
	return t, nil
}

// TypicalValues returns the values the program has; there may be none.
var TypicalValues = sync.OnceValue(func() *Typical {
	t, err := readTypical(data)
	if err != nil {
		panic(err)
	}
	return t
})

// Choice is a place in the tables: a construction and when it was built.
type Choice struct {
	Table int    `json:"table" jsonschema:"number of the table"`
	Row   int    `json:"row,omitempty" jsonschema:"number of the row; left out when the person does not know which one"`
	Kind  string `json:"kind,omitempty" jsonschema:"instead of the row, the kind of part, such as wall: the value is then the range of all rows for it"`
	Class string `json:"class" jsonschema:"id of the class, such as 1958"`
}

// Range is the lowest and the highest value of all rows of a table that fit a kind of part, for one time.
func (t *Table) Range(kind string, class int) (r Range, ok bool) {
	for _, x := range t.Rows {
		if u := x.U[class]; u != nil && slices.Contains(x.Kinds, kind) {
			if !ok {
				r, ok = Range{*u, *u}, true
			}
			r = Range{min(r.Low, *u), max(r.High, *u)}
		}
	}
	return r, ok
}

func (t *Typical) find(c Choice) (table *Table, row *Row, class int) {
	i := slices.IndexFunc(t.Tables, func(x Table) bool { return x.Table == c.Table })
	if i < 0 {
		return nil, nil, 0
	}
	table = &t.Tables[i]
	if class = slices.IndexFunc(table.Classes, func(x Class) bool { return x.ID == c.Class }); class < 0 {
		return nil, nil, 0
	}
	if k := slices.IndexFunc(table.Rows, func(x Row) bool { return x.Row == c.Row }); k >= 0 {
		row = &table.Rows[k]
	}
	return table, row, class
}

// Value looks up a choice and names its place for the file.
func (t *Typical) Value(c Choice) (u Range, place string, err error) {
	table, row, class := t.find(c)
	switch {
	case table == nil, row == nil && c.Kind == "", row != nil && c.Kind != "":
		return u, "", fault.New(fault.Ref, "typical", "there is no such typical value")
	case row == nil:
		var ok bool
		if u, ok = table.Range(c.Kind, class); !ok {
			return u, "", fault.New(fault.Usage, "typical", "the source has no value for this construction and time")
		}
		return u, fmt.Sprintf("%s/%d/%s/%s", t.Source.ID, c.Table, c.Kind, c.Class), nil
	case row.U[class] == nil:
		return u, "", fault.New(fault.Usage, "typical", "the source has no value for this construction and time")
	}
	return Range{*row.U[class], *row.U[class]}, fmt.Sprintf("%s/%d/%d/%s", t.Source.ID, c.Table, c.Row, c.Class), nil
}

// At is the choice that a place in the file names.
func (t *Typical) At(place string) (c Choice, ok bool) {
	parts := strings.Split(place, "/")
	if len(parts) != 4 || parts[0] != t.Source.ID {
		return c, false
	}
	table, err := strconv.Atoi(parts[1])
	if err != nil {
		return c, false
	}
	c = Choice{Table: table, Class: parts[3]}
	if c.Row, err = strconv.Atoi(parts[2]); err != nil {
		c.Row, c.Kind = 0, parts[2]
	}
	return c, true
}

// Holds reports whether a value is the one at the place it names. Without the file nobody can tell, and it is left alone.
func (t *Typical) Holds(x *building.UValue) bool {
	if len(t.Tables) == 0 {
		return true
	}
	c, ok := t.At(x.Typical)
	if !ok {
		return false
	}
	u, _, err := t.Value(c)
	return err == nil && u == Range{x.U, max(x.U, x.To)}
}

// fits reports whether a value is the one it names, and meant for a kind of part.
func (t *Typical) fits(x *building.UValue, kind string) bool {
	c, _ := t.At(x.Typical)
	return t.Holds(x) && (len(t.Tables) == 0 || t.Fits(c, kind))
}

// Fits reports whether the rows of a choice are meant for a kind of part.
func (t *Typical) Fits(c Choice, kind string) bool {
	table, row, _ := t.find(c)
	switch {
	case table == nil:
		return false
	case row != nil:
		return slices.Contains(row.Kinds, kind)
	}
	return !slices.ContainsFunc(table.Rows, func(r Row) bool { return slices.Contains(r.Kinds, c.Kind) && !slices.Contains(r.Kinds, kind) })
}

// Describe says in words which place a value was taken from.
func (t *Typical) Describe(place, lang string) string {
	parts := strings.Split(place, "/")
	if len(parts) != 4 || parts[0] != t.Source.ID {
		return place
	}
	number, err := strconv.Atoi(parts[1])
	if err != nil {
		return place
	}
	row, err := strconv.Atoi(parts[2])
	table, x, class := t.find(Choice{Table: number, Row: row, Class: parts[3]})
	switch {
	case table == nil:
	case err != nil:
		return i18n.T(lang, "all constructions, %s (table %d)", table.Classes[class].Names.In(lang), number)
	case x != nil:
		return i18n.T(lang, "%s, %s (table %d, row %d)", x.Names.In(lang), table.Classes[class].Names.In(lang), number, row)
	}
	return place
}
