package check_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// Hints about the record of the boxes, each provoked by one change to the invented box of the example.
func TestBoardHints(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(b *building.Building)
		want   []string // rule and the objects, without the found lines of the example
	}{
		{"as it is", func(*building.Building) {}, nil},
		{"two devices at one place", func(b *building.Building) {
			f2, _ := b.Device("dev-f2")
			f3, _ := b.Device("dev-f3")
			f3.Slot = f2.Slot
		}, []string{"devices_overlap dev-f2 dev-f3"}},
		{"a row too short", func(b *building.Building) {
			f2, _ := b.Device("dev-f2")
			f2.Slot = 40
		}, []string{"device_outside_row dev-f2"}},
		{"no circuit on a breaker", func(b *building.Building) {
			f2, _ := b.Device("dev-f2")
			f2.Circuits, f2.Text = nil, ""
		}, []string{"breaker_without_circuit dev-f2", "circuit_without_breaker sys-circuit-kitchen"}},
		{"no residual current device", func(b *building.Building) {
			f2, _ := b.Device("dev-f2")
			f2.FedBy = ""
		}, []string{"socket_circuit_without_rcd dev-f2 sys-circuit-kitchen"}},
		{"three phases behind one pole", func(b *building.Building) {
			b.Node("n-so-kitchen-1").Props = map[string]any{"elec.three_phase": true}
		}, []string{"three_phase_on_one dev-f2 sys-circuit-kitchen"}},
		{"circuit at the output of an actuator", func(b *building.Building) {
			f2, _ := b.Device("dev-f2")
			a1, _ := b.Device("dev-a1")
			a1.Channels[0].Circuits = f2.Circuits
			f2.Circuits, f2.Text = nil, "Spare"
		}, nil},
		{"a found place beside its wall", func(b *building.Building) {
			far := 12000.0
			b.Found[0].Spots[0].Along = &far
		}, []string{"found_spot_off_wall found-1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, r := houses.Fresh(t, houses.Example(t, "detached-house"))
			c.change(b)
			findings, err := check.Run(context.Background(), b, r, r.Geometry.InputHash)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range findings {
				if f.Rule != "found_open_end" {
					got = append(got, f.Rule+" "+strings.Join(f.Objects, " "))
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
