package planning_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
)

const kitchen = "op-kitchen-south"

func withShutters(t *testing.T) map[string][]byte {
	t.Helper()
	files := house(t)
	delete(files, "model/elements/solar.yaml") // nothing planned yet
	files["observations/shutters.jsonl"] = []byte(`{"id": "o-shutter-1", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter", "value": "roller", "source": "statement"}
{"id": "o-shutter-2", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter_drive", "value": "belt", "source": "statement"}
{"id": "o-shutter-3", "kind": "property", "target": "op-kitchen-east", "param": "core.shutter", "value": "roller", "source": "statement"}
`)
	return files
}

func TestMakeAShutterElectric(t *testing.T) {
	t.Parallel()
	files := withShutters(t)
	line := planning.Line{Type: "elec:cable", Name: "Shutter", From: planning.End{Node: "n-board"},
		To: planning.End{Type: geometry.ShutterMotorType, Place: planning.Place{Opening: kitchen}}}
	planned, done := apply(t, files, planning.Request{Line: &line})
	b, r := derive(t, planned)
	_, end := ends(t, planned, done.Created[0])
	var motor *geometry.Node
	for _, s := range r.Geometry.Systems {
		for _, n := range s.Nodes {
			if n.ID == end {
				motor = n
			}
		}
	}
	// the window reaches from x 7780 to 9540 and from 1100 to 2250 above the floor; the wall inside is at y 360
	if motor == nil || motor.Room != "r-kitchen" || motor.Props[geometry.ShutterMotorOf] != kitchen || motor.Position[0] != 8660 || motor.Position[1] != 360 || motor.Position[2] != 2250 {
		t.Fatalf("%+v", motor)
	}
	plan := planning.List(b, r.Geometry, "de")
	if len(plan.Lines) != 1 || !slices.ContainsFunc(plan.Material, func(s planning.Sum) bool { return s.What == "Rollladenmotor" && s.Quantity == 1 }) || !strings.Contains(plan.Note, "Fachkraft") || len(plan.Devices) != 1 || plan.Devices[0].Where != "Küche, Nr. 15 auf dem Messblatt, Platz angenommen" || !plan.Devices[0].Assumed {
		t.Errorf("%+v", plan)
	}
	if s := geometry.Shutters(b)[kitchen]; s.Drive != "belt" {
		t.Errorf("a plan does not change what is there: %+v", s)
	}
	findings, err := check.Run(t.Context(), b, r, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if slices.Contains(f.Objects, end) {
			t.Errorf("%+v", f)
		}
	}

	request := planning.Request{Built: []string{done.Created[0]}}
	built, _ := apply(t, planned, request)
	b, _ = derive(t, built)
	if s := geometry.Shutters(b)[kitchen]; s.Drive != "motor" || b.Node(end).State == building.Planned {
		t.Errorf("%+v", s)
	}
	again, _ := apply(t, planned, request)
	for name := range built {
		if !bytes.Equal(built[name], again[name]) {
			t.Errorf("%s differs the second time", name)
		}
	}
}

func TestAMotorNeedsAShutterAtAWindow(t *testing.T) {
	t.Parallel()
	files := withShutters(t)
	at := func(kind string, place planning.Place) planning.Request {
		return planning.Request{Device: &planning.Device{Type: kind, Place: place}}
	}
	motor := func(opening string) planning.Request {
		return at(geometry.ShutterMotorType, planning.Place{Opening: opening})
	}
	b, _ := derive(t, files)
	for name, r := range map[string]planning.Request{
		"no shutter there":      motor("op-study-north"),
		"no such window":        motor("op-nowhere"),
		"no window at all":      at(geometry.ShutterMotorType, wall(b, "r-kitchen", 500, 300)),
		"something else at one": at("elec:socket", planning.Place{Opening: kitchen}),
	} {
		if err := refused(t, files, r); err == nil {
			t.Error(name)
		}
	}
	once, _ := apply(t, files, motor(kitchen))
	if err := refused(t, once, motor(kitchen)); !strings.Contains(err.Error(), "already") {
		t.Error(err)
	}
	if _, done := apply(t, once, motor("op-kitchen-east")); len(done.Created) != 1 {
		t.Error("the other window can have one too")
	}

	// nobody knows how high the window reaches: then the height has to be said
	unknown := withShutters(t)
	var kept []string
	for _, row := range strings.SplitAfter(string(unknown["observations/plan.jsonl"]), "\n") {
		if !strings.Contains(row, `"target": "op-kitchen-south", "param": "height"`) {
			kept = append(kept, row)
		}
	}
	unknown["observations/plan.jsonl"] = []byte(strings.Join(kept, ""))
	_, r := derive(t, unknown)
	i := slices.IndexFunc(r.Geometry.Openings, func(o *geometry.Opening) bool { return o.ID == kitchen })
	if o := r.Geometry.Openings[i]; o.Height.Value != nil && o.Determined {
		t.Fatalf("the height of the window is still known: %+v", o.Height)
	}
	if err := refused(t, unknown, motor(kitchen)); !strings.Contains(err.Error(), "height above the floor") {
		t.Error(err)
	}
	given := motor(kitchen)
	given.Device.Height = ptr(2300)
	planned, done := apply(t, unknown, given)
	_, r = derive(t, planned)
	placed := false
	for _, s := range r.Geometry.Systems {
		for _, n := range s.Nodes {
			placed = placed || n.ID == done.Created[0] && n.Position[2] == 2300
		}
	}
	if !placed {
		t.Error("the motor is not at the height that was given")
	}
}

func TestTheMotorIsOnTheSideOfTheDrive(t *testing.T) {
	// the kitchen lies north of its south window: looking out, the left hand points east
	for side, x := range map[string]float64{"left": 9540, "right": 7780} {
		files := withShutters(t)
		files["observations/side.jsonl"] = []byte(`{"id": "o-side-1", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter_side", "value": "` + side + `", "source": "statement"}` + "\n")
		planned, done := apply(t, files, planning.Request{Device: &planning.Device{Type: geometry.ShutterMotorType, Place: planning.Place{Opening: kitchen}}})
		_, r := derive(t, planned)
		for _, s := range r.Geometry.Systems {
			for _, n := range s.Nodes {
				if n.ID == done.Created[0] && (n.Position[0] != x || n.Position[1] != 360) {
					t.Errorf("%s: %v", side, n.Position)
				}
			}
		}
	}
}

// Threat: somebody buys as much cable as the straight line is long.
func TestAWayNobodyHasDrawnIsNoLengthOfCable(t *testing.T) {
	t.Parallel()
	files := withShutters(t)
	b, _ := derive(t, files)
	drawn := planning.Line{Type: "elec:cable", From: planning.End{Node: "n-board"}, To: planning.End{Type: "elec:socket", Place: wall(b, "r-kitchen", 500, 300)}}
	files, _ = apply(t, files, planning.Request{Line: &drawn})
	open := planning.Line{Type: "elec:cable", From: planning.End{Node: "n-board"}, To: planning.End{Type: geometry.ShutterMotorType, Place: planning.Place{Opening: kitchen}}}
	files, done := apply(t, files, planning.Request{Line: &open})
	b, r := derive(t, files)
	plan := planning.List(b, r.Geometry, "en")
	const note = "straight line only, way not drawn yet"
	cables := map[string]float64{}
	for _, s := range plan.Material {
		if s.Unit == "m" {
			cables[s.What] = s.Quantity
		}
	}
	metres := map[bool]float64{}
	for _, l := range plan.Lines {
		if metres[l.Straight] = l.Metres; l.Straight != (l.ID == done.Created[0]) || l.Straight != (l.Remark == note) {
			t.Errorf("%+v", l)
		}
	}
	if len(cables) != 2 || cables["Cable"] != metres[false] || cables["Cable, "+note] != metres[true] || metres[true] == 0 {
		t.Errorf("%v, lines %v", cables, metres)
	}

	// a new name says nothing about the way, a point on it does
	from, to := ends(t, files, done.Created[0])
	again := planning.Line{ID: done.Created[0], Type: "elec:cable", Name: "Shutter", From: planning.End{Node: from}, To: planning.End{Node: to}}
	for _, via := range [][]planning.Place{nil, {wall(b, "r-kitchen", 500, 2300)}} {
		again.Via = via
		files, _ = apply(t, files, planning.Request{Line: &again})
		b, r = derive(t, files)
		for _, l := range planning.List(b, r.Geometry, "en").Lines {
			if l.ID == done.Created[0] && l.Straight != (len(via) == 0) {
				t.Errorf("%d points: %+v", len(via), l)
			}
		}
	}
}

// The material list repeats what somebody entered about a motor and its cable, and says nothing where nobody did.
func TestTheMaterialSaysWhatIsKnownOfAMotor(t *testing.T) {
	files := withShutters(t)
	for _, window := range []string{kitchen, "op-kitchen-east"} {
		line := planning.Line{Type: "elec:cable", From: planning.End{Node: "n-board"}, To: planning.End{Type: geometry.ShutterMotorType, Place: planning.Place{Opening: window}}}
		files, _ = apply(t, files, planning.Request{Line: &line})
	}
	files["observations/motor.jsonl"] = []byte(`{"id": "o-motor-1", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter_motor", "value": "10 Nm, 140 W", "source": "statement"}
{"id": "o-motor-2", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter_cable", "value": "4 x 1.5", "source": "statement"}
{"id": "o-motor-3", "kind": "property", "target": "op-kitchen-south", "param": "core.shutter_motor_from", "value": "label", "source": "statement"}
{"id": "o-motor-4", "kind": "property", "target": "op-kitchen-east", "param": "core.shutter_motor", "value": "\u200b", "source": "statement"}
{"id": "o-motor-5", "kind": "property", "target": "op-kitchen-east", "param": "core.shutter_motor_from", "value": "label", "source": "statement"}
`)
	b, r := derive(t, files)
	plan := planning.List(b, r.Geometry, "de")
	for _, l := range plan.Lines { // whoever changes a line gives its size as a number, so no text may stand there
		if l.Size != "" {
			t.Errorf("the size of %s is %q", l.ID, l.Size)
		}
	}
	var got []string
	for _, s := range plan.Material {
		got = append(got, s.What)
	}
	const way = ", nur gerade Linie, Weg noch nicht gezeichnet"
	want := []string{"Leitung 4 x 1.5 (Typenschild oder Aufdruck)" + way, "Leitung" + way, "Rollladenmotor", "Rollladenmotor 10 Nm, 140 W (Typenschild oder Aufdruck)"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
