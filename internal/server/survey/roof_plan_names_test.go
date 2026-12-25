package survey

import (
	"strings"
	"testing"
)

// The layers of a plan have both names of a material, as those that are built, and may come back with both. The plan
// keeps only that of the model.
func TestAPlanNamesMaterialsTwice(t *testing.T) {
	p := pool(usual())
	files := lowHut(t, p)
	page := layersNow(t, p, files, `{}`)
	if page.Layers[0].Recorded == "" {
		t.Fatalf("%+v", page.Layers)
	}
	layers := insulated(page)
	layers[0].Material, layers[0].Recorded = "Holzfaser", "something else"
	r, _, err := editLayersBy(t, p, files, `{"roof":"e-roof","work":"inside","plan":"keep","layers":`+asJSON(t, layers)+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(r.Files["model/building.yaml"]) + string(r.Files["model/storeys/s-ground.yaml"]); strings.Contains(text, "recorded_") {
		t.Errorf("the plan keeps a name that is only for the answer")
	}
	plan := layersNow(t, p, r.Files, `{}`).Plan
	if plan == nil || len(plan.Layers) != 3 || plan.Layers[0].Recorded != "wood fibre" || plan.Layers[1].Recorded != page.Layers[0].Recorded || plan.Changed || len(plan.Clashes) > 0 {
		t.Errorf("%+v", plan)
	}
}
