package check

import (
	"cmp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// boards gives hints about what is recorded of the distribution boards. They are about the record, and none of them
// says that an installation is in order or safe.
func (c *checker) boards() {
	for _, f := range c.b.Found {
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
	protected := map[string]bool{}
	for _, board := range c.b.Boards {
		for i, d := range board.Devices {
			name := cmp.Or(d.Label, strings.TrimPrefix(d.ID, "dev-"))
			if d.Slot+d.Width-1 > float64(board.Modules) || d.Row > board.Rows {
				c.add(newFinding("device_outside_row", []string{d.ID}, name))
			}
			for _, other := range board.Devices[i+1:] {
				if other.Row == d.Row && other.Slot < d.Slot+d.Width && d.Slot < other.Slot+other.Width {
					c.add(newFinding("devices_overlap", []string{d.ID, other.ID}, name, cmp.Or(other.Label, strings.TrimPrefix(other.ID, "dev-"))))
				}
			}
			breaker := d.Kind == "breaker" || d.Kind == "rcbo"
			if breaker && d.Text == "" && len(d.Circuits) == 0 && len(d.Channels) == 0 && !c.feeds(d.ID) {
				c.add(newFinding("breaker_without_circuit", []string{d.ID}, name))
			}
			if !breaker {
				continue
			}
			behindResidual, x, on := false, d, board
			for n := 0; x != nil && n <= building.MaxFeeders; n++ {
				behindResidual = behindResidual || x.Kind == "rcd" || x.Kind == "rcbo"
				x, on = c.b.Feeder(x, on)
			}
			for _, id := range d.Circuits {
				protected[id] = true
				s := c.b.System(id)
				if s == nil {
					continue
				}
				sockets := slices.ContainsFunc(s.Nodes, func(n *building.Node) bool { return n.Type == "elec:socket" && n.State != building.Removed })
				if sockets && !behindResidual {
					c.add(newFinding("socket_circuit_without_rcd", []string{d.ID, id}, name))
				}
				// a consumer on three phases behind a single pole
				if len(d.Phases) == 1 && slices.ContainsFunc(s.Nodes, func(n *building.Node) bool { return n.Props["elec.three_phase"] == true }) {
					c.add(newFinding("three_phase_on_one", []string{d.ID, id}, name))
				}
			}
		}
	}
	for _, s := range c.b.Systems {
		if s.Type == "elec:circuit" && !protected[s.ID] {
			c.add(newFinding("circuit_without_breaker", []string{s.ID}))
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
