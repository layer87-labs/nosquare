package houses

import (
	"slices"
	"testing"
)

// quiet is a test that may fail.
type quiet struct {
	testing.TB
	failed   bool
	cleanups []func()
}

func (q *quiet) Error(...any)     { q.failed = true }
func (q *quiet) Cleanup(f func()) { q.cleanups = append(q.cleanups, f) }

func (q *quiet) end() bool {
	for _, f := range q.cleanups {
		f()
	}
	return q.failed
}

func TestTheSameFilesAreDerivedOnce(t *testing.T) {
	h := Example(t, "detached-house")
	b, r := h.Derive()
	again, same := Example(t, "detached-house").Derive()
	if again.Storeys[0] != b.Storeys[0] || same.Geometry.Rooms[0] != r.Geometry.Rooms[0] {
		t.Error("the same files were derived twice")
	}
	again.Storeys, same.Geometry.Rooms, same.Report.Skipped = nil, nil, nil
	if b, r = h.Derive(); b.Storeys == nil || r.Geometry.Rooms == nil {
		t.Error("a field that one test has set is so for the next")
	}
	if own, other := Fresh(t, h); own.Storeys[0] == b.Storeys[0] || other.Geometry.Rooms[0] == r.Geometry.Rooms[0] {
		t.Error("Fresh gives what others have")
	}
	h.Edit("model/building.yaml", "building:", "building: ") // means the same, but these are other files
	if _, other := h.Derive(); other.Geometry.Rooms[0] == r.Geometry.Rooms[0] {
		t.Error("changed files give the old result")
	}
}

func TestWhoChangesASharedResultFails(t *testing.T) {
	h := Example(t, "terraced-house")
	b, r := h.Derive()
	room, wall, dig, floor := r.Geometry.Rooms[0], b.Storeys[0].Walls[0], b.Observations[0], b.Storeys[1]
	one := shared.last[0]
	for _, c := range []struct {
		what         string
		change, undo func()
	}{
		{"nothing", func() {}, func() {}},
		{"a room", func() { room.ID += "x" }, func() { room.ID = room.ID[:len(room.ID)-1] }},
		{"a wall, which JSON leaves out", func() { wall.ID += "x" }, func() { wall.ID = wall.ID[:len(wall.ID)-1] }},
		{"a measurement", func() { dig.Sigma++ }, func() { dig.Sigma-- }},
		{"the order", func() { slices.Reverse(b.Storeys) }, func() { slices.Reverse(b.Storeys) }},
		{"one more", func() { floor.Rooms = append(floor.Rooms, floor.Rooms[0]) }, func() { floor.Rooms = floor.Rooms[:len(floor.Rooms)-1] }},
	} {
		q := &quiet{TB: t}
		shared.last = []*derived{one}
		Derive(q, h)
		c.change()
		if failed := q.end(); failed != (c.what != "nothing") {
			t.Errorf("%s was changed, the test fails: %t", c.what, failed)
		}
		c.undo()
	}
	if again, _ := h.Derive(); again.Storeys[0] == b.Storeys[0] {
		t.Error("the next test gets what the one before has changed")
	}
}

func TestAChangeIsFoundWhenTheResultIsDropped(t *testing.T) {
	b, _ := Example(t, "detached-house").Derive()
	b.Observations[0].Sigma++
	q := &quiet{TB: t}
	h := Example(t, "terraced-house")
	for range kept {
		h.Add(Row{"kind": "note", "at": "p-parlour-1", "note": "seen"})
		Derive(q, h)
	}
	if !q.failed {
		t.Error("nobody hears that a result was changed that is gone")
	}
	if len(shared.last) != kept {
		t.Errorf("%d results are kept", len(shared.last))
	}
}
