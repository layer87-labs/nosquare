package houses_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/ifc"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/quantity"
)

// Whoever counts, estimates, draws or hands on a building of which a part could not be computed says so.
func TestWhatIsMissingIsSaidEverywhere(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	said := func() map[string]string {
		list, err := quantity.Of(b, r, quantity.Selection{}, "en")
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]string{"quantities": strings.Join(list.Notes, " "), "heat": heat.Rooms(b, r.Geometry, "en").Note}
		var file bytes.Buffer
		if _, err := ifc.Write(t.Context(), &file, r.Geometry, ifc.Options{Language: "en"}); err != nil {
			t.Fatal(err)
		}
		result["ifc"] = file.String()
		m, err := draw.New(t.Context(), r.Geometry, "en", 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Draw(t.Context(), draw.Request{Types: []string{"plan"}, Storey: "s-ground"}, draw.Meta{}, func(_ int, s *draw.Sheet) error {
			var paper strings.Builder
			for _, item := range s.Paper.Flat() {
				if text, ok := item.(draw.Text); ok {
					paper.WriteString(text.Value + " ")
				}
			}
			result["drawing"] = paper.String()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for where, text := range said() {
		if text == "" || strings.Contains(text, "Not everything could be computed") {
			t.Errorf("%s of a whole house: %.300s", where, text)
		}
	}
	name := "Kitchen window"
	r.Geometry.Broken = []*geometry.Broken{{ID: "w-lost", Rule: geometry.NotComputed}, {ID: "op-lost", Rule: geometry.GoneWith, With: "w-lost"}}
	r.Geometry.Broken[1].Name = &name
	for where, text := range said() {
		if !strings.Contains(text, "Not everything could be computed") || !strings.Contains(text, "w-lost, Kitchen window") {
			t.Errorf("%s says nothing: %.300s", where, text)
		}
	}
}
