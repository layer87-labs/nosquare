package check_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func TestPlacesOutsideThatNobodyCanTell(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/plot.yaml", "elements:\n", "  - {id: \"p-far\", kind: \"site\"}\n  - {id: \"p-lost\", kind: \"site\"}\nelements:\n")
	// from the street corners the garden and the street are equally possible
	h.Add(houses.Row{"kind": "distance", "from": "p-stone-1", "to": "p-far", "value": 12000, "sigma": 20},
		houses.Row{"kind": "distance", "from": "p-stone-2", "to": "p-far", "value": 12000, "sigma": 20},
		houses.Row{"kind": "distance", "from": "p-stone-1", "to": "p-lost", "value": 3000, "sigma": 20})
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	for rule, id := range map[string]string{"plot_point_ambiguous": "p-far", "plot_point_unplaced": "p-lost"} {
		i := slices.IndexFunc(found, func(f check.Finding) bool { return f.Rule == rule })
		if i < 0 || !slices.Equal(found[i].Objects, []string{id}) || found[i].Message == "" || found[i].In("de").Message == found[i].In("en").Message {
			t.Errorf("%s: %+v", rule, found)
		}
	}
	if check.Contradicts(found) {
		t.Error("a missing distance is not a contradiction")
	}
}
