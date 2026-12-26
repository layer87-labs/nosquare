package building

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/observation"
)

type fields = map[string]any

// Create writes an empty building and returns its files. The building gets an id of its own, by which a measuring sheet
// is told from that of another building.
func Create(ctx context.Context, store Store, name, locale string) ([]string, error) {
	for _, name := range nosquare.ConfigFiles() {
		file, err := store.Open(ctx, name)
		if err == nil {
			return nil, errors.Join(fault.New(fault.Exists, name, "already a building directory"), file.Close())
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, fault.Wrap(fault.IO, name, err)
		}
	}
	var random [6]byte
	_, _ = rand.Read(random[:]) // never fails
	type instruments struct {
		Laser       Instrument `json:"laser"`
		FoldingRule Instrument `json:"folding_rule"`
		SpiritLevel Instrument `json:"spirit_level"`
		Plan        Instrument `json:"plan"`
	}
	type point struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Note string `json:"note"`
	}
	type storey struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type building struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Datum Datum  `json:"datum"`
	}
	type ring struct {
		ID      string   `json:"id"`
		Outline []string `json:"outline"`
	}
	empty := []string{}
	files := []struct {
		path    string
		content any
	}{
		{nosquare.ConfigFile, struct {
			Schema      int         `json:"schema"`
			Nosquare    string      `json:"nosquare"`
			Locale      string      `json:"locale"`
			Instruments instruments `json:"instruments"`
		}{nosquare.SchemaVersion, ">=0.1", locale, instruments{Instrument{3}, Instrument{2}, Instrument{1}, Instrument{50}}}},
		{"model/building.yaml", struct {
			Building building `json:"building"`
			Storeys  []storey `json:"storeys"`
			Points   []point  `json:"points"`
		}{
			building{"bldg-" + hex.EncodeToString(random[:]), name, Datum{Point: "p-datum", XAxisTo: "p-datum-x", Storey: "s-ground"}},
			[]storey{{"s-ground", "Ground floor"}},
			[]point{{"p-datum", "reference", "origin"}, {"p-datum-x", "reference", "gives the direction of the x axis"}},
		}},
		{"model/storeys/ground.yaml", struct {
			Storey   ring     `json:"storey"`
			Points   []string `json:"points"`
			Rooms    []string `json:"rooms"`
			Walls    []string `json:"walls"`
			Openings []string `json:"openings"`
		}{ring{"s-ground", empty}, empty, empty, empty, empty}},
		{findingsPath, fields{"findings": empty}},
	}
	var written []string
	for _, f := range files {
		node, err := canon.FromValue(f.content)
		if err != nil {
			return written, fault.Wrap(fault.Parse, f.path, err)
		}
		if err := store.Write(ctx, f.path, node.YAML()); err != nil {
			return written, fault.Wrap(fault.IO, f.path, err)
		}
		written = append(written, f.path)
	}
	return written, nil
}

// AddOptions control how new observations are taken in.
type AddOptions struct {
	By, Time string // filled in where a row has none
	// Confirmed accepts distances outside the expectation window.
	Confirmed bool
	// Expect returns the distance between two points in the current geometry; nil switches the window off.
	Expect func(from, to string) (float64, bool)
}

var sessionName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Add validates rows and appends them to a session: all of them or none. Ids, default sigmas, author and time are
// filled in. b stays as it is; load the building again to see the result.
func (b *Building) Add(ctx context.Context, store Store, session string, rows []*canon.Node, options AddOptions) ([]*canon.Node, error) {
	if !sessionName.MatchString(session) {
		return nil, fault.New(fault.Schema, "session", "'%s' is not lowercase text with dashes, e.g. 2026-12-23-a", session)
	}
	target := Session{Path: "observations/" + session + ".jsonl"}
	sessions := slices.DeleteFunc(slices.Clone(b.Sessions), func(s Session) bool {
		if s.Path == target.Path {
			target = s
			target.Rows = slices.Clone(s.Rows)
			return true
		}
		return false
	})
	last := 0
	for _, o := range target.Rows {
		if n, err := strconv.Atoi(o.ID[strings.LastIndex(o.ID, "-")+1:]); err == nil {
			last = max(last, n)
		}
	}
	var problems fault.List
	added := make([]*canon.Node, 0, len(rows))
	for i, row := range rows {
		place := fmt.Sprintf("input row %d", i+1)
		if row.Kind != canon.Map {
			problems = append(problems, fault.New(fault.Schema, place, "an observation is a JSON object"))
			continue
		}
		row = b.complete(row, fmt.Sprintf("o-%s-%03d", session, last+i+1), options)
		decoded, found := decodeObservation(row, place)
		if len(found) == 0 && !options.Confirmed {
			found = unexpected(decoded, place, options.Expect)
		}
		if len(found) == 0 {
			if p := b.half(decoded, place); p != nil {
				found = fault.List{p}
			}
		}
		problems = append(problems, found...)
		target.Rows = append(target.Rows, decoded)
		added = append(added, row)
	}
	if len(problems) > 0 {
		return nil, problems
	}
	r := &references{b: b}
	r.observations(append(sessions, target))
	if len(r.problems) > 0 {
		return nil, r.problems
	}
	data := canon.JSONL(added)
	if len(target.Raw) > 0 && !bytes.HasSuffix(target.Raw, []byte("\n")) {
		data = append([]byte("\n"), data...)
	}
	if err := store.Append(ctx, target.Path, data); err != nil {
		return nil, fault.Wrap(fault.IO, target.Path, err)
	}
	return added, nil
}

// half refuses a number of things that is no whole number, such as 2.5 steps.
func (b *Building) half(o *observation.Observation, place string) *fault.Error {
	broken := func(value float64) bool { return value != math.Trunc(value) }
	text := func(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }
	switch number, ok := o.Content.(float64); {
	case o.Kind == observation.Property && ok && broken(number):
		if p, _ := b.Registry.Property(o.Param); p.Whole {
			return fault.New(fault.Usage, place, "%s: %s is no whole number", o.Param, text(number))
		}
	case o.Kind == observation.Dimension && len(o.Value) == 1 && broken(o.Value[0]):
		if e := b.Element(o.Target.ID); e != nil && e.Object != "" {
			if t := b.Template(e.Object); t.Param(o.Param) != nil && t.Param(o.Param).Whole {
				return fault.New(fault.Usage, place, "%s: %s is no whole number", t.Word(o.Param), text(o.Value[0]))
			}
		}
	}
	return nil
}

func (b *Building) complete(row *canon.Node, id string, options AddOptions) *canon.Node {
	row = &canon.Node{Kind: canon.Map, Keys: slices.Clone(row.Keys), Items: slices.Clone(row.Items)}
	row.Prepend("id", canon.NewString(id))
	for _, d := range []struct{ key, value string }{{"source", "survey"}, {"by", options.By}, {"time", options.Time}} {
		if d.value != "" && row.Get(d.key) == nil {
			row.Set(d.key, canon.NewString(d.value))
		}
	}
	if name := row.Get("instrument"); name != nil && row.Get("sigma") == nil {
		if instrument, ok := b.Config.Instruments[name.Text]; ok {
			row.Set("sigma", canon.NewNumber(instrument.Sigma))
		}
	}
	return row
}

// unexpected asks for a confirmation when a distance is more than 15 % or 300 mm away from the current geometry.
func unexpected(o *observation.Observation, place string, expect func(from, to string) (float64, bool)) fault.List {
	if o.Kind != observation.Distance || expect == nil {
		return nil
	}
	expected, known := expect(o.From, o.To)
	value := o.Value.Number()
	if !known || math.Abs(value-expected) <= min(300, max(0.15*expected, 3*o.Sigma)) {
		return nil
	}
	return fault.List{fault.New(fault.Expectation, place, "%s mm from %s to %s, expected about %.0f mm",
		canon.FormatNumber(value), o.From, o.To, expected)}
}
