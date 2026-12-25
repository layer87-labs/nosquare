package plot

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	roughSlack  = 100.0 // mm the house may stick out: the width of a plot between two houses is seldom known better
	roughSigma  = 1000.0
	roughShare  = 0.1       // of the longer side: how far a corner of a guessed rectangle may well be off
	longestSide = 1_000_000 // mm
	leastSide   = 1000.0
	beyond      = 1000.0 // mm outside a guessed edge, where a known point speaks against it
)

// Rough is what people know about a plot that nobody has measured.
type Rough struct {
	Area   float64   // m²
	Width  float64   // mm along the street
	Street float64   // mm from the wall to the edge at the street
	Wall   [2]string // the corners of the house at the ends of the wall that faces the street
	// Left is how far the house stands from the left edge as seen from the street. Without it the house stands in the middle.
	Left *float64
	// Replace is the word that a boundary that is there may go.
	Replace bool
	Note    string // kept with every corner
}

// Proposal is the rectangle that follows from it, and how. Lengths are mm; left and right are as seen from the street.
type Proposal struct {
	Area    float64            `json:"area_m2"`
	Width   float64            `json:"width"`
	Depth   float64            `json:"depth"` // area divided by width
	Street  float64            `json:"street"`
	House   [2]float64         `json:"house"` // along the street, and from the wall to its back
	Behind  float64            `json:"behind"`
	Left    float64            `json:"left"`
	Right   float64            `json:"right"`
	Middle  bool               `json:"middle,omitempty"` // nobody has said where the house stands between the two sides
	Sigma   float64            `json:"sigma"`            // of a corner
	Corners [4]geometry.Point2 `json:"corners"`          // left and right at the street, then right and left at the back
	Points  [4]string          `json:"points"`           // their ids
	Names   [4]string          `json:"names"`
	Before  []string           `json:"before,omitempty"`  // labels of the boundary that goes
	Stay    bool               `json:"stay,omitempty"`    // its points stay, and the corners are new ones
	Outside []string           `json:"outside,omitempty"` // known points of the plot that lie clearly beyond it
}

// Propose makes the boundary a rectangle beside the wall that faces the street. That is a guess, and every corner is
// recorded as one: whoever measures it later replaces it.
func (c *Change) Propose(r Rough) (*Proposal, error) {
	within := func(v, least, most float64) bool { return v >= least && v <= most }
	switch {
	case !within(r.Area, 10, 1e6):
		return nil, fault.New(fault.Usage, "", "the area of a plot is between 10 and 1 000 000 m²")
	case !within(r.Width, leastSide, longestSide):
		return nil, fault.New(fault.Usage, "", "the width of a plot is between 1 m and 1 km")
	case !within(r.Street, 0, longestSide):
		return nil, fault.New(fault.Usage, "", "the distance from the house to the street is between 0 and 1 km")
	case r.Left != nil && !within(*r.Left, 0, longestSide):
		return nil, fault.New(fault.Usage, "", "the distance from the house to the side is between 0 and 1 km")
	}
	house, corners := House(c.g)
	if len(house) == 0 {
		return nil, fault.New(fault.Usage, "", "the outline of the house is not known yet")
	}
	ends, err := c.find(r.Wall[:])
	if err != nil {
		return nil, err
	}
	side := Outwards(c.g, ends[0], ends[1])
	if side == 0 {
		return nil, fault.New(fault.Usage, strings.Join(r.Wall[:], ", "), "this is no wall of the house from one corner to the next")
	}
	at := func(id string) plane.P2 {
		return corners[slices.IndexFunc(corners, func(k Corner) bool { return k.Point == id })].At
	}
	from := at(ends[0])
	along := plane.Unit(from, at(ends[1]))
	out := plane.P2{}.Add(side, plane.Left(along)) // towards the street
	right := plane.Left(out)                       // as seen from there
	low, high := plane.P2{math.Inf(1), math.Inf(1)}, plane.P2{math.Inf(-1), math.Inf(-1)}
	for _, ring := range house {
		for _, p := range ring {
			for i, v := range [2]float64{p.Sub(from).Dot(right), p.Sub(from).Dot(out)} {
				low[i], high[i] = min(low[i], v), max(high[i], v)
			}
		}
	}
	p := &Proposal{Area: r.Area, Width: r.Width, Depth: math.Round(r.Area * 1e6 / r.Width), Street: r.Street,
		House: [2]float64{math.Round(high[0] - low[0]), math.Round(-low[1])}, Middle: r.Left == nil}
	p.Sigma = math.Round(max(roughSigma, roughShare*max(p.Width, p.Depth))/100) * 100
	if p.Depth < leastSide || p.Depth > longestSide {
		return nil, fault.New(fault.Usage, "", "%s m² with a width of %s make a plot %s deep: one of the two is wrong", short(r.Area), inMetres(p.Width), inMetres(p.Depth))
	}
	free := p.Width - p.House[0]
	if p.Left = math.Round(free / 2); r.Left != nil {
		p.Left = *r.Left
	}
	left := math.Round(low[0] - p.Left)
	p.Right, p.Behind = free-p.Left, math.Round(p.Depth-p.Street+low[1])
	switch {
	case free < -roughSlack:
		return nil, fault.New(fault.Usage, "", "the house does not fit: it is %s wide along the street, the plot %s", inMetres(p.House[0]), inMetres(p.Width))
	case p.Right < -roughSlack:
		return nil, fault.New(fault.Usage, "", "the house does not fit: %s to the left and %s of house are more than the %s of the plot", inMetres(p.Left), inMetres(p.House[0]), inMetres(p.Width))
	case high[1]-p.Street > roughSlack:
		return nil, fault.New(fault.Usage, "", "the house does not fit: another part of it stands %s further out than this wall, the street is only %s away", inMetres(high[1]), inMetres(p.Street))
	case p.Behind < -roughSlack:
		return nil, fault.New(fault.Usage, "", "the house does not fit: %s m² with a width of %s make a plot %s deep, but the distance to the street and the house already need %s",
			short(r.Area), inMetres(p.Width), inMetres(p.Depth), inMetres(p.Street-low[1]))
	}
	p.Left, p.Right, p.Behind = max(p.Left, 0), max(p.Right, 0), max(p.Behind, 0)
	if err := c.replaced(r.Replace, p); err != nil {
		return nil, err
	}
	again := c.guessed() // the corners of the last guess move, nobody needs eight of them
	p.Stay = again == nil && len(p.Before) > 0
	for i, place := range [4][2]float64{{left, p.Street}, {left + p.Width, p.Street}, {left + p.Width, p.Street - p.Depth}, {left, p.Street - p.Depth}} {
		corner := from.Add(place[0], right).Add(place[1], out)
		p.Corners[i] = corner.Round()
		if again != nil {
			p.Points[i], p.Names[i] = again[i], c.Places.Label(again[i])
		} else {
			p.Names[i] = c.unnamed("S" + strconv.Itoa(i+1))
			if p.Points[i], _, err = c.Point(p.Names[i], "", nil); err != nil {
				return nil, err
			}
		}
		c.guess(p.Points[i], ends, corner.Sub(from), along, p.Sigma, r.Note)
	}
	for _, x := range c.g.Points {
		if x.X != nil && x.Y != nil && c.b.Outside(x.ID) && !slices.Contains(p.Points[:], x.ID) {
			here := geometry.Point2{*x.X, *x.Y}
			if ring := plane.Ring(p.Corners[:]); !ring.Contains(here) {
				if _, away := ring.Nearest(here); away > beyond {
					p.Outside = append(p.Outside, c.Places.Label(x.ID))
				}
			}
		}
	}
	return p, c.Boundary(p.Points[:])
}

// HouseBeyond reports whether the boundary leaves out a part of the house. That can be right, for a house on two plots, but
// mostly a wrong point is in it.
func HouseBeyond(g *geometry.Geometry) bool {
	if g.Site == nil || g.Site.Boundary == nil {
		return false
	}
	ring := plane.PlanRing(g.Site.Boundary.Ring)
	beyond := func(p plane.P2, r plane.Ring, inside bool) bool {
		_, away := r.Nearest(p)
		return r.Contains(p) == inside && away > roughSlack
	}
	house, _ := House(g)
	return slices.ContainsFunc(house, func(part plane.Ring) bool {
		return slices.ContainsFunc(part, func(p plane.P2) bool { return beyond(p, ring, false) }) ||
			slices.ContainsFunc(ring, func(p plane.P2) bool { return beyond(p, part, true) })
	})
}

// replaced refuses to put a guess in the place of a boundary unless somebody has agreed to that.
func (c *Change) replaced(agreed bool, p *Proposal) error {
	measured := false
	for _, id := range c.boundary() {
		p.Before = append(p.Before, c.Places.Label(id))
		measured = measured || !c.loose(id)
	}
	if len(p.Before) == 0 || agreed {
		return nil
	}
	if measured {
		return fault.New(fault.Exists, strings.Join(p.Before, ", "), "the plot has a boundary already, with corners that are not guessed: say that the guess is to replace it")
	}
	return fault.New(fault.Exists, strings.Join(p.Before, ", "), "the plot has a boundary already: say that the guess is to replace it")
}

func (c *Change) boundary() (ids []string) {
	for _, x := range itemsOf(c.root.Get("plot"), "boundary") {
		ids = append(ids, x.Text)
	}
	return ids
}

// guessed returns the corners of a boundary that was only proposed, nil for every other one.
func (c *Change) guessed() []string {
	ids := c.boundary()
	if len(ids) != 4 || slices.ContainsFunc(ids, func(id string) bool { return !c.loose(id) }) {
		return nil
	}
	return ids
}

// loose reports whether the place of a point rests on one guess like those of Propose alone.
func (c *Change) loose(id string) bool {
	guesses := 0
	for _, o := range c.b.Rows() {
		if o.Kind == observation.LevelTransfer || !slices.Contains(o.Mentioned(), id) {
			continue
		}
		if o.Kind != observation.Offset || o.At != id || o.Provenance() != observation.Assumed {
			return false
		}
		guesses++
	}
	return guesses == 1 && c.b.Outside(id)
}

func (c *Change) guess(point string, wall []string, from, along plane.P2, sigma float64, note string) {
	row := &canon.Node{Kind: canon.Map}
	row.Set("kind", canon.NewString(string(observation.Offset)))
	row.Set("at", canon.NewString(point))
	row.Set("chord", texts(wall))
	row.Set("along", canon.NewNumber(math.Round(from.Dot(along))))
	row.Set("value", canon.NewNumber(math.Round(from.Dot(plane.Left(along)))))
	row.Set("sigma", canon.NewNumber(sigma))
	if note != "" {
		row.Set("note", canon.NewString(note))
	}
	c.signed(row, "assumption", func(o *observation.Observation) bool {
		return o.Kind == observation.Offset && o.At == point && o.Provenance() == observation.Assumed
	})
}

// Wall is an outside wall of the house from one corner to the next, as somebody names it.
type Wall struct {
	From   string  `json:"from"` // marks of the corners
	To     string  `json:"to"`
	Length float64 `json:"length"`
}

const shortestWall = 1000.0 // mm: no smaller piece is the side towards a street

// Walls lists the outside walls, clockwise.
func Walls(g *geometry.Geometry) []Wall {
	house, corners := House(g)
	walls := []Wall{}
	for _, ring := range house {
		var own []Corner
		for _, k := range corners {
			if slices.Contains(ring, k.At) {
				own = append(own, k)
			}
		}
		for i, a := range own {
			b := own[(i+1)%len(own)]
			if length := plane.Dist(a.At, b.At); length >= shortestWall && Outwards(g, a.Point, b.Point) != 0 {
				walls = append(walls, Wall{a.Mark, b.Mark, math.Round(length)})
			}
		}
	}
	return walls
}

// GuessedBoundary reports whether the boundary of a plot rests on guesses alone.
func GuessedBoundary(b *building.Building) bool {
	if b.Plot == nil || len(b.Plot.Boundary) == 0 {
		return false
	}
	c := &Change{b: b}
	return !slices.ContainsFunc(b.Plot.Boundary, func(id string) bool { return !c.loose(id) })
}

func inMetres(mm float64) i18n.Number {
	return i18n.Number(strconv.FormatFloat(mm/1000, 'f', 2, 64) + " m")
}

func short(v float64) i18n.Number { return i18n.Number(strconv.FormatFloat(v, 'f', -1, 64)) }
