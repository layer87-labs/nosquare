package geometry_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/schema"
)

const kitchen = "op-kitchen-south" // 1760 × 1150 at x 7780, its lower edge at 1100; the wall reaches from y 0 to 360, outside at 0

func says(target, param string, value any) houses.Row {
	return houses.Row{"kind": "property", "target": target, "param": param, "value": value}
}

func sized(target, param string, value float64) houses.Row {
	return houses.Row{"kind": "dimension", "target": target, "param": param, "value": value, "reference": "structural", "instrument": "folding_rule"}
}

func shuttered(t *testing.T, id string, rows ...houses.Row) (*geometry.Geometry, *geometry.Shutter) {
	t.Helper()
	h := houses.Example(t, "detached-house")
	h.Add(rows...)
	_, r := h.Derive()
	data, err := canon.JSON(r.Geometry)
	if err != nil {
		t.Fatal(err)
	}
	node, err := canon.ParseJSON(data, "geometry.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range schema.Check(schema.Geometry, "", node, "geometry.json") {
		t.Error(problem)
	}
	return r.Geometry, houses.By(t, r.Geometry.Openings, func(o *geometry.Opening) string { return o.ID }, id).Shutter
}

// The box of a window in the south wall, as low and high corner.
func TestWhereTheBoxOfAShutterSits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		place, access string
		y, z          [2]float64
	}{
		{"on_wall", "", [2]float64{-180, 0}, [2]float64{2250, 2430}},
		{"in_reveal", "", [2]float64{0, 180}, [2]float64{2070, 2250}},
		{"in_insulation", "", [2]float64{0, 180}, [2]float64{2250, 2430}},
		{"in_wall", "", [2]float64{90, 270}, [2]float64{2250, 2430}},
		{"in_wall", "inside", [2]float64{180, 360}, [2]float64{2250, 2430}},
		{"in_wall", "outside", [2]float64{0, 180}, [2]float64{2250, 2430}},
		{"on_frame", "", [2]float64{90, 270}, [2]float64{2250, 2430}},
		{"in_room", "", [2]float64{360, 540}, [2]float64{2250, 2430}},
	} {
		_, s := shuttered(t, kitchen, says(kitchen, "core.shutter", "roller"), says(kitchen, "core.shutter_box", c.place),
			says(kitchen, "core.shutter_access", c.access), sized(kitchen, "shutter_box_height", 180), sized(kitchen, "shutter_box_depth", 180))
		if s == nil || s.BoxSolid == nil {
			t.Fatalf("%s: no box: %+v", c.place, s)
		}
		low, high := s.BoxSolid.Bottom[0], s.BoxSolid.Top[0]
		for i := range s.BoxSolid.Bottom {
			for k := range 3 {
				low[k], high[k] = min(low[k], s.BoxSolid.Bottom[i][k]), max(high[k], s.BoxSolid.Top[i][k])
			}
		}
		if low != (geometry.Point3{7780, c.y[0], c.z[0]}) || high != (geometry.Point3{9540, c.y[1], c.z[1]}) {
			t.Errorf("%s %s: from %v to %v", c.place, c.access, low, high)
		}
		if !slices.Equal(s.Assumed, []string{"curtain_place", "box_place", "box_width"}) || len(s.Curtain) != 4 {
			t.Errorf("%s: %v %v", c.place, s.Assumed, s.Curtain)
		}
	}
}

func TestAShutterIsDrawnFromKnownMeasuresOnly(t *testing.T) {
	t.Parallel()
	roller, place := says(kitchen, "core.shutter", "roller"), says(kitchen, "core.shutter_box", "on_wall")
	height, depth := sized(kitchen, "shutter_box_height", 180), sized(kitchen, "shutter_box_depth", 200)
	for name, rows := range map[string][]houses.Row{
		"no measure":            {roller, place},
		"no depth":              {roller, place, height},
		"no height":             {roller, place, depth},
		"no place":              {roller, height, depth},
		"a leaf has no box":     {says(kitchen, "core.shutter", "hinged"), place, height, depth},
		"a word nobody foresaw": {says(kitchen, "core.shutter", "something"), place, height, depth},
	} {
		if _, s := shuttered(t, kitchen, rows...); s == nil || s.BoxSolid != nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
	_, s := shuttered(t, kitchen, roller, place, height, depth, sized(kitchen, "shutter_box_width", 2000))
	if ring := s.BoxSolid.Bottom; slices.Contains(s.Assumed, "box_width") || area(ring) != 2000*200 {
		t.Errorf("%v %v", s.Assumed, ring)
	}

	h := houses.Example(t, "detached-house")
	h.DropLines("observations/plan.jsonl", `"target": "op-kitchen-south", "param": "height"`)
	h.Add(roller, place, height, depth)
	_, r := h.Derive()
	if s := houses.By(t, r.Geometry.Openings, func(o *geometry.Opening) string { return o.ID }, kitchen).Shutter; s == nil || s.Curtain != nil || s.BoxSolid != nil {
		t.Errorf("nobody knows how high the window is: %+v", s)
	}
}

func TestShutterWithMotorFromBeforeThereWasADrive(t *testing.T) {
	t.Parallel()
	g, s := shuttered(t, kitchen, says(kitchen, "core.shutter", "roller_electric"))
	if g.Version != "1.10" || s.Kind != "roller" || s.Drive != "motor" || s.State != building.Existing || s.Box != "" {
		t.Errorf("%s %+v", g.Version, s)
	}
	if _, s = shuttered(t, kitchen, says(kitchen, "core.shutter", "roller_electric"), says(kitchen, "core.shutter_drive", "crank")); s.Drive != "crank" {
		t.Error(s.Drive)
	}
	for _, rows := range [][]houses.Row{nil, {says(kitchen, "core.shutter", "none")}} {
		if g, s := shuttered(t, kitchen, rows...); s != nil || slices.ContainsFunc(g.Openings, func(o *geometry.Opening) bool { return o.Shutter != nil }) {
			t.Errorf("%+v", s) // the version without one: TestEveryAdditionRaisesTheFormatAlone
		}
	}
}

func TestMeasuresOutsideDoNotChangeTheWindow(t *testing.T) {
	before, _ := shuttered(t, kitchen)
	after, s := shuttered(t, kitchen, says(kitchen, "core.shutter", "roller"), says(kitchen, "core.shutter_state", "planned"),
		sized(kitchen, "outside_width_top", 1802), sized(kitchen, "outside_height_left", 1204), sized(kitchen, "reveal_depth_outside", 140))
	find := func(g *geometry.Geometry) *geometry.Opening {
		return houses.By(t, g.Openings, func(o *geometry.Opening) string { return o.ID }, kitchen)
	}
	if a, b := find(before), find(after); a.QuadInside != b.QuadInside || a.QuadOutside != b.QuadOutside {
		t.Errorf("%v %v", a.QuadOutside, b.QuadOutside)
	}
	if s.State != building.Planned || len(s.Measures) != 3 || *s.Measures["outside_width_top"].Value != 1802 || s.Measures["outside_width_top"].Provenance != "survey" {
		t.Errorf("%+v", s)
	}
}

func TestWhatIsMeasuredForAShutter(t *testing.T) {
	five := geometry.ShutterMeasures[:5]
	box := []string{"shutter_box_height", "shutter_box_depth"}
	for _, c := range []struct {
		s    geometry.Shutter
		want []string
	}{
		{geometry.Shutter{Kind: "roller", State: building.Existing}, box},
		{geometry.Shutter{Kind: "hinged", State: building.Existing}, nil},
		{geometry.Shutter{Kind: "something", State: building.Planned}, nil},
		{geometry.Shutter{Kind: "blind", Box: "on_wall", State: building.Planned}, append(slices.Clone(five), "room_above")},
		{geometry.Shutter{Kind: "roller", Box: "in_reveal", State: building.Planned}, append(slices.Clone(five), "reveal_depth_outside")},
		{geometry.Shutter{Kind: "roller", Box: "on_frame", State: building.Planned}, five},
		{geometry.Shutter{Kind: "roller", Box: "in_wall", State: building.Planned}, append(slices.Clone(five), box...)},
		{geometry.Shutter{Kind: "screen", State: building.Planned}, append(slices.Clone(five), "reveal_depth_outside", "room_above")},
		{geometry.Shutter{Kind: "sliding", State: building.Planned}, append(slices.Clone(five), "reveal_depth_outside", "room_above", "room_left", "room_right")},
	} {
		if got := c.s.Wanted(); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
}

// Threat: somebody orders by the mean of two numbers, which nobody has measured.
func TestAMeasureIsNeverAMean(t *testing.T) {
	const param = "outside_width_top"
	guess := sized(kitchen, param, 1700)
	guess["source"], guess["sigma"] = "assumption", 50
	for name, c := range map[string]struct {
		rows []houses.Row
		want float64
	}{
		"measured twice":              {[]houses.Row{sized(kitchen, param, 1900), sized(kitchen, param, 1910)}, 1910},
		"guessed, then measured":      {[]houses.Row{guess, sized(kitchen, param, 1812)}, 1812},
		"measured, and guessed later": {[]houses.Row{sized(kitchen, param, 1812), guess}, 1812},
	} {
		_, s := shuttered(t, kitchen, append(c.rows, says(kitchen, "core.shutter", "roller"))...)
		if q := s.Measures[param]; q.Value == nil || *q.Value != c.want || q.Provenance != observation.Survey {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestLeavesHaveNoBox(t *testing.T) {
	for kind, want := range map[string]int{"roller": 3, "hinged": 1} {
		_, s := shuttered(t, kitchen, sized(kitchen, "shutter_box_height", 200), sized(kitchen, "shutter_box_depth", 180), sized(kitchen, "outside_width_top", 1812), says(kitchen, "core.shutter", kind))
		if len(s.Measures) != want {
			t.Errorf("%s: %v", kind, s.Measures)
		}
	}
}
