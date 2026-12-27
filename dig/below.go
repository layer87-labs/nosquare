package dig

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The same question for something planned with an outline: which lines, devices and trenches lie below it.

// Answers to whether the layers of a planned surface reach down to something.
const (
	Yes    = "yes"
	No     = "no"
	Unsaid = "cannot be said"
)

// Why something is not known. They have a translation.
const (
	noDepth    = "Nobody has recorded how deep it lies here."
	noDepths   = "How deep it lies is not known at both of these points, so nobody can tell it in between."
	unevenWay  = "The ground does not run evenly between these points, for example at a wall, at a bank or where it was changed. How deep it lies in between is not known."
	fromDevice = "It leads into the house or to a device here. How deep it lies on the way is not known."
	noSurface  = "The height of what is planned here is not known."
	noGround   = "How far below the new surface it lies needs a measured height of the ground at this point."
	noGrounds  = "How far below the new surface it lies needs a measured height of the ground at both of these points."

	noPlace    = "Nobody has measured where it lies. It may lie here."
	partPlace  = "Only a part of it has a place. The rest may lie anywhere, also here."
	foundLine  = "Somebody came across it at some spots. How it runs between and beyond them is not known."
	foundNear  = "Somebody came across it near here. Where it leads is not known, maybe here."
	loosePlace = "The measurements allow another place for it too."
	otherPlace = "It is drawn beside the outline, but the measurements allow another place for it too. That one may be here."
	besideIt   = "It is recorded beside the outline, but its place is not sure enough to rule it out here."
)

// Surface is what is planned on an outline.
type Surface struct {
	ID        string
	Level     *plane.Plane       // nil when its height is not known
	From      *geometry.Quantity // the height of the ground that Level starts from; nil when somebody has entered one
	Thickness *geometry.Quantity // of its layers, nil when nobody has entered it
	Two       map[string]bool    // points for which a second place fits the measurements
}

// Below is something in the ground at an outline.
type Below struct {
	ID    string
	Named building.Named
	Kind  string
	Type  string
	State building.State
	Course
}

// Course is what is known about something in the ground at an outline.
type Course struct {
	Length *float64 `json:"length_mm,omitempty"` // of it that lies in the outline
	// Beside is how far it lies outside, for what is listed because its place or course is not sure.
	Beside *float64 `json:"beside_mm,omitempty"`
	Sigma  float64  `json:"place_sigma_mm,omitempty"`
	Points []Spot   `json:"points,omitempty"`
	More   int      `json:"points_not_listed,omitempty"` // the deepest of them and those of unknown depth
	// Layers says whether the layers that are entered reach down to it: yes, no or cannot be said.
	Layers  string                  `json:"within_the_layers,omitempty"`
	Missing []geometry.MissingPlace `json:"points_without_a_place,omitempty"`
	Two     []string                `json:"points_with_two_places,omitempty"`
	Unknown []string                `json:"unknown,omitempty"`
}

// Spot is how deep something lies at a place, up to its upper edge.
type Spot struct {
	At          string              `json:"at,omitempty"`       // a point of it
	Between     []string            `json:"between,omitempty"`  // or on the way between two points: there it is taken as even
	Place       *plane.P2           `json:"place_mm,omitempty"` // of a place on the way
	Depth       *float64            `json:"depth_mm,omitempty"` // below the ground as it is
	Sigma       *float64            `json:"depth_sigma_mm,omitempty"`
	Source      geometry.Provenance `json:"depth_source,omitempty"`         // only survey was measured on site
	Below       *float64            `json:"below_new_surface_mm,omitempty"` // negative: it would stick out
	BelowSigma  *float64            `json:"below_new_surface_sigma_mm,omitempty"`
	BelowSource geometry.Provenance `json:"below_new_surface_source,omitempty"` // the weakest of all it is computed from
	Layers      string              `json:"within_the_layers,omitempty"`
	Unknown     string              `json:"unknown,omitempty"`
}

// mostSpots is how many places of one line are listed.
const mostSpots = 20

// Under lists everything in the ground that lies below an outline, or may lie there: what is off by twice the uncertainty of
// its place, found lines that lead away near it, and what nobody knows the place of. Nothing is left out.
func Under(g *geometry.Geometry, outline []geometry.Point3, on Surface) []Below {
	u := &under{ring: plane.PlanRing(outline), on: on, uncertain: map[string]bool{}, points: map[string]plane.P2{}}
	for _, p := range g.Points {
		u.uncertain[p.ID] = !p.Determined || on.Two[p.ID]
		if p.X != nil && p.Y != nil {
			u.points[p.ID] = plane.P2{*p.X, *p.Y}
		}
	}
	for _, system := range g.Systems {
		for _, n := range system.Nodes {
			if n.Ground != nil && n.State.Or() != building.Removed {
				u.device(n)
			}
		}
	}
	for _, system := range g.Systems {
		for _, s := range system.Segments {
			if s.State.Or() != building.Removed && inGround(s) {
				u.line(Below{ID: s.ID, Named: s.Named, Kind: Line, Type: s.Type, State: s.State.Or()}, geometry.KnownRun{Line: s.Polyline, Ground: s.Ground})
			}
		}
	}
	if g.Site == nil {
		return u.all
	}
	found, named := map[string][]geometry.KnownRun{}, []string{}
	kinds := map[string]string{}
	for _, f := range g.Site.Found {
		if found[f.ID] == nil {
			named = append(named, f.ID)
		}
		found[f.ID], kinds[f.ID] = append(found[f.ID], geometry.KnownRun{Line: f.Spots, Ground: f.Ground}), f.Kind
	}
	lost := map[string][]geometry.MissingPlace{}
	for _, x := range g.Site.Unplaced {
		if x.Kind == Found && found[x.ID] != nil {
			lost[x.ID] = x.Missing
		}
	}
	for _, id := range named {
		u.line(Below{ID: id, Kind: Found, Type: kinds[id], State: building.Existing, Course: Course{Missing: lost[id]}}, found[id]...)
	}
	for _, x := range g.Site.Unplaced {
		if x.State.Or() != building.Removed && lost[x.ID] == nil {
			u.line(Below{ID: x.ID, Named: x.Named, Kind: x.Kind, Type: x.Type, State: x.State.Or(), Course: Course{Missing: x.Missing, Unknown: []string{noPlace}}}, x.Runs...)
		}
	}
	for _, t := range g.Site.Trenches {
		if t.State.Or() != building.Removed && t.ID != on.ID {
			u.line(Below{ID: t.ID, Named: t.Named, Kind: Trench, Type: t.Type, State: t.State.Or()}, geometry.KnownRun{Line: t.Line, Ground: t.Ground})
		}
	}
	return u.all
}

// Beside looks once more at what is recorded elsewhere: a second place fits the measurements of some points, so what hangs on
// them may lie here although it is drawn further away. Two are these points.
func (a *Answer) Beside(g *geometry.Geometry, two map[string]bool) {
	if len(two) == 0 {
		return
	}
	names := map[string]building.Named{}
	for _, p := range g.Points {
		names[p.ID] = building.Named{Name: p.Label}
	}
	listed := map[string]bool{}
	for _, x := range a.Found {
		listed[x.ID] = true
	}
	for _, x := range a.Unplaced {
		listed[x.ID] = true
	}
	add := func(x geometry.Unplaced, ground ...*geometry.Ground) {
		for _, at := range ground {
			if at != nil && two[at.Point] && !slices.ContainsFunc(x.Missing, func(m geometry.MissingPlace) bool { return m.ID == at.Point }) {
				x.Missing = append(x.Missing, geometry.MissingPlace{ID: at.Point, Named: names[at.Point], Kind: "point"})
			}
		}
		if x.Missing != nil && x.State.Or() != building.Removed && !listed[x.ID] {
			a.Elsewhere, listed[x.ID] = append(a.Elsewhere, x), true
		}
	}
	for _, system := range g.Systems {
		for _, n := range system.Nodes {
			if n.Ground != nil && underground(n) {
				add(geometry.Unplaced{ID: n.ID, Named: n.Named, Kind: Device, Type: n.Type, System: system.ID, State: n.State}, n.Ground)
			}
		}
		for _, s := range system.Segments {
			if inGround(s) {
				add(geometry.Unplaced{ID: s.ID, Named: s.Named, Kind: Line, Type: s.Type, System: system.ID, State: s.State}, s.Ground...)
			}
		}
	}
	if g.Site == nil {
		return
	}
	for _, f := range g.Site.Found {
		add(geometry.Unplaced{ID: f.ID, Kind: Found, Type: f.Kind}, f.Ground...)
	}
	for _, t := range g.Site.Trenches {
		add(geometry.Unplaced{ID: t.ID, Named: t.Named, Kind: Trench, Type: t.Type, State: t.State}, t.Ground...)
	}
}

// inGround is false for what runs along the roof or the wall of the house.
func inGround(s *geometry.Segment) bool {
	return s.Type != geometry.GutterType && s.Type != geometry.RainPipeType && slices.ContainsFunc(s.Ground, func(p *geometry.Ground) bool { return p != nil })
}

type under struct {
	ring      plane.Ring
	on        Surface
	uncertain map[string]bool // points for which the measurements allow another place
	points    map[string]plane.P2
	all       []Below
}

// outside is how far a place lies outside the outline, 0 in it and on its edge.
func (u *under) outside(p plane.P2) float64 {
	if _, away := u.ring.Nearest(p); away >= 1 && !u.ring.Contains(p) {
		return away
	}
	return 0
}

func (u *under) device(n *geometry.Node) {
	x := Below{ID: n.ID, Named: n.Named, Kind: Device, Type: n.Type, State: n.State.Or()}
	away := max(0, u.outside(n.Position.Plan())-math.Hypot(n.Size[0], n.Size[1])/2) // to its corners, as in At
	u.two(&x, []*geometry.Ground{n.Ground})
	if away > 2*n.Ground.Sigma {
		if x.Two != nil {
			u.elsewhere(&x, away)
		}
		return
	}
	x.Sigma = n.Ground.Sigma
	u.place(&x, away, u.uncertain[n.Ground.Point])
	if underground(n) {
		x.Points = []Spot{u.spot(n.Ground, n.Ground, 0, n.Position.Plan())}
		x.Layers = u.verdict(x)
	}
	u.all = append(u.all, x)
}

// place says that something is only listed because of its uncertain place.
func (u *under) place(x *Below, away float64, uncertain bool) {
	if uncertain {
		x.Unknown = append(x.Unknown, loosePlace)
	}
	if away > 0 {
		x.Beside = new(math.Round(away))
		if x.Unknown == nil {
			x.Unknown = []string{besideIt}
		}
	}
}

// two names the points of something for which a second place fits the measurements.
func (u *under) two(x *Below, ground []*geometry.Ground) {
	for _, g := range ground {
		if g != nil && u.on.Two[g.Point] && !slices.Contains(x.Two, g.Point) {
			x.Two = append(x.Two, g.Point)
		}
	}
}

// elsewhere adds something that is drawn beside the outline, but may lie at its other place.
func (u *under) elsewhere(x *Below, away float64) {
	if !math.IsInf(away, 0) {
		x.Beside = new(math.Round(away))
	}
	x.Unknown, x.Layers = []string{otherPlace}, Unsaid
	u.all = append(u.all, *x)
}

// line adds a line of which one or more runs have a place, or none.
func (u *under) line(x Below, runs ...geometry.KnownRun) {
	here := &reach{u: u, x: &x, nearest: math.Inf(1)}
	partly := x.Missing != nil || x.Unknown != nil
	for _, run := range runs {
		here.run(twice(run.Line), twice(run.Ground))
		u.two(&x, run.Ground)
	}
	if !here.any {
		switch {
		case x.Kind == Found && here.nearest <= Reach:
			x.Beside, x.Unknown = new(math.Round(here.nearest)), []string{foundNear}
			x.Layers = Unsaid
			u.all = append(u.all, x)
		case partly: // it may lie anywhere
			x.Unknown, x.Layers = []string{noPlace}, Unsaid
			if len(runs) > 0 {
				x.Unknown = []string{partPlace}
			}
			u.all = append(u.all, x)
		case x.Two != nil:
			u.elsewhere(&x, here.nearest)
		}
		return
	}
	x.Unknown = nil
	if partly {
		x.Unknown = append(x.Unknown, partPlace)
	}
	if x.Kind == Found {
		x.Unknown = append(x.Unknown, foundLine)
	}
	away := 0.0
	if here.length > 0 {
		x.Length = new(math.Round(here.length))
	} else {
		away = here.nearest
	}
	u.place(&x, away, here.uncertain)
	here.list()
	u.all = append(u.all, x)
}

// reach collects where a line lies below the outline.
type reach struct {
	u         *under
	x         *Below
	any       bool
	uncertain bool
	length    float64
	nearest   float64
	points    []Spot
	way       []Spot
}

func (r *reach) run(line []geometry.Point3, ground []*geometry.Ground) {
	if len(ground) != len(line) {
		return
	}
	area := plane.Area{r.u.ring}
	last := -1 // the last point that is listed
	for i := 1; i < len(line); i++ {
		p, q := ground[i-1], ground[i]
		if p == nil && q == nil { // in the house
			continue
		}
		a, b := line[i-1].Plan(), line[i].Plan()
		way, size := b.Sub(a), plane.Dist(a, b)
		sigma, uncertain := 0.0, false
		for _, end := range []*geometry.Ground{p, q} {
			if end != nil {
				sigma, uncertain = max(sigma, end.Sigma), uncertain || r.u.uncertain[end.Point]
			}
		}
		spans := area.Covered(a, b)
		t, away := r.u.nearest(a, b)
		r.nearest = min(r.nearest, away)
		if away > 2*sigma {
			continue
		}
		r.any, r.uncertain, r.x.Sigma = true, r.uncertain || uncertain, max(r.x.Sigma, sigma)
		if size < 1 { // straight up or down: the ends have a depth, but on the way to a device nobody knows it
			for k := i - 1; k <= i; k++ {
				if end := ground[k]; end != nil && k > last {
					if last < 0 || ground[last] != end { // one point alone stands there twice
						r.points = append(r.points, r.u.spot(end, end, 0, line[k].Plan()))
					}
					last = k
				}
			}
			if p == nil || q == nil {
				r.way = append(r.way, r.u.spot(p, q, 0, a))
			}
			continue
		}
		at := []float64{t}
		for _, s := range spans {
			r.length += size * (s[1] - s[0])
			at = append(at, s[0], s[1])
		}
		for _, end := range []float64{0, 1} { // a point beside it may lie in it
			if r.u.outside(a.Add(end, way)) <= 2*sigma {
				at = append(at, end)
			}
		}
		slices.Sort(at)
		whys := map[string]bool{}
		for _, t := range slices.Compact(at) {
			k, end := -1, ground[i-1]
			if t*size < 1 {
				k = i - 1
			} else if (1-t)*size < 1 {
				k, end = i, ground[i]
			}
			if k >= 0 && end != nil {
				if k > last {
					r.points, last = append(r.points, r.u.spot(end, end, 0, line[k].Plan())), k
				}
				continue
			}
			spot := r.u.spot(p, q, t, a.Add(t, way))
			if spot.Unknown == "" || !whys[spot.Unknown] { // one place is enough for a reason
				r.way, whys[spot.Unknown] = append(r.way, spot), true
			}
		}
		if p != nil && q != nil && p.StepAfter && !whys[unevenWay] { // both ends say nothing about it
			r.way = append(r.way, r.u.spot(p, q, 0.5, a.Add(0.5, way)))
		}
	}
}

// nearest is where the way from a to b comes closest to the outline, as a share of it, and how far that is.
func (u *under) nearest(a, b plane.P2) (at, away float64) {
	way := b.Sub(a)
	size := way.Dot(way)
	if spans := (plane.Area{u.ring}).Covered(a, b); len(spans) > 0 {
		return spans[0][0], 0
	}
	at, away = 0, u.outside(a)
	if far := u.outside(b); far < away {
		at, away = 1, far
	}
	for _, c := range u.ring {
		if size < 1 {
			break
		}
		t := min(1, max(0, c.Sub(a).Dot(way)/size))
		if far := plane.Dist(a.Add(t, way), c); far < away {
			at, away = t, far
		}
	}
	return at, away
}

// list keeps the points, and of the ways between them the places where the line comes highest and every reason why a depth
// is not known.
func (r *reach) list() {
	x := r.x
	x.Points = r.points
	everywhere := slices.Concat(r.points, r.way)
	higher := func(value func(Spot) *float64) {
		var best *Spot
		for i, s := range everywhere {
			if v := value(s); v != nil && (best == nil || *v < *value(*best)) {
				best = &everywhere[i]
			}
		}
		if best != nil && best.At == "" && !slices.ContainsFunc(x.Points, func(s Spot) bool { return s.At == "" && *s.Place == *best.Place }) {
			x.Points = append(slices.Clip(x.Points), *best)
		}
	}
	higher(func(s Spot) *float64 { return s.Below })
	higher(func(s Spot) *float64 { return s.Depth })
	for _, s := range r.way {
		if s.Unknown != "" && !slices.ContainsFunc(x.Points, func(o Spot) bool { return o.Place != nil && *o.Place == *s.Place }) {
			x.Points = append(slices.Clip(x.Points), s)
		}
	}
	all := *x
	all.Points = everywhere
	x.Layers = r.u.verdict(all)
	if len(x.Points) > mostSpots {
		x.More = len(x.Points) - mostSpots
		kept := slices.Clone(x.Points)
		slices.SortStableFunc(kept, func(a, b Spot) int { return cmp.Compare(a.height(), b.height()) })
		x.Points = kept[:mostSpots]
	}
}

// height is what comes first in a list that is too long: what may be reached, then what lies highest.
func (s Spot) height() float64 {
	switch {
	case s.Layers == Yes:
		return math.Inf(-1)
	case s.Below != nil:
		return *s.Below
	case s.Depth != nil:
		return *s.Depth
	}
	return math.Inf(1)
}

// verdict is the answer for all of something: one place that is reached is enough for yes, and no takes a course that is
// known all the way.
func (u *under) verdict(x Below) string {
	is := func(answer string) bool {
		return slices.ContainsFunc(x.Points, func(s Spot) bool { return s.Layers == answer })
	}
	switch {
	case is(Yes):
		return Yes
	case len(x.Points) == 0 || is(Unsaid) || x.Unknown != nil:
		return Unsaid
	}
	return No
}

// spot is what is known on the way from one point to the next, t of the way along; at a point both are the same.
func (u *under) spot(p, q *geometry.Ground, t float64, at plane.P2) Spot {
	s := Spot{Layers: Unsaid}
	one := p == q
	if one {
		s.At = p.Point
	} else {
		s.Place = new(at.Round())
		for _, end := range []*geometry.Ground{p, q} {
			if end != nil {
				s.Between = append(s.Between, end.Point)
			}
		}
		if p == nil || q == nil {
			s.Unknown = fromDevice
			return s
		}
		if p.StepAfter {
			s.Unknown = unevenWay
			return s
		}
	}
	if deep := onTheWay(depthOf(p), depthOf(q), t); deep != nil {
		s.Depth, s.Sigma, s.Source = deep.Value, deep.Sigma, deep.Provenance
	}
	below := onTheWay(u.below(p), u.below(q), t)
	if below == nil {
		switch {
		case s.Depth == nil && one:
			s.Unknown = noDepth
		case s.Depth == nil:
			s.Unknown = noDepths
		case u.on.Level == nil:
			s.Unknown = noSurface
		case one:
			s.Unknown = noGround
		default:
			s.Unknown = noGrounds
		}
		return s
	}
	s.Below, s.BelowSigma, s.BelowSource = new(math.Round(*below.Value)), below.Sigma, below.Provenance
	s.Layers = u.reached(below)
	return s
}

// below is how far something lies below the planned surface at a point, also at one beside it: there the surface is taken
// further, so that the way between two points can be told.
func (u *under) below(g *geometry.Ground) *geometry.Quantity {
	if p := g.Planned; p != nil && p.Area == u.on.ID && p.Depth != nil {
		return &geometry.Quantity{Value: p.Depth, Sigma: p.DepthSigma, Provenance: p.DepthProvenance, Determined: true}
	}
	at, ok := u.points[g.Point]
	lies := g.Lies()
	if !ok || lies == nil || u.on.Level == nil {
		return nil
	}
	result := *lies
	result.Value = new(math.Round((u.on.Level.Z(at)-*lies.Value)*10) / 10)
	if from := u.on.From; from != nil {
		result.Provenance = observation.Weakest(lies.Provenance, from.Provenance)
		result.Sigma = new(math.Round(math.Hypot(*lies.Sigma, *from.Sigma)*10) / 10)
	}
	return &result
}

// reached compares the layers with something below the surface. What is only assumed can warn, but it never clears. Neither
// can two values that differ by less than twice their uncertainty.
func (u *under) reached(below *geometry.Quantity) string {
	if u.on.Thickness == nil || u.on.Thickness.Value == nil || below.Sigma == nil {
		return Unsaid
	}
	sigma := *below.Sigma
	if s := u.on.Thickness.Sigma; s != nil {
		sigma = math.Hypot(sigma, *s)
	}
	switch over := *below.Value - *u.on.Thickness.Value; {
	case over+2*sigma <= 0:
		return Yes
	case over-2*sigma > 0 && below.Provenance != observation.Assumed:
		return No
	}
	return Unsaid
}
