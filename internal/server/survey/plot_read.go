package survey

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

// What an AI client reads about the plot.

const (
	spotRemark = "x and y in mm from the origin of the plan. place_sigma_mm is the standard deviation of x and of y, each by itself, " +
		"computed from all measurements and the points they start from: the point probably lies within that in two of three cases. " +
		"It is not the sigma that was entered with one value; several values together make it smaller. Once something was measured to a point, it can mean 1000 or much more from about 600 on. " +
		"two_places_possible: two places fit the measurements, and one of them is shown, the one nearer to an estimate if there is one; or it hangs on such a point. One more distance tells which. place_not_determined: the measurements do not settle the place, for that or another reason. If somebody has estimated the point and at most two measurements hold it, perhaps a second place fits them as well: the one that fits the estimate is shown, and a third distance tells which; do not call it certain, however small place_sigma_mm is. " +
		"ground_mm is the height of the ground above the floor from which heights count, only where it was measured. Everything here is an estimate."
	areaWithoutHouse = "seen from above, without the house and without what lies on top of it, as in geometry.json; outline_m2 is the whole outline"
	areaCovered      = "nothing of it is left: the house and what lies on top cover it; outline_m2 is the whole outline"
	areaToday        = "as it is today, seen from above, without the house and without what lies on top of it; what is only planned on it does not count. outline_m2 is the whole outline"
	areaPlanned      = "as planned, seen from above, without the house and without what stands there or is planned to stand there. Other surfaces do not count, neither those of today nor other planned ones. outline_m2 is the whole outline"
	areaPlannedUnder = areaPlanned + ". Another plan that was recorded later lies on a part or on all of it: there the site plan, the overview and the quantities count only the later one"
	newSurfaceIs     = "computed for the surface that is planned, a rough estimate. height_mm and ground_mm count like ground_mm of a point. ground_source says who knows the ground at a corner: survey was measured on site, plan was read off a drawing, assumed is neither; without ground_source it is computed from heights beside it. ground_source of the surface is the weakest of the heights in it and within 5 m, and the m³ are no surer than that. Between known heights the ground is taken as straight, also from heights beside the surface; where a surface with a measured fall lies today, its own plane counts. The m³ of earth hold for computed_over_m2 and nothing else: left_out_m2 is the rest of area_m2, and left_out_because says why nobody can tell the earth there. Beyond the boundary the ground is only known where its height is recorded at every corner, or where a surface with a measured fall lies; without a recorded boundary it is only known between the recorded heights. beyond_the_heights_m2 is the part of computed_over_m2 that does not lie between known heights; there the ground is taken further. " +
		"area_m2 leaves out the house and what stands there or is planned to stand there, but no other surface: an old one that is still there gets dug up. layers_m3 holds for all of area_m2. also_planned_here names other planned surfaces on the same ground, for example a second variant; each is computed as if it were alone, so their m³ do not add up. " +
		"dig_m3 and fill_m3 compare the ground as it is with the new surface, and with the bottom of its layers when thickness_mm is known; earth as it lies, not loosened, without working space, slopes at the edge or a layer under kerbs. Nothing here says what the layers should be or where water runs"
	inTheWayIs = "what is recorded inside the outline. Lines, shafts, trenches and found lines come first and are all listed, also those whose place or course is not known, and those drawn beside it that may lie here because a second place fits their measurements: points_with_two_places names the points, and one more distance settles them; in_the_way_not_listed counts what is left out of the rest, by kind. Depths go to the upper edge. A point with between lies on the way between two points of the line and is computed as if the line ran evenly there; of all places on the way, the one where it lies highest is listed. depth_source and below_new_surface_source: survey was measured on site, plan was read off a drawing, assumed is neither. " +
		"within_the_layers: yes when the entered layers reach down to it, no when they do not, cannot be said when a depth, a height or the thickness is missing, is only assumed or differs by less than twice its uncertainty. A yes can rest on an assumed depth, a no never does; neither does a line get a no that ends at a device inside the outline, because it comes up there"
	halfway    = "halfway along; ends has both ends, which can differ"
	areaOfBank = "seen from above, between its top and its foot, without the house; the slope itself is larger"
)

// Spot is what is known about a point of the plot.
type Spot struct {
	At        *geometry.Point2       `json:"at_mm,omitempty"`
	Sigma     *float64               `json:"place_sigma_mm,omitempty"`
	Source    observation.Provenance `json:"place_source,omitempty"`
	Ambiguous bool                   `json:"two_places_possible,omitempty"`
	Loose     bool                   `json:"place_not_determined,omitempty"`
	Unplaced  bool                   `json:"no_place_yet,omitempty"`

	Ground       *float64               `json:"ground_mm,omitempty"`
	GroundSigma  *float64               `json:"ground_sigma_mm,omitempty"`
	GroundSource observation.Provenance `json:"ground_source,omitempty"`
}

// spots tells where points are.
type spots struct {
	points    map[string]*geometry.Point
	ambiguous map[string]bool
	plot      *building.Plot
}

func spotsOf(now *state) spots {
	r := now.result
	s := spots{map[string]*geometry.Point{}, map[string]bool{}, now.b.Plot}
	for _, p := range r.Geometry.Points {
		s.points[p.ID] = p
	}
	for _, x := range r.Report.Skipped {
		if x.Rule == "plot_point_ambiguous" {
			s.ambiguous[x.ID] = true
		}
	}
	return s
}

func (s spots) of(id string) Spot {
	p := s.points[id]
	if p == nil || p.X == nil || p.Y == nil {
		return Spot{Unplaced: true}
	}
	spot := Spot{At: &geometry.Point2{*p.X, *p.Y}, Sigma: p.SigmaXY, Source: p.Provenance, Ambiguous: s.ambiguous[id], Loose: !p.Determined || s.plot != nil && plot.PerhapsTwo(s.plot, id)}
	if h := p.Ground; h != nil {
		spot.Ground, spot.GroundSigma, spot.GroundSource = h.Value, h.Sigma, h.Provenance
	}
	return spot
}

// EdgeSpot is a point of something on the plot.
type EdgeSpot struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Edge string `json:"edge,omitempty"` // boundary, outline, line, top, foot or at
	Spot
}

// PlotShape is a surface, bank, wall or something else on the plot, or a point of it. What is not known is missing, and
// Unknown says why.
type PlotShape struct {
	Points  []EdgeSpot         `json:"points"`
	Area    *geometry.Quantity `json:"area_m2,omitempty"`
	AreaIs  string             `json:"area_is,omitempty"`
	Outline *float64           `json:"outline_m2,omitempty"`
	Length  *float64           `json:"length_mm,omitempty"`
	Height  *geometry.Quantity `json:"height_mm,omitempty"`
	Width   *geometry.Quantity `json:"width_mm,omitempty"`
	Between *geometry.Quantity `json:"ground_step_mm,omitempty"` // how much the ground behind a wall lies above that in front
	Slope   *PlotSlope         `json:"slope,omitempty"`
	Halfway string             `json:"height_and_slope_are,omitempty"` // of a bank
	StepIs  string             `json:"ground_step_is,omitempty"`       // of a wall
	Ends    []PlotEnd          `json:"ends,omitempty"`                 // of a bank or a wall with a foot
	Steps   *float64           `json:"steps,omitempty"`
	Rise    *float64           `json:"step_rise_mm,omitempty"`

	// of something that is planned
	New        *plot.Works      `json:"new_surface,omitempty"`
	NewIs      string           `json:"new_surface_is,omitempty"`
	InTheWay   *[]plot.InTheWay `json:"in_the_way,omitempty"` // empty is an answer too
	InTheWayIs string           `json:"in_the_way_is,omitempty"`
	NotListed  map[string]int   `json:"in_the_way_not_listed,omitempty"` // by kind; never lines and what else lies in the ground
	BeforeDig  string           `json:"before_digging,omitempty"`
	Beyond     *float64         `json:"outside_the_boundary_m2,omitempty"`

	Unknown map[string]string `json:"unknown,omitempty"`
	Remark  string            `json:"remark"`
}

// PlotEnd is how a bank or wall falls at one end of its top.
type PlotEnd struct {
	At      string   `json:"at"` // point of the top
	Height  float64  `json:"height_mm"`
	Sigma   *float64 `json:"height_sigma_mm,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Degrees *float64 `json:"degrees,omitempty"`
}

// ends adds both ends of the top. The slope of a wall means nothing.
func (r *plotReader) ends(top, foot []geometry.Point3, sigma *float64, slope bool) {
	drops := geometry.Drops(top, foot)
	names := slices.DeleteFunc(slices.Clone(r.out.Points), func(p EdgeSpot) bool { return p.Edge != "top" })
	for i, p := range []EdgeSpot{names[0], names[len(names)-1]} {
		end := PlotEnd{At: p.ID, Height: math.Round(drops[i].Height), Sigma: sigma}
		if percent := 100 * drops[i].Height / drops[i].Run; slope && drops[i].Run > 0 {
			end.Percent, end.Degrees = new(math.Round(percent)), new(degreesOf(percent))
		}
		r.out.Ends = append(r.out.Ends, end)
	}
	if slope {
		r.out.Halfway = halfway
	} else {
		r.out.StepIs = halfway
	}
}

// PlotSlope is how much something falls.
type PlotSlope struct {
	Percent  float64                `json:"percent"`
	Degrees  float64                `json:"degrees"`
	Sigma    *float64               `json:"percent_sigma,omitempty"`
	Downhill *geometry.Point2       `json:"downhill,omitempty"` // direction in plan
	Source   observation.Provenance `json:"source"`
	Wanted   bool                   `json:"wanted,omitempty"` // somebody wants it, nobody has measured it
}

// plotShape is nil for what does not belong to the plot.
func plotShape(ctx context.Context, now *state, lang, id string) (*PlotShape, error) {
	b := now.b
	if b.Plot == nil {
		return nil, nil
	}
	r := &plotReader{ctx: ctx, now: now, spots: spotsOf(now), names: plot.NewPlaces(now.result.Geometry),
		today: now.result.Geometry.Today(plane.NewKit(ctx)), lang: lang,
		out: &PlotShape{Points: []EdgeSpot{}, Unknown: map[string]string{}, Remark: spotRemark}}
	if slices.ContainsFunc(b.Plot.Points, func(p *building.Point) bool { return p.ID == id }) {
		r.edge("", id)
		if spot := r.out.Points[0]; spot.Ground == nil {
			r.out.Unknown["ground_mm"] = r.noGround(id)
		}
		return r.out, nil
	}
	if id == b.Plot.ID {
		r.boundary()
		return r.out, nil
	}
	i := slices.IndexFunc(b.Plot.Elements, func(e *building.Element) bool { return e.ID == id })
	if i < 0 {
		return nil, nil
	}
	r.element(b.Plot.Elements[i])
	return r.out, r.err
}

type plotReader struct {
	ctx   context.Context
	err   error
	now   *state
	spots spots
	names *plot.Places
	today *geometry.Today
	lang  string
	out   *PlotShape
}

func (r *plotReader) edge(name string, ids ...string) {
	for _, id := range ids {
		spot := EdgeSpot{ID: id, Edge: name, Spot: r.spots.of(id)}
		if label := r.names.Label(id); label != id {
			spot.Name = label
		}
		r.out.Points = append(r.out.Points, spot)
	}
}

// noGround says why the height of the ground at a point is not known.
func (r *plotReader) noGround(id string) string {
	skipped := func(rule string) bool {
		return slices.ContainsFunc(r.now.result.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == rule && s.ID == id })
	}
	switch {
	case skipped("plot_height_loose"):
		return "a height was measured here, but nothing connects it to the house"
	case slices.ContainsFunc(r.now.b.Rows(), func(o *observation.Observation) bool {
		return o.Kind == observation.LevelTransfer && (o.From == id || o.To == id)
	}):
		return "a height was measured here, but it does not say how high the ground is now: the point has no place yet, or the surface was changed after it"
	}
	return "nobody has measured the height of the ground here"
}

// boundary is the plot itself.
func (r *plotReader) boundary() {
	r.edge("boundary", r.now.b.Plot.Boundary...)
	if edge := plotEdge(r.now); edge.Area != nil {
		r.out.Area, r.out.AreaIs, r.out.Length = edge.Area, "the whole plot with the house", edge.Perimeter
	} else {
		r.out.Unknown["area_m2"] = edge.Unknown
	}
}

func (r *plotReader) element(e *building.Element) {
	top := "line"
	if e.Type == geometry.BankType || len(e.Foot) > 0 {
		top = "top"
	}
	r.edge("outline", e.Outline...)
	r.edge(top, e.Line...)
	r.edge("foot", e.Foot...)
	if e.At != "" {
		r.edge("at", e.At)
	}
	var unplaced, low []string
	for _, p := range r.out.Points {
		if p.Unplaced {
			unplaced = append(unplaced, p.ID)
		} else if p.Ground == nil {
			low = append(low, p.ID)
		}
	}
	if len(low) > 0 {
		r.out.Unknown["ground_mm"] = "not measured at " + some(low) + ": read the point for the reason"
	}
	s := r.now.result.Geometry.Site
	if len(unplaced) > 0 || s == nil {
		r.out.Unknown["form"] = "no place yet: " + some(unplaced) + ". Measure each from two or more known points"
		return
	}
	for _, a := range s.Areas {
		if a.ID == e.ID {
			r.area(a)
			if a.State == building.Planned && r.err == nil {
				r.toCome(a, e)
				r.inTheWay(a.ID, a.Ring)
			}
			return
		}
	}
	for _, x := range s.Objects {
		if x.ID == e.ID && x.State == building.Planned && len(x.Ring) > 2 {
			r.inTheWay(x.ID, x.Ring)
		}
	}
	for _, x := range s.Banks {
		if x.ID == e.ID {
			r.bank(x)
			return
		}
	}
	for _, x := range s.Barriers {
		if x.ID == e.ID {
			r.barrier(x, e)
			return
		}
	}
	if len(e.Outline) > 0 && !slices.ContainsFunc(s.Objects, func(x *geometry.SiteObject) bool { return x.ID == e.ID }) {
		r.out.Unknown["form"] = "it cannot be computed; check says why"
	}
}

func (r *plotReader) heights() (known int, sigma float64) {
	for _, p := range r.out.Points {
		if p.Ground != nil {
			known++
			sigma = max(sigma, *p.GroundSigma)
		}
	}
	return known, sigma
}

func (r *plotReader) area(a *geometry.SiteArea) {
	outline := math.Round(100*ringArea(a.Ring)) / 100
	r.out.Area, r.out.AreaIs, r.out.Outline = &a.Area, areaWithoutHouse, &outline
	switch today := r.today.Area(a); {
	case a.State == building.Planned && a.Area.Value != nil:
		area := a.Area
		area.Value = new(plane.Round(r.today.Extent(a).Area()/1e6, 2))
		if math.Abs(*area.Value-*a.Area.Value) < 0.01 {
			area.Value = a.Area.Value
		}
		r.out.Area, r.out.AreaIs = &area, areaPlanned
		if today != nil && *area.Value-*today >= 0.01 {
			r.out.AreaIs = areaPlannedUnder
		}
	case today != a.Area.Value:
		area := a.Area
		area.Value = today
		r.out.Area, r.out.AreaIs = &area, areaToday
	}
	if r.err = r.today.Err(); r.err != nil {
		return
	}
	if outline > 0 && r.out.Area.Value != nil && *r.out.Area.Value == 0 {
		r.out.AreaIs = areaCovered
	}
	known, _ := r.heights()
	if a.Type == geometry.StepsType {
		if n := geometry.Number(a.Props[plot.StepsCount]); n > 0 {
			r.out.Steps = &n
		} else {
			r.out.Unknown["steps"] = "nobody has said how many steps there are"
		}
		if r.out.Rise = a.Rise; a.Rise == nil {
			switch {
			case r.out.Steps == nil:
				r.out.Unknown["step_rise_mm"] = "it needs the number of steps"
			case known < len(r.out.Points):
				r.out.Unknown["step_rise_mm"] = fmt.Sprintf("it needs the height of the ground at all four corners; known at %d", known)
			default:
				r.out.Unknown["step_rise_mm"] = "the steps do not fit: the outline has to begin with the lower edge, and that has to lie below the upper one"
			}
		}
		return
	}
	switch f := a.Fall; {
	case f != nil:
		r.out.Slope = &PlotSlope{Percent: f.Percent, Degrees: degreesOf(f.Percent), Sigma: f.Sigma, Downhill: f.Direction, Source: f.Provenance, Wanted: f.Wanted}
	case known < 3:
		r.out.Unknown["slope"] = fmt.Sprintf("it needs the height of the ground at three corners or more; known at %d of %d", known, len(r.out.Points))
	case !slices.Contains(slopedAreas, a.Type):
		r.out.Unknown["slope"] = "one slope is only computed for driveways, paths, terraces and parking spaces, which are laid in one plane; compare the heights of the corners"
	default:
		r.out.Unknown["slope"] = "the corners with a height do not lie in one plane, or lie too close together, so there is no single slope; compare their heights"
	}
}

// toCome says how a planned surface comes to lie, and why that is not known.
func (r *plotReader) toCome(a *geometry.SiteArea, e *building.Element) {
	if r.out.New, r.err = plot.WorksOf(r.ctx, r.now.b, r.now.result.Geometry, a); r.err != nil {
		return
	}
	if r.out.New == nil {
		if !slices.Contains(slopedAreas, a.Type) {
			return
		}
		r.out.Unknown["new_surface"] = noNewSurface(e)
		return
	}
	r.out.NewIs = newSurfaceIs
	r.out.New.NoEarth, r.out.New.WhyLeft = r.say(r.out.New.NoEarth), r.say(r.out.New.WhyLeft)
	if r.out.New.Thickness == nil {
		r.out.Unknown["layers_m3"] = "nobody has entered how thick everything is that will be laid: the dimension thickness of this surface, in mm. The person has to say it; do not fill in a usual one"
	}
}

// say translates a text of another package; "" stays.
func (r *plotReader) say(text string) string {
	if text == "" {
		return ""
	}
	return i18n.T(r.lang, text)
}

// noNewSurface is why the height of a planned surface is not known.
func noNewSurface(e *building.Element) string {
	if e.Grade != nil {
		return "it needs the height of the new surface at " + e.Grade.From + " (height in grade), or a measured height of the ground there"
	}
	return "it needs grade: from and to, two points in the direction of the fall, fall in percent, and height, that of the new surface at from"
}

// NewSurface is a planned surface in the preview of a change.
type NewSurface struct {
	ID      string      `json:"id"`
	Name    string      `json:"name,omitempty"`
	Works   *plot.Works `json:"new_surface,omitempty"`
	Unknown string      `json:"unknown,omitempty"`
}

const surfacesListed = 5

// newSurfaces are the planned surfaces that a change touches, also by another place or height of a corner or by other ground
// below, so that heights and amounts are seen before it is stored. The second list has the ids of more of them.
func newSurfaces(ctx context.Context, c Change, before, forms map[string]form, after *state, lang string) (all []NewSurface, more []string) {
	site := after.result.Geometry.Site
	if site == nil || after.b.Plot == nil {
		return nil, nil
	}
	touched := map[string]bool{}
	for _, x := range c.Difference.Added {
		touched[x.ID] = true
	}
	for _, x := range c.Difference.Changed {
		touched[x.ID] = true
	}
	for _, row := range c.Added {
		touched[text(row, "target")] = true
	}
	for _, a := range site.Areas {
		if a.State != building.Planned || !touched[a.ID] && !liesDifferently(before[a.ID].laid, forms[a.ID].laid) {
			continue
		}
		x := NewSurface{ID: a.ID}
		if a.Name != nil {
			x.Name = *a.Name
		}
		if len(all) == surfacesListed {
			more = append(more, a.ID)
			continue
		}
		works, err := plot.WorksOf(ctx, after.b, after.result.Geometry, a)
		switch i := slices.IndexFunc(after.b.Plot.Elements, func(e *building.Element) bool { return e.ID == a.ID }); {
		case err != nil: // no reason to refuse the change
			x.Unknown = "its heights and amounts could not be computed"
		case works != nil:
			if works.NoEarth != "" {
				works.NoEarth = i18n.T(lang, works.NoEarth)
			}
			x.Works = works
		case i >= 0 && slices.Contains(slopedAreas, a.Type):
			x.Unknown = noNewSurface(after.b.Plot.Elements[i])
		default:
			continue
		}
		all = append(all, x)
	}
	return all, more
}

// liesDifferently compares the pieces of a surface before and after a change.
func liesDifferently(before, after [][]geometry.Point3) bool {
	const least = 5.0 // mm; every new measurement moves everything a little
	return !slices.EqualFunc(before, after, func(p, q []geometry.Point3) bool {
		return slices.EqualFunc(p, q, func(a, b geometry.Point3) bool { return plane.Dist3(a, b) < least })
	})
}

const waysListed = 40

func (r *plotReader) inTheWay(id string, ring []geometry.Point3) {
	if r.err != nil {
		return
	}
	found, beyond, err := plot.WhatIsInTheWay(r.ctx, r.now.b, r.now.result, id, ring)
	if r.err = err; err != nil {
		return
	}
	listed, rest := []plot.InTheWay{}, 0
	for _, x := range found {
		if !x.InGround() {
			if rest++; rest > waysListed {
				if r.out.NotListed == nil {
					r.out.NotListed = map[string]int{}
				}
				r.out.NotListed[x.Kind]++
				continue
			}
		}
		for i := range x.Points {
			x.Points[i].Unknown = r.say(x.Points[i].Unknown)
		}
		for i, text := range x.Unknown {
			x.Unknown[i] = r.say(text)
		}
		listed = append(listed, x)
	}
	r.out.InTheWay, r.out.InTheWayIs, r.out.BeforeDig = &listed, inTheWayIs, i18n.T(r.lang, dig.Notice)
	if r.out.Beyond = beyond; beyond == nil {
		r.out.Unknown["outside_the_boundary_m2"] = plotEdge(r.now).Unknown
	}
}

func (r *plotReader) bank(x *geometry.Bank) {
	r.out.Length = &x.Length
	if area := x.Area(); area != nil {
		r.out.Area, r.out.AreaIs = area, areaOfBank
	} else {
		r.out.Unknown["area_m2"] = "it needs a foot beside the top, both with a place"
	}
	if x.Height != nil && x.Pitch != nil {
		percent := math.Round(100 * math.Tan(*x.Pitch*math.Pi/180)) // the pitch is rounded, so there is no more to tell
		r.out.Height, r.out.Slope = x.Height, &PlotSlope{Percent: percent, Degrees: *x.Pitch, Source: x.Height.Provenance}
		r.ends(x.Top, x.Foot, x.Height.Sigma, true)
		return
	}
	why := r.noStep(len(x.Foot) > 0)
	r.out.Unknown["height_mm"], r.out.Unknown["slope"] = why, why
}

// noStep says why the difference in height between a top and a foot is not known.
func (r *plotReader) noStep(foot bool) string {
	if !foot {
		return "nobody has recorded its foot"
	}
	missing := []string{}
	for i, p := range r.out.Points {
		end := i == 0 || i == len(r.out.Points)-1 || p.Edge != r.out.Points[i-1].Edge || p.Edge != r.out.Points[i+1].Edge
		if end && p.Ground == nil {
			missing = append(missing, p.ID)
		}
	}
	if len(missing) > 0 {
		return "it needs the height of the ground at both ends of the top and of the foot; missing at " + some(missing)
	}
	return "the foot has to lie beside the top and below it everywhere; with these measurements it does not"
}

func (r *plotReader) barrier(x *geometry.Barrier, e *building.Element) {
	r.out.Length = &x.Length
	for _, size := range []struct {
		name string
		from geometry.Quantity
		to   **geometry.Quantity
	}{{"height_mm", x.Height, &r.out.Height}, {"width_mm", x.Width, &r.out.Width}} {
		if size.from.Determined {
			*size.to = &size.from
			continue
		}
		r.out.Unknown[size.name] = "nobody has measured it"
		if size.from.Value != nil {
			r.out.Unknown[size.name] += fmt.Sprintf("; it is drawn with %.0f mm, which is a usual size or follows from the ground", *size.from.Value)
		}
	}
	if x.Type != geometry.WallType {
		return
	}
	if step := stepHeight(x); step != nil {
		_, sigma := r.heights()
		sigma = math.Round(10*sigma*math.Sqrt2) / 10
		step.Sigma, step.Determined = &sigma, true
		for _, p := range r.out.Points {
			if p.Ground != nil {
				step.Provenance = observation.Weakest(append([]observation.Provenance{p.GroundSource}, nonEmpty(step.Provenance)...)...)
			}
		}
		r.out.Between = step
		r.ends(x.Line, x.Foot, &sigma, false)
		return
	}
	if level, _ := x.Props["site.level"].(bool); level {
		return // somebody has said that there is none
	}
	why := r.noStep(len(e.Foot) > 0)
	if len(e.Foot) == 0 {
		why = "nobody has recorded a foot, so nothing is known about a step in the ground here"
	} else if x.State != building.Existing {
		why = "the wall is not there as existing, so it makes no step in the ground"
	}
	r.out.Unknown["ground_step_mm"] = why
}

func nonEmpty(p observation.Provenance) []observation.Provenance {
	if p == "" {
		return nil
	}
	return []observation.Provenance{p}
}

func degreesOf(percent float64) float64 {
	return math.Round(10*math.Atan(percent/100)*180/math.Pi) / 10
}

// some names a few of many ids.
func some(ids []string) string {
	const few = 20
	if len(ids) > few {
		return strings.Join(ids[:few], ", ") + fmt.Sprintf(" and %d more", len(ids)-few)
	}
	return strings.Join(ids, ", ")
}

// ringArea is the area of a ring in plan in m².
func ringArea(ring []geometry.Point3) float64 {
	sum := 0.0
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		sum += p[0]*q[1] - q[0]*p[1]
	}
	return math.Abs(sum) / 2e6
}

// PlotEdge is the plot itself in the overview.
type PlotEdge struct {
	ID        string             `json:"id"`
	Name      string             `json:"name,omitempty"`
	Boundary  []string           `json:"boundary"`
	Area      *geometry.Quantity `json:"area_m2,omitempty"` // with the house
	Perimeter *float64           `json:"perimeter_mm,omitempty"`
	Unknown   string             `json:"unknown,omitempty"`
	Remark    string             `json:"remark"`
}

// unplaced are the points of the boundary without a place.
func unplaced(now *state) (ids []string) {
	places := spotsOf(now)
	for _, id := range boundaryOf(now.b) {
		if places.of(id).Unplaced {
			ids = append(ids, id)
		}
	}
	return ids
}

func plotEdge(now *state) *PlotEdge {
	p := now.b.Plot
	if p == nil {
		return nil
	}
	edge := &PlotEdge{ID: p.ID, Boundary: p.Boundary, Remark: spotRemark}
	if edge.Boundary == nil {
		edge.Boundary = []string{}
	}
	if p.Name != nil {
		edge.Name = *p.Name
	}
	if s := now.result.Geometry.Site; s != nil && s.Boundary != nil {
		edge.Area, edge.Perimeter = &s.Boundary.Area, &s.Boundary.Perimeter
	} else if len(p.Boundary) == 0 {
		edge.Unknown = "nobody has recorded the boundary, so the area of the plot is not known"
	} else if lost := unplaced(now); len(lost) > 0 {
		edge.Unknown = "no place yet: " + some(lost) + ", so the area of the plot is not known. Measure each from two or more known points"
	} else {
		edge.Unknown = "the boundary crosses itself, so the area of the plot is not known"
	}
	return edge
}
