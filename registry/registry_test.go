package registry_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/registry"
)

// Drawings and the 3D view tell a timber by the category of its material. Every kind of wood that can be chosen has to be
// a known material for that reason; one without a category is drawn worse than one that nobody recorded.
func TestWoodThatCanBeChosenIsWood(t *testing.T) {
	r, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	property, ok := r.Property("core.material")
	if !ok {
		t.Fatal("no core.material")
	}
	other := []string{"glass", "steel", "concrete", "stone", "zinc", "copper"} // a new choice is wood or belongs here
	checked := 0
	for _, c := range property.Choices {
		m := r.DescribeMaterial(c.Value)
		if slices.Contains(other, c.Value) {
			if m.Category == "wood" {
				t.Errorf("%s is wood", c.Value)
			}
			continue
		}
		checked++
		if m.Category != "wood" || m.Color == nil || m.Names["de"] != c.Names["de"] || m.Names["en"] != c.Names["en"] {
			t.Errorf("%s: %+v", c.Value, m)
		}
	}
	if checked < 4 {
		t.Errorf("only %d kinds of wood", checked)
	}
}
