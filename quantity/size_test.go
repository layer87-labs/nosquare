package quantity

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

// Windows measured 1251, 1252 and 1258 mm wide are one line that says from how much to how much; 1275 is another.
func TestNearlyEqualSizes(t *testing.T) {
	r, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	c := &counter{b: &building.Building{Registry: r}, lines: map[string]*Line{}, lang: "en"}
	var all []pending
	for i, width := range []float64{1258, 1275, 1251, 1252} {
		height := 1350.0
		all = append(all, pending{Line{Group: Windows, Type: "core:window", Size: &Size{Width: &width, Height: &height}}, "r-a", observation.Survey, string(rune('a' + i))})
	}
	c.bySize(all)
	var got []string
	for _, l := range c.lines {
		got = append(got, l.SizeText("en")+" x"+Number(l.Count, "en"))
	}
	slices.Sort(got)
	if want := []string{"125–126 × 135 cm x3", "128 × 135 cm x1"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
