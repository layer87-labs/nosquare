package planning_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/planning"
)

const oldDrive = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`

func TestThePlanNamesWhatIsPlannedOutside(t *testing.T) {
	h := houses.Slope(t)
	if got := list(t, h, "en"); len(got) != 0 {
		t.Fatalf("nothing is planned yet: %+v", got)
	}
	h.Edit("model/plot.yaml", "\nelements:\n", "\n  - {id: \"p-nowhere\", kind: \"site\"}\nelements:\n")
	h.Edit("model/plot.yaml", oldDrive, oldDrive+`
  - {id: "e-new", type: "site:driveway", name: "New drive", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4], props: {site.surface: "gravel"}}
  - {id: "e-garage", type: "site:outbuilding", state: "planned", outline: [p-m3, p-s3, p-s4, p-m4]}
  - {id: "e-edge", type: "site:hedge", state: "planned", line: [p-s1, p-s2]}
  - {id: "e-lost", type: "site:tree", state: "planned", at: "p-nowhere"}`)
	got := list(t, h, "en")
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	if x := got[0]; x.Name != "New drive" || x.Surface != "gravel" || x.Area == nil || *x.Area < 33.5 || *x.Area > 33.7 || x.Kind != "Driveway" {
		t.Errorf("the driveway: %+v", x)
	}
	if x := got[1]; x.Area == nil || *x.Area < 102.8 || *x.Area > 102.9 || x.Length != nil || x.Unplaced {
		t.Errorf("the garage: %+v", x)
	}
	if x := got[2]; x.Length == nil || *x.Length < 10900 || *x.Length > 11100 || x.Area != nil {
		t.Errorf("the hedge: %+v", x)
	}
	if x := got[3]; !x.Unplaced || x.Area != nil {
		t.Errorf("the tree has no place: %+v", x)
	}
	if de := list(t, h, "de")[0]; de.Kind == "Driveway" {
		t.Errorf("in German: %+v", de)
	}
}

func list(t *testing.T, h *houses.House, lang string) []planning.Outside {
	t.Helper()
	b, r := h.Derive()
	return planning.List(b, r.Geometry, lang).Outside
}
