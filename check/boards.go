package check

import (
	"cmp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// boards gives hints about what is recorded of the distribution boards. They are about the record, and none of them
// says that an installation is in order or safe.
func (c *checker) boards() {
	points := map[string]*geometry.Point{}
	for _, p := range c.g.Points {
		points[p.ID] = p
	}
	for _, f := range c.b.Found {
		c.spots(f, points)
		if f.OpenEnds() > 0 {
			kind := i18n.M("cable")
			switch f.Kind {
			case "pipe":
				kind = i18n.M("pipe")
			case "duct":
				kind = i18n.M("duct")
			}
			c.add(newFinding("found_open_end", []string{f.ID}, f.Number(), kind, f.OpenEnds()))
		}
	}
	if len(c.b.Boards) == 0 {
		return
	}
	protected, seen := map[string]bool{}, map[string]bool{}
	for _, box := range c.b.Boards {
		for i, d := range box.Devices {
			name := cmp.Or(d.Label, strings.TrimPrefix(d.ID, "dev-"))
			if d.Slot+d.Width-1 > float64(box.Modules) || d.Row > box.Rows {
				c.add(newFinding("device_outside_row", []string{d.ID}, name))
			}
			for _, other := range box.Devices[i+1:] {
				if other.Row == d.Row && other.Slot < d.Slot+d.Width && d.Slot < other.Slot+other.Width {
					c.add(newFinding("devices_overlap", []string{d.ID, other.ID}, name, cmp.Or(other.Label, strings.TrimPrefix(other.ID, "dev-"))))
				}
			}
			breaker := d.Kind == "breaker" || d.Kind == "rcbo"
			if breaker && d.Text == "" && len(d.Circuits) == 0 && len(d.Channels) == 0 && !c.feeds(d.ID) {
				c.add(newFinding("breaker_without_circuit", []string{d.ID}, name))
			}
			c.circuitsBehind(d, box, protected, seen)
		}
	}
	for _, s := range c.b.Systems {
		if s.Type == "elec:circuit" && !protected[s.ID] {
			c.add(newFinding("circuit_without_breaker", []string{s.ID}))
		}
	}
}

// circuitsBehind looks at the circuits a device lists, itself or through its channels: the breaker and the residual
// current device may be the device or lie in front of it.
func (c *checker) circuitsBehind(d *building.Device, board *building.Board, protected, seen map[string]bool) {
	circuits := d.AllCircuits()
	if len(circuits) == 0 {
		return
	}
	var breaker *building.Device
	residual, x, on := false, d, board
	for n := 0; x != nil && n <= building.MaxFeeders; n++ {
		if breaker == nil && (x.Kind == "breaker" || x.Kind == "rcbo") {
			breaker = x
		}
		residual = residual || x.Kind == "rcd" || x.Kind == "rcbo"
		x, on = c.b.Feeder(x, on)
	}
	if breaker == nil {
		return
	}
	name := cmp.Or(breaker.Label, strings.TrimPrefix(breaker.ID, "dev-"))
	add := func(rule string, circuit string) {
		if key := rule + " " + breaker.ID + " " + circuit; !seen[key] {
			seen[key] = true
			c.add(newFinding(rule, []string{breaker.ID, circuit}, name))
		}
	}
	for _, id := range circuits {
		protected[id] = true
		s := c.b.System(id)
		if s == nil {
			continue
		}
		reached := c.b.Reached(s)
		if !residual && slices.ContainsFunc(reached, func(n *building.Node) bool { return n.Type == "elec:socket" }) {
			add("socket_circuit_without_rcd", id)
		}
		// a consumer on three phases behind a single pole
		if len(breaker.Phases) == 1 && slices.ContainsFunc(reached, func(n *building.Node) bool { return n.Props["elec.three_phase"] == true }) {
			add("three_phase_on_one", id)
		}
	}
}

// spots gives hints about places of found lines that do not lie where they say, e.g. after a wall was measured again.
func (c *checker) spots(f *building.Found, points map[string]*geometry.Point) {
	for _, s := range f.Spots {
		room := c.b.Room(s.Room)
		if room == nil || len(s.Edge) != 2 {
			continue
		}
		to := s.Edge[0]
		if to == s.Anchor {
			to = s.Edge[1]
		}
		length, straight, known := building.Straight(room.Boundary, func(id string) (float64, float64, bool) {
			if p := points[id]; p != nil && p.X != nil && p.Y != nil {
				return *p.X, *p.Y, true
			}
			return 0, 0, false
		}, s.Anchor, to)
		if known && (!straight || s.Along != nil && !board.OnWall(length, *s.Along)) {
			c.add(newFinding("found_spot_off_wall", []string{f.ID}, f.Number()))
			return
		}
	}
}

// feeds says whether a device has other devices or a box behind it.
func (c *checker) feeds(id string) bool {
	for _, board := range c.b.Boards {
		if board.FedBy == id || slices.ContainsFunc(board.Devices, func(d *building.Device) bool { return d.FedBy == id }) {
			return true
		}
	}
	return false
}
