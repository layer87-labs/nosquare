package survey

// The one place that reads the derived geometry.

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/solve"
)

func number(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func measuredSize(q geometry.Quantity) (float64, bool) {
	if q.Value == nil || !q.Determined || q.Provenance == "assumed" {
		return 0, false
	}
	return *q.Value, true
}

// FactsFrom takes from a derived geometry what the sheet needs.
func FactsFrom(b *building.Building, result *geometry.Result) Facts {
	g := result.Geometry
	f := Facts{
		Points: map[string]PointFact{}, Floorless: map[string]bool{}, Surveyed: map[string]bool{},
		HasHeight: map[string]bool{}, Thickness: map[string]float64{}, OpeningHeight: map[string]float64{},
		Sill: map[string]float64{}, StoreyHeight: map[string]float64{}, Openings: map[string]Quad{},
		Rooms: map[string]Grade{}, Storeys: map[string]Grade{},
	}
	for _, p := range g.Points {
		f.Points[p.ID] = PointFact{X: p.X, Y: p.Y, SigmaXY: number(p.SigmaXY), Determined: p.Determined,
			ZFloor: p.ZFloor, ZCeiling: p.ZCeiling}
	}
	for _, r := range g.Rooms {
		f.Floorless[r.ID] = r.Floor != nil && r.Floor.Kind == "none"
		f.Surveyed[r.ID] = r.Provenance == "survey"
		f.HasHeight[r.ID] = r.ClearHeight.Determined
	}
	for _, w := range g.Walls {
		f.Walls = append(f.Walls, WallShape{Storey: w.Storey, Rings: w.Footprint})
		if w.Thickness.Provenance != "assumed" {
			f.Thickness[w.ID] = w.Thickness.Mean
		}
	}
	for _, o := range g.Openings {
		if v, ok := measuredSize(o.Height); ok {
			f.OpeningHeight[o.ID] = v
		}
		if v, ok := measuredSize(o.SillHeight); ok {
			f.Sill[o.ID] = v
		}
		in, out := o.QuadInside, o.QuadOutside
		f.Openings[o.ID] = Quad{onPlan(in[0]), onPlan(in[1]), onPlan(out[1]), onPlan(out[0])}
	}
	for _, s := range g.Storeys {
		if s.Height != nil && s.Height.Value != nil && s.Height.Determined {
			f.StoreyHeight[s.ID] = *s.Height.Value
		}
	}
	for _, c := range result.Report.Conflicts {
		for i, x := range c.ToRepeat() {
			s := Suspect{ID: x.ID, Certain: c.Strength == "contradiction", Group: len(c.Suspects), First: i == 0, Likely: c.Likely}
			if slices.Contains(c.RepeatParts, x.ID) {
				s.Wall, s.WallParts = c.RepeatWall, len(c.RepeatParts)
			} else {
				s.AfterWall = len(c.RepeatParts) > 0
			}
			if i == 0 && (c.Likely || len(c.Suspects) == 1) { // a guess about every one of them would only confuse
				s.Point = x.Slip == solve.Point
				if x.WouldFit != nil {
					s.WouldFit = *x.WouldFit
				}
			}
			f.Suspects = append(f.Suspects, s)
		}
	}
	quality := result.Report.Quality
	f.Quality = quality.Rooms
	for _, s := range b.Storeys {
		all := true
		for _, r := range s.Rooms {
			f.Rooms[r.ID] = grade(f.Surveyed[r.ID], quality.Rooms[r.ID])
			all = all && f.Surveyed[r.ID]
		}
		if len(s.Rooms) > 0 {
			f.Storeys[s.ID] = grade(all, quality.Storeys[s.ID])
		}
	}
	return f
}

// grade is the solver's rating, except that a shape which only comes from a plan has not been checked by anybody.
func grade(surveyed bool, g geometry.Grade) Grade {
	if !surveyed || g.Grade == "" {
		return Sketch
	}
	return Grade(g.Grade)
}

func onPlan(p geometry.Point3) plane.P2 { return plane.P2{p[0], p[1]} }
