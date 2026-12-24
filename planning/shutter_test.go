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
	if len(plan.Lines) != 1 || !slices.ContainsFunc(plan.Material, func(s planning.Sum) bool { return s.What == "Rollladenmotor" && s.Quantity == 1 }) || !strings.Contains(plan.Note, "Fachkraft") || len(plan.Devices) != 1 || plan.Devices[0].Where != "Küche, Nr. 15 auf dem Messblatt" {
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
	b, _ = derive(t, unknown)
	if err := refused(t, unknown, motor(kitchen)); !strings.Contains(err.Error(), "height above the floor") {
		t.Error(err)
	}
	given := motor(kitchen)
	given.Device.Height = ptr(2300)
	apply(t, unknown, given)
}
