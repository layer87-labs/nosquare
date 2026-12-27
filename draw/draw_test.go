package draw

// Literal dimensions of the example buildings, true scale in the files, and what a professional would check.

import (
	"bytes"
	"compress/zlib"
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const pointsPerMM = 72 / 25.4

func load(t *testing.T, name string) *geometry.Geometry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "examples", name, "derived", "geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func modelOf(t *testing.T, g *geometry.Geometry, language string, precision float64) *Model {
	t.Helper()
	m, err := New(context.Background(), g, language, precision)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func sheets(t *testing.T, m *Model, r Request) []*Sheet {
	t.Helper()
	total, err := m.Count(r)
	if err != nil {
		t.Fatal(err)
	}
	result := make([]*Sheet, total)
	if _, err := m.Draw(context.Background(), r, Meta{}, func(i int, s *Sheet) error { result[i] = s; return nil }); err != nil {
		t.Fatal(err)
	}
	return result
}

var drawn sync.Map // the sheets of a type are drawn once for all tests

func drawnOf(t *testing.T, name, kind string, scale float64, language string) []*Sheet {
	t.Helper()
	key := strings.Join([]string{name, kind, strconv.Itoa(int(scale)), language}, " ")
	if found, ok := drawn.Load(key); ok {
		return found.([]*Sheet)
	}
	found := sheets(t, modelOf(t, load(t, name), language, 0), Request{Types: []string{kind}, Scale: scale, Planned: kind == "panels"})
	drawn.Store(key, found)
	return found
}

func named(t *testing.T, all []*Sheet, name string) *Sheet {
	t.Helper()
	for _, s := range all {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no sheet %s", name)
	return nil
}

func textsOf(c *Canvas, layer string) []string {
	var result []string
	for _, x := range c.Flat() {
		if text, ok := x.(Text); ok && strings.HasPrefix(text.Style.Layer, layer) {
			result = append(result, text.Value)
		}
	}
	return result
}

func onPaper(s *Sheet) string { return strings.Join(textsOf(s.Paper, ""), " ") }

func dimensions(s *Sheet, layer string) []Dimension {
	var result []Dimension
	for _, x := range s.Drawing.Items {
		if d, ok := x.(Dimension); ok && (layer == "" || d.Style.Layer == layer) {
			result = append(result, d)
		}
	}
	return result
}

func values(all []Dimension) []string {
	result := make([]string, len(all))
	for i, d := range all {
		result[i] = d.Label.Value
	}
	return result
}

func missing(t *testing.T, what string, all []string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !slices.Contains(all, w) {
			t.Errorf("%s: no %q in %q", what, w, all)
		}
	}
}

func TestDimensionText(t *testing.T) {
	for _, x := range []struct {
		value, step, precision float64
		want                   string
	}{
		{3625, 1, 0, "3.62⁵"}, {885, 1, 0, "88⁵"}, {1010, 1, 0, "1.01"}, {240, 1, 0, "24"}, {4000, 1, 0, "4.00"},
		{999.6, 1, 0, "1.00"},
		// rounded to what is known
		{3623, 1, 0, "3.62³"}, {3623, 5, 0, "3.62⁵"}, {3623, 10, 0, "3.62"}, {3623, 10, 1, "3.62³"},
	} {
		n := Numbers{Separator: ".", Precision: x.precision}
		if got := n.metres(x.value, n.step(x.step)); got != x.want {
			t.Errorf("%v by %v: %q, want %q", x.value, x.step, got, x.want)
		}
		n.Separator = ","
		if got := n.metres(x.value, n.step(x.step)); got != strings.ReplaceAll(x.want, ".", ",") {
			t.Errorf("%v with a comma: %q", x.value, got)
		}
	}
	n := Numbers{Separator: ","}
	for value, want := range map[float64]string{0: "±0,00", 2800: "+2,80", -150: "-0,15"} {
		if got := n.level(value, 1); got != want {
			t.Errorf("level %v: %q, want %q", value, got, want)
		}
	}
}

func TestRoundedRowAddsUpToTheRoundedWhole(t *testing.T) {
	// 104 + 104 + 104 = 312: rounded one by one the parts would add up to 30, not 31
	places := []float64{0, 104, 208, 312}
	if got := (Numbers{Separator: "."}).row(places, 10, nil); !slices.Equal(got, []string{"11", "10", "10"}) {
		t.Error(got)
	}
	// the opening keeps the width that is written beside it
	got := (Numbers{Separator: "."}).row(places, 10, map[int]bool{0: true})
	if !slices.Equal(got, []string{"10", "11", "10"}) {
		t.Error(got)
	}
}

func TestPlanDimensions(t *testing.T) {
	plan := named(t, drawnOf(t, "detached-house", "plan", 50, "de"), "plan-ground")
	rows := map[float64][]Dimension{}
	for _, d := range dimensions(plan, "A-DIMS") {
		if d.Angle == 0 {
			rows[math.Round(d.Base[1])] = append(rows[math.Round(d.Base[1])], d)
		}
	}
	var found []string
	for _, row := range rows {
		found = append(found, strings.Join(values(row), " "))
	}
	// south side from the outside in: whole length, wall axes, openings between the piers
	missing(t, "rows", found, "10,72", "36 6,40 21 3,39 36", "1,31 2,51 89 1,51 1,56 1,76 1,18")
	missing(t, "plan", textsOf(plan.Drawing, ""), "16 Stg 17⁵/27")
	missing(t, "rooms", textsOf(plan.Drawing, "A-ROOM-TEXT"), "Wohnzimmer", "24,29 m²", "Eiche", "±0,00")
	sills := slices.DeleteFunc(textsOf(plan.Drawing, "A-OPENING-TEXT"), func(s string) bool { return s != "BRH 1,10" })
	if len(sills) != 3 {
		t.Errorf("%d sills of 1.10 m, want 3", len(sills))
	}
	if inside := values(dimensions(plan, "A-DIMS-INSIDE")); slices.Contains(inside, "6,40") || slices.Contains(inside, "3,39") {
		t.Errorf("inner dimensions repeat the outer ones: %q", inside)
	}
}

func TestDecimalSeparatorFollowsTheLanguage(t *testing.T) {
	for language, x := range map[string][3]string{"de": {"10,72", "."}, "en": {"10.72", ","}} {
		plan := named(t, drawnOf(t, "detached-house", "plan", 50, language), "plan-ground")
		all := strings.Join(values(dimensions(plan, "")), " ")
		if !strings.Contains(all, x[0]) || strings.Contains(all, x[1]) {
			t.Errorf("%s: %s", language, all)
		}
	}
}

func TestPrecisionForConstructionDrawings(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "de", 1)
	plan := sheets(t, m, Request{Types: []string{"plan"}, Scale: 50, Storey: "s-ground"})[0]
	missing(t, "plan", values(dimensions(plan, "")), "6,40", "20⁵", "3,39⁵")
}

func TestAccuracyOfDimensionsAndOfPositionsAreToldApart(t *testing.T) {
	text := onPaper(drawnOf(t, "terraced-house", "plan", 50, "de")[0])
	for _, want := range []string{
		"Maße innerhalb eines Raums ±", "Lage der Räume zueinander im ganzen Geschoss ±", "Nordrichtung nicht erfasst",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
}

func TestDimensionTextsWithoutSpaceDoNotOverlap(t *testing.T) {
	c := newCanvas(50, Numbers{Separator: "."})
	c.chain(rowAlong(p2{}, p2{1, 0}, []float64{0, 75, 150, 1000}, p2{0, -500}, 1))
	all := dimensions(&Sheet{Drawing: c}, "")
	if got := values(all); !slices.Equal(got, []string{"7⁵", "7⁵", "85"}) {
		t.Error(got)
	}
	for i, a := range all {
		for _, b := range all[i+1:] {
			if shared := (area{a.Label.box(0)}).Shared(b.Label.box(0)); shared > 0 {
				t.Errorf("%q and %q overlap", a.Label.Value, b.Label.Value)
			}
		}
	}
}

func TestEachRowAddsUpToTheWholeLength(t *testing.T) {
	for _, s := range drawnOf(t, "terraced-house", "plan", 50, "de") {
		rows := map[[2]float64]float64{}
		for _, d := range dimensions(s, "A-DIMS") {
			sin, cos := sincos(d.Angle)
			key := [2]float64{plane.Round(d.Angle, 6), math.Round(d.Base[1]*cos - d.Base[0]*sin)}
			rows[key] += plane.Dist(d.P, d.Q)
		}
		if len(rows) == 0 {
			t.Errorf("%s: no dimensions", s.Name)
		}
		for key, length := range rows {
			if length <= 4000 {
				t.Errorf("%s: row %v is %v mm long", s.Name, key, length)
			}
		}
	}
}

// segments are the horizontal and vertical extents of the straight lines in a PDF, in mm on paper.
func segments(t *testing.T, file []byte) [][2]float64 {
	t.Helper()
	line := regexp.MustCompile(`(-?[\d.]+) (-?[\d.]+) m\s(-?[\d.]+) (-?[\d.]+) l`)
	var result [][2]float64
	for rest := file; ; {
		start := bytes.Index(rest, []byte("stream\n"))
		if start < 0 {
			return result
		}
		rest = rest[start+7:]
		packed, err := zlib.NewReader(bytes.NewReader(rest))
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(packed)
		for _, x := range line.FindAllSubmatch(content, -1) {
			var v [4]float64
			for i := range v {
				v[i], _ = strconv.ParseFloat(string(x[i+1]), 64)
			}
			result = append(result, [2]float64{math.Abs(v[2]-v[0]) / pointsPerMM, math.Abs(v[3]-v[1]) / pointsPerMM})
		}
	}
}

func TestPDFIsTrueToScale(t *testing.T) {
	// the overall dimension of 10.72 m; 1 m is 10 mm at 1:100
	for scale, length := range map[float64]float64{50: 214.4, 100: 107.2, 200: 53.6} {
		var file bytes.Buffer
		if err := PDF(&file, named(t, drawnOf(t, "detached-house", "plan", scale, "de"), "plan-ground")); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(segments(t, file.Bytes()), func(s [2]float64) bool {
			return math.Abs(s[0]-length) < 0.01 && s[1] < 0.001
		}) {
			t.Errorf("1:%v: no line of %v mm", scale, length)
		}
	}
}

func TestScaleBarHasTheLengthItSays(t *testing.T) {
	s := named(t, drawnOf(t, "detached-house", "plan", 100, "de"), "plan-ground")
	fields := 0
	for _, x := range s.Paper.Items {
		if p, ok := x.(Path); ok && p.Closed && len(p.Points) == 4 {
			if low, high := ring(p.Points).Bounds(); math.Abs(high[0]-low[0]-20) < 0.001 {
				fields++
			}
		}
	}
	if fields != 5 {
		t.Errorf("%d fields of 2 m, want 5", fields)
	}
	missing(t, "sheet", textsOf(s.Paper, ""), "0", "2", "4", "6", "8", "10")
}

func TestSection(t *testing.T) {
	s := named(t, drawnOf(t, "detached-house", "section", 50, "de"), "section-a")
	missing(t, "levels", textsOf(s.Drawing, "A-LEVELS"),
		"OKFF ±0,00", "OKFF +2,80", "OKRF +2,68", "First +7,58", "Traufe +3,70", "Gelände -0,15", "38,7°")
	missing(t, "heights", textsOf(s.Drawing, "A-DIMS-INSIDE"), "2,50", "2,40")
	if text := onPaper(s); !strings.Contains(text, "Eiche 1⁵ / Zementestrich 6⁵ / EPS-Dämmung 12") {
		t.Error(text)
	}
	low := named(t, drawnOf(t, "terraced-house", "section", 50, "de"), "section-b")
	missing(t, "void above a low ceiling", textsOf(low.Drawing, "A-CEILING"), "Hohlraum")
}

func TestSectionRunsThroughTheStairAndLooksAtTheOtherFlight(t *testing.T) {
	for _, name := range []string{"detached-house", "office"} {
		m := modelOf(t, load(t, name), "de", 0)
		mark, foot := m.markers()[0], m.g.Stairs[0].Footprint
		low, high := foot.Bounds()
		if mark.P[0] != mark.Q[0] || mark.P[0] <= low[0] || mark.P[0] >= high[0] {
			t.Errorf("%s: section at %v, stair from %v to %v", name, mark.P, low, high)
		}
		if plane.Mid(low, high).Sub(mark.P).Dot(mark.Look) <= 0 {
			t.Errorf("%s: looks away from the stair", name)
		}
	}
}

func TestLayersOfARoofInTheSection(t *testing.T) {
	s := named(t, drawnOf(t, "terraced-house", "section", 50, "en"), "section-b")
	missing(t, "table", textsOf(s.Paper, ""), "Rafters: Spruce (90 mm wide, every 720 mm; between them: Wood fibre)",
		"140", "measured", "Membrane: Vapour control layer", "not counted", "Covering: Clay tiles", "40", "stated", "Sum of the layers", "250", "Recorded for the whole", "plan")
	if text := onPaper(named(t, drawnOf(t, "detached-house", "section", 50, "en"), "section-a")); strings.Contains(text, "Roof layers") {
		t.Error("a roof without layers has a table of them")
	}
}

func TestRoofFromInsideOfUnknownThicknessHasNoLevels(t *testing.T) {
	t.Parallel()
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    corners: \"inside\"")
	texts := func() string {
		_, r := h.Derive()
		all := ""
		for _, kind := range []string{"section", "elevation", "site"} {
			for _, s := range sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{kind}, Scale: 100}) {
				text := strings.Join(textsOf(s.Drawing, ""), "|")
				if note := strings.Contains(onPaper(s), "without the levels of ridge and eaves"); note == strings.Contains(text, "Ridge +") {
					t.Errorf("%s: note %v in %s", s.Name, note, text)
				}
				all += text
			}
		}
		return all
	}
	if text := texts(); !strings.Contains(text, "Ridge +7.97") || !strings.Contains(text, "Eaves +") { // 7584 + 300 × 1.2806
		t.Error(text)
	}
	h.DropLines("observations/plan.jsonl", "o-plan-0273")
	if text := texts(); strings.Contains(text, "Ridge +") || strings.Contains(text, "Eaves +") {
		t.Error("levels that nobody knows:", text)
	}
}

// A second roof of its own, lower than the first one, is known.
func TestLevelsOfTheOtherRoofs(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    corners: \"inside\"")
	h.DropLines("observations/plan.jsonl", "o-plan-0273")
	planes, ids := "", ""
	for i, at := range [][3]float64{{12000, 0, 3000}, {16000, 0, 3000}, {16000, 4000, 5000}, {12000, 4000, 5000}} {
		id := "p-annex-" + strconv.Itoa(i)
		planes += "  - {id: \"" + id + "\", kind: \"roof\"}\n"
		ids += `"` + id + `", `
		h.Add(houses.Row{"kind": "coordinate", "at": id, "value": at})
	}
	if err := h.Write(t.Context(), "model/elements/annex.yaml", []byte("points:\n"+planes+"elements:\n  - {id: \"e-annex\", type: \"core:roof\", name: \"Annex\", planes: [{id: \"only\", points: ["+strings.TrimSuffix(ids, ", ")+"]}]}\n")); err != nil {
		t.Fatal(err)
	}
	_, r := h.Derive()
	for _, s := range sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"elevation"}, Scale: 100}) {
		text := strings.Join(textsOf(s.Drawing, "A-LEVELS"), "|")
		if !strings.Contains(text, "Ridge +5.00") || !strings.Contains(text, "Eaves +3.00") || !strings.Contains(onPaper(s), "given from inside, thickness not known") {
			t.Errorf("%s: %s", s.Name, text)
		}
	}
}

// 160 mm on the rafters do not fit into the 250 mm of the plan.
func TestLayersThatDoNotFitAreNotDrawn(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	layers := func() (int, string) {
		_, r := h.Derive()
		s := named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"section"}, Scale: 50}), "section-b")
		count := 0
		for _, x := range s.Drawing.Flat() {
			if hatch, ok := x.(Hatch); ok && hatch.Pattern == "insulation" {
				count++
			}
		}
		return count, onPaper(s)
	}
	const why = "the layers add up to 410 mm, 250 mm are recorded for the whole. That does not fit, so the layers are not drawn."
	if count, text := layers(); count == 0 || strings.Contains(text, "the layers are not drawn") {
		t.Errorf("they fit: %d, %s", count, text)
	}
	h.Edit("model/building.yaml", `      - {id: "underlay"`, "      - {id: \"board\", function: \"sarking\", material: \"wood fibre board\"}\n      - {id: \"underlay\"")
	h.Add(houses.Row{"kind": "dimension", "target": "b-roof/board", "param": "thickness", "value": 160})
	if count, text := layers(); count != 0 || !strings.Contains(text, why) || !strings.Contains(text, "build-up not recorded or not consistent") {
		t.Errorf("%d, %s", count, text)
	}
}

// The legend shows insulation as the drawing does.
func TestInsulationInTheLegend(t *testing.T) {
	for _, scale := range []float64{50, 100} {
		s := named(t, drawnOf(t, "terraced-house", "section", scale, "en"), "section-b")
		zigzags := func(c *Canvas) (yes, no int) {
			for _, x := range c.Flat() {
				if h, ok := x.(Hatch); ok && h.Pattern == "insulation" {
					if slices.ContainsFunc(h.Lines, func(l line) bool { return len(l) > 2 }) {
						yes++
					} else {
						no++
					}
				}
			}
			return yes, no
		}
		drawing, _ := zigzags(s.Drawing)
		legend, plain := zigzags(s.Paper)
		if (drawing > 0) != (scale == 50) || (legend > 0) != (drawing > 0) || legend+plain == 0 {
			t.Errorf("1:%v: %d zigzags in the drawing, %d and %d without in the legend", scale, drawing, legend, plain)
		}
	}
}

func TestFreeSection(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "de", 0)
	s := sheets(t, m, Request{Types: []string{"section"}, Scale: 50, Section: &[2][2]float64{{2000, -500}, {2000, 9000}}})
	text := textsOf(s[0].Drawing, "")
	missing(t, "section", text, "Arbeitszimmer")
	if len(s) != 1 || slices.Contains(text, "Küche") {
		t.Errorf("%d sheets, %q", len(s), text)
	}
}

func TestElevations(t *testing.T) {
	all := drawnOf(t, "terraced-house", "elevation", 50, "de")
	windows := func(name string) int {
		ids := map[string]bool{}
		for _, x := range named(t, all, name).Drawing.Items {
			if style := x.Look(); style.Layer == "A-GLAZING-SYMBOL" {
				ids[style.ID] = true
			}
		}
		return len(ids)
	}
	if front, gable := windows("elevation-1"), windows("elevation-2"); front != 5 || gable != 0 {
		t.Errorf("%d windows on the street side, want 5 and none of the back; %d on the gable, want 0", front, gable)
	}
	var names []string
	for _, s := range drawnOf(t, "detached-house", "elevation", 50, "de") { // here north is known
		names = append(names, s.Name)
	}
	if want := "elevation-south-east elevation-north-east elevation-north-west elevation-south-west"; strings.Join(names, " ") != want {
		t.Error(names)
	}
}

func TestRoomSheet(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "de", 0)
	s := sheets(t, m, Request{Types: []string{"room"}, Scale: 25, Room: "r-shower"})[0]
	missing(t, "room", textsOf(s.Drawing, ""), "Wand A", "Wand B", "Wand C", "Wand D", "8,49 m², ohne Öffnungen 7,91 m²")
	// socket: 2.30 m from the left corner of wall C, 1.15 m above the floor
	if text := onPaper(s); !strings.Contains(text, "Steckdose C 2,30 1,15 Waschmaschine") {
		t.Error(text)
	}
}

func TestServicesPlan(t *testing.T) {
	s := named(t, drawnOf(t, "detached-house", "systems", 50, "de"), "services-water-ground")
	layers := map[string]bool{}
	for _, x := range s.Drawing.Items {
		layers[x.Look().Layer] = true
		if strings.HasPrefix(x.Look().Layer, "S-ELEC") {
			t.Errorf("electric line in the water plan: %s", x.Look().Layer)
		}
	}
	if !layers["S-PLUMB-COLD-WATER"] || !layers["S-PLUMB-HOT-WATER"] {
		t.Error(layers)
	}
	missing(t, "services", textsOf(s.Drawing, ""), "Ø16")
	if !strings.Contains(onPaper(s), "57,1 m") {
		t.Error("the length of the pipes is missing")
	}
}

func TestLinesOnTopOfEachOtherAreDrawnSideBySide(t *testing.T) {
	first := run{key: laneKey{number: 1}, points: line{{0, 0}, {1000, 0}}}
	second := run{key: laneKey{number: 2}, points: line{{0, 0}, {1000, 0}, {1000, 500}}}
	both := spread([]run{first, second}, 50)
	var middles []float64
	for i, l := range both {
		points := []run{first, second}[i].points
		if l[0] != points[0] || l[len(l)-1] != points[len(points)-1] {
			t.Errorf("line %d no longer ends at its device: %v", i, l)
		}
		for j := 1; j < len(l); j++ {
			if math.Abs(l[j][0]-l[j-1][0]) > 900 && l[j][1] == l[j-1][1] {
				middles = append(middles, l[j][1])
			}
		}
	}
	slices.Sort(middles)
	if !slices.Equal(middles, []float64{-25, 25}) {
		t.Error(middles)
	}
	for _, l := range spread([]run{first, first}, 50) { // the same circuit
		if !slices.Equal(l, first.points) {
			t.Error(l)
		}
	}
}

func TestStructurePlans(t *testing.T) {
	all := drawnOf(t, "detached-house", "structure", 50, "de")
	ground, roof := named(t, all, "structure-ground"), named(t, all, "structure-roof")
	missing(t, "ground", textsOf(ground.Drawing, "S-POSITION"), "Sturz 17⁵/24, UK +2,14", "Ringanker 17⁵/18")
	missing(t, "roof", textsOf(roof.Drawing, "S-POSITION"), "Sparren 8/22, e = 75")
	if text := onPaper(roof); !strings.Contains(text, "Sparren 8/22 5,97 32 191,1") {
		t.Error(text)
	}
	if got := values(dimensions(roof, "")); !slices.Equal(got[:3], []string{"75", "75", "75"}) {
		t.Error(got)
	}
	counts := map[string]int{}
	for _, p := range modelOf(t, load(t, "detached-house"), "de", 0).structure().positions {
		for _, e := range p.members {
			counts[p.kind] += count(e)
		}
	}
	if counts["core:rafter"] != 32 || counts["core:wall_plate"] != 2 {
		t.Error(counts)
	}
}

func TestUnmeasuredPartsAreMarked(t *testing.T) {
	marked := func(g *geometry.Geometry) map[string]bool {
		result := map[string]bool{}
		for _, x := range sheets(t, modelOf(t, g, "de", 0), Request{Types: []string{"plan"}, Scale: 50, Storey: "s-ground"})[0].Drawing.Items {
			if x.Look().Dash == "undetermined" {
				result[x.Look().Layer] = true
			}
		}
		return result
	}
	g := load(t, "detached-house")
	if got := marked(g); len(got) != 0 {
		t.Error(got)
	}
	for i := range g.Walls {
		if g.Walls[i].ID == "w-living-study" {
			g.Walls[i].Determined = false
			for j := range g.Points {
				if g.Points[j].Kind == "corner" && slices.Contains(g.Walls[i].Faces[0].Points, g.Points[j].ID) {
					g.Points[j].Determined = false
				}
			}
		}
	}
	if got := marked(g); len(got) != 1 || !got["A-UNDETERMINED"] {
		t.Error(got)
	}
}

func TestEverySheetHasItsNoteAndNothingBesideIt(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		for _, kind := range []string{"plan", "section", "site", "elevation"} {
			scale := 100.0
			if kind == "site" && name == "office" {
				scale = 500 // the campus of the office is 140 m wide
			}
			for _, s := range drawnOf(t, name, kind, scale, "de") {
				text := onPaper(s)
				if !strings.Contains(text, "Bestandsaufnahme, nicht geprüft. Keine Bauvorlage.") || !strings.Contains(text, "±") {
					t.Errorf("%s %s: no note on the sheet", name, s.Name)
				}
				low, high := s.Drawing.bounds()
				low, high = s.Origin.Add(1/s.Scale(), low), s.Origin.Add(1/s.Scale(), high)
				if low[0] < 20 || low[1] < 10 || high[0] > s.Width-10 || high[1] > s.Height-10 {
					t.Errorf("%s %s: drawing from %v to %v on %v x %v", name, s.Name, low, high, s.Width, s.Height)
				}
			}
		}
	}
}

func TestSameInputSameBytes(t *testing.T) {
	for _, format := range Formats() {
		var files [2]bytes.Buffer
		for i := range files {
			m := modelOf(t, load(t, "terraced-house"), "de", 0)
			s := sheets(t, m, Request{Types: []string{"plan"}, Scale: 50, Storey: "s-ground"})[0]
			if err := s.Write(&files[i], format); err != nil {
				t.Fatal(err)
			}
		}
		if files[0].Len() == 0 || !bytes.Equal(files[0].Bytes(), files[1].Bytes()) {
			t.Errorf("%s: %d and %d bytes differ", format, files[0].Len(), files[1].Len())
		}
	}
}

func TestDXFHasRealDimensions(t *testing.T) {
	var file bytes.Buffer
	if err := named(t, drawnOf(t, "detached-house", "plan", 50, "de"), "plan-ground").Write(&file, "dxf"); err != nil {
		t.Fatal(err)
	}
	// pairs of a code and a value
	rows := strings.Split(strings.ReplaceAll(file.String(), "\r\n", "\n"), "\n")
	lengths, inside := map[string]bool{}, false
	for i := 0; i+1 < len(rows); i += 2 {
		switch strings.TrimSpace(rows[i]) {
		case "0":
			inside = rows[i+1] == "DIMENSION"
		case "42":
			if value, err := strconv.ParseFloat(rows[i+1], 64); inside && err == nil {
				lengths[strconv.FormatFloat(plane.R1(value), 'f', -1, 64)] = true
			}
		}
	}
	for _, want := range []string{"10720", "6400", "3395", "205", "360"} {
		if !lengths[want] {
			t.Errorf("no dimension of %s mm in %v", want, lengths)
		}
	}
}

func TestRequestsThatCannotBeDrawn(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	for _, x := range []struct {
		request Request
		code    fault.Code
	}{
		{Request{Types: []string{"room"}, Room: "r-none"}, fault.Ref},
		{Request{Types: []string{"plan"}, Storey: "s-none"}, fault.Ref},
		{Request{Types: []string{"map"}}, fault.Usage},
	} {
		_, err := m.Count(x.request)
		if all := fault.All(err); err == nil || all[0].Code != x.code {
			t.Errorf("%+v: %v, want %s", x.request, err, x.code)
		}
	}
	for text, code := range map[string]fault.Code{
		`{"format": `: fault.Parse, `{"format": "something"}`: fault.Geometry,
		`{"format": "nosquare-geometry", "version": "1.0"}`: fault.Geometry,
	} {
		g, err := Parse([]byte(text))
		if err == nil {
			_, err = New(context.Background(), g, "en", 0)
		}
		if err == nil || fault.All(err)[0].Code != code {
			t.Errorf("%s: %v, want %s", text, err, code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := m.Draw(ctx, Request{Types: []string{"plan"}}, Meta{}, func(int, *Sheet) error { return nil })
	if err == nil {
		t.Error("goes on after the context has ended")
	}
}

func TestCastStairHasAStraightSoffit(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	// the lower front edges of the first flight climb 175 every 270 mm
	for i, x := range m.built()[0].Solids[2:6] {
		low, _ := heights(x)
		if want := 175 * float64(i+1); low != want {
			t.Errorf("step %d starts at %v, want %v", i+3, low, want)
		}
		var ends []float64
		for _, p := range x.Bottom {
			ends = append(ends, p[2]-(p[1]-6010)*175/270)
		}
		if slices.Max(ends)-slices.Min(ends) > 1 || math.Abs(ends[0]-175) > 1 {
			t.Errorf("step %d leaves the line of the soffit: %v", i+3, x.Bottom)
		}
	}
	if timber := modelOf(t, load(t, "terraced-house"), "en", 0); timber.built()[0] != timber.stairs[0] {
		t.Error("the timber stair was changed")
	}
}

func TestDashedLinesStopAtTexts(t *testing.T) {
	s := named(t, drawnOf(t, "terraced-house", "plan", 50, "de"), "plan-ground")
	beams := 0
	for _, x := range s.Drawing.Items {
		p, ok := x.(Path)
		if !ok || p.Style.Dash == "" || p.Closed {
			continue
		}
		beams++
		for _, y := range s.Drawing.Items {
			if w, ok := y.(Text); ok {
				if inside, _ := line(p.Points).Split([]area{{w.box(0)}}); len(inside) > 0 {
					t.Errorf("%s runs through %q", p.Style.Layer, w.Value)
				}
			}
		}
	}
	if beams == 0 {
		t.Error("no beams")
	}
}

func TestLineToADeviceOfAnotherDisciplineNamesIt(t *testing.T) {
	s := named(t, drawnOf(t, "detached-house", "systems", 50, "de"), "services-power-ground")
	missing(t, "end of circuit 3", textsOf(s.Drawing, "S-ELEC-CIRCUIT"), "3", "Wärmepumpe, Innengerät")
}

// One room with a missing diagonal is how every survey starts. No storey has an outline then, so there is no site plan,
// and the other drawings are made all the same.
func TestAllDrawingsOfARoomThatIsHalfMeasured(t *testing.T) {
	m := modelOf(t, load(t, "../geometry/testdata/room-without-diagonal"), "en", 0)
	var titles []string
	for _, s := range sheets(t, m, Request{Types: Types()}) {
		titles = append(titles, s.Name)
	}
	if want := []string{"plan-ground", "section-a", "section-b", "elevation-1", "elevation-2", "elevation-3", "elevation-4", "room-a"}; !slices.Equal(titles, want) {
		t.Errorf("drawings %q, want %q", titles, want)
	}
	if _, err := m.Count(Request{Types: []string{"site"}}); fault.CodeOf(err) != fault.Empty {
		t.Errorf("a site plan without an outline: %v", err)
	}
}

// The raw level is the top of what carries, also when that is made of beams and nobody knows how high they are.
func TestRawLevelOnBeams(t *testing.T) {
	size := func(v float64) geometry.Quantity { return geometry.Quantity{Value: &v, Determined: true} }
	s := &geometry.Storey{ID: "s", Elevation: size(3000)}
	floor := func(layers ...geometry.SurfaceLayer) *Model {
		r := &geometry.Room{ID: "r", Storey: "s", Floor: &geometry.Surface{Kind: "level", Layers: layers}}
		return &Model{rooms: []*geometry.Room{r}}
	}
	for name, beams := range map[string]geometry.SurfaceLayer{"known": {Function: "joists", State: "existing", Thickness: size(200)}, "unknown": {Function: "joists", State: "existing"}} {
		m := floor(geometry.SurfaceLayer{Function: "boards", State: "existing", Thickness: size(30)}, beams)
		if z, ok := m.rawLevel(s); !ok || z != 2970 {
			t.Errorf("%s: %g %v", name, z, ok)
		}
	}
}

// All corners have a place, but two parts of the storey are not tied to each other: the walls that join them are dashed.
func TestWallsBetweenPartsThatNothingTiesAreMarked(t *testing.T) {
	for _, tied := range []bool{false, true} {
		h := houses.TwoParts(t)
		if tied {
			h.Edit("observations/a.jsonl", `"sigma": 300`, `"sigma": 50`)
		}
		h.Edit("observations/a.jsonl", `"source": "assumption"`, `"source": "plan"`) // told values are dashed anyway
		_, r := h.Derive()
		m := modelOf(t, r.Geometry, "en", 0)
		for _, w := range m.walls {
			if m.stands(w) != tied {
				t.Errorf("tied %v: %s stands: %v", tied, w.ID, !tied)
			}
		}
	}
}
