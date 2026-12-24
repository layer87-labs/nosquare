package survey

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
)

func roomBy(t *testing.T, p *Pool, files map[string][]byte, args string) (Change, *Result, error) {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoom, Language: "en", By: "Ada", Time: "2026-12-24T03:00:00Z", Confirmed: true, Args: []byte(args)}})
	if err != nil {
		return Change{}, nil, err
	}
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil {
		t.Fatal(err)
	}
	return c, r, nil
}

func derived(t *testing.T, r *Result) *geometry.Geometry {
	t.Helper()
	var g geometry.Geometry
	if err := json.Unmarshal(r.Geometry, &g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// Three rooms side by side: the wall between two of them is one wall, however long either of them is, and everything
// else has an outer wall.
func TestRoomsByHand(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House", "storeys": 2}`)
	var last *Result
	for _, args := range []string{
		`{"storey":"s-ground","name":"Küche","width":4000,"depth":3000,"height":2500,"outer":300,
		  "openings":[{"wall":"c","kind":"window","width":1200,"height":1200,"sill":900},{"wall":"d","kind":"door","width":800,"height":2000,"along":100}]}`,
		`{"storey":"s-ground","name":"Flur","width":2000,"depth":5000,"height":2500,"outer":300,"beside":"r-kueche","wall":"2-3","between":120,
		  "openings":[{"wall":"c","kind":"door","width":1000,"height":2100}]}`,
		`{"storey":"s-ground","name":"Bad","width":2000,"depth":3000,"height":2500,"outer":300,"beside":"r-flur","wall":"1-2","between":120,
		  "cut":{"corner":"cd","width":500,"depth":600},"openings":[{"wall":"a","kind":"door","width":800,"height":2010},{"wall":"c","kind":"window","width":600,"height":600}]}`,
		`{"storey":"s-upper","name":"Bad","width":2000,"depth":3000,"height":2300,"outer":300,"beside":"r-kueche"}`,
	} {
		c, r, err := roomBy(t, p, files, args)
		if err != nil {
			t.Fatalf("%v: %s", err, args)
		}
		for _, f := range c.Findings.Opened {
			t.Errorf("%s: %s %s", c.Room.Name, f.ID, f.Message)
		}
		files, last = r.Files, r
		// also while the storey above has no room yet, and so no height
		if picture, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPictures}}); err != nil || !strings.Contains(string(picture.Document), "<path") {
			t.Fatalf("%s: no drawings: %v", c.Room.Name, err)
		}
	}
	if last.Summary.Undetermined != 0 {
		t.Errorf("%d points without a place", last.Summary.Undetermined)
	}
	g := derived(t, last)
	areas := map[string]float64{"r-kueche": 12, "r-flur": 10, "r-bad": 5.7, "r-bad-2": 6}
	for _, r := range g.Rooms {
		if !r.Determined || r.Area.Value == nil || math.Abs(*r.Area.Value-areas[r.ID]) > 0.01 || r.Provenance != "assumed" {
			t.Errorf("%s: %+v %s", r.ID, r.Area, r.Provenance)
		}
	}
	if len(g.Rooms) != 4 || g.Storeys[1].Elevation.Value == nil || *g.Storeys[1].Elevation.Value != 2800 {
		t.Errorf("%d rooms, %+v", len(g.Rooms), g.Storeys[1].Elevation)
	}
	between := 0
	for _, w := range g.Walls {
		want := 300.0
		if w.Faces[1].Room != nil {
			want, between = 120, between+1
		}
		if w.External != (want == 300) || math.Abs(w.Thickness.Mean-want) > 1 || len(w.Solids) == 0 {
			t.Errorf("%s: %+v", w.ID, w.Thickness)
		}
	}
	if between != 2 {
		t.Errorf("%d walls between rooms", between)
	}
	leads := map[string]string{"op-kueche-window": "r-kueche", "op-kueche-door": "r-kueche r-flur", "op-flur-door": "r-flur",
		"op-bad-door": "r-flur r-bad", "op-bad-window": "r-bad"}
	for _, o := range g.Openings {
		var rooms []string
		for _, r := range o.Rooms {
			if r != nil {
				rooms = append(rooms, *r)
			}
		}
		if strings.Join(rooms, " ") != leads[o.ID] || !o.Width.Determined {
			t.Errorf("%s leads to %v", o.ID, rooms)
		}
	}
}

// A room beside those of a measured house changes no position and no size of what was there.
func TestRoomBesideMeasuredRooms(t *testing.T) {
	p := pool(usual())
	files := example(t, "terraced-house")
	before, err := p.Derive(t.Context(), "ada", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	c, after, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Shed","width":2000,"depth":2500,"height":2300,"outer":240,"beside":"r-corridor","wall":"2-3","between":120,"shift":500}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range c.Findings.Opened {
		t.Errorf("%s %s", f.ID, f.Message)
	}
	old, now := derived(t, before), derived(t, after)
	areas := map[string]float64{}
	for _, r := range now.Rooms {
		areas[r.ID] = *r.Area.Value
	}
	for _, r := range old.Rooms {
		if areas[r.ID] != *r.Area.Value {
			t.Errorf("%s: %g is now %g m²", r.ID, *r.Area.Value, areas[r.ID])
		}
	}
	for _, w := range old.Walls {
		for _, x := range now.Walls {
			if x.ID == w.ID && math.Abs(x.Thickness.Mean-w.Thickness.Mean) > w.Thickness.Sigma && x.External {
				t.Errorf("%s: %g is now %g mm thick", w.ID, w.Thickness.Mean, x.Thickness.Mean)
			}
		}
	}
}

func TestRoomThatDoesNotFit(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	for _, c := range []struct{ args, want string }{
		{`"beside":"r-hall","wall":"2-3","between":120`, "would lie over Utility room"},
		{`"beside":"r-hall","wall":"1-2","between":120`, "in the corner of the new room"},
		{`"beside":"r-hall","wall":"1-9","between":120`, "choose the wall of Hall"},
		{`"beside":"r-nowhere","wall":"1-2","between":120`, "no such room"},
		{`"openings":[{"wall":"a","kind":"door","width":2500,"height":2000}]`, "does not fit into wall A"},
		{`"openings":[{"wall":"a","kind":"door","width":800,"height":2000},{"wall":"a","kind":"window","width":800,"height":1000}]`, "lie over each other in wall A"},
		{`"openings":[{"wall":"a","kind":"window","width":800,"height":2000,"sill":900}]`, "under the ceiling"},
		{`"cut":{"corner":"ab","width":1900,"depth":500}`, "smaller than the room"},
	} {
		_, _, err := roomBy(t, p, files, `{"storey":"s-ground","name":"New","width":2000,"depth":2500,"height":2300,"outer":300,`+c.args+`}`)
		if code := fault.CodeOf(err); code != fault.Usage && code != fault.Ref || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.args, err)
		}
	}
}

// A wall whose thickness was measured keeps it, whatever somebody types for the new room.
func TestRoomBehindAMeasuredWall(t *testing.T) {
	p := pool(usual())
	files := example(t, "terraced-house")
	storey := ""
	before, err := p.Derive(t.Context(), "ada", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	old := derived(t, before)
	for _, r := range old.Rooms {
		if r.ID == "r-bath" {
			storey = r.Storey
		}
	}
	_, after, err := roomBy(t, p, files, `{"storey":"`+storey+`","name":"New","width":1500,"depth":1500,"height":2300,"outer":240,"beside":"r-bath","wall":"1-2","between":150}`)
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]geometry.Point{}
	for _, x := range derived(t, after).Points {
		at[x.ID] = *x
	}
	for _, x := range old.Points {
		if y := at[x.ID]; x.X != nil && y.X != nil && math.Hypot(*x.X-*y.X, *x.Y-*y.Y) > 10 { // corners there are known to 55 mm
			t.Errorf("%s has moved by %.0f mm", x.ID, math.Hypot(*x.X-*y.X, *x.Y-*y.Y))
		}
	}
}

// A door that no longer fits into its wall shows only in the result.
func TestRoomNeverPushesADoorOutOfItsWall(t *testing.T) {
	_, _, err := roomBy(t, pool(usual()), example(t, "terraced-house"), `{"storey":"s-ground","name":"New","width":2000,"depth":1500,"height":2300,"outer":300,"beside":"r-kitchen","wall":"1-2","between":150}`)
	if fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "in the corner of the new room") {
		t.Errorf("%v", err)
	}
}

// People read why something was not stored in their language; programs get English.
func TestProblemInTheLanguageOfThePerson(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House"}`)
	for via, want := range map[string]string{"browser": "gib dem Raum einen Namen", "ai": "give the room a name"} {
		_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoom, Language: "de", Via: via, Args: []byte(`{"storey":"s-ground"}`)}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", via, err)
		}
	}
}
