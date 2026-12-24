package geometry

import "strings"

// Floating tells from the floors of which storeys heights count that fit nothing but each other, because nobody knows how
// high those floors lie. It is empty for a building in which all storeys have a height.
type Floating struct {
	storeys map[string]bool
	of      map[string]string // rooms, openings, devices, points that a line passes, and elements
}

// Floating finds what has no height of its own.
func (g *Geometry) Floating() Floating {
	f := Floating{map[string]bool{}, map[string]string{}}
	for _, s := range g.Storeys {
		if s.Elevation.Value == nil {
			f.storeys[s.ID] = true
		}
	}
	if len(f.storeys) == 0 {
		return f
	}
	see := func(id, storey string) {
		if f.storeys[storey] {
			f.of[id] = storey
		}
	}
	for _, r := range g.Rooms {
		see(r.ID, r.Storey)
	}
	for _, o := range g.Openings {
		see(o.ID, o.Storey)
	}
	for _, p := range g.Points {
		if p.Room != nil {
			see(p.ID, f.of[*p.Room])
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes { // one without a room hangs on the roof or stands outside
			see(n.ID, f.of[n.Room])
		}
	}
	for _, e := range g.Elements {
		// a member with a cross-section lies between points or over its opening, a window in the roof on its slope
		if e.Opening != "" {
			see(e.ID, f.of[e.Opening])
		} else if e.Room != nil && e.Section == "" && e.On == nil {
			see(e.ID, f.of[*e.Room])
		}
	}
	return f
}

// Storey reports whether nobody knows how high a storey lies.
func (f Floating) Storey(id string) bool { return f.storeys[id] }

// Of is the storey from whose floor the height of a room, opening, device, point or element counts, "" when its height is
// known.
func (f Floating) Of(id string) string { return f.of[id] }

// Along is Of for every point of a line.
func (f Floating) Along(x *Segment) []string {
	result := make([]string, len(x.Polyline))
	if len(f.of) == 0 || len(result) == 0 {
		return result
	}
	for i, p := range x.Points {
		if p != nil && i < len(result) {
			result[i] = f.of[*p]
		}
	}
	from, _, _ := strings.Cut(x.From, "/")
	to, _, _ := strings.Cut(x.To, "/")
	result[0], result[len(result)-1] = f.of[from], f.of[to]
	return result
}
