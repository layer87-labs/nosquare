package survey

import (
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/plot"
)

// ToolSlopeDay tells what was measured on the day on which a surface or steps were built.
const ToolSlopeDay = "slope_day"

// SlopeDay asks for it; the answer is plot.DayValues.
type SlopeDay struct {
	Area string `json:"area"`
	Day  string `json:"day"`
}

func (j *job) slopeDay(now *state) (*Result, error) {
	var a SlopeDay
	if err := j.Input.Tool.arguments(&a); err != nil {
		return nil, err
	}
	values := &plot.DayValues{Rows: []plot.DayValue{}}
	if e := now.b.Element(a.Area); e != nil && now.b.Outside(e.ID) && len(a.Day) == len("2006-01-02") {
		change, err := plot.Begin(now.b, now.result.Geometry, furniture.Origin{Date: j.Input.Tool.day()})
		if err != nil {
			return nil, err
		}
		values = change.DayValues(a.Area, a.Day)
	}
	return answeredWith(values, visibleJSON)
}

// newGround refuses a day since when a surface or steps are there that was written past the page for the ground, when
// something was measured there on it: nobody was asked whether that was before or after the work.
func (j *job) newGround(now, after *state) error {
	if after.b.Plot == nil || j.Input.Tool.Name == ToolSlopeForm {
		return nil
	}
	since := func(b *building.Building, id string) string {
		e := b.Element(id)
		if e == nil {
			return ""
		}
		if e.Grade != nil && e.Grade.Since != "" {
			return e.Grade.Since
		}
		day, _ := e.Props[geometry.StepsSince].(string)
		return day
	}
	for _, e := range after.b.Plot.Elements {
		if day := since(after.b, e.ID); day != "" && day != since(now.b, e.ID) {
			if err := plot.CheckSince(after.b, after.result.Geometry, e.ID, day, j.Input.Tool.day()); err != nil {
				return err
			}
		}
	}
	return nil
}
