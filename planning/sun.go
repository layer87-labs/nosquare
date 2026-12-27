package planning

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solar"
)

// MuchShade is the share of its sun from which on a panel is pointed out.
const MuchShade = 0.2

// SunNote is shown wherever the sun is.
const SunNote = "Direct sun under a clear sky, by the sun's own time: at 12 it is highest. Clouds and light from the whole sky are not in it, trees count as if they had their leaves all year, and shade on one panel can cost others power too."

// AssumedNorth is said beside every result when nobody has measured where north is.
const AssumedNorth = "North is only assumed here, so the hours and the shade are rough; read a compass at one side of the house"

// UncountedText is said beside every result when something next door has no shape.
const UncountedText = "No shade is counted from %s: the outline crosses itself"

// OpenText is said beside the result when a fence or gate rises above the lowest panels: it lets sun through, and how much
// of it is closed is not recorded.
const OpenText = "No shade is counted from %s: nobody has recorded how much of it is closed"

// LeftOutText is said beside the result when things have too many parts to follow their shade.
const LeftOutText = "No shade is counted from %s: with it there is too much to compute"

// GuessedText is said beside the result when something throws its shade with a size that nobody has recorded.
const GuessedText = "The shade of %s is counted with a size that is only assumed: nobody has recorded how high or how wide it is"

// Names joins names for a sentence. It says the first ten and how many more there are, and cuts long ones, so that what
// comes after them is read as well.
func Names(lang string, names []string) string {
	const many, long = 10, 60 // names, characters
	var said []string
	for _, name := range names[:min(len(names), many)] {
		if letters := []rune(name); len(letters) > long {
			name = strings.TrimRight(string(letters[:long]), " ") + "…"
		}
		said = append(said, name)
	}
	text := strings.Join(said, ", ")
	if more := len(names) - many; more > 0 {
		return i18n.T(lang, "%s and %d more", text, more)
	}
	return text
}

// Percent says a share as whole percent, without the sign. A little is not nothing.
func Percent(lang string, share float64) string {
	if share > 0 && share < 0.01 {
		return i18n.T(lang, "less than %d", 1)
	}
	return strconv.FormatFloat(math.Round(plane.Round(share*100, 6)), 'f', 0, 64)
}

// MissingText says what has to be known before anything can be said about the sun.
func MissingText(s *Sunshine) string {
	switch {
	case len(s.Missing) == 2:
		return "Nothing can be said about the sun yet: the latitude and the direction of north are missing"
	case s.Missing[0] == "north":
		return "Nothing can be said about the sun yet: the direction of north is missing"
	}
	return "Nothing can be said about the sun yet: the latitude is missing"
}

// Sunshine is what is known about the sun on the planned panels.
type Sunshine struct {
	Missing      []string   `json:"missing,omitempty"` // latitude, north: without them there is no result
	Latitude     *float64   `json:"latitude,omitempty"`
	NorthAssumed bool       `json:"north_assumed,omitempty"` // say so beside every number
	Fields       []FieldSun `json:"fields,omitempty"`
	// Uncounted names what stands next door but has no shape, so that its shade is missing in every number.
	Uncounted []string `json:"uncounted,omitempty"`
	// Open names fences and gates that are as high as panels. Their shade is missing too, see OpenText.
	Open []string `json:"open,omitempty"`
	// Guessed names what stands on the plot, is as high as panels and casts shade with an assumed size, see GuessedText.
	Guessed []string `json:"guessed,omitempty"`
	// LeftOut names things without which the shade can be followed and with which it is too much, see LeftOutText.
	LeftOut []string `json:"left_out,omitempty"`
	Note    string   `json:"note,omitempty"`

	Defects []*fault.Panic `json:"-"` // for the log, see geometry.Result
}

// FieldSun is the shade on one field.
type FieldSun struct {
	ID       string     `json:"id"`
	TooLarge bool       `json:"too_large,omitempty"` // too much to follow: there are no numbers
	Lost     float64    `json:"lost"`                // share of the direct sun of a year that shade takes
	Good     int        `json:"good"`                // panels that lose less than a fifth
	Shaded   []LostSun  `json:"shaded"`              // those that lose a fifth or more
	Panels   []LostSun  `json:"-"`
	Seasons  []Daylight `json:"seasons"`
}

// LostSun is what one panel loses.
type LostSun struct {
	Row    int     `json:"row"`
	Column int     `json:"column"`
	Lost   float64 `json:"lost"`
}

// Daylight is a day of a season, hour by hour of sun time.
type Daylight struct {
	Season string     `json:"season"` // december, march (and september) or june
	Hours  []HourLost `json:"hours"`
}

// HourLost is how much of a field lies in the shade at an hour at which the sun shines on this side.
type HourLost struct {
	Hour int     `json:"hour"`
	Lost float64 `json:"lost"`
}

// Sun follows the shade over a year for every planned field. It takes a moment, so nothing else asks for it.
func Sun(ctx context.Context, b *building.Building, g *geometry.Geometry, lang string) (*Sunshine, error) {
	s := &Sunshine{NorthAssumed: g.Building.NorthProvenance == observation.Assumed}
	if q := g.Building.Latitude; q != nil && q.Value != nil && math.Abs(*q.Value) <= 66 {
		s.Latitude = q.Value
	} else {
		s.Missing = append(s.Missing, "latitude")
	}
	if g.Building.North == nil {
		s.Missing = append(s.Missing, "north")
	}
	if len(s.Missing) > 0 {
		return s, nil
	}
	s.Note = strings.TrimSpace(g.Incomplete(lang) + " " + i18n.T(lang, SunNote))
	for _, x := range around(b, nil, lang) {
		if g.Lacks(geometry.AroundStep) || slices.ContainsFunc(g.Broken, func(lost *geometry.Broken) bool { return lost.ID == x.ID }) {
			continue // the note says so: its outline need not cross itself
		}
		if !slices.ContainsFunc(g.Around, func(a *geometry.Around) bool { return a.ID == x.ID }) {
			s.Uncounted = append(s.Uncounted, x.Name)
		}
	}
	kit := plane.NewKit(ctx)
	bodies, tops := bodiesOf(kit, g)
	s.Defects = kit.Defects
	// What stands in the open can have any number of parts. When it is too much, it is left out and named, so that roofs,
	// chimneys and trees still count. Each of the two tries may take the whole effort: with less for the first one, things
	// would be left out that can be followed.
	extra := func(t top) bool { return t.name != "" }
	err := s.follow(ctx, b, g, lang, bodies, tops)
	if err == nil && slices.ContainsFunc(tops, extra) && slices.ContainsFunc(s.Fields, func(f FieldSun) bool { return f.TooLarge }) {
		few, low := []solar.Body{}, []top{}
		for i, t := range tops {
			if !extra(t) {
				few, low = append(few, bodies[i]), append(low, t)
			}
		}
		s.Fields, s.Open, s.Guessed = nil, nil, nil
		if err = s.follow(ctx, b, g, lang, few, low); err == nil {
			s.LeftOut = leftOut(b, g, lang, tops)
			s.Guessed = slices.DeleteFunc(s.Guessed, func(name string) bool { return slices.Contains(s.LeftOut, name) })
		}
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// leftOut names the things above the lowest panels that have been left out.
func leftOut(b *building.Building, g *geometry.Geometry, lang string, tops []top) (names []string) {
	low := math.Inf(1)
	for _, f := range g.Solar {
		if f.State == building.Planned {
			low = min(low, lowest(f))
		}
	}
	for _, t := range tops {
		if name := nameOf(b, t.name, lang); t.name != "" && t.high > low && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func lowest(f *geometry.SolarField) float64 {
	low := math.Inf(1)
	for _, p := range f.Panels {
		for _, q := range p.Solid.Top {
			low = min(low, q[2])
		}
	}
	return low
}

// follow works out the shade of some bodies on every planned field.
func (s *Sunshine) follow(ctx context.Context, b *building.Building, g *geometry.Geometry, lang string, bodies []solar.Body, tops []top) error {
	var spent solar.Effort
	lets, guessed := seeThrough(b, g, lang), guesses(b, g, lang)
	for _, f := range g.Solar {
		if len(f.Panels) == 0 || f.State != building.Planned {
			continue
		}
		scene := solar.Scene{Latitude: *s.Latitude, North: *g.Building.North}
		low := lowest(f)
		for _, p := range f.Panels {
			var panel solar.Panel
			for i := range panel {
				panel[i] = solar.Vector(p.Solid.Top[i])
			}
			scene.Panels = append(scene.Panels, panel)
		}
		for i, body := range bodies {
			if tops[i].high > low && tops[i].on != f.OnRoof {
				scene.Bodies = append(scene.Bodies, body)
			}
		}
		s.Open, s.Guessed = above(low, lets, s.Open), above(low, guessed, s.Guessed)
		x := FieldSun{ID: f.ID, Shaded: []LostSun{}, Seasons: []Daylight{}}
		result, err := solar.Shade(ctx, scene, &spent)
		if fault.CodeOf(err) == fault.Limit {
			x.TooLarge = true
			s.Fields = append(s.Fields, x)
			continue
		} else if err != nil {
			return err
		}
		x.Lost = result.Total
		for i, p := range f.Panels {
			lost := LostSun{p.Row, p.Column, result.Lost[i]}
			if x.Panels = append(x.Panels, lost); lost.Lost >= MuchShade {
				x.Shaded = append(x.Shaded, lost)
			}
		}
		x.Good = len(f.Panels) - len(x.Shaded)
		for i, row := range result.Hours {
			day := Daylight{Season: solar.Seasons[i].Name, Hours: []HourLost{}}
			for n, v := range row {
				if !math.IsNaN(v) {
					day.Hours = append(day.Hours, HourLost{solar.FirstHour + n, v})
				}
			}
			x.Seasons = append(x.Seasons, day)
		}
		s.Fields = append(s.Fields, x)
	}
	return nil
}

// seen is something on the plot that has to be named beside the result, with the height of its top.
type seen struct {
	name string
	high float64
}

// bars reports whether something is drawn with bars, so that the solids say nothing about its shade.
func bars(g *geometry.Geometry, kind string) bool { return g.Types[kind].Appearance == "bars" }

func seeThrough(b *building.Building, g *geometry.Geometry, lang string) (result []seen) {
	if g.Site == nil {
		return nil
	}
	for _, x := range g.Site.Barriers {
		if x.State == building.Removed || !bars(g, x.Type) {
			continue
		}
		result = append(result, seen{nameOf(b, x.ID, lang), highest(x.Solids)})
	}
	return result
}

// guesses are the things on the plot whose shade follows from a size that nobody has recorded.
func guesses(b *building.Building, g *geometry.Geometry, lang string) (result []seen) {
	if g.Site == nil {
		return nil
	}
	for _, x := range g.Site.Barriers {
		if x.State != building.Removed && !bars(g, x.Type) && x.Height.Provenance == observation.Assumed {
			result = append(result, seen{nameOf(b, x.ID, lang), highest(x.Solids)})
		}
	}
	for _, x := range g.Site.Objects {
		if x.State == building.Removed {
			continue
		}
		o := seen{nameOf(b, x.ID, lang), highest(g.SolidsOf(x))}
		unknown := !recorded(b, x.ID, "height")
		switch {
		case x.Type == geometry.TreeType: // its trunk casts no shade
			middle, half := geometry.Crown(x.Position, x.Size)
			o.high, unknown = middle[2]+half[2], unknown || !recorded(b, x.ID, "crown")
		case x.Object != "":
			unknown = x.SizeProvenance == observation.Assumed
		}
		if unknown {
			result = append(result, o)
		}
	}
	return result
}

// recorded reports whether somebody has entered a size, and not only as a guess.
func recorded(b *building.Building, id, param string) bool {
	return slices.ContainsFunc(b.Values(id, param), func(o *observation.Observation) bool { return o.Source != "assumption" })
}

func highest(solids []geometry.Solid) float64 {
	high := math.Inf(-1)
	for _, s := range solids {
		for _, p := range s.Top {
			high = max(high, p[2])
		}
	}
	return high
}

// above adds the names of what rises over a height, each once.
func above(low float64, things []seen, names []string) []string {
	for _, x := range things {
		if x.high > low && !slices.Contains(names, x.name) {
			names = append(names, x.name)
		}
	}
	return names
}

type top struct {
	high float64
	on   geometry.OnRoof // the plane it is
	name string          // the id of what is left out first when there is too much; empty for the house and its trees
}

// bodiesOf is everything that can throw a shadow on a roof.
func bodiesOf(kit *plane.Kit, g *geometry.Geometry) (bodies []solar.Body, tops []top) {
	put := func(on geometry.OnRoof, id string, solids ...geometry.Solid) {
		for _, s := range solids {
			if body, high := bodyOf(kit, s); len(body.Triangles) > 0 {
				bodies, tops = append(bodies, body), append(tops, top{high, on, id})
			}
		}
	}
	add := func(on geometry.OnRoof, solids ...geometry.Solid) { put(on, "", solids...) }
	tree := func(at geometry.Point3, size [3]float64) {
		middle, half := geometry.Crown(at, size)
		bodies = append(bodies, solar.Body{Middle: solar.Vector(middle), Radius: solar.Vector(half)})
		tops = append(tops, top{high: middle[2] + half[2]})
	}
	there := func(s building.State) bool { return s != building.Removed }
	for _, r := range g.Roofs {
		if !there(r.State) {
			continue
		}
		for _, x := range r.Planes {
			add(geometry.OnRoof{Roof: r.ID, Plane: x.ID}, geometry.Solid{Bottom: x.Underside, Top: x.Ring})
		}
		add(geometry.OnRoof{}, r.Cheeks...)
	}
	floating := g.Floating()
	for _, x := range g.Walls {
		if there(x.State) && !floating.Storey(x.Storey) {
			add(geometry.OnRoof{}, x.Solids...)
		}
	}
	for _, x := range g.Elements {
		if there(x.State) && x.On == nil && floating.Of(x.ID) == "" {
			add(geometry.OnRoof{}, x.Solids...)
		}
	}
	for _, x := range g.InTheOpen() {
		put(geometry.OnRoof{}, x.ID, x.Solids...)
	}
	for _, x := range g.Around {
		if add(geometry.OnRoof{}, x.Solids...); x.Type == geometry.TreeType {
			tree(x.Position, x.Size)
		}
	}
	if g.Site != nil {
		for _, x := range g.Site.Objects {
			if !there(x.State) {
				continue
			}
			id := ""
			if x.Object != "" {
				id = x.ID
			}
			if put(geometry.OnRoof{}, id, g.SolidsOf(x)...); x.Type == geometry.TreeType {
				tree(x.Position, x.Size)
			}
		}
		for _, x := range g.Site.Barriers {
			if there(x.State) && !bars(g, x.Type) {
				put(geometry.OnRoof{}, x.ID, x.Solids...)
			}
		}
	}
	return bodies, tops
}

// bodyOf is the skin of a solid.
func bodyOf(kit *plane.Kit, s geometry.Solid) (solar.Body, float64) {
	var body solar.Body
	n, high := len(s.Top), math.Inf(-1)
	if n < 3 || len(s.Bottom) != n {
		return body, high
	}
	for _, p := range s.Top {
		high = max(high, p[2])
	}
	parts := [][3]int{{0, 1, 2}}
	if n == 4 {
		parts = append(parts, [3]int{0, 2, 3})
	} else if n > 4 {
		// Not exact is more shade, never less, and so is the fan: every place inside a ring lies in one of its triangles.
		if err := kit.Try(func() { parts, _ = kit.Ends(s.Bottom, s.Top) }); err != nil {
			parts = nil
			for i := 1; i+1 < n; i++ {
				parts = append(parts, [3]int{0, i, i + 1})
			}
		}
	}
	tri := func(a, b, c geometry.Point3) {
		body.Triangles = append(body.Triangles, [3]solar.Vector{solar.Vector(a), solar.Vector(b), solar.Vector(c)})
	}
	for _, t := range parts {
		tri(s.Top[t[0]], s.Top[t[1]], s.Top[t[2]])
		tri(s.Bottom[t[0]], s.Bottom[t[1]], s.Bottom[t[2]])
	}
	for i := range n {
		k := (i + 1) % n
		tri(s.Bottom[i], s.Bottom[k], s.Top[k])
		tri(s.Bottom[i], s.Top[k], s.Top[i])
	}
	return body, high
}
