package draw

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func TestRaftersBelowPanels(t *testing.T) {
	request := Request{Types: []string{"panels"}, Planned: true}
	g := load(t, "detached-house")
	all := sheets(t, modelOf(t, g, "en", 0), request)
	if len(all) != 1 || all[0].Name != "panels-solar-1" {
		t.Fatalf("%d sheets", len(all))
	}
	s := all[0]
	if n := strings.Count(strings.Join(values(dimensions(s, "")), " "), "75"); n < 13 {
		t.Errorf("%d distances of 75 cm between 14 rafters", n)
	}
	sheet := onPaper(s)
	for _, text := range []string{"from plan", "Hooks", "14"} {
		if !strings.Contains(sheet, text) {
			t.Errorf("no %q on the sheet: %s", text, sheet)
		}
	}
	if _, err := modelOf(t, g, "en", 0).Count(Request{Types: []string{"panels"}}); fault.CodeOf(err) != fault.Empty {
		t.Errorf("planned panels on a drawing of what is there: %v", err)
	}

	bare := *g
	bare.Elements = slices.DeleteFunc(slices.Clone(g.Elements), func(e *geometry.Element) bool { return e.Type == "core:rafter" })
	for language, words := range map[string][]string{"en": {"not entered", "attic"}, "de": {"nicht eingegeben", "Dachraum"}} {
		text := onPaper(sheets(t, modelOf(t, &bare, language, 0), request)[0])
		for _, w := range words {
			if !strings.Contains(text, w) {
				t.Errorf("%s: no %q without rafters: %s", language, w, text)
			}
		}
	}
}

func raftersSheet(t *testing.T, name string) *Sheet {
	t.Helper()
	g, _ := houses.RaftersBelowPanels(t, load(t, "detached-house"), name)
	return sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"panels"}, Planned: true})[0]
}

// membersOn are the outlines of the rafters of a sheet, each with its lowest and highest place up the slope.
func membersOn(s *Sheet) (all [][]p2) {
	for _, x := range s.Drawing.Items {
		if o, ok := x.(Path); ok && o.Style.Layer == "S-RAFTER" {
			all = append(all, o.Points)
		}
	}
	return all
}

func TestARafterEndsAtAWindow(t *testing.T) {
	s := raftersSheet(t, "a rafter in two pieces with a window between them")
	outlines := membersOn(s)
	if len(outlines) != 2 {
		t.Fatalf("%d pieces", len(outlines))
	}
	for _, o := range outlines {
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range o {
			low, high = min(low, p[1]), max(high, p[1])
		}
		if low < 1500 && high > 2300 {
			t.Errorf("a rafter through the window, from %v to %v", low, high)
		}
	}
	text := onPaper(s)
	for _, w := range []string{"8 (from plan)", "12 (measured)"} {
		if !strings.Contains(text, w) {
			t.Errorf("no width %q: %s", w, text)
		}
	}
}

func TestASheetOfRaftersDoesNotContradictItself(t *testing.T) {
	const beside, askew = "none lies below the panels", "at an angle to this side"
	if text := onPaper(raftersSheet(t, "a row turned by 4.7 degrees")); strings.Contains(text, beside) || !strings.Contains(text, askew) {
		t.Errorf("only rafters at an angle: %s", text)
	}
	if text := onPaper(raftersSheet(t, "straight ones and one at an angle")); !strings.Contains(text, askew) {
		t.Errorf("one at an angle: %s", text)
	}
}

func TestCrookedRaftersAreDrawnAsTheyLie(t *testing.T) {
	s := raftersSheet(t, "a row turned by 2.4 degrees")
	o := membersOn(s)[0]
	low, high := math.Inf(1), math.Inf(-1)
	for _, p := range o {
		low, high = min(low, p[0]), max(high, p[0])
	}
	if math.Abs(high-low-283) > 5 { // 203 from end to end and 80 wide
		t.Errorf("drawn over %v mm along the roof", high-low)
	}
	if text := onPaper(s); !strings.Contains(text, "79 – 99") || !strings.Contains(text, "as they lie") {
		t.Errorf("not both ends in the list: %s", text)
	}
}

func TestRowsOfRaftersHaveTheirOwnDimensions(t *testing.T) {
	s := raftersSheet(t, "two rows one above the other")
	all := values(dimensions(s, ""))
	if n := slices.Index(all, "10"); n >= 0 {
		t.Errorf("a distance between rafters that are not beside each other: %v", all)
	}
	missing(t, "distances", all, "80")
	if text := onPaper(s); !strings.Contains(text, "80 (No. 3)") || !strings.Contains(text, "may differ by 1 cm") {
		t.Errorf("the list does not name the next one beside it: %s", text)
	}
}

func TestARafterAtTheEdgeOfThePanels(t *testing.T) {
	g, id := houses.RaftersBelowPanels(t, load(t, "detached-house"), "a single one")
	f := *g.Solar[slices.IndexFunc(g.Solar, func(f *geometry.SolarField) bool { return f.ID == id })]
	x := geometry.RaftersUnder(g, id).Under[0]
	// one panel, moved so that its edge lies 20 mm beside the middle of the rafter
	p := f.Panels[0]
	side := geometry.RaftersUnder(g, id)
	move := x.At + 20 - side.Low[0]
	p.Solid.Bottom, p.Solid.Top = slices.Clone(p.Solid.Bottom), slices.Clone(p.Solid.Top)
	for i := range p.Solid.Bottom {
		p.Solid.Bottom[i][0] += move
		p.Solid.Top[i][0] += move
	}
	f.Panels = []geometry.Panel{p}
	g.Solar = []*geometry.SolarField{&f}
	if rows := geometry.RaftersUnder(g, id).Rows(); len(rows) != 1 || math.Abs(rows[0].Steps[0].Length+20) > 1 {
		t.Fatalf("not at the edge: %+v", rows)
	}
	for _, d := range dimensions(sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"panels"}, Planned: true})[0], "") {
		if d.Label.Value == "2" || strings.HasPrefix(d.Label.Value, "-") {
			t.Errorf("a dimension of %s from the edge back to the rafter", d.Label.Value)
		}
	}
}

func TestNumbersOfRaftersDoNotLieOnEachOther(t *testing.T) {
	s := raftersSheet(t, "doubled ones")
	var at []Text
	for _, x := range s.Drawing.Items {
		if n, ok := x.(Text); ok && n.Style.Layer == "S-RAFTER" {
			at = append(at, n)
		}
	}
	if len(at) != 22 {
		t.Fatalf("%d numbers", len(at))
	}
	for i, a := range at {
		for _, b := range at[i+1:] {
			if wide := (textWidth(a.Value, a.Height, false) + textWidth(b.Value, b.Height, false)) / 2; math.Abs(a.At[0]-b.At[0]) < wide && math.Abs(a.At[1]-b.At[1]) < a.Height {
				t.Errorf("%s and %s lie on each other", a.Value, b.Value)
			}
		}
	}
}

func TestBattensBelowPanelsAreDrawnWhenAskedFor(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	named := func(battens bool, name string) *Sheet {
		all := sheets(t, m, Request{Types: []string{"panels"}, Planned: true, Battens: battens})
		i := slices.IndexFunc(all, func(s *Sheet) bool { return s.Name == name })
		if i < 0 {
			t.Fatalf("no sheet %s", name)
		}
		return all[i]
	}
	count := func(s *Sheet, layer string) (n int) {
		for _, x := range s.Drawing.Items {
			if o, ok := x.(Path); ok && o.Style.Layer == layer {
				n++
			}
		}
		return n
	}
	const south, east = "panels-solar-main-south", "panels-solar-wing-east"
	if s := named(false, south); count(s, "S-BATTEN") > 0 || strings.Contains(onPaper(s), "Batten") {
		t.Error("battens although nobody asked")
	}
	s := named(true, south)
	if count(s, "S-BATTEN") < 8 || count(s, "S-COUNTER") < 8 {
		t.Errorf("%d battens, %d counter battens", count(s, "S-BATTEN"), count(s, "S-COUNTER"))
	}
	if text := onPaper(s); !strings.Contains(text, "340 mm (measured)") || strings.Contains(text, "500 mm") {
		t.Errorf("not the spacing of the battens outside: %s", text)
	}
	s = named(true, east)
	if count(s, "S-BATTEN")+count(s, "S-COUNTER") > 0 {
		t.Error("battens of unknown spacing are drawn")
	}
	if text := onPaper(s); !strings.Contains(text, "30 mm (assumed)") || !strings.Contains(text, "not entered") || !strings.Contains(text, "layers of the roof") {
		t.Errorf("the sheet does not say what is missing: %s", text)
	}
}

func TestASheetSaysWhatThePanelsGoAround(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	all := sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"panels"}, Planned: true, Field: "e-solar-main-south"})
	outlines, names := 0, 0
	for _, x := range all[0].Drawing.Items {
		if n, ok := x.(Text); ok && n.Value == "Roof of the gable" {
			names++
		}
		if p, ok := x.(Path); ok && p.Style.ID == "e-roof-gable" {
			outlines++
		}
	}
	if outlines == 0 || names != 1 {
		t.Errorf("%d outlines of the gable with %d names", outlines, names)
	}
	// where the drawing has no room for a name, the notes have it
	g := *r.Geometry
	g.Solar = slices.Clone(g.Solar)
	for i, f := range g.Solar {
		if f.ID == "e-solar-main-south" {
			small := *f
			at := f.KeptFree[len(f.KeptFree)-1].Ring[0]
			small.KeptFree = []geometry.KeptFree{{ID: "e-roof-gable", Ring: []geometry.Point3{at, {at[0] + 300, at[1], at[2]}, {at[0] + 300, at[1] + 300, at[2] + 250}, {at[0], at[1] + 300, at[2] + 250}}}}
			g.Solar[i] = &small
		}
	}
	all = sheets(t, modelOf(t, &g, "en", 0), Request{Types: []string{"panels"}, Planned: true, Field: "e-solar-main-south"})
	if text := onPaper(all[0]); !strings.Contains(text, "The panels go around: Roof of the gable.") {
		t.Errorf("a small thing has no name: %s", text)
	}
}

func TestRaftersInAGapThatAreBelowNoPanel(t *testing.T) {
	const remark = "more of them are recorded in between"
	if text := onPaper(raftersSheet(t, "rafters shortened at a valley")); strings.Contains(text, remark) {
		t.Errorf("no rafter is recorded in the gap: %s", text)
	}
	g, id := houses.RaftersBelowPanels(t, load(t, "detached-house"), "rafters shortened at a valley")
	for _, e := range g.Elements {
		if e.ID == "e-jack-1" { // one that ends above the gable, below no panel
			x := *e
			x.ID, x.Solids = "e-between", []geometry.Solid{movedAlong(e.Solids[0], 5000-12620)}
			g.Elements = append(slices.Clone(g.Elements), &x)
			break
		}
	}
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"panels"}, Planned: true, Field: id})
	if text := onPaper(all[0]); strings.Count(text, remark) != 1 {
		t.Errorf("nothing says that there are rafters in the gap: %s", text)
	}
}

func movedAlong(s geometry.Solid, x float64) geometry.Solid {
	s.Bottom, s.Top = slices.Clone(s.Bottom), slices.Clone(s.Top)
	for _, ring := range [][]geometry.Point3{s.Bottom, s.Top} {
		for i := range ring {
			ring[i][0] += x
		}
	}
	return s
}

func TestAListOfVeryManyRaftersFitsOnASheet(t *testing.T) {
	g, id := houses.RaftersBelowPanels(t, load(t, "detached-house"), "a single one")
	g.Elements = slices.Clone(g.Elements)
	for i, e := range g.Elements {
		if e.ID == "e-one" {
			x := *e
			x.Solids, x.Count = nil, 488
			for n := range x.Count {
				x.Solids = append(x.Solids, movedAlong(e.Solids[0], float64(n%8)))
			}
			g.Elements[i] = &x
		}
	}
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"panels"}, Planned: true, Field: id})
	if text := onPaper(all[0]); !strings.Contains(text, "and 388 more") {
		t.Errorf("the list does not say what it leaves out: %s", text)
	}
}

func TestOneFieldOfPanelsAlone(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	m := modelOf(t, r.Geometry, "de", 0)
	if n := len(sheets(t, m, Request{Types: []string{"panels"}, Planned: true})); n != 8 {
		t.Errorf("%d sheets for 8 fields", n)
	}
	all := sheets(t, m, Request{Types: []string{"panels"}, Planned: true, Field: "e-solar-wing-west"})
	if len(all) != 1 || all[0].Name != "panels-solar-wing-west" {
		t.Fatalf("%d sheets for one field", len(all))
	}
	if text := onPaper(all[0]); !strings.Contains(text, "Modulplan") || !strings.Contains(text, "nach Westen") || !strings.Contains(text, "nicht eingegeben") {
		t.Errorf("the sheet does not say which side it is, or that nobody has entered rafters: %s", text)
	}
	if _, err := m.Count(Request{Types: []string{"panels"}, Planned: true, Field: "e-none"}); fault.CodeOf(err) != fault.Ref {
		t.Errorf("a field that is not there: %v", err)
	}
}
