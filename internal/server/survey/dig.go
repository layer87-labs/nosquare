package survey

import (
	"context"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
)

// What lies in the ground around a place, asked before somebody digs. Every answer says how much it is worth: what is
// not certain, what nobody measured, and that the ground is not free because nothing is recorded.

// DigArgs say where.
type DigArgs struct {
	Point  string    `json:"point,omitempty" jsonschema:"a corner of the house by its letter or a point of the plot by its name or id"`
	From   []DigFrom `json:"from,omitempty" jsonschema:"instead of point: tape distances from corners of the house or points of the plot to the place, two or better three. Two alone fit two places"`
	Within float64   `json:"within_mm,omitempty" jsonschema:"how far around, default 1000"`
}

// DigPageArgs also take a place that somebody has tapped in the 3D view.
type DigPageArgs struct {
	DigArgs
	At    *geometry.Point2 `json:"at,omitempty"`       // mm
	Sigma float64          `json:"sigma_mm,omitempty"` // how exactly it can be tapped
}

// tapped is the best a finger or a mouse on a screen can do, in mm.
const tapped = 30.0

// DigFrom is one distance.
type DigFrom struct {
	Point    string  `json:"point" jsonschema:"letter of a corner of the house, e.g. A, or a point of the plot"`
	Distance float64 `json:"distance_mm"`
}

// DigAnswer is what is recorded around the place.
type DigAnswer struct {
	Here   *Here      `json:"here,omitempty"` // nil while nobody has asked for a place
	Points []DigPoint `json:"points"`         // from which a place can be measured
	Site   bool       `json:"site"`           // whether anything is recorded about the plot
	// NoTerrain says that the 3D view has no ground to tap on, for example because it has too many points for a surface.
	NoTerrain bool `json:"no_terrain,omitempty"`
}

// Here is a place in the garden with what lies around it, the nearest first.
type Here struct {
	At       geometry.Point2 `json:"at"`
	Sigma    float64         `json:"sigma"`
	Certain  bool            `json:"certain"` // false: another place fits the measurements too
	Within   float64         `json:"within"`
	House    bool            `json:"house"` // inside the house, where lines are not looked at
	Found    []Buried        `json:"found"`
	Unplaced []Lost          `json:"unplaced"` // recorded somewhere in the garden; may lie here too
	Passing  []Seen          `json:"passing"`  // found lines seen a little further away; where they lead is not known, maybe here
	// Elsewhere is drawn further away, but a second place fits its measurements, so it may lie here too. Missing are the
	// points that one more distance settles.
	Elsewhere []Lost `json:"elsewhere,omitempty"`
	Notice    string `json:"notice"`
}

// Lost is something of which nobody measured where it lies, or only for a part.
type Lost struct {
	Object
	Missing []string `json:"missing"` // the points and devices that need a place
}

// Buried is one of the things, in words.
type Buried struct {
	dig.Buried
	Name     string `json:"name"`
	KindName string `json:"kind_name"`
	Measured bool   `json:"depth_measured"` // the depth was measured on site, not taken from a plan or assumed
}

// Seen is a found line in words.
type Seen struct {
	dig.Seen
	Name     string `json:"name"`
	KindName string `json:"kind_name"`
}

// DigPoint is a corner of the house or a point of the plot.
type DigPoint struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Corner bool   `json:"corner,omitempty"`
}

// maxFrom is the most distances to one place.
const maxFrom = 8

func (j *job) dig(ctx context.Context, now *state) (*Result, error) {
	var args DigPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if j.Input.Tool.Name == ToolDig {
		args.At = nil
	}
	g := now.result.Geometry
	house, corners := plot.House(g)
	a := DigAnswer{Points: []DigPoint{}, Site: g.Site != nil, NoTerrain: g.Site != nil && len(g.Site.Terrain.Facets) == 0}
	for _, c := range corners {
		a.Points = append(a.Points, DigPoint{c.Point, harmlessText(c.Mark), true})
	}
	if now.b.Plot != nil && g.Site != nil {
		places, outside := plot.NewPlaces(g), map[string]bool{}
		for _, p := range now.b.Plot.Points {
			outside[p.ID] = true
		}
		for _, p := range g.Points {
			if outside[p.ID] && p.X != nil && p.Y != nil {
				a.Points = append(a.Points, DigPoint{ID: p.ID, Label: harmlessText(places.Label(p.ID))})
			}
		}
	}
	if args.Point == "" && len(args.From) == 0 && args.At == nil {
		if j.Input.Tool.Name == ToolDig {
			return nil, fault.New(fault.Usage, "point", "say where: a point, or distances from two or better three points")
		}
		return answeredWith(a, visibleJSON)
	}
	if args.Within == 0 {
		args.Within = dig.Within
	}
	if !(args.Within > 0 && args.Within <= dig.MaxWithin) {
		return nil, fault.New(fault.Usage, "within_mm", "is between 0 and %v m", dig.MaxWithin/1000)
	}
	place, err := j.digPlace(ctx, now, args.DigArgs)
	if at := args.At; at != nil {
		if g.Site == nil {
			return nil, fault.New(fault.Ref, "place", "nothing is recorded about the plot")
		}
		place, err = dig.Place{At: *at, Sigma: max(args.Sigma, tapped), Certain: true}, nil
	}
	if err != nil {
		return nil, err
	}
	answer := dig.At(g, place, args.Within, house)
	answer.Beside(g, plot.TwoPlaces(now.b, now.result))
	here := &Here{At: answer.At, Sigma: answer.Sigma, Certain: answer.Certain, Within: answer.Within, House: answer.House,
		Found: []Buried{}, Unplaced: []Lost{}, Passing: []Seen{}, Notice: i18n.T(j.Input.Tool.Language, dig.Notice)}
	a.Here = here
	names := j.digNames(now)
	for _, b := range answer.Found {
		b.Props = nil
		here.Found = append(here.Found, Buried{Buried: b, Name: names(b.ID), KindName: i18n.T(j.Input.Tool.Language, names(b.Type)), Measured: b.Depth != nil && b.DepthSource == observation.Survey})
	}
	for _, b := range answer.Passing {
		here.Passing = append(here.Passing, Seen{Seen: b, Name: names(b.ID), KindName: i18n.T(j.Input.Tool.Language, names(b.Type))})
	}
	places := plot.NewPlaces(g)
	lost := func(u geometry.Unplaced) Lost {
		lost := Lost{Object: Object{u.ID, names(u.ID)}, Missing: []string{}}
		for _, m := range u.Missing {
			text := (&objectNames{now: now, lang: j.Input.Tool.Language}).of(m.Named, "", m.ID)
			if now.b.Outside(m.ID) { // the lists of the page have this name
				text = harmlessText(places.Label(m.ID))
			}
			if m.Room != "" {
				text += " (" + names(m.Room) + ")"
			}
			lost.Missing = append(lost.Missing, text)
		}
		return lost
	}
	for _, u := range answer.Unplaced {
		here.Unplaced = append(here.Unplaced, lost(u))
	}
	for _, u := range answer.Elsewhere {
		here.Elsewhere = append(here.Elsewhere, lost(u))
	}
	return answeredWith(a, visibleJSON)
}

// digPlace finds the place: a known point, or one that is measured and thrown away again.
func (j *job) digPlace(ctx context.Context, now *state, args DigArgs) (place dig.Place, err error) {
	g, id := now.result.Geometry, ""
	switch {
	case args.Point != "" && len(args.From) > 0:
		return place, fault.New(fault.Usage, "point", "say where: a point, or distances from two or better three points")
	case args.Point != "":
		if id, err = plot.NewPlaces(g).Find(args.Point); err != nil {
			return place, err
		}
	case len(args.From) < 2 || len(args.From) > maxFrom:
		return place, fault.New(fault.Usage, "from", "say where: a point, or distances from two or better three points")
	default:
		change, err := plot.Begin(now.b, g, furniture.Origin{Date: j.Input.Tool.day()})
		if err != nil {
			return place, err
		}
		if id, _, err = change.Point("nosquare-dig-here", "", nil); err != nil {
			return place, err
		}
		for _, f := range args.From {
			from, err := change.Places.Find(f.Point)
			if err != nil {
				return place, err
			}
			if !(f.Distance > 0 && f.Distance <= dig.MaxWithin) {
				return place, fault.New(fault.Usage, f.Point, "is between 0 and %v m", dig.MaxWithin/1000)
			}
			if err := change.Distance(from, id, furniture.Measure{Value: f.Distance}); err != nil {
				return place, err
			}
		}
		memory := storage.NewMemory(now.files)
		if _, err := change.Write(ctx, memory, j.Input.Tool.day()+"-dig"); err != nil {
			return place, err
		}
		files, err := j.readBack(ctx, memory)
		if err != nil {
			return place, err
		}
		tried, err := j.open(ctx, files)
		if err != nil {
			return place, err
		}
		g = tried.result.Geometry
	}
	for _, p := range g.Points {
		if p.ID == id && p.X != nil && p.Y != nil {
			place = dig.Place{At: geometry.Point2{*p.X, *p.Y}, Certain: p.Determined}
			if p.SigmaXY != nil {
				place.Sigma = *p.SigmaXY
			}
			return place, nil
		}
	}
	return place, fault.New(fault.Ref, "place", "this place is not known yet: give two or better three distances")
}

// digNames calls a line by its system and where it leads, like the 3D view.
func (j *job) digNames(now *state) func(id string) string {
	names := &objectNames{now: now, lang: j.Input.Tool.Language}
	g, all := now.result.Geometry, map[string]string{}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			all[n.ID] = names.of(n.Named, n.Type, n.ID)
		}
	}
	for _, s := range g.Systems {
		system := names.of(s.Named, s.Type, s.ID)
		for _, x := range s.Segments {
			to, _, _ := strings.Cut(x.To, "/")
			if end := all[to]; end != "" {
				to = end
			}
			all[x.ID] = system + " → " + to
			if x.Name != nil {
				all[x.ID] = names.of(x.Named, x.Type, x.ID)
			}
		}
	}
	for _, s := range now.b.Systems { // a line without a place is not in the geometry
		for _, x := range s.Segments {
			if all[x.ID] != "" {
				continue
			}
			to, _, _ := strings.Cut(x.To, "/")
			end := to
			if n := now.b.Node(to); n != nil {
				end = names.of(n.Named, n.Type, n.ID)
			}
			if all[x.ID] = names.of(s.Named, s.Type, s.ID) + " → " + end; x.Name != nil {
				all[x.ID] = names.of(x.Named, x.Type, x.ID)
			}
		}
	}
	if g.Site != nil {
		for _, t := range g.Site.Trenches {
			all[t.ID] = names.of(t.Named, t.Type, t.ID)
		}
		for _, u := range g.Site.Unplaced {
			if all[u.ID] == "" {
				all[u.ID] = names.of(u.Named, u.Type, u.ID)
			}
		}
	}
	for _, r := range g.Rooms {
		all[r.ID] = names.of(r.Named, "", r.ID)
	}
	for _, f := range now.b.Found {
		all[f.ID] = i18n.T(names.lang, "found line %d (%s)", f.Number(), i18n.T(names.lang, f.Kind))
	}
	return func(id string) string {
		if all[id] != "" {
			return all[id]
		}
		return names.of(building.Named{}, id, id) // a type
	}
}
