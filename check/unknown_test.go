package check_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// A building opens with layers and properties nobody knows, and the check says so.
func TestWhatNobodyKnowsIsSaid(t *testing.T) {
	h := houses.Slope(t)
	before := named(t, h)
	if len(before) > 0 {
		t.Fatalf("nothing is wrong yet: %+v", before)
	}
	h.Edit("model/plot.yaml", `outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`,
		`outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway", build_up: "b-gravel", props: {site.surfce: "gravel", site.surface: "gravel", my.paint: "red"}}`)
	found := named(t, h)
	if len(found) != 2 {
		t.Fatalf("one for the layers and one for the property: %+v", found)
	}
	for i, want := range []struct{ rule, name, near string }{{"build_up_unknown", "b-gravel", "b-"}, {"property_unknown", "site.surfce", "site.surface"}} {
		f := found[i]
		if f.Rule != want.rule || !slices.Equal(f.Objects, []string{"e-drive"}) || !strings.Contains(f.Message, want.name) || !strings.Contains(f.Message, want.near) || f.In("de").Message == f.Message {
			t.Errorf("%s: %+v", want.rule, f)
		}
	}
	if check.Contradicts(found) {
		t.Error("nothing contradicts anything")
	}
}

// What is gone is not looked at.
func TestNobodyKnowsWhatIsGone(t *testing.T) {
	h := houses.Slope(t)
	const drive = `outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h.Edit("model/plot.yaml", drive, `outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway", state: "removed", build_up: "b-gravel", props: {site.surfce: "gravel"}}`)
	if found := named(t, h); len(found) != 0 {
		t.Errorf("the driveway is gone: %+v", found)
	}
}

func named(t *testing.T, h *houses.House) []check.Finding {
	t.Helper()
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(found, func(f check.Finding) bool { return f.Rule != "build_up_unknown" && f.Rule != "property_unknown" })
}
