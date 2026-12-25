package plot_test

import (
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/plot"
)

func TestAPitchNeedsItsUnit(t *testing.T) {
	for text, want := range map[string]float64{"100 %": 45, "100%": 45, "45°": 45, "45 Grad": 45, "17,6 percent": 9.98, "20 degrees": 20} {
		if got, err := plot.ParsePitch(text); err != nil || math.Abs(got-want) > 0.01 {
			t.Errorf("%q: %v %v", text, got, err)
		}
	}
	for _, text := range []string{"", "35", "-5 %", "a°", "1:3"} {
		if got, err := plot.ParsePitch(text); err == nil {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// Threat: a computed height is stored as if it had been measured, or the bank goes the wrong way up.
func TestABankFromItsPitch(t *testing.T) {
	const half = 26.565 // degrees, 50 %
	mm := func(v float64) furniture.Measure { return furniture.Measure{Value: v} }
	for name, x := range map[string]struct {
		step       plot.Step
		away, down float64
	}{
		"down from the distance":            {plot.Step{Away: mm(4000)}, 4000, 2000},
		"away from the height":              {plot.Step{Down: [2]furniture.Measure{mm(1500)}}, 3000, 1500},
		"up from the distance":              {plot.Step{Up: true, Away: mm(4000)}, 4000, 2000},
		"up from the height, to the street": {plot.Step{Up: true, Left: true, Down: [2]furniture.Measure{mm(1500)}}, 3000, 1500},
	} {
		files := houses.Slope(t)
		var h *plot.Sloped
		id := ""
		g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
			x.step.Kind, x.step.From, x.step.To, x.step.Pitch, x.step.Told = "bank", "S1", "S2", half, "50 %"
			id, h, err = c.Bank(x.step)
			return err
		})
		if math.Abs(h.Away[0]-x.away) > 1 || math.Abs(h.Down[1]-x.down) > 1 || h.Sigma < 15 {
			t.Errorf("%s: %+v", name, h)
		}
		b, _ := files.Derive()
		found := false
		for _, k := range g.Site.Banks {
			if k.ID != id {
				continue
			}
			found = k.Height != nil && k.Height.Value != nil && math.Abs(*k.Height.Value-x.down) < 5
			if found = found && len(k.Top) == 2 && len(k.Foot) == 2; !found {
				t.Errorf("%s: %+v", name, k)
				continue
			}
			for i, edge := range [2][2]float64{{k.Top[0][0], k.Top[0][1]}, {k.Foot[0][0], k.Foot[0][1]}} {
				want := h.Edge[0]
				if (i == 1) != x.step.Up {
					want = h.Other[0]
				}
				if math.Hypot(edge[0]-want[0], edge[1]-want[1]) > 5 {
					t.Errorf("%s: edge %d lies at %v, shown was %v", name, i, edge, want)
				}
			}
		}
		if !found {
			t.Errorf("%s: no bank", name)
		}
		marked := 0
		for _, o := range b.Rows() {
			if strings.Contains(o.Note, "computed from a pitch of 50 % and") {
				marked++
				if o.Source != "assumption" || o.Sigma != h.Sigma || (o.Kind == "offset") != (h.Computed == "away") {
					t.Errorf("%s: %+v", name, o)
				}
			}
		}
		if marked != 2 {
			t.Errorf("%s: %d values are marked as computed", name, marked)
		}
	}
}

func TestABankBetweenPointsThatAreThere(t *testing.T) {
	files := houses.Slope(t)
	place := func(name string, along, value float64) func(*plot.Change) error {
		return func(c *plot.Change) error {
			id, _, err := c.Point(name, "", nil)
			if err == nil {
				c.Beside(id, "p-ground-x1", "p-ground-x2", &furniture.Measure{Value: along}, furniture.Measure{Value: value})
			}
			return err
		}
	}
	change(t, files, "2027-01-10", place("Z1", -1600, -9000))
	change(t, files, "2027-01-10", place("Z2", 9400, -11000))
	bank := plot.Step{Kind: "bank", From: "S1", To: "S2", Up: true, Pitch: 45, Other: []string{"Z2", "Z1"}} // the wrong way round
	var h *plot.Sloped
	change(t, files, "2027-01-11", func(c *plot.Change) (err error) { _, h, err = c.Bank(bank); return err })
	if math.Abs(h.Down[0]-2000) > 10 || math.Abs(h.Down[1]-4000) > 10 || h.Names != [2]string{"Z1", "Z2"} {
		t.Errorf("%+v", h)
	}
	b, r := files.Derive()
	refuse := func(want string, s plot.Step) {
		t.Helper()
		c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-12"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Bank(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
	refuse("has a height already", bank) // computed or measured: it is not replaced without a word
	bank.Other, bank.Away = nil, furniture.Measure{Value: 9000}
	bank.Down[0] = furniture.Measure{Value: 100}
	refuse("either the level distance or the height", bank)
	bank.Down[0] = furniture.Measure{}
	bank.Pitch = 85
	refuse("between 0.5° and 80°", bank)
	bank.Pitch, bank.Kind = 10, "wall"
	refuse("only a bank", bank)
	bank.Kind = "bank"
	for _, left := range []bool{false, true} {
		bank.Left = left
		c, _ := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-12"})
		if _, _, err := c.Bank(bank); left != (err == nil) || err != nil && !strings.Contains(err.Error(), "through the house") {
			t.Errorf("lower ground to the left %v: %v", left, err)
		}
	}
}
