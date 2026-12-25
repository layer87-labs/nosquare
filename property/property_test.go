package property_test

import (
	"bytes"
	"encoding/csv"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/registry"
)

func core(t *testing.T) *registry.Registry {
	t.Helper()
	r, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReadValues(t *testing.T) {
	r := core(t)
	for _, c := range []struct {
		key, text string
		want      any
	}{
		{"core.glazing", "Dreifach", "triple"}, {"core.glazing", "triple", "triple"}, {"core.frame", "Holz-Alu", "wood_aluminium"},
		{"core.u_value", "1,1", 1.1}, {"core.smoke_protection", "ja", true}, {"core.year", "1978", 1978.0},
		{"core.material", "Lärche", "Lärche"}, {"core.material", "Eiche", "oak"}, {"core.glazing", "", nil},
		{"core.installed_on", "1998-05", "1998-05"}, {"core.size", "12.5", 12.5}, {"core.size", "", nil}, {"my.paint", "3", 3.0}, {"my.paint", "blue", "blue"},
	} {
		if got, err := property.Read(r, c.key, c.text); err != nil || got != c.want {
			t.Errorf("%s=%s: %v %v, want %v", c.key, c.text, got, err, c.want)
		}
	}
	for key, text := range map[string]string{
		"core.glazing": "quadruple", "core.u_value": "110", "core.year": "old", "core.smoke_protection": "maybe", "core.installed_on": "1998-13",
	} {
		if got, err := property.Read(r, key, text); err == nil {
			t.Errorf("%s=%s gives %v", key, text, got)
		}
	}
	// 400,300 may be a width and a height, or a number with a fraction
	for _, text := range []string{"400,300", "12,5", "[200, 100]", "[100]", "200 x 100", "DN 100", "0", "-100", "wide"} {
		if got, err := property.Read(r, "core.size", text); err == nil {
			t.Errorf("a size of %s gives %v", text, got)
		}
	}
}

func TestDictation(t *testing.T) {
	b, _ := houses.Example(t, "detached-house").Derive()
	for _, c := range []struct {
		said    string
		values  map[string]any
		targets []string
		asks    bool
	}{
		{"Alle Fenster in der Küche sind doppelt verglast, Holz-Alu, U-Wert 1,1",
			map[string]any{"core.glazing": "double", "core.frame": "wood_aluminium", "core.u_value": 1.1}, []string{"op-kitchen-south", "op-kitchen-east"}, false},
		{"both windows in the kitchen have external blinds, no wait, an external blind and a plastic frame",
			map[string]any{"core.shutter": "blind", "core.frame": "plastic"}, []string{"op-kitchen-south", "op-kitchen-east"}, false},
		{"the window in the kitchen is triple glazed", map[string]any{"core.glazing": "triple"}, []string{"op-kitchen-south", "op-kitchen-east"}, true},
		{"Die Treppe ist offen und aus Holz", map[string]any{"core.risers": "open", "core.material": "wood"}, []string{"e-stair"}, false},
		{"Das Fenster im Arbeitszimmer hat Rollladen mit Motor", map[string]any{"core.shutter": "roller_electric"}, []string{"op-study-north"}, false},
		{"Das Fenster im Arbeitszimmer hat Schiebeläden", map[string]any{"core.shutter": "sliding"}, []string{"op-study-north"}, false},
		{"Fenster im Arbeitszimmer: Rollladen, Rollladenkasten in der Wand über dem Fenster, Rollladenantrieb Gurt",
			map[string]any{"core.shutter": "roller", "core.shutter_box": "in_wall", "core.shutter_drive": "belt"}, []string{"op-study-north"}, false},
		{"Fenster ohne Rollladen im Arbeitszimmer", map[string]any{"core.shutter": "none"}, []string{"op-study-north"}, false},
	} {
		p := property.Parse(c.said, b.Registry, b)
		if p == nil {
			t.Errorf("%s: nothing", c.said)
			continue
		}
		got := map[string]any{}
		for _, v := range p.Values {
			got[v.Key] = v.Value
		}
		for key, want := range c.values {
			if got[key] != want {
				t.Errorf("%s: %s is %v", c.said, key, got[key])
			}
		}
		if len(got) != len(c.values) || !slices.Equal(p.Targets, c.targets) || (p.Question != "") != c.asks {
			t.Errorf("%s: %v %v %q", c.said, got, p.Targets, p.Question)
		}
	}
	for _, said := range []string{"1-2 3 Meter 45, Eiche 84 cm", "Wohnzimmer 1-2 3,45", "Rollladenkasten in der Küche", ""} {
		if p := property.Parse(said, b.Registry, b); p != nil {
			t.Errorf("%s: %v", said, p)
		}
	}
}

func TestTableForASpreadsheet(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "property", "target": "op-kitchen-east", "param": "core.manufacturer", "value": `=HYPERLINK("x")`, "source": "statement"})
	b, r := h.Derive()
	var out bytes.Buffer
	n, err := property.WriteCSV(&out, b, r.Geometry, []string{"core:window"}, "de")
	if err != nil || n != 13 {
		t.Fatal(n, err)
	}
	table := csv.NewReader(strings.NewReader(strings.TrimPrefix(out.String(), "\ufeff")))
	table.Comma = ';'
	rows, err := table.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(rows, func(r []string) bool { return r[0] == "op-kitchen-east" })
	got := map[string]string{}
	for k, title := range rows[0] {
		got[title] = rows[i][k]
	}
	for title, want := range map[string]string{
		"Raum": "Küche", "Breite (mm)": "1010", "Verglasung": "Dreifach", "Quelle Verglasung": "Modell", "U-Wert (W/(m²K))": "0,9",
		"Quelle U-Wert": "Plan", "Hersteller": `'=HYPERLINK("x")`, "Quelle Hersteller": "laut Aussage",
	} {
		if got[title] != want {
			t.Errorf("%s: %q, want %q", title, got[title], want)
		}
	}
}

func TestTableHasTheCrossSectionOfAMember(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	terraced := houses.Example(t, "terraced-house")
	terraced.DropLines("observations/2026-01-10-a.jsonl", `"target": "e-parlour-beam", "param": "underside"`)
	b2, r2 := terraced.Derive()
	sizes := func(b *building.Building, r *geometry.Result, kinds ...string) map[string]string {
		var out bytes.Buffer
		if _, err := property.WriteCSV(&out, b, r.Geometry, kinds, "en"); err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(out.String(), "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		width, height := slices.Index(rows[0], "Width (mm)"), slices.Index(rows[0], "Height (mm)")
		source := slices.Index(rows[0], "Weakest source of width and height")
		if source < 0 {
			t.Fatal(rows[0])
		}
		result := map[string]string{}
		for _, row := range rows[1:] {
			result[row[0]] = row[width] + " x " + row[height] + " " + row[source]
		}
		return result
	}
	got := sizes(b, r, "core:rafter", "core:post", "core:lintel", "core:bed", "core:stair", "core:window", "core:roof_window")
	maps.Copy(got, sizes(b2, r2, "core:joists", "core:boxed_beam"))
	for id, want := range map[string]string{
		"e-rafters-south": "80 x 220 plan", "e-ridge-posts": "120 x 120 plan", "e-lintel-front-door": "175 x 240 plan",
		"e-bed-1": "1600 x 900 assumed or only told", "op-kitchen-east": "1010 x 1150 plan", "e-stair": " x  ",
		"e-window-child-1": "660 x 1180 measured", "e-kitchen-joists": "140 x 180 measured", "e-parlour-beam": "240 x 220 measured",
	} {
		if got[id] != want {
			t.Errorf("%s: %q, want %q", id, got[id], want)
		}
	}
}

// What was recorded about a tree is listed like what was recorded about a window.
func TestThingsInTheGarden(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "property", "target": "e-apple", "param": "site.species", "value": "Boskoop", "source": "statement"})
	b, r := h.Derive()
	var out bytes.Buffer
	if n, err := property.WriteCSV(&out, b, r.Geometry, []string{"site:tree"}, "en"); err != nil || n != 2 || !strings.Contains(out.String(), "e-apple,Apple tree,Tree,") || !strings.Contains(out.String(), ",Boskoop,") {
		t.Errorf("%d %v\n%s", n, err, out.String())
	}
}
