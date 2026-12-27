package survey

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func ground(t *testing.T, p *Pool, files map[string][]byte, tool, args string) (a DigAnswer) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: tool, Language: "en", Args: []byte(args)})
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if r.Files != nil {
		t.Error("a question changes the building")
	}
	return a
}

func TestWhatLiesHere(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	a := ground(t, p, files, ToolGround, `{}`)
	if a.Here != nil || !a.Site || len(a.Points) < 10 || !a.Points[0].Corner {
		t.Fatalf("%+v", a)
	}
	// at a joint of the rain water pipe
	known := ground(t, p, files, ToolDig, `{"point":"D1"}`).Here
	if known == nil || len(known.Found) == 0 || !strings.Contains(known.Notice, "not proof that the ground is free") {
		t.Fatalf("%+v", known)
	}
	for _, f := range known.Found {
		if f.Name == "" || strings.HasPrefix(f.Name, "g-") || f.KindName == "" || f.Measured && f.Depth == nil {
			t.Errorf("%+v", f)
		}
	}
	near := ""
	for _, x := range a.Points {
		if x.Label == "D1" {
			near = x.ID
		}
	}
	// the same place by tape from three corners
	var corners []DigPoint
	for _, x := range a.Points {
		if x.Corner {
			corners = append(corners, x)
		}
	}
	position := map[string][2]float64{}
	for _, x := range corners {
		at := ground(t, p, files, ToolDig, `{"point":"`+x.ID+`"}`).Here.At
		position[x.ID] = [2]float64{at[0], at[1]}
	}
	var from []DigFrom
	for _, x := range corners[:3] {
		q := position[x.ID]
		from = append(from, DigFrom{Point: x.Label, Distance: math.Round(math.Hypot(known.At[0]-q[0], known.At[1]-q[1]))})
	}
	args, _ := json.Marshal(DigArgs{From: from})
	measured := ground(t, p, files, ToolDig, string(args)).Here
	if d := math.Hypot(measured.At[0]-known.At[0], measured.At[1]-known.At[1]); d > 5 || !measured.Certain || len(measured.Found) != len(known.Found) {
		t.Errorf("%.0f mm off, %+v", d, measured)
	}
	// two distances fit two places
	args, _ = json.Marshal(DigArgs{From: from[:2]})
	if two := ground(t, p, files, ToolDig, string(args)); two.Here.Certain {
		t.Error("two distances are enough")
	}
	for args, code := range map[string]fault.Code{
		`{}`: fault.Usage, `{"from":[{"point":"A","distance_mm":4000}]}`: fault.Usage, `{"point":"Q9"}`: fault.Ref,
		`{"point":"D1","from":[{"point":"A","distance_mm":4000}]}`:                  fault.Usage,
		`{"point":"D1","within_mm":-1}`:                                             fault.Usage,
		`{"from":[{"point":"A","distance_mm":4000},{"point":"B","distance_mm":0}]}`: fault.Usage,
	} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolDig, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	// a cable somebody saw at the cistern, asked about from a point a few metres on
	files["model/found.yaml"] = []byte("found:\n  - {id: found-1, kind: cable, live: unknown, spots: [{point: " + near + "}]}\n")
	passing := false
	for _, x := range a.Points {
		here := ground(t, p, files, ToolDig, `{"point":"`+x.ID+`","within_mm":100}`).Here
		for _, f := range here.Passing {
			passing = passing || f.ID == "found-1" && f.Name == "found line 1 (cable)" && f.Distance > 100 && f.Distance <= 10_000
		}
		if len(here.Passing)+len(here.Found) == 0 && math.Hypot(here.At[0]-known.At[0], here.At[1]-known.At[1]) < 9000 {
			t.Errorf("%s: the line found nearby is not named", x.Label)
		}
	}
	if !passing {
		t.Error("nobody hears of a line that may pass here")
	}
	if none := ground(t, p, example(t, "terraced-house"), ToolGround, `{}`); none.Site {
		t.Error("a house without a plot has one")
	}
}

// A line whose way into the house nobody measured has no place. It is still called what the person calls it.
func TestLineWithoutAPlaceHasAName(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	change := edits(`{"op": "add", "kind": "system", "values": {"id": "sys-lamp", "type": "elec:circuit", "name": "Garden lamp"}},
		{"op": "add", "kind": "point", "in": "sys-lamp", "values": {"id": "p-lamp-wall", "kind": "route", "placement": {"host": {"room": "r-utility", "edge": ["p-utility-4", "p-utility-1"]}, "anchor": "p-utility-4"}}},
		{"op": "add", "kind": "node", "in": "sys-lamp", "values": {"id": "n-lamp", "type": "elec:light", "name": "Lamp at the pond", "ports": [{"id": "in", "role": "in"}], "placement": {"host": {"point": "p-gate-drive"}}}},
		{"op": "add", "kind": "segment", "in": "sys-lamp", "values": {"id": "g-lamp-1", "type": "elec:cable", "from": "n-board/out", "to": "n-lamp/in", "route": [{"via": "p-lamp-wall"}]}}`)
	change.Confirmed = true
	_, r := asked(t, p, files, change)
	here := ground(t, p, r.Files, ToolDig, `{"point":"D1"}`).Here
	if !slices.ContainsFunc(here.Unplaced, func(o Lost) bool {
		return o.Name == "Garden lamp → Lamp at the pond" && slices.Equal(o.Missing, []string{"p-lamp-wall (Utility room)"})
	}) {
		t.Errorf("%+v", here.Unplaced)
	}
}

// The point that needs one more distance is called as in the lists of the page.
func TestAPointWithoutAPlaceIsCalledAsInTheLists(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	change := edits(`{"op": "add", "kind": "point", "in": "plot", "values": {"id": "p-lamp", "kind": "site"}},
		{"op": "add", "kind": "system", "values": {"id": "sys-lamp", "type": "elec:circuit", "name": "Garden lamp"}},
		{"op": "add", "kind": "node", "in": "sys-lamp", "values": {"id": "n-lamp", "type": "elec:light", "name": "Lamp", "ports": [{"id": "in", "role": "in"}], "placement": {"host": {"point": "p-lamp"}}}},
		{"op": "add", "kind": "segment", "in": "sys-lamp", "values": {"id": "g-lamp-1", "type": "elec:cable", "from": "n-board/out", "to": "n-lamp/in", "route": [{"via": "p-gate-drive"}]}}`)
	change.Confirmed = true
	_, r := asked(t, p, files, change)
	here := ground(t, p, r.Files, ToolDig, `{"point":"D1"}`).Here
	if !slices.ContainsFunc(here.Unplaced, func(o Lost) bool { return slices.Contains(o.Missing, "lamp") }) {
		t.Errorf("%+v", here.Unplaced)
	}
}

// Threat: something with a link to another program can never be removed.
func TestRemovingTakesTheLinkAlong(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	change := edits(`{"op": "add", "kind": "element", "in": "plot", "values": {"id": "e-new", "type": "site:tree", "state": "planned", "at": "p-gate-drive"}}`)
	change.Confirmed = true
	_, r := asked(t, p, files, change)
	const links = "model/bindings/test.yaml"
	r.Files[links] = []byte("bindings:\n  - {target: \"e-new\", entity: \"sensor.tree\", role: \"state\"}\n")
	// Threat: built meanwhile, taken out and entered again in one call, it loses a link that is right.
	again := edits(`{"op": "remove", "kind": "element", "id": "e-new"}, {"op": "add", "kind": "element", "in": "plot", "values": {"id": "e-new", "type": "site:tree", "at": "p-gate-drive"}}`)
	again.Confirmed = true
	if _, kept := asked(t, p, r.Files, again); !strings.Contains(string(kept.Files[links]), "sensor.tree") {
		t.Error("the tree is there and its link is gone")
	}
	change = edits(`{"op": "remove", "kind": "element", "id": "e-new"}`)
	change.Confirmed = true
	if _, r = asked(t, p, r.Files, change); strings.Contains(string(r.Files[links]), "sensor.tree") {
		t.Error("the link is still there")
	}
}
