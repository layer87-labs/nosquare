package survey_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/survey"
)

// asked are the fields of a sheet for the shutters, as window and measure.
func asked(t *testing.T, h *houses.House, o survey.Options) (fields []string, sheet *survey.Sheet, pdf []byte) {
	t.Helper()
	c, err := survey.Open(t.Context(), h)
	if err != nil {
		t.Fatal(err)
	}
	selection, err := c.Select(o)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if sheet, err = c.WriteSheet(&out, selection, "de", "2026-12-24"); err != nil {
		t.Fatal(err)
	}
	for _, f := range sheet.Fields {
		if i := c.Items[f.Key]; i != nil && i.ForShutter() {
			fields = append(fields, strings.TrimPrefix(f.Key, "dimension|op-")+": "+f.Label)
			if selection.Must(i) {
				t.Errorf("%s does not decide the shape of a room", f.Key)
			}
		}
	}
	return fields, sheet, out.Bytes()
}

func TestTheSheetAsksForShuttersWhereTheyAre(t *testing.T) {
	says := func(target, param, value string) houses.Row {
		return houses.Row{"kind": "property", "target": target, "param": param, "value": value}
	}
	h := houses.Example(t, "detached-house")
	h.Add(says("op-study-north", "core.shutter", "none"))
	before, plain, _ := asked(t, h, survey.Options{Priority: 3})
	if len(before) != 0 {
		t.Fatal(before)
	}
	h.Add(
		says("op-living-west", "core.shutter", "roller_electric"),
		says("op-kitchen-south", "core.shutter", "roller"), says("op-kitchen-south", "core.shutter_state", "planned"), says("op-kitchen-south", "core.shutter_box", "in_reveal"),
		says("op-kitchen-east", "core.shutter", "hinged"),
	)
	want := []string{
		"kitchen-south|outside_width_top: Breite oben", "kitchen-south|outside_width_mid: Breite Mitte", "kitchen-south|outside_width_bottom: Breite unten",
		"kitchen-south|outside_height_left: Höhe links, von außen", "kitchen-south|outside_height_right: Höhe rechts, von außen", "kitchen-south|reveal_depth_outside: Laibungstiefe",
	}
	for name, o := range map[string]survey.Options{
		"all": {Priority: 3}, "the usual ones": {}, "what a drawing needs": {MissingOnly: true, Needed: map[string]bool{"x": true}},
	} {
		got, sheet, _ := asked(t, h, o)
		if slices.Sort(got); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
			t.Errorf("%s: %q", name, got)
		}
		if len(sheet.Clashes) > 0 {
			t.Errorf("%s: %q", name, sheet.Clashes)
		}
		if name == "all" && len(sheet.Fields) != len(plain.Fields)+len(want) {
			t.Errorf("%d fields instead of %d", len(sheet.Fields), len(plain.Fields)+len(want))
		}
	}
	if got, _, _ := asked(t, h, survey.Options{Rooms: []string{"Living room"}}); len(got) != 0 {
		t.Errorf("the living room has its shutter already: %q", got)
	}
	if got, _, _ := asked(t, h, survey.Options{Priority: 1}); len(got) != 0 {
		t.Errorf("the shortest sheet: %q", got)
	}
}

func TestMeasuresOfAShutterComeBackFromTheSheet(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "property", "target": "op-kitchen-south", "param": "core.shutter", "value": "roller"},
		houses.Row{"kind": "property", "target": "op-kitchen-south", "param": "core.shutter_state", "value": "planned"})
	c, err := survey.Open(t.Context(), h)
	if err != nil {
		t.Fatal(err)
	}
	field := "dimension|op-kitchen-south|"
	result, err := c.Import(t.Context(), h, []survey.Named{
		{Name: field + "outside_width_top", Entry: survey.Entry{Value: "181,2"}},
		{Name: field + "reveal_depth_outside", Entry: survey.Entry{Value: "14"}},
		{Name: field + "outside_width_mid", Entry: survey.Entry{Value: "18"}}, // a digit is missing
	}, survey.ImportOptions{Date: "2026-12-24", Evidence: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Added) != 2 || len(result.Held) != 1 || result.Held[0].Key != field+"outside_width_mid" {
		t.Fatalf("%d added, held %+v", len(result.Added), result.Held)
	}
	b, err := building.Load(t.Context(), h, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]float64{}
	for _, o := range b.Observations {
		if o.Target.ID == "op-kitchen-south" && len(o.Value) == 1 {
			found[o.Param] = o.Value.Number()
		}
	}
	if found["outside_width_top"] != 1812 || found["reveal_depth_outside"] != 140 {
		t.Error(found)
	}
}

// Threat: the sheet replaces one of several values, and the others go on counting.
func TestTheSheetReplacesAllValuesOfAShutter(t *testing.T) {
	const window, param = "op-kitchen-south", "outside_width_top"
	width := func(value int, source string) houses.Row {
		return houses.Row{"kind": "dimension", "target": window, "param": param, "value": value, "sigma": 3, "source": source}
	}
	for name, rows := range map[string][]houses.Row{
		"two measured":              {width(1900, "survey"), width(1910, "survey")},
		"a guess and a measurement": {width(1700, "assumption"), width(1910, "survey")},
		"a guess after it":          {width(1910, "survey"), width(1700, "assumption")},
	} {
		h := houses.Example(t, "detached-house")
		h.Add(houses.Row{"kind": "property", "target": window, "param": "core.shutter", "value": "roller"},
			houses.Row{"kind": "property", "target": window, "param": "core.shutter_state", "value": "planned"})
		h.Add(rows...)
		c, err := survey.Open(t.Context(), h)
		if err != nil {
			t.Fatal(err)
		}
		if i := c.Items["dimension|"+window+"|"+param]; *i.Expected != 1910 || len(i.Measured) != 1 || i.Measured[0].Value.Number() != 1910 {
			t.Errorf("%s: the sheet says %v", name, *i.Expected)
		}
		if _, err := c.Import(t.Context(), h, []survey.Named{{Name: "dimension|" + window + "|" + param, Entry: survey.Entry{Value: "181,2"}}},
			survey.ImportOptions{Date: "2026-12-24", Evidence: "test", Confirmed: true}); err != nil {
			t.Fatal(err)
		}
		b, _ := h.Derive()
		if left := b.Values(window, param); len(left) != 1 || left[0].Value.Number() != 1812 {
			t.Errorf("%s: %d values are left", name, len(left))
		}
	}
}
