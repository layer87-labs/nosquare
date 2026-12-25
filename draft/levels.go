package draft

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
)

const sameHeight = 1 // mm; a storey that is off by less has not moved

// standing is what the building says about its storeys without the file that is written again.
type standing struct {
	rows    []*observation.Observation
	heights map[string]float64 // of the storeys that have one, above the one from which heights count

	before map[string]float64 // the same with that file as it is, so what people see until now
	said   map[pair]bool      // the heights from storey to storey in that file
	drawn  map[string]bool    // and their storeys
	again  bool               // there is such a file
}

func (d *drafter) stand(ctx context.Context, path string) error {
	d.stands.said, d.stands.drawn = map[pair]bool{}, map[string]bool{}
	for _, s := range d.b.Sessions {
		if s.Path == path {
			d.stands.again = true
			for _, o := range s.Rows {
				if o.Kind == observation.LevelTransfer {
					d.stands.said[pair{o.From, o.To}] = true
					d.stands.drawn[o.From], d.stands.drawn[o.To] = true, true
				}
			}
			continue
		}
		for _, o := range s.Rows {
			if !d.b.Withdrawn(o) {
				d.stands.rows = append(d.stands.rows, o)
			}
		}
	}
	d.stands.rows = observation.Active(d.stands.rows)
	var err error
	if d.stands.heights, err = geometry.StoreyHeights(ctx, d.b, d.stands.rows); err != nil {
		return err
	}
	d.stands.before, err = geometry.StoreyHeights(ctx, d.b, d.b.Observations)
	return err
}

type pair struct{ from, to string }

func (d *drafter) sheetStorey(id string) *storey {
	if i := slices.IndexFunc(d.order, func(s *storey) bool { return "s-"+s.ID == id }); i >= 0 {
		return d.order[i]
	}
	return nil
}

// later tells whether another drawing was issued after this sheet.
func (d *drafter) later(o *observation.Observation) bool {
	this := &observation.Observation{Drawing: d.spec.Drawing.Number, Revision: d.spec.Drawing.Revision, Issued: d.spec.Drawing.Issued}
	return o.Drawing != "" && observation.Compete(this, o).Decided
}

// levels records how high the storeys of a sheet lie. A sheet with the storey from which heights count says it from one
// storey to the next. Any other sheet only gives a height to storeys that have none: it cannot tell what else hangs on
// the others.
func (d *drafter) levels() {
	var written []pair
	write := func(low, high *storey) {
		written = append(written, pair{"s-" + low.ID, "s-" + high.ID})
		d.value(says(low.Stated, "elevation") || says(high.Stated, "elevation"), "kind", "level_transfer", "from", "s-"+low.ID, "to", "s-"+high.ID,
			"value", high.Elevation-low.Elevation, "datum", d.heights())
	}
	datum := d.b.Info.Datum.Storey
	if d.whole = d.countsAsAWhole(); d.whole {
		for i := 1; i < len(d.order); i++ {
			write(d.order[i-1], d.order[i])
		}
	} else {
		for _, s := range d.order {
			low, high := &storey{ID: strings.TrimPrefix(datum, "s-"), Elevation: d.zero()}, s
			if high.Elevation < low.Elevation {
				low, high = high, low
			}
			_, known := d.stands.heights["s-"+s.ID]
			if known && !d.stands.said[pair{"s-" + low.ID, "s-" + high.ID}] || "s-"+s.ID == datum {
				continue
			}
			d.lone = append(d.lone, s)
			write(low, high)
		}
	}
	// What an earlier drawing says between two storeys of this sheet, it says as well: so the later one counts, and
	// not the mean of both. A sheet entered again only does so where it did before or has a new storey: else the same sheet
	// would move something.
	for _, o := range d.stands.rows {
		if o.Kind != observation.LevelTransfer || o.Drawing == "" || d.later(o) {
			continue
		}
		low, high, this := d.sheetStorey(o.From), d.sheetStorey(o.To), pair{o.From, o.To}
		if low == nil || high == nil || slices.Contains(written, this) {
			continue
		}
		if !d.whole && !(slices.Contains(d.lone, low) && slices.Contains(d.lone, high)) {
			continue
		}
		if !d.stands.said[this] && d.stands.drawn[o.From] && d.stands.drawn[o.To] {
			continue
		}
		write(low, high)
	}
	for _, s := range d.order {
		for _, p := range []struct {
			name  string
			value *float64
		}{{"floor_build_up", s.FloorBuildUp}, {"ceiling_build_up", s.CeilingBuildUp}, {"slab_thickness", s.SlabThickness}} {
			if p.name == "floor_build_up" && d.bare && d.changesBuildUp(s) {
				d.remark("the floor build-up of storey %s was not taken over, because a height entered earlier would then move another storey: enter a sheet that also has the ground floor", short(s.ID))
			} else if p.value != nil {
				d.value(says(s.Stated, p.name), "kind", "dimension", "target", "s-"+s.ID, "param", p.name, "value", *p.value)
			}
		}
	}
}

// zero is the height that the sheet gives the storey from which heights count.
func (d *drafter) zero() float64 {
	if s := d.sheetStorey(d.b.Info.Datum.Storey); s != nil {
		return s.Elevation
	}
	return 0
}

// countsAsAWhole is false when the heights of a sheet would only disturb what is known: it does not reach down to where
// heights count from, or its raw heights cannot be used.
func (d *drafter) countsAsAWhole() bool {
	datum := d.b.Info.Datum.Storey
	if d.sheetStorey(datum) == nil {
		return false
	}
	known, usable := false, true
	for _, s := range d.order {
		id := "s-" + s.ID
		_, stands := d.stands.heights[id]
		_, ok := d.buildUp(id)
		known, usable = known || stands && id != datum, usable && ok
	}
	return !known || usable || d.heights() != "raw"
}

// buildUp is the floor build-up of a storey, by this sheet or by what is there.
func (d *drafter) buildUp(id string) (float64, bool) {
	if s := d.sheetStorey(id); s != nil && s.FloorBuildUp != nil && !(d.bare && d.changesBuildUp(s)) {
		return *s.FloorBuildUp, true
	}
	if d.b.Storey(id) == nil {
		return 0, false
	}
	return geometry.StoreyBuildUp(d.b, d.stands.rows, id)
}

// changesBuildUp tells whether the sheet has another floor build-up for a storey than the building.
func (d *drafter) changesBuildUp(s *storey) bool {
	if s.FloorBuildUp == nil {
		return false
	}
	if d.b.Storey("s-"+s.ID) == nil {
		return true
	}
	have, ok := geometry.StoreyBuildUp(d.b, d.b.Observations, "s-"+s.ID)
	return !ok || math.Abs(have-*s.FloorBuildUp) >= sameHeight
}

func (d *drafter) newBuildUp() bool { return slices.ContainsFunc(d.order, d.changesBuildUp) }

// height is how high a storey lies by this sheet, from finished floor to finished floor.
func (d *drafter) height(s *storey) (float64, bool) {
	up := s.Elevation - d.zero()
	if d.heights() != "raw" {
		return up, true
	}
	below, ok := d.buildUp(d.b.Info.Datum.Storey)
	above, known := d.buildUp("s-" + s.ID)
	return up + above - below, ok && known
}

// checkLevels compares the heights of the storeys before and after, and says what this sheet did not change and what it did.
// moved is true when a storey that has a height without this sheet lies elsewhere with it or has none.
func (d *drafter) checkLevels(ctx context.Context, made *building.Building) (moved bool, _ error) {
	after, err := geometry.StoreyHeights(ctx, made, made.Observations)
	if err != nil {
		return false, err
	}
	datum := d.b.Info.Datum.Storey
	off := func(a, b float64) bool { return math.Abs(a-b) >= sameHeight }
	mm := func(v float64) string { return number(math.Round(v)) }
	for _, have := range made.Storeys {
		s := d.sheetStorey(have.ID)
		id := short(have.ID)
		before, stood := d.stands.before[have.ID]
		now, stands := after[have.ID]
		if have.ID == datum {
			continue
		}
		if without, known := d.stands.heights[have.ID]; known && (!stands || off(without, now)) {
			moved = true
		}
		switch {
		case stood && !stands:
			d.remark("storey %s has no known height any more; before it lay at %s mm", id, mm(before))
			continue
		case s != nil && !stands:
			over := []string{datum, have.ID}
			if d.whole { // from one to the next
				over = nil
				for _, s := range d.order {
					over = append(over, "s-"+s.ID)
				}
			}
			var missing []string
			for _, of := range over {
				if _, ok := d.buildUp(of); !ok && d.heights() == "raw" {
					missing = append(missing, short(of))
				}
			}
			if slices.ContainsFunc(d.stands.rows, func(o *observation.Observation) bool {
				return o.Kind == observation.LevelTransfer && (o.From == have.ID || o.To == have.ID) && d.later(o)
			}) {
				d.remark("the height of storey %s is still not known: a later drawing gives one that cannot be used yet", id)
			} else if len(missing) > 0 {
				d.remark("the height of storey %s goes from raw floor to raw floor and only counts once the floor build-up is known; missing for: %s", id, strings.Join(missing, ", "))
			} else {
				d.remark("the height of storey %s was not taken over", id)
			}
			continue
		case !stands:
			continue
		}
		if s != nil {
			if says, ok := d.height(s); !ok {
				d.remark("storey %s already lies at %s mm; the raw height in this sheet does not change it", id, mm(now))
			} else if off(says, now) {
				switch {
				case d.whole || slices.Contains(d.lone, s):
					d.remark("storey %s lies at %s mm, although this sheet says %s mm: other values count as well", id, mm(now), mm(says))
				case d.sheetStorey(datum) == nil:
					d.remark("storey %s already lies at %s mm; this sheet says %s mm and does not change it: enter a sheet that also has the ground floor", id, mm(now), mm(says))
				default:
					d.remark("storey %s already lies at %s mm; this sheet says %s mm and does not change it", id, mm(now), mm(says))
				}
			}
			if d.whole && !d.stands.again {
				continue // it was meant to move
			}
		}
		if stood && off(before, now) {
			d.remark("storey %s lies at %s mm now, before at %s mm", id, mm(now), mm(before))
		}
	}
	return moved, nil
}
