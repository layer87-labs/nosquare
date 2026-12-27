package survey

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
)

// The ground around the house, typed in by hand: its height at points and house corners, walls and banks between two
// levels, surfaces with a wanted fall, steps and inspection shafts.

const (
	ToolSlope     = "slope_page"
	ToolSlopeForm = "slope_form"

	SlopeGround = "ground"
	SlopeStep   = "step"
	SlopeFall   = "fall"
	SlopeBuilt  = "built"
	SlopeRemove = "remove"
	SlopeLevel  = "level"  // the ground is as high on both sides of a garden wall
	SlopeUneven = "uneven" // it is not, or nobody knows
	SlopeStairs = "stairs"
	SlopeCount  = "count" // how many steps there are
	SlopeShaft  = "shaft"
	SlopeCover  = "cover" // how high the cover of a shaft lies

	slopeListed = 400 // points, areas and steps on the page, each
)

// SlopePage is what the page about the ground shows.
type SlopePage struct {
	Floor    string        `json:"floor"` // the storey whose floor the heights count from
	House    []plane.Ring  `json:"house"`
	Boundary plane.Ring    `json:"boundary,omitempty"`
	Plot     SlopeAbout    `json:"plot"`
	Points   []SlopePoint  `json:"points"`
	Areas    []SlopeArea   `json:"areas"`
	Steps    []SlopeEdge   `json:"steps"`
	Stairs   []SlopeFlight `json:"stairs"`
	Shafts   []SlopeShafts `json:"shafts"`
	More     bool          `json:"more,omitempty"` // there are too many to list all
}

// SlopePoint is a point of the plot or an outer corner of the house.
type SlopePoint struct {
	ID     string                 `json:"id"`
	Label  string                 `json:"label"`
	At     geometry.Point2        `json:"at"`
	Corner bool                   `json:"corner,omitempty"`
	Below  *float64               `json:"below,omitempty"` // mm the ground lies below the floor, when that was measured directly
	Source observation.Provenance `json:"source,omitempty"`
}

// SlopeArea is a driveway, path, terrace or row of parking spaces.
type SlopeArea struct {
	Object
	Ring   plane.Ring         `json:"ring"`
	State  building.State     `json:"state"`
	Points []string           `json:"points"`
	Fall   *geometry.AreaFall `json:"fall,omitempty"`
	From   string             `json:"from,omitempty"` // labels of the points it falls from and to
	To     string             `json:"to,omitempty"`
	// Upper and Lower are what lies at the two ends of the wanted fall, when one of them is a point that was only worked out.
	// Both are missing when nothing tells the ends apart. From and To are empty then.
	Upper *SlopeSide `json:"upper,omitempty"`
	Lower *SlopeSide `json:"lower,omitempty"`
	// Corners counts the points that were only worked out for this planned surface; they are not among the points of the page.
	Corners int `json:"corners,omitempty"`
}

const (
	SideHouse    = "house"
	SideBoundary = "boundary" // between the two points in the name
	SideThing    = "thing"    // a gate, a building
	SideNear     = "near"     // the nearest point that has a name
)

// SlopeSide is something a person recognises at the end of a surface.
type SlopeSide struct {
	What string `json:"what"`
	Name string `json:"name,omitempty"`
}

// SlopeEdge is a wall or bank between two levels.
type SlopeEdge struct {
	Object
	Type   string         `json:"type"`
	State  building.State `json:"state"`
	Top    plane.Ring     `json:"top"`
	Foot   plane.Ring     `json:"foot"`
	Open   bool           `json:"open,omitempty"`   // its foot was not recorded
	Level  bool           `json:"level,omitempty"`  // a garden wall with the same ground on both sides
	Denied bool           `json:"denied,omitempty"` // that is said, but measured heights differ
	Height *float64       `json:"height,omitempty"` // halfway along
	Ends   []SlopeEnd     `json:"ends,omitempty"`   // both ends of the top
}

// SlopeEnd is the height of a bank or wall at one end of its top.
type SlopeEnd struct {
	Point  string  `json:"point"` // its label
	Height float64 `json:"height"`
}

// SlopeFlight is a flight of steps outside.
type SlopeFlight struct {
	Object
	State  building.State `json:"state"`
	Ring   plane.Ring     `json:"ring"`
	Count  *float64       `json:"count,omitempty"`
	Source string         `json:"source,omitempty"` // of the count; empty: nobody has said
	Rise   *float64       `json:"rise,omitempty"`   // mm, of one step
	Wrong  bool           `json:"wrong,omitempty"`  // upside down, or a number that cannot be
	Old    string         `json:"old,omitempty"`    // name of the steps that go when these planned ones are built
}

// SlopeShafts is one inspection shaft.
type SlopeShafts struct {
	Object
	State  building.State         `json:"state"`
	At     geometry.Point2        `json:"at"`
	Point  string                 `json:"point"`           // its label
	Water  string                 `json:"water,omitempty"` // name of the type of its system
	Above  *float64               `json:"above,omitempty"` // mm its cover lies above the ground
	Source observation.Provenance `json:"source,omitempty"`
	Below  *float64               `json:"below,omitempty"` // mm its cover lies below the floor, when the ground was measured there
	Ends   bool                   `json:"ends,omitempty"`  // lines end at it
	Old    string                 `json:"old,omitempty"`   // name of the shaft that goes when this planned one is built
	Moved  int                    `json:"moved,omitempty"` // lines that still end at a removed shaft at this point
}

// SlopeArgs are what one form of the page sends. Lengths are mm.
type SlopeArgs struct {
	Do      string   `json:"do"`
	Source  string   `json:"source,omitempty"` // survey, plan or assumption
	Point   string   `json:"point,omitempty"`  // SlopeGround
	Below   *float64 `json:"below,omitempty"`  // of the floor, also the height of a new surface at From
	Kind    string   `json:"kind,omitempty"`   // SlopeStep: wall or bank
	Name    string   `json:"name,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
	House   bool     `json:"house,omitempty"` // the lower ground is on the side of the house
	Away    float64  `json:"away,omitempty"`
	Down    float64  `json:"down,omitempty"`
	DownTo  *float64 `json:"down_to,omitempty"` // at To, when it differs
	Lower   bool     `json:"lower,omitempty"`   // From and To are the lower edge
	Pitch   string   `json:"pitch,omitempty"`   // 35 % or 20°, of a bank: Away or Down is missing then and gets computed
	Planned bool     `json:"planned,omitempty"`
	Area    string   `json:"area,omitempty"`
	Percent float64  `json:"percent,omitempty"`
	Day     string   `json:"day,omitempty"`
	// Measured says for SlopeBuilt when something was measured there on that day: before or after the work,
	// with the mark of the values, or both.
	Measured string   `json:"measured,omitempty"`
	High     string   `json:"high,omitempty"` // SlopeStairs: the upper edge; From and To are the lower one
	HighTo   string   `json:"high_to,omitempty"`
	Count    *float64 `json:"count,omitempty"`
	Water    string   `json:"water,omitempty"` // SlopeShaft: waste, rain or any
	Above    *float64 `json:"above,omitempty"` // of a cover above the ground
	// Points are the names of the corners for SlopePlot, one after the other.
	Points []string    `json:"points,omitempty"`
	Rough  *SlopeGuess `json:"rough,omitempty"`
}

var slopedAreas = []string{"site:driveway", "site:path", "site:terrace", geometry.ParkingType}

func (j *job) slopePage(now *state) (*Result, error) {
	g, places := now.result.Geometry, plot.NewPlaces(now.result.Geometry)
	names := &objectNames{now: now, lang: j.Input.Tool.Language}
	house, corners := plot.House(g)
	page := SlopePage{House: house, Points: []SlopePoint{}, Areas: []SlopeArea{}, Steps: []SlopeEdge{}, Stairs: []SlopeFlight{}, Shafts: []SlopeShafts{}, Floor: plot.GroundStorey(now.b)}
	if s := now.b.Storey(page.Floor); s != nil {
		page.Floor = names.of(s.Named, "", s.ID)
	}
	heights := groundHeights(now.b, g)
	add := func(id, label string, at geometry.Point2, corner bool) {
		if len(page.Points) == slopeListed {
			page.More = true
			return
		}
		p := SlopePoint{ID: id, Label: harmlessText(label), At: at, Corner: corner}
		if x, ok := heights[id]; ok {
			below := -x.up
			p.Below, p.Source = &below, x.source
		}
		page.Points = append(page.Points, p)
	}
	for _, c := range corners {
		if now.b.GroundCorner(c.Point) {
			add(c.Point, c.Mark, c.At, true)
		}
	}
	worked, err := plot.WorkedOut(now.b, g)
	if err != nil {
		return nil, err
	}
	for _, p := range g.Points {
		if now.b.Outside(p.ID) && p.X != nil && p.Y != nil && worked[p.ID] == "" {
			add(p.ID, places.Label(p.ID), geometry.Point2{*p.X, *p.Y}, false)
		}
	}
	if err := j.slopeAbout(now, &page, places); err != nil {
		return nil, err
	}
	j.slopeShafts(now, &page, names, places, heights)
	if g.Site == nil {
		return answeredWith(page, visibleJSON)
	}
	if b := g.Site.Boundary; b != nil {
		page.Boundary = plane.PlanRing(b.Ring)
	}
	for _, a := range g.Site.Areas {
		if a.State == building.Removed || !slices.Contains(slopedAreas, a.Type) {
			continue
		}
		if len(page.Areas) == slopeListed {
			page.More = true
			break
		}
		x := SlopeArea{Object: Object{a.ID, names.of(a.Named, a.Type, a.ID)}, Ring: plane.PlanRing(a.Ring), State: a.State, Points: a.Points, Fall: a.Fall}
		if e := now.b.Element(a.ID); e != nil && e.Grade != nil {
			x.From, x.To = harmlessText(places.Label(e.Grade.From)), harmlessText(places.Label(e.Grade.To))
			if worked[e.Grade.From] != "" || worked[e.Grade.To] != "" {
				x.Upper, x.Lower = endsOf(now, names, &page, e.Grade)
				x.From, x.To = "", ""
			}
		}
		for _, of := range worked {
			if of == a.ID {
				x.Corners++
			}
		}
		if a.Fall != nil && !a.Fall.Wanted && a.Fall.Direction != nil {
			x.From, x.To = fallsBetween(g, places, a)
		}
		page.Areas = append(page.Areas, x)
	}
	for _, a := range g.Site.Areas {
		if a.State == building.Removed || a.Type != geometry.StepsType {
			continue
		}
		if len(page.Stairs) == slopeListed {
			page.More = true
			break
		}
		x := SlopeFlight{Object: Object{a.ID, names.of(a.Named, a.Type, a.ID)}, State: a.State, Ring: plane.PlanRing(a.Ring), Rise: a.Rise}
		if n := geometry.Number(a.Props[plot.StepsCount]); n > 0 {
			x.Count, x.Source = &n, now.b.PropertySources[a.ID][plot.StepsCount]
		}
		x.Wrong = stairsRise(now.b, g, a.ID) != nil ||
			slices.ContainsFunc(now.result.Report.Skipped, func(s geometry.Skipped) bool { return s.ID == a.ID && s.Rule == "steps_impossible" })
		for _, old := range plot.ReplacesSteps(now.b, now.b.Element(a.ID)) {
			x.Old = names.of(old.Named, old.Type, old.ID)
		}
		page.Stairs = append(page.Stairs, x)
	}
	edge := func(x geometry.SiteItem, top, foot []geometry.Point3, height *geometry.Quantity) {
		entry := now.b.Element(x.ID)
		if x.State == building.Removed || entry == nil || len(entry.Foot) == 0 && x.Type != geometry.BankType && x.Type != geometry.WallType {
			return
		}
		if len(page.Steps) == slopeListed {
			page.More = true
			return
		}
		e := SlopeEdge{Object: Object{x.ID, names.of(x.Named, x.Type, x.ID)}, Type: x.Type, State: x.State, Top: plane.PlanRing(top), Foot: plane.PlanRing(foot), Open: len(entry.Foot) == 0}
		e.Level, _ = entry.Props["site.level"].(bool)
		counts, _ := x.Props["site.level"].(bool)
		e.Denied = e.Level && !counts
		if height != nil {
			e.Height = height.Value
			drops := geometry.Drops(top, foot)
			for i, id := range []string{entry.Line[0], entry.Line[len(entry.Line)-1]} {
				e.Ends = append(e.Ends, SlopeEnd{harmlessText(places.Label(id)), math.Round(drops[i].Height)})
			}
		}
		page.Steps = append(page.Steps, e)
	}
	for _, x := range g.Site.Barriers {
		edge(x.SiteItem, x.Line, x.Foot, stepHeight(x))
	}
	for _, x := range g.Site.Banks {
		edge(x.SiteItem, x.Top, x.Foot, x.Height)
	}
	return answeredWith(page, visibleJSON)
}

func (j *job) slopeShafts(now *state, page *SlopePage, names *objectNames, places *plot.Places, heights map[string]groundHeight) {
	renewed := plot.NewGround(now.b, now.result.Geometry)
	for _, s := range now.result.Geometry.Systems {
		for _, n := range s.Nodes {
			if n.Type != geometry.ChamberType || n.State == building.Removed || n.Ground == nil {
				continue
			}
			if len(page.Shafts) == slopeListed {
				page.More = true
				return
			}
			x := SlopeShafts{Object: Object{n.ID, names.of(n.Named, n.Type, n.ID)}, State: n.State, At: n.Position.Plan(),
				Point: harmlessText(places.Label(n.Ground.Point)), Ends: plot.Connected(now.b, n.ID)}
			x.Water = names.of(building.Named{}, s.Type, s.Type)
			for _, old := range plot.Replaces(now.b, now.b.Node(n.ID)) {
				x.Old = names.of(old.Named, old.Type, old.ID)
			}
			x.Moved = leftAt(now.b, n)
			for _, o := range slices.Backward(now.b.Rows()) {
				if o.Kind == observation.Dimension && o.Target.ID == n.ID && (o.Param == "height_above_ground" || o.Param == "depth") {
					if outdated(renewed, n.Ground.Point, o) {
						break
					}
					above := o.Value.Number()
					if o.Param == "depth" {
						above = -above
					}
					x.Above, x.Source = &above, o.Provenance()
					if ground, ok := heights[n.Ground.Point]; ok {
						below := -ground.up - above
						x.Below = &below
					}
					break
				}
			}
			page.Shafts = append(page.Shafts, x)
		}
	}
}

// leftAt counts the lines that still end at a shaft that a new one has replaced.
func leftAt(b *building.Building, n *geometry.Node) (count int) {
	if n.State != building.Existing {
		return 0
	}
	for _, s := range b.Systems {
		for _, x := range s.Segments {
			if x.State != building.Removed && slices.ContainsFunc([]string{x.From, x.To}, func(port string) bool {
				id, _, _ := strings.Cut(port, "/")
				old := b.Node(id)
				return old != nil && old.Type == geometry.ChamberType && old.State == building.Removed && old.Placement != nil && old.Placement.Host.Point == n.Ground.Point
			}) {
				count++
			}
		}
	}
	return count
}

// outdated reports whether something was measured from ground that is no longer there.
func outdated(renewed func(string) []string, point string, o *observation.Observation) bool {
	return slices.ContainsFunc(renewed(point), func(day string) bool { return geometry.MeasuredBefore(o.Time, day) })
}

// endsOf names what lies at the two ends of a wanted fall: the house, a gate, a building or a side of the boundary close
// by, otherwise the nearest point with a name.
func endsOf(now *state, names *objectNames, page *SlopePage, grade *building.Grade) (upper, lower *SlopeSide) {
	const close = 1000.0 // mm
	g, places := now.result.Geometry, plot.NewPlaces(now.result.Geometry)
	at := func(id string) (geometry.Point2, bool) {
		for _, p := range g.Points {
			if p.ID == id && p.X != nil && p.Y != nil {
				return geometry.Point2{*p.X, *p.Y}, true
			}
		}
		return geometry.Point2{}, false
	}
	side := func(p geometry.Point2) *SlopeSide {
		least, best := close, (*SlopeSide)(nil)
		look := func(away float64, what, name string) {
			if away < least {
				least, best = away, &SlopeSide{what, name}
			}
		}
		for _, x := range g.Site.Barriers { // a gate goes before the boundary it stands on
			if x.State == building.Existing && x.Type == geometry.GateType && len(x.Line) > 1 {
				look(plane.SegmentDistance(p, x.Line[0].Plan(), x.Line[len(x.Line)-1].Plan()), SideThing, names.of(x.Named, x.Type, x.ID))
			}
		}
		if best != nil {
			return best
		}
		for _, ring := range page.House {
			_, away := ring.Nearest(p)
			look(away, SideHouse, "")
		}
		for _, x := range g.Site.Objects {
			if x.State == building.Existing && x.Type == "site:outbuilding" && len(x.Ring) > 2 {
				_, away := plane.PlanRing(x.Ring).Nearest(p)
				look(away, SideThing, names.of(x.Named, x.Type, x.ID))
			}
		}
		if b := g.Site.Boundary; b != nil && len(b.Points) == len(b.Ring) {
			for i := range b.Ring {
				n := (i + 1) % len(b.Ring)
				look(plane.SegmentDistance(p, b.Ring[i].Plan(), b.Ring[n].Plan()), SideBoundary, harmlessText(places.Label(b.Points[i])+"–"+places.Label(b.Points[n])))
			}
		}
		return best
	}
	near := func(p geometry.Point2) *SlopeSide {
		least, best := math.Inf(1), (*SlopeSide)(nil)
		for _, x := range page.Points {
			if away := plane.Dist(p, x.At); away < least {
				least, best = away, &SlopeSide{SideNear, x.Label}
			}
		}
		return best
	}
	from, hasFrom := at(grade.From)
	to, hasTo := at(grade.To)
	if !hasFrom || !hasTo {
		return nil, nil
	}
	if upper, lower = side(from), side(to); upper == nil {
		upper = near(from)
	}
	if lower == nil {
		lower = near(to)
	}
	if upper == nil || lower == nil || *upper == *lower {
		return nil, nil // the page says how much it falls, and shows the surface
	}
	return upper, lower
}

// fallsBetween names the corners of an area at the upper and at the lower end of its fall.
func fallsBetween(g *geometry.Geometry, places *plot.Places, a *geometry.SiteArea) (from, to string) {
	type corner struct {
		label string
		down  float64
	}
	var all []corner
	low, high := math.Inf(1), math.Inf(-1)
	for _, p := range g.Points {
		if p.X != nil && p.Y != nil && slices.Contains(a.Points, p.ID) {
			down := geometry.Point2{*p.X, *p.Y}.Dot(*a.Fall.Direction)
			all = append(all, corner{harmlessText(places.Label(p.ID)), down})
			low, high = min(low, down), max(high, down)
		}
	}
	var upper, lower []string
	for _, c := range all { // the corners of one end may lie a little apart
		if c.down <= low+(high-low)/5 {
			upper = append(upper, c.label)
		} else if c.down >= high-(high-low)/5 {
			lower = append(lower, c.label)
		}
	}
	return strings.Join(upper, "/"), strings.Join(lower, "/")
}

type groundHeight struct {
	up     float64 // mm above the floor of the ground storey
	source observation.Provenance
}

// groundHeights follows the measured heights from the floor to the points, also from one point to the next like from the
// top of a wall to its foot. The latest measurement counts, and none of ground that is no longer there.
func groundHeights(b *building.Building, g *geometry.Geometry) map[string]groundHeight {
	renewed := plot.NewGround(b, g)
	floor := plot.GroundStorey(b)
	outside := func(id string) bool { return b.Outside(id) || b.GroundCorner(id) }
	known := map[string]groundHeight{floor: {source: observation.Survey}}
	for grown := true; grown; {
		grown = false
		for _, direct := range []bool{true, false} {
			for _, o := range slices.Backward(b.Rows()) {
				if o.Kind != observation.LevelTransfer || direct != (o.From == floor || o.To == floor) || outdated(renewed, o.From, o) || outdated(renewed, o.To, o) {
					continue
				}
				from, there := known[o.From]
				to, here := known[o.To]
				switch up := o.Value.Number(); {
				case there && !here && outside(o.To):
					known[o.To] = groundHeight{from.up + up, observation.Weakest(from.source, o.Provenance())}
				case here && !there && outside(o.From):
					known[o.From] = groundHeight{to.up - up, observation.Weakest(to.source, o.Provenance())}
				default:
					continue
				}
				grown = true
			}
		}
	}
	return known
}

// stepHeight is how far the ground behind a wall lies above that in front of it, in the middle between its ends.
func stepHeight(x *geometry.Barrier) *geometry.Quantity {
	if len(x.Line) < 2 || len(x.Foot) < 2 || x.State != building.Existing {
		return nil
	}
	high := (x.Line[0][2] + x.Line[len(x.Line)-1][2] - x.Foot[0][2] - x.Foot[len(x.Foot)-1][2]) / 2
	if high = math.Round(high); high <= 0 {
		return nil
	}
	return &geometry.Quantity{Value: &high}
}

func (j *job) slopeWrite(ctx context.Context, now *state) (*Result, error) {
	var a SlopeArgs
	if err := j.Input.Tool.arguments(&a); err != nil {
		return nil, err
	}
	measured := slices.Contains([]string{SlopeGround, SlopeStep, SlopeCount, SlopeCover}, a.Do) || a.Do == SlopeStairs && a.Count != nil || a.Do == SlopeShaft && a.Above != nil
	if !measured { // nothing else has a measured value
		a.Source = "statement"
	} else if !slices.Contains([]string{"survey", "plan", "assumption"}, a.Source) {
		return nil, fault.New(fault.Usage, "source", "a value is measured, from a plan, or a guess")
	}
	origin := furniture.Origin{Source: a.Source, By: j.Input.Tool.By, Date: j.Input.Tool.day()}
	change, err := plot.Begin(now.b, now.result.Geometry, origin)
	if err != nil {
		return nil, err
	}
	measure := a.measure
	id := ""
	switch a.Do {
	case SlopeGround:
		if a.Below == nil {
			return nil, fault.New(fault.Usage, "below", "the height is missing")
		}
		_, err = change.Ground(a.Point, measure(*a.Below))
	case SlopeStep:
		id, _, err = addStep(change, now, &a)
	case SlopeFall:
		var height *float64
		if a.Below != nil {
			up := -*a.Below
			height = &up
		}
		_, err = change.Fall(a.Area, a.From, a.To, a.Percent, height)
	case SlopeBuilt:
		err = change.Built(a.Area, a.Day, a.Measured)
	case SlopeRemove:
		err = change.Drop(a.Area)
	case SlopeLevel, SlopeUneven:
		err = change.LevelWall(a.Area, a.Do == SlopeLevel)
	case SlopeStairs:
		id, err = change.Stairs(plot.Stairs{Name: a.Name, Low: [2]string{a.From, a.To}, High: [2]string{a.High, a.HighTo}, Count: a.Count, Planned: a.Planned})
	case SlopeCount:
		if a.Count == nil {
			return nil, fault.New(fault.Usage, "count", "the number of steps is missing")
		}
		err = change.Count(a.Area, *a.Count)
	case SlopeShaft:
		s := plot.Shaft{Water: a.Water, Name: a.Name, At: a.Point, Planned: a.Planned}
		if a.Above != nil {
			above := measure(*a.Above)
			s.Above = &above
		}
		_, err = change.Shaft(s)
	case SlopeCover:
		if a.Above == nil {
			return nil, fault.New(fault.Usage, "above", "the height is missing")
		}
		err = change.Cover(a.Area, measure(*a.Above))
	case SlopePlot:
		err = writePlot(change, now, &a)
	case SlopeRough:
		err = writeRough(change, &a)
	default:
		return nil, fault.New(fault.Usage, "do", "unknown action")
	}
	if err != nil {
		return nil, err
	}
	memory := storage.NewMemory(now.files)
	if _, err := change.Write(ctx, memory, j.Input.Tool.day()+"-plot"); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	if a.Do == SlopePlot {
		if err := crossed(after); err != nil {
			return nil, err
		}
	}
	if a.Do == SlopeStairs {
		if err := stairsRise(after.b, after.result.Geometry, id); err != nil {
			return nil, err
		}
	}
	if id != "" && a.Do == SlopeStep {
		house, _ := plot.House(after.result.Geometry)
		foot := append(slices.Clone(after.b.Element(id).Foot), after.b.Element(id).Line...)
		for _, p := range after.result.Geometry.Points {
			if slices.Contains(foot, p.ID) && p.X != nil && p.Y != nil && slices.ContainsFunc(house, func(r plane.Ring) bool { return r.Contains(plane.P2{*p.X, *p.Y}) }) {
				return nil, fault.New(fault.Usage, a.From, "the other edge would lie in the house: check the distance and which side is lower")
			}
		}
	}
	for _, f := range after.found {
		if a.Do == SlopeLevel && f.Rule == "level_contradicted" && slices.Contains(f.Objects, a.Area) {
			return nil, fault.New(fault.Usage, a.Area, "the measured heights on the two sides of this wall differ, so the ground is not as high on both sides")
		}
	}
	for _, f := range after.found { // it would stand there without a step in the ground
		if id != "" && slices.Contains(f.Objects, id) {
			switch f.Rule {
			case "step_height_missing":
				return nil, fault.New(fault.Usage, a.From, "enter the height of the ground at both ends of this edge first")
			case "step_impossible":
				return nil, fault.New(fault.Usage, a.From, "this wall or bank would cross another one, or its foot would not lie below it")
			}
		}
	}
	return j.changedTo(ctx, now, after, Change{NeedsConfirm: !j.Input.Tool.Confirmed})
}

// stairsRise refuses steps whose lower edge does not lie below the upper one, as far as the heights are known.
func stairsRise(b *building.Building, g *geometry.Geometry, id string) error {
	outline := b.Element(id).Outline
	if len(outline) != 4 { // from files or an AI client; which edge is the upper one nobody can tell
		return nil
	}
	heights, up := groundHeights(b, g), [2]float64{}
	for i, p := range outline {
		h, ok := heights[p]
		if !ok {
			return nil
		}
		up[i/2] += h.up
	}
	if up[0] >= up[1] {
		return fault.New(fault.Usage, id, "the lower edge has to lie below the upper one: check which is which")
	}
	return nil
}

// houseIsLeft reports on which side of a line the house stands.
func houseIsLeft(g *geometry.Geometry, places *plot.Places, from, to string) (bool, error) {
	var at [2]plane.P2
	for i, name := range []string{from, to} {
		id, err := places.Find(name)
		if err != nil {
			return false, err
		}
		k := slices.IndexFunc(g.Points, func(p *geometry.Point) bool { return p.ID == id && p.X != nil && p.Y != nil })
		if k < 0 {
			return false, fault.New(fault.Usage, name, "this point has no place yet: measure it first")
		}
		at[i] = plane.P2{*g.Points[k].X, *g.Points[k].Y}
	}
	house, _ := plot.House(g)
	if len(house) == 0 {
		return false, fault.New(fault.Usage, from, "the outline of the house is not known yet")
	}
	low, high := house[0].Bounds()
	return at[1].Sub(at[0]).Cross(plane.Mid(low, high).Sub(at[0])) > 0, nil
}
