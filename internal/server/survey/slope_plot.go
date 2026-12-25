package survey

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

// The plot on the page for the ground: its name and boundary, and a rough boundary that is shown before it is stored.

const (
	SlopePlot  = "plot"  // name and boundary
	SlopeRough = "rough" // a boundary guessed from area, width and distance to the street
)

// SlopeAbout is what the page says about the plot as a whole.
type SlopeAbout struct {
	Name     string                 `json:"name,omitempty"`
	Boundary []string               `json:"boundary,omitempty"` // labels
	Area     *float64               `json:"area,omitempty"`     // m²
	Source   observation.Provenance `json:"source,omitempty"`
	Beyond   bool                   `json:"beyond,omitempty"` // a part of the house lies outside
	Walls    []plot.Wall            `json:"walls"`
	Proposal *plot.Proposal         `json:"proposal,omitempty"` // what SlopeTry asked for
	Bank     *plot.Sloped           `json:"bank,omitempty"`     // the same
}

// SlopeTry asks the page for a rough boundary or a bank with a computed value without storing it.
type SlopeTry struct {
	Rough *SlopeGuess `json:"rough,omitempty"`
	Bank  *SlopeArgs  `json:"bank,omitempty"`
}

// SlopeGuess is what a person has typed in for a rough boundary, mm and m².
type SlopeGuess struct {
	Area    float64   `json:"area_m2"`
	Width   float64   `json:"width"`
	Street  float64   `json:"street"`
	Wall    [2]string `json:"wall"`
	Left    *float64  `json:"left,omitempty"`
	Replace bool      `json:"replace,omitempty"`
}

func (r *SlopeGuess) rough() plot.Rough {
	return plot.Rough{Area: r.Area, Width: r.Width, Street: r.Street, Wall: r.Wall, Left: r.Left, Replace: r.Replace, Note: roughNote}
}

func (j *job) slopeAbout(now *state, page *SlopePage, places *plot.Places) error {
	g := now.result.Geometry
	page.Plot.Walls, page.Plot.Beyond = plot.Walls(g), plot.HouseBeyond(g)
	if p := now.b.Plot; p != nil {
		if p.Name != nil {
			page.Plot.Name = visibleText(*p.Name)
		}
		for _, id := range p.Boundary {
			page.Plot.Boundary = append(page.Plot.Boundary, visibleText(places.Label(id)))
		}
	}
	if g.Site != nil && g.Site.Boundary != nil {
		page.Plot.Area, page.Plot.Source = g.Site.Boundary.Area.Value, observation.Provenance(g.Site.Boundary.Provenance)
	}
	var try SlopeTry
	if err := j.Input.Tool.arguments(&try); err != nil {
		return err
	}
	if try.Bank != nil {
		change, err := plot.Begin(now.b, g, furniture.Origin{Source: "assumption", Date: j.Input.Tool.day()})
		if err != nil {
			return err
		}
		_, page.Plot.Bank, err = addStep(change, now, try.Bank)
		return err
	}
	if try.Rough == nil {
		return nil
	}
	change, err := plot.Begin(now.b, g, furniture.Origin{Source: "assumption", Date: j.Input.Tool.day()})
	if err != nil {
		return err
	}
	rough := try.Rough.rough()
	rough.Replace = true // nothing is stored here; the page says what would go
	page.Plot.Proposal, err = change.Propose(rough)
	return err
}

// writePlot takes over the name and the boundary as typed in.
func writePlot(change *plot.Change, now *state, a *SlopeArgs) error {
	if err := change.Name(a.Name); err != nil {
		return err
	}
	if len(a.Points) == 0 && (now.b.Plot == nil || len(now.b.Plot.Boundary) == 0) {
		return nil
	}
	return change.Boundary(a.Points)
}

func writeRough(change *plot.Change, a *SlopeArgs) error {
	if a.Rough == nil {
		return fault.New(fault.Usage, "rough", "the values are missing")
	}
	_, err := change.Propose(a.Rough.rough())
	return err
}

// crossed refuses a boundary that cannot be one.
func crossed(after *state) error {
	for _, f := range after.found {
		if f.Rule == "boundary_impossible" {
			return fault.New(fault.Usage, "", "this boundary crosses itself: name the points one after the other around the plot")
		}
	}
	return nil
}

// Around returns what is known and the proposed corners, for the picture of a proposal. The points of a boundary that goes
// are left out.
func (p *SlopePage) Around() *SlopePage {
	view := &SlopePage{House: p.House, Steps: p.Steps}
	for _, x := range p.Points {
		if x.Corner || !slices.Contains(p.Plot.Proposal.Names[:], x.Label) && !slices.Contains(p.Plot.Proposal.Before, x.Label) {
			view.Points = append(view.Points, x)
		}
	}
	for i, at := range p.Plot.Proposal.Corners {
		view.Boundary = append(view.Boundary, at)
		if !slices.ContainsFunc(view.Points, func(x SlopePoint) bool { return math.Hypot(x.At[0]-at[0], x.At[1]-at[1]) < 1 }) {
			view.Points = append(view.Points, SlopePoint{Label: p.Plot.Proposal.Names[i], At: geometry.Point2(at)})
		}
	}
	return view
}

func (a *SlopeArgs) measure(mm float64) furniture.Measure {
	return furniture.Measure{Value: mm, Estimated: a.Source == "assumption"}
}

// addStep adds a wall or bank; one with a pitch says what was computed.
func addStep(change *plot.Change, now *state, a *SlopeArgs) (id string, sloped *plot.Sloped, err error) {
	s := plot.Step{Kind: a.Kind, Name: a.Name, From: a.From, To: a.To, Up: a.Lower,
		Away: a.measure(a.Away), Down: [2]furniture.Measure{a.measure(a.Down), a.measure(a.Down)}, Planned: a.Planned}
	if a.DownTo != nil {
		s.Down[1] = a.measure(*a.DownTo)
	}
	if s.Left, err = houseIsLeft(now.result.Geometry, change.Places, a.From, a.To); err != nil {
		return "", nil, err
	}
	s.Left = s.Left == a.House
	if a.Pitch == "" {
		id, err = change.Step(s)
		return id, nil, err
	}
	if a.DownTo != nil {
		return "", nil, fault.New(fault.Usage, "", "with a pitch the bank is as high at both ends")
	}
	s.Told = a.Pitch
	if s.Pitch, err = plot.ParsePitch(a.Pitch); err != nil {
		return "", nil, err
	}
	return change.Bank(s)
}

// BankTry returns the ground with the bank that is only shown so far.
func (p *SlopePage) BankTry() *SlopePage {
	view, b := *p, p.Plot.Bank
	top, foot := b.Edge, b.Other
	if b.Raised {
		top, foot = foot, top
	}
	view.Steps = append(slices.Clone(p.Steps), SlopeEdge{Top: top[:], Foot: foot[:]})
	view.Points = slices.Clone(p.Points)
	for i, at := range b.Other {
		view.Points = append(view.Points, SlopePoint{Label: b.Names[i], At: geometry.Point2(at)})
	}
	return &view
}
