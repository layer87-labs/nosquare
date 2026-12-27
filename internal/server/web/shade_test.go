package web

import (
	"testing"

	"github.com/layer87-labs/nosquare/planning"
)

func TestALittleShadeIsNotNone(t *testing.T) {
	x := &solarField{}
	x.shade("en", planning.FieldSun{Lost: 0.002, Seasons: []planning.Daylight{{Hours: []planning.HourLost{{Hour: 8, Lost: 0.004}}}}})
	if x.Lost != "Taken together, shade takes less than 1 % of the direct sun of a year." || x.Hours[0].Lost[0] != "less than 1 %" {
		t.Errorf("%q, %q", x.Lost, x.Hours[0].Lost)
	}
}
