package radio

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The properties of a device that sends. All of them come from its data sheet, by way of a person.
const (
	SourceKey = "net.radio_source"
	UplinkKey = "net.radio_uplink"   // cable or radio
	MeantKey  = "net.radio_power_is" // conducted or eirp: whether the power contains the gain of the antenna
	Conducted = "conducted"
	EIRP      = "eirp"
	powerKey  = "_power" // dBm, after net. and the id of the band
	gainKey   = "_gain"  // dBi

	moved = 300.0 // mm by which the place of a device may change until it counts as another one
)

// PowerKey and GainKey are the properties for a band.
func PowerKey(band string) string { return "net." + band + powerKey }
func GainKey(band string) string  { return "net." + band + gainKey }

// Sends lists the types of devices that can have such data.
func Sends(kind string) bool {
	return kind == "net:access_point" || kind == "net:border_router" || kind == "net:radio_node"
}

// Group is a kind of wall, opening or floor for which one loss holds.
type Group struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"` // how many of them the ways may pass
	Never bool   `json:"never"` // no loss can be entered: something is missing in the model
}

// reader collects what is in the way.
type reader struct {
	g       *geometry.Geometry
	lang    string
	level   *Level
	floor   *float64            // height of the storey that is looked at
	heights map[string]*float64 // of all storeys
	names   map[string]string
	groups  map[string]*Group
}

func (r *reader) add(b Barrier, name string) {
	if len(b.Parts) == 0 {
		return
	}
	if r.groups[b.Group] == nil {
		r.groups[b.Group] = &Group{ID: b.Group, Name: name, Never: b.Never}
	}
	r.groups[b.Group].Count++
	r.level.Barriers = append(r.level.Barriers, b)
}

func said(names map[string]string, lang string, or ...string) string {
	for _, n := range append([]string{names[i18n.Language(lang)], names["en"]}, or...) {
		if n != "" {
			return n
		}
	}
	return ""
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func number(props map[string]any, key string) (float64, bool) {
	switch v := props[key].(type) {
	case float64:
		return v, !math.IsNaN(v) && math.Abs(v) <= 100
	case int:
		return float64(v), v >= -100 && v <= 100
	case int64:
		return float64(v), v >= -100 && v <= 100
	}
	return 0, false
}

// Radiated reads the power a device radiates in each band. Data sheets give it with the gain of the antenna (EIRP) or
// without (conducted). Where nobody has said which, the gain is left out: that never promises too much. A conducted
// power without a gain gives no result, and incomplete names the band.
func Radiated(props map[string]any) (radiated map[string]float64, cautious bool, incomplete []string) {
	radiated = map[string]float64{}
	meant, _ := props[MeantKey].(string)
	for _, b := range Bands() {
		power, ok := number(props, PowerKey(b.ID))
		if !ok {
			continue
		}
		gain, known := number(props, GainKey(b.ID))
		switch meant {
		case EIRP:
			radiated[b.ID] = tenth(power)
		case Conducted:
			if known {
				radiated[b.ID] = tenth(power + gain)
			} else {
				incomplete = append(incomplete, b.ID)
			}
		default: // a gain below zero counts, so this is the smaller of the two readings
			cautious = true
			radiated[b.ID] = tenth(power + min(0, gain))
		}
	}
	return radiated, cautious, incomplete
}

func flat(ring []geometry.Point3) [][2]float64 {
	result := make([][2]float64, len(ring))
	for i, p := range ring {
		result[i] = [2]float64{p[0], p[1]}
	}
	return result
}

func prism(s geometry.Solid) (Part, bool) {
	p := Part{Ring: flat(s.Bottom), Low: math.Inf(1), High: math.Inf(-1)}
	for _, at := range s.Bottom {
		p.Low = min(p.Low, at[2])
	}
	for _, at := range s.Top {
		p.High = max(p.High, at[2])
	}
	return p, len(p.Ring) > 2 && p.High > p.Low
}

// FloorOf is how high a storey lies; nil when nobody knows.
func FloorOf(g *geometry.Geometry, storey string) *float64 {
	for _, s := range g.Storeys {
		if s.ID == storey {
			return s.Elevation.Value
		}
	}
	return nil
}

// Changed says why a signal no longer belongs to the device it was read off from: "moved" or "figures", or "" when it
// does; "unsaid" when nobody stored how the device was then. A place that is a little more exact by now is the same place.
func Changed(g *geometry.Geometry, n *geometry.Node, band string, then *observation.Sender) string {
	if then == nil || then.Radiated == nil {
		return "unsaid"
	}
	if n.Storey != then.Storey || math.Hypot(n.Position[0]-then.X, n.Position[1]-then.Y) > moved {
		return "moved"
	}
	if floor := FloorOf(g, n.Storey); floor != nil && then.Height != nil && math.Abs(n.Position[2]-*floor-*then.Height) > moved {
		return "moved"
	}
	radiated, _, _ := Radiated(n.Props)
	if now, ok := radiated[band]; ok && math.Abs(now-*then.Radiated) > 0.05 {
		return "figures"
	}
	return ""
}

// Of reads one storey out of a geometry: its rooms, and all walls, openings, floors and devices of the building that
// ways to it may pass. What is removed is left out, what is planned is in it. Railings, furniture, columns, stairs,
// lift shafts without walls and the roof are not counted. What is missing in the model is in the way as something
// unknown: a storey without a height, and rooms with no wall between them.
func Of(g *geometry.Geometry, storey, lang string) (*Level, []Group, error) {
	heights := map[string]*float64{}
	names := map[string]string{}
	for _, s := range g.Storeys {
		heights[s.ID], names[s.ID] = s.Elevation.Value, said(s.Names, lang, text(s.Name), s.ID)
	}
	floor, ok := heights[storey]
	if !ok {
		return nil, nil, fault.New(fault.Ref, storey, "there is no such storey")
	}
	l := &Level{ID: storey, Floor: 0}
	if floor != nil {
		l.Floor = *floor
	} else {
		// nobody knows how high the storey lies; what is on it fits together all the same
		for _, r := range g.Rooms {
			if r.Storey == storey && len(r.Floor.Facets) > 0 && len(r.Floor.Facets[0]) > 0 {
				l.Floor = r.Floor.Facets[0][0][2]
				break
			}
		}
	}
	// heights of two storeys can be compared only when both are known
	fits := func(other string) bool { return other == storey || floor != nil && heights[other] != nil }
	for _, r := range g.Rooms {
		if r.Storey == storey && r.State != building.Removed && len(r.Polygon) > 2 {
			room := Room{ID: r.ID, Name: said(r.Names, lang, text(r.Name), r.ID)}
			for _, p := range r.Polygon {
				room.Ring = append(room.Ring, [2]float64{p[0], p[1]})
			}
			l.Rooms = append(l.Rooms, room)
		}
	}
	rd := &reader{g: g, lang: lang, level: l, floor: floor, heights: heights, names: names, groups: map[string]*Group{}}
	add := rd.add
	kind := func(t string) string { return said(g.Types[t].Names, lang, t) }
	material := func(m string) string { return said(g.Materials[m].Names, lang, m) }
	choice := func(key string, value any) string {
		v, _ := value.(string)
		return said(g.Properties[key].Choices[v], lang, v)
	}
	for _, w := range g.Walls {
		if w.State == building.Removed || w.Type == "core:railing" || !fits(w.Storey) {
			continue
		}
		b := Barrier{ID: w.ID, Thickness: w.Thickness.Mean}
		for _, s := range w.Solids {
			if p, ok := prism(s); ok {
				b.Parts = append(b.Parts, p)
			}
		}
		if len(b.Parts) == 0 {
			// It is there, only where it ends is not known, as under a roof nobody has entered: then it counts up to
			// the storey above, except where one of its openings is.
			low, high := rd.reach(w.Storey)
			for _, ring := range w.Footprint {
				part := Part{Low: low, High: high}
				for _, p := range ring {
					part.Ring = append(part.Ring, [2]float64{p[0], p[1]})
				}
				b.Parts = append(b.Parts, part)
			}
			for _, o := range g.Openings {
				if o.State != building.Removed && slices.Contains(w.Openings, o.ID) {
					b.Holes = append(b.Holes, hole(o))
				}
			}
			if len(b.Parts) > 0 {
				l.Endless = append(l.Endless, w.ID)
			}
		}
		var name string
		if w.BuildUp != nil && len(w.Layers) > 0 {
			b.Group = "wall/" + *w.BuildUp
			var layers []string
			for _, x := range w.Layers {
				if m := material(x.Material); m != "" && !slices.Contains(layers, m) {
					layers = append(layers, m)
				}
			}
			name = strings.Join(layers, ", ")
		} else {
			// Without a build-up only the thickness tells walls apart, in steps of 5 cm.
			made, _ := w.Props["core.material"].(string)
			name = kind(w.Type)
			if made != "" {
				if name = choice("core.material", made); name == made {
					name = material(made)
				}
			}
			size := "?"
			if w.Thickness.Determined {
				size = fmt.Sprint(int(math.Round(plane.R1(w.Thickness.Mean)/50) * 5))
				name += ", " + size + " cm"
			} else {
				name += ", " + i18n.T(lang, "thickness not known")
			}
			b.Group = "wall/" + short(w.Type+"/"+made+"/"+size)
		}
		add(b, name)
	}
	for _, o := range g.Openings {
		if o.State == building.Removed || !fits(o.Storey) || strings.Contains(o.Type, "passage") {
			continue // a passage takes nothing
		}
		p := hole(o)
		b := Barrier{ID: o.ID, Host: o.Wall, Thickness: plane.R1(plane.Dist(plane.P2(p.Ring[0]), plane.P2(p.Ring[3])))}
		if p.High > p.Low {
			b.Parts = []Part{p}
		}
		name, id := kind(o.Type), o.Type
		for _, key := range []string{"core.material", "core.glazing"} {
			if v, _ := o.Props[key].(string); v != "" {
				name += ", " + said(g.Properties[key].Names, lang, key) + ": " + choice(key, v)
				id += "/" + v
			}
		}
		b.Group = "opening/" + short(id)
		add(b, name)
	}
	lowest := "" // nobody sends from under it
	if len(g.Storeys) > 0 {
		lowest = g.Storeys[0].ID
	}
	slabs := map[string]*Barrier{}
	for _, s := range g.Slabs {
		if s.State == building.Removed || s.Storey == lowest || !fits(s.Storey) {
			continue
		}
		if slabs[s.Storey] == nil {
			slabs[s.Storey] = &Barrier{ID: "slab/" + s.Storey, Group: "slab/" + s.Storey, Thickness: math.Inf(1)}
		}
		b := slabs[s.Storey]
		var low, high = math.Inf(1), math.Inf(-1)
		for _, x := range s.Solids {
			if p, ok := prism(x); ok {
				b.Parts = append(b.Parts, p)
				low, high = min(low, p.Low), max(high, p.High)
			}
		}
		if thick := high - low; thick > 0 {
			b.Thickness = min(b.Thickness, thick)
		}
	}
	for _, s := range g.Storeys {
		if b := slabs[s.ID]; b != nil {
			add(*b, i18n.T(lang, "Floor under: %s", names[s.ID]))
		}
	}
	rd.skipped()
	for _, s := range g.Storeys {
		if fits(s.ID) {
			rd.gaps(s.ID)
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			if !Sends(n.Type) || n.State == building.Removed || n.Storey == "" {
				continue // outside, where the house has no storey
			}
			if !fits(n.Storey) {
				l.Left = append(l.Left, n.ID)
				continue
			}
			radiated, cautious, _ := Radiated(n.Props)
			if !n.Determined {
				radiated = nil // where it hangs is not known, so nothing can be said about it
			}
			l.Devices = append(l.Devices, Device{ID: n.ID, Name: said(n.Names, lang, text(n.Name), kind(n.Type)), Storey: n.Storey,
				At: Place(n.Position), Planned: n.State == building.Planned, Sure: n.Determined,
				Repeats: n.Props[UplinkKey] == "radio", Cautious: cautious, Radiated: radiated})
		}
	}
	result := make([]Group, 0, len(rd.groups))
	for _, x := range rd.groups {
		result = append(result, *x)
	}
	slices.SortFunc(result, func(a, b Group) int { return cmp.Compare(a.ID, b.ID) })
	return l, result, nil
}

func hole(o *geometry.Opening) Part {
	return Part{Ring: flat([]geometry.Point3{o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0]}), Low: o.QuadInside[0][2], High: o.QuadInside[2][2]}
}

// short keeps the id of a group within what a file takes.
func short(id string) string {
	if r := []rune(id); len(r) > 150 {
		return string(r[:150])
	}
	return id
}
