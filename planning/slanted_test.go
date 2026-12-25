package planning_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// Threat: somebody drills into a line that is there, because it leads up at a slant to a storey whose height nobody knows
// and was compared with nothing.
func TestALineThereOnItsWayToAStoreyWithoutAHeightIsNamed(t *testing.T) {
	for _, c := range []struct {
		name, from string // the device on the lower floor
		files      map[string][]byte
		lost       []string // storeys whose height is taken out of the model afterwards
		want       []string
	}{
		{"all known", "n-so-kitchen-1", example(t, "terraced-house"), nil, nil},
		{"attic unknown", "n-so-kitchen-1", withoutAttic(t), nil, []string{"s-attic 200", "s-ground 2100", "s-upper 1000"}},
		{"attic unknown, from the upper floor", "n-so-upper-4", withoutAttic(t), nil, []string{"s-attic 200", "s-upper 1000"}},
		{"both unknown, from the upper floor", "n-so-upper-4", withoutHeights(t), nil, []string{"s-attic 200", "s-upper 1000"}},
		{"both unknown, from the ground floor", "n-so-kitchen-1", withoutHeights(t), nil, []string{"s-attic 200", "s-ground 2100", "s-upper 1000"}},
		{"one known between two unknown", "n-so-kitchen-1", example(t, "terraced-house"), []string{"s-ground", "s-attic"}, []string{"s-attic 200", "s-ground 2100", "s-upper 1000"}},
		{"one unknown between two known", "n-so-kitchen-1", withoutUpper(t), nil, []string{"s-upper 1000"}},
	} {
		up := planning.Line{Type: "elec:cable", From: planning.End{Node: c.from}, To: planning.End{Node: "n-so-attic-2"}}
		files, done := apply(t, c.files, planning.Request{Line: &up})
		there := done.Created[0]
		files, _ = apply(t, files, planning.Request{Built: done.Created})
		_, r := derive(t, files)
		var from, to geometry.Point3
		for _, s := range r.Geometry.Systems {
			for _, x := range s.Segments {
				if x.ID == there {
					from, to = x.Polyline[0], x.Polyline[len(x.Polyline)-1]
				}
			}
		}
		length, along := plane.Dist(from.Plan(), to.Plan()), plane.Unit(from.Plan(), to.Plan())
		if length < 3000 {
			t.Fatalf("%s: not at a slant: %v %v", c.name, from, to)
		}
		// short pipes across the way of that line as seen from above, and one of each beside it
		names := map[string]string{}
		for _, x := range []struct {
			storey string
			height float64
		}{{"s-ground", 300}, {"s-ground", 2100}, {"s-upper", 1000}, {"s-attic", 200}} {
			for _, beside := range []float64{0, 400} {
				at := func(side float64) planning.End {
					p := from.Plan().Add(length/2, along).Add(side+beside, plane.Left(along))
					return planning.End{Place: planning.Place{Storey: x.storey, X: ptr(p[0]), Y: ptr(p[1]), Height: ptr(x.height)}}
				}
				files, done = apply(t, files, planning.Request{Line: &planning.Line{Type: "plumb:pipe", From: at(-150), To: at(150)}})
				names[done.Created[0]] = fmt.Sprintf("%s %.0f", x.storey, x.height)
				if beside > 0 {
					names[done.Created[0]] += " beside"
				}
			}
		}
		b, r := derive(t, files)
		lose(r.Geometry, c.lost)
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range found {
			if f.Rule == "planned_may_meet" && f.Objects[1] == there && names[f.Objects[0]] != "" { // the example has planned pipes of its own
				got = append(got, names[f.Objects[0]])
			}
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// withoutHeights is the terraced house of which nobody has measured how high the two upper storeys lie.
func withoutHeights(t *testing.T) map[string][]byte {
	files := withoutAttic(t)
	for name, data := range files {
		if strings.HasPrefix(name, "observations/") {
			files[name] = bytes.Join(slices.DeleteFunc(bytes.SplitAfter(data, []byte("\n")), func(l []byte) bool { return bytes.Contains(l, []byte(`"to": "s-upper"`)) }), nil)
		}
	}
	return files
}

// withoutUpper is the terraced house whose attic was measured from the ground floor, and its upper floor not at all.
func withoutUpper(t *testing.T) map[string][]byte {
	files := withoutHeights(t)
	const survey = "observations/2026-01-10-a.jsonl"
	files[survey] = append(files[survey], []byte(`{"id": "o-2026-01-10-a-9001", "kind": "level_transfer", "from": "s-ground", "to": "s-attic", "value": 5297, "sigma": 5, "instrument": "laser", "source": "survey", "by": "surveyor"}`+"\n")...)
	return files
}

// lose takes the height of storeys out of a model: what is on them counts from their floor then.
func lose(g *geometry.Geometry, storeys []string) {
	for _, s := range g.Storeys {
		if !slices.Contains(storeys, s.ID) {
			continue
		}
		up := *s.Elevation.Value
		s.Elevation.Value = nil
		nodes := map[string]bool{}
		for _, system := range g.Systems {
			for _, n := range system.Nodes {
				if n.Storey == s.ID {
					nodes[n.ID] = true
					n.Position[2] -= up
				}
			}
		}
		points := map[string]bool{}
		for _, p := range g.Points {
			points[p.ID] = p.Storey != nil && *p.Storey == s.ID
		}
		for _, system := range g.Systems {
			for _, x := range system.Segments {
				for i := range x.Polyline {
					end := ""
					if i == 0 {
						end, _, _ = strings.Cut(x.From, "/")
					} else if i == len(x.Polyline)-1 {
						end, _, _ = strings.Cut(x.To, "/")
					}
					if nodes[end] || i < len(x.Points) && x.Points[i] != nil && points[*x.Points[i]] {
						x.Polyline[i][2] -= up
					}
				}
			}
		}
	}
}

// Threat: a line goes a little to the side on its way up, or past a storey without a height, and is looked at only where
// it ends.
func TestAWayPastAStoreyWithoutAHeightIsNamed(t *testing.T) {
	type way struct {
		aside float64 // how far it goes sideways
		to    string
	}
	const attic, upper, ground = "s-attic", "s-upper", "s-ground"
	for _, c := range []struct {
		name          string
		files         map[string][]byte
		up            way
		across        string // the storey of the pipe across its middle
		there, itself string // what is said when the way up is there and the pipe planned, and the other way round
	}{
		{"all known, straight up", example(t, "terraced-house"), way{0, attic}, upper, "planned_crosses_line", "planned_crosses_line"},
		{"all known, at a slant", example(t, "terraced-house"), way{450, attic}, upper, "", ""},
		{"straight up", withoutAttic(t), way{0, attic}, attic, "planned_crosses_line", "planned_crosses_line"},
		{"a little to the side", withoutAttic(t), way{450, attic}, attic, "planned_may_meet", "planned_may_meet"},
		{"a little to the side, below", withoutAttic(t), way{450, attic}, upper, "planned_may_meet", "planned_may_meet"},
		{"more to the side", withoutAttic(t), way{550, attic}, attic, "planned_may_meet", "planned_not_checked s-attic"},
		{"straight up past one, neither known", withoutHeights(t), way{0, attic}, upper, "planned_crosses_line", "planned_crosses_line"},
		{"to the side past one, neither known", withoutHeights(t), way{450, attic}, upper, "planned_may_meet", "planned_not_checked s-upper"},
		{"straight up between known ones", withoutUpper(t), way{0, attic}, upper, "planned_crosses_line", "planned_crosses_line"},
		{"to the side between known ones", withoutUpper(t), way{450, attic}, upper, "planned_may_meet", "planned_not_checked s-upper"},
		{"on a storey between known ones", withoutUpper(t), way{450, ground}, upper, "", ""},
	} {
		const x, y = 2300, 9300
		place := func(storey string, x, y, height float64) planning.End {
			return planning.End{Place: planning.Place{Storey: storey, X: ptr(x), Y: ptr(y), Height: ptr(height)}}
		}
		height := 1500.0
		if c.up.to == ground {
			height = 2300
		}
		over := map[string]float64{upper: 2450, attic: 200}[c.across]
		up := planning.Line{Type: "elec:cable", From: place(ground, x-c.up.aside/2, y, 700), To: place(c.up.to, x+c.up.aside/2, y, height)}
		pipe := planning.Line{Type: "plumb:pipe", From: place(c.across, x, y-150, over), To: place(c.across, x, y+150, over)}
		for i, lines := range [][2]planning.Line{{up, pipe}, {pipe, up}} { // the first is there, the second planned
			files, done := apply(t, c.files, planning.Request{Line: &lines[0]})
			there := done.Created[0]
			files, _ = apply(t, files, planning.Request{Built: done.Created})
			files, done = apply(t, files, planning.Request{Line: &lines[1]})
			b, r := derive(t, files)
			found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
			if err != nil {
				t.Fatal(err)
			}
			want, got := []string{c.there, c.itself}[i], []string{}
			for _, f := range found {
				if f.Objects[0] != done.Created[0] {
					continue
				}
				if f.Objects[1] == there {
					got = append(got, f.Rule)
				} else if f.Rule == "planned_not_checked" {
					got = append(got, f.Rule+" "+f.Objects[1])
				}
			}
			if want == "" && len(got) > 0 || want != "" && !slices.Contains(got, want) || len(got) > 2 {
				t.Errorf("%s, %d: %q, want %q", c.name, i, got, want)
			}
		}
	}
}

// Threat: somebody drills into the side of a duct, because the list knows only where its middle runs.
func TestTheSizeOfALineThatIsThereCounts(t *testing.T) {
	place := func(x, y, height float64) planning.End {
		return planning.End{Place: planning.Place{Storey: "s-ground", X: ptr(x), Y: ptr(y), Height: ptr(height)}}
	}
	for _, c := range []struct {
		size, beside float64
		want         string
	}{{400, 150, "planned_crosses_line"}, {400, 250, "planned_near_line"}, {400, 350, ""}, {0, 150, ""}} {
		duct := planning.Line{Type: "hvac:duct", From: place(1500, 9000, 1500), To: place(2500, 9000, 1500)}
		if c.size > 0 {
			duct.Size = ptr(c.size)
		}
		files, done := apply(t, example(t, "terraced-house"), planning.Request{Line: &duct})
		there := done.Created[0]
		files, _ = apply(t, files, planning.Request{Built: done.Created})
		files, done = apply(t, files, planning.Request{Line: &planning.Line{Type: "plumb:pipe", From: place(1500, 9000, 1500+c.beside), To: place(2500, 9000, 1500+c.beside)}})
		b, r := derive(t, files)
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range found {
			if f.Objects[0] == done.Created[0] && f.Objects[1] == there {
				got += f.Rule
			}
		}
		if got != c.want {
			t.Errorf("%.0f mm, %.0f mm beside its middle: %q, want %q", c.size, c.beside, got, c.want)
		}
	}
}

// Threat: somebody drills into a duct whose size was entered as a bare number or as a text, and nothing says that only
// its middle was looked at.
func TestASizeEnteredInAnotherWay(t *testing.T) {
	place := func(height float64) (from, to planning.End) {
		at := func(x float64) planning.End {
			return planning.End{Place: planning.Place{Storey: "s-ground", X: ptr(x), Y: ptr(9000), Height: ptr(height)}}
		}
		return at(1500), at(2500)
	}
	for size, want := range map[string]string{
		"[400]": "planned_crosses_line", "400": "planned_crosses_line", "[400, 300]": "planned_crosses_line", "null": "",
		`"400"`: "line_size_unreadable", "DN 400": "line_size_unreadable", "-400": "line_size_unreadable", "0": "line_size_unreadable", "[]": "line_size_unreadable",
		// what can be read of it counts, and check says that it is not all
		"[400, wide]": "line_size_unreadable planned_crosses_line", "[wide, 400]": "line_size_unreadable planned_crosses_line", "[400, 0]": "line_size_unreadable planned_crosses_line",
	} {
		from, to := place(1500)
		files, done := apply(t, example(t, "terraced-house"), planning.Request{Line: &planning.Line{Type: "hvac:duct", Size: ptr(400), From: from, To: to}})
		there := done.Created[0]
		files, _ = apply(t, files, planning.Request{Built: done.Created})
		changed := 0
		for name, data := range files {
			lines := strings.SplitAfter(string(data), "\n")
			if i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, there) }); i >= 0 && strings.HasPrefix(name, "model/systems/") {
				text := strings.Replace(string(data), "core.size: [400]", "core.size: "+size, 1)
				if text != string(data) || size == "[400]" {
					files[name] = []byte(text)
					changed++
				}
			}
		}
		if changed != 1 {
			t.Fatalf("%s: the size was not found", size)
		}
		from, to = place(1650)
		files, done = apply(t, files, planning.Request{Line: &planning.Line{Type: "plumb:pipe", From: from, To: to}})
		b, r := derive(t, files)
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		var rules []string
		for _, f := range found {
			if slices.Contains(f.Objects, there) && (f.Rule == "line_size_unreadable" || f.Objects[0] == done.Created[0]) {
				rules = append(rules, f.Rule)
			}
		}
		slices.Sort(rules)
		if got := strings.Join(rules, " "); got != want {
			t.Errorf("%s: %q, want %q", size, got, want)
		}
	}
}

// Threat: a line that goes up meets one near the floor below and one far up on the next storey, and both are shown at the
// first of them.
func TestALineThatGoesUpMeetsEachLineWhereItIs(t *testing.T) {
	end := func(storey string, x, height float64) planning.End {
		return planning.End{Place: planning.Place{Storey: storey, X: ptr(x), Y: ptr(9000), Height: ptr(height)}}
	}
	files := example(t, "terraced-house")
	var there []string
	for _, l := range []planning.Line{
		{Type: "plumb:pipe", From: end("s-ground", 1500, 200), To: end("s-ground", 2500, 200)},
		{Type: "plumb:pipe", From: end("s-upper", 1500, 2200), To: end("s-upper", 2500, 2200)},
	} {
		var done planning.Done
		files, done = apply(t, files, planning.Request{Line: &l})
		there = append(there, done.Created[0])
		files, _ = apply(t, files, planning.Request{Built: done.Created})
	}
	files, done := apply(t, files, planning.Request{Line: &planning.Line{Type: "elec:cable", From: end("s-ground", 2000, 100), To: end("s-upper", 2000, 2300)}})
	b, r := derive(t, files)
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	level := map[string]float64{}
	for _, s := range r.Geometry.Storeys {
		level[s.ID] = *s.Elevation.Value
	}
	got := map[string]string{}
	for _, f := range found {
		if f.Rule == "planned_crosses_line" && f.Objects[0] == done.Created[0] && f.Place != nil {
			got[f.Objects[1]] = fmt.Sprintf("%s %.0f %.0f %t", f.Place.Storey, f.Place.At[0], f.Place.At[2]-level[f.Place.Storey], f.Place.High)
		}
	}
	// the kitchen lies a step of 99 mm above the floor of its storey
	if got[there[0]] != "s-ground 2000 299 true" || got[there[1]] != "s-upper 2000 2200 true" {
		t.Errorf("%v", got)
	}
}
