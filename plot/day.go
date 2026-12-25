package plot

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// When something was measured on the day on which the ground was changed. Before and after count only for the values
// somebody has seen: they are followed by a colon and their Mark.
const (
	BeforeWork = "before"
	AfterWork  = "after"
	BothTimes  = "both"
)

// DayValue is a height or depth that was measured on a day.
type DayValue struct {
	ID    string  `json:"id"`
	Place string  `json:"place"` // label of the point
	What  string  `json:"what"`  // height, depth or height_above_ground
	Value float64 `json:"value"` // mm; of a height how far the ground lies below the floor or the other point
	Time  string  `json:"time"`

	of string // what was measured: twice on one day means once before and once after the work, or a correction
}

// DayValues are the values measured on a day within an area.
type DayValues struct {
	Rows  []DayValue `json:"rows"`
	Mark  string     `json:"mark"`            // of exactly these values
	Twice string     `json:"twice,omitempty"` // label of a point at which the same was measured twice on this day
}

func (v *DayValues) places() string {
	var all []string
	for _, x := range v.Rows {
		if !slices.Contains(all, x.Place) {
			all = append(all, x.Place)
		}
	}
	return strings.Join(all, ", ")
}

// sinceWhen returns the day from which on measurements count from the new ground.
func (c *Change) sinceWhen(id, day, answer string) (string, error) {
	values := c.DayValues(id, day)
	if len(values.Rows) == 0 {
		return day, nil
	}
	when, mark, _ := strings.Cut(answer, ":")
	switch {
	case values.Twice != "" || when == BothTimes:
		return "", fault.New(fault.Usage, day, "on this day something was measured here before the work and something after it, or twice at one place (%s), and nobody can tell them apart later. Go back to the version before the later values. Say there that it is built, and that the rest was measured before the work. Then enter the later values again, with the day of today and not with the old one", values.places())
	case (when == BeforeWork || when == AfterWork) && mark == values.Mark:
		if when == AfterWork { // from this day on everything counts from the new ground
			return day, nil
		}
		next, _ := time.Parse(time.DateOnly, day) // what was measured on this day counts from the old one
		if day = next.AddDate(0, 0, 1).Format(time.DateOnly); day > c.origin.Date {
			return "", fault.New(fault.Usage, day, "something was measured here today, at %s, before the work. So the new ground counts from tomorrow on: say then that it is built, and measure the new ground after that", values.places())
		}
		return day, nil
	}
	list := fault.List{fault.New(fault.Usage, day, "something was measured here on this day. Was that before the work, after it, or both? Depths count from it. Answer with before:%s, after:%s or both, for exactly these values", values.Mark, values.Mark)}
	for _, x := range values.Rows {
		size := fmt.Sprintf("%.0f mm", x.Value)
		switch x.What {
		case "height":
			list = append(list, fault.New(fault.Usage, x.Place, "a height was measured: %s lower, %s", size, x.Time))
		case "depth":
			list = append(list, fault.New(fault.Usage, x.Place, "a depth was measured: %s, %s", size, x.Time))
		default:
			list = append(list, fault.New(fault.Usage, x.Place, "a height above the ground was measured: %s, %s", size, x.Time))
		}
	}
	return "", list
}

// DayValues finds what was measured on a day within an area: heights of the ground, depths, also of a line that only ends
// there, and how far something stands above the ground.
func (c *Change) DayValues(area, day string) *DayValues {
	found := &DayValues{Rows: []DayValue{}}
	if day == "" {
		return found
	}
	at := map[string]geometry.Point2{}
	for _, p := range c.g.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = geometry.Point2{*p.X, *p.Y}
		}
	}
	var ring plane.Ring
	for _, p := range c.b.Element(area).Outline {
		if q, ok := at[p]; ok {
			ring = append(ring, q)
		}
	}
	if len(ring) < 3 {
		return found
	}
	below := map[string]string{} // the point there that something lies or stands at
	for _, p := range c.g.Points {
		if q, ok := at[p.ID]; ok {
			if _, away := ring.Nearest(q); away < 10 || ring.Contains(q) {
				below[p.ID] = p.ID
			}
		}
	}
	for _, s := range c.b.Systems {
		for _, n := range s.Nodes {
			if n.Placement != nil && below[n.Placement.Host.Point] != "" {
				below[n.ID] = n.Placement.Host.Point
			}
		}
		for _, x := range s.Segments {
			for _, port := range []string{x.From, x.To} { // a line may begin or end there
				node, _, _ := strings.Cut(port, "/")
				if below[node] != "" {
					below[x.ID] = below[node]
				}
			}
			for _, v := range x.Route {
				if below[v.Via] != "" {
					below[x.ID] = v.Via
				}
			}
		}
	}
	for _, e := range c.b.Plot.Elements {
		for _, p := range e.Line {
			if below[p] != "" {
				below[e.ID] = p
			}
		}
	}
	valid := map[string]bool{}
	for _, o := range c.b.Rows() {
		valid[o.ID] = true
	}
	twice := map[string]string{} // what was measured, and where
	counted := map[string]bool{}
	for _, s := range c.b.Sessions { // also what was replaced since
		for _, o := range s.Rows {
			if !strings.HasPrefix(o.Time, day) {
				continue
			}
			x, ok := c.dayValue(o, below)
			if !ok {
				continue
			}
			if counted[x.of] {
				twice[x.of] = x.Place
			}
			counted[x.of] = true
			if valid[o.ID] {
				found.Rows = append(found.Rows, x)
			}
		}
	}
	if len(found.Rows) == 0 {
		return found
	}
	sum := sha256.New()
	for _, x := range found.Rows {
		if found.Twice == "" {
			found.Twice = twice[x.of]
		}
		fmt.Fprintf(sum, "%s|%s|%s|%v|%s\n", x.ID, x.of, x.Place, x.Value, x.Time)
	}
	found.Mark = hex.EncodeToString(sum.Sum(nil))[:8]
	return found
}

func (c *Change) dayValue(o *observation.Observation, below map[string]string) (DayValue, bool) {
	x := DayValue{ID: o.ID, Value: o.Value.Number(), Time: o.Time}
	switch {
	case o.Kind == observation.LevelTransfer:
		at := below[o.From]
		if x.What = "height"; at == "" {
			at, x.Value = below[o.To], -x.Value
		}
		if at == "" {
			return x, false
		}
		x.Place = c.Places.Label(at)
		ends := []string{o.From, o.To}
		slices.Sort(ends)
		x.of = "height|" + strings.Join(ends, "|")
	case o.Kind == observation.Dimension && (o.Param == "depth" || o.Param == "height_above_ground"):
		target := o.Target.ID
		if _, point, along := strings.Cut(target, "/"); along {
			target = point
		}
		if below[target] == "" {
			return x, false
		}
		x.Place, x.What, x.of = c.Places.Label(below[target]), o.Param, o.Param+"|"+o.Target.ID
	default:
		return x, false
	}
	return x, true
}
