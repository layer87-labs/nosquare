package todo

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
)

// Many long entries run over several pages without texts on top of each other.
func TestPDFLayout(t *testing.T) {
	var items []Item
	for i := range 40 {
		items = append(items, Item{Entry: building.Entry{Kind: "job", Text: strings.Repeat("word ", 30+i*5), Who: strings.Repeat("w", 200)}, Number: i + 1, Now: "open", Where: "Hall"})
	}
	doc, err := document(&geometry.Result{Geometry: &geometry.Geometry{}}, &building.Building{}, items, Letter{Project: "Example"}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if clashes := doc.Clashes(); doc.Pages() < 4 || len(clashes) > 0 {
		t.Errorf("%d pages, on top of each other: %q", doc.Pages(), clashes[:min(len(clashes), 5)])
	}
}

// More entries than fit on paper are refused before anything is drawn.
func TestTooMany(t *testing.T) {
	_, err := document(&geometry.Result{Geometry: &geometry.Geometry{}}, &building.Building{}, make([]Item, maxPrinted+1), Letter{}, "en")
	if err == nil {
		t.Error("accepted")
	}
}
