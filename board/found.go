package board

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Place is where a spot of a found line is in the coordinates of the geometry.
type Place struct {
	Spot  int             `json:"spot"` // index among the spots of the line
	Point geometry.Point3 `json:"point"`
	// HeightKnown is false when nobody measured how high it is: the third coordinate of the point then says nothing,
	// and a drawing must not show the line at the floor as if it were there.
	HeightKnown bool `json:"height_known"`
}

// Locate gives the places of a found line, in the order of its spots. A spot whose place in plan cannot be worked out,
// e.g. one without a distance, or one beside its wall, is left out.
func Locate(b *building.Building, g *geometry.Result, f *building.Found) []Place {
	return NewLocator(b, g)(f)
}

// NewLocator is Locate for many lines of one building: the points are looked up only once.
func NewLocator(b *building.Building, g *geometry.Result) func(*building.Found) []Place {
	points := map[string]*geometry.Point{}
	for _, p := range g.Geometry.Points {
		points[p.ID] = p
	}
	floors := map[string]*plane.Surface{}
	for _, r := range g.Geometry.Rooms {
		if r.Floor == nil || !r.Floor.Determined {
			continue
		}
		facets := r.Floor.Facets
		if len(facets) == 0 { // open to what is below, but its corners have a height
			var corners []geometry.Point3
			for _, id := range r.Points {
				if p := points[id]; p != nil && p.X != nil && p.Y != nil && p.ZFloor != nil {
					corners = append(corners, geometry.Point3{*p.X, *p.Y, *p.ZFloor})
				}
			}
			if len(corners) < 3 {
				continue
			}
			facets = [][]geometry.Point3{corners}
		}
		floors[r.ID] = plane.NewSurface(facets)
	}
	return func(f *building.Found) []Place { return locate(b, points, floors, f) }
}

// floorAt is the floor at a corner. The edge of a door or window mostly has no height of its own; there it is the floor
// of the room, if that is known.
func floorAt(p *geometry.Point, floor *plane.Surface) (float64, bool) {
	if p.ZFloor != nil {
		return *p.ZFloor, true
	}
	if floor.Empty() {
		return 0, false
	}
	return floor.Z(plane.P2{*p.X, *p.Y}), true
}

func locate(b *building.Building, points map[string]*geometry.Point, floors map[string]*plane.Surface, f *building.Found) []Place {
	at := func(id string) (float64, float64, bool) {
		if p := points[id]; p != nil && p.X != nil && p.Y != nil {
			return *p.X, *p.Y, true
		}
		return 0, 0, false
	}
	result := []Place{}
	for i, s := range f.Spots {
		if s.Point != "" {
			if x, y, ok := at(s.Point); ok {
				place := Place{Spot: i, Point: geometry.Point3{x, y, 0}}
				if z := points[s.Point].Z; z != nil {
					place.Point[2] = *z // the terrain: how deep the line lies is not known
				}
				result = append(result, place)
			}
			continue
		}
		room := b.Room(s.Room)
		if room == nil || len(s.Edge) != 2 || s.Along == nil {
			continue
		}
		from, to := s.Anchor, s.Edge[0]
		if to == from {
			to = s.Edge[1]
		}
		length, straight, known := building.Straight(room.Boundary, at, from, to)
		if !known || !straight || !OnWall(length, *s.Along) {
			continue
		}
		ax, ay, _ := at(from)
		bx, by, _ := at(to)
		place := Place{Spot: i, Point: geometry.Point3{math.Round(ax + (bx-ax)/length**s.Along), math.Round(ay + (by-ay)/length**s.Along), 0}}
		if floor, ok := floorAt(points[from], floors[s.Room]); ok && s.Height != nil {
			place.Point[2], place.HeightKnown = math.Round(floor+*s.Height), true
		}
		result = append(result, place)
	}
	return result
}

// OnWall says whether a distance from a corner still lies on a wall of that length, a little measuring error allowed.
func OnWall(length, along float64) bool { return along >= -50 && along <= length+50 }

// Attach puts the found lines of a building into its geometry, for the 3D view and the drawings.
func Attach(b *building.Building, r *geometry.Result) { AttachIn(b.Config.Locale, b, r) }

// AttachIn is Attach with the names of rooms in one language, as far as they have one.
func AttachIn(language string, b *building.Building, r *geometry.Result) {
	r.Geometry.Found, r.Geometry.FoundUnplaced, r.Geometry.FoundBehind = overlay(language, b, r)
	r.Geometry.FoundOver = beyondStorey(language, b, r)
}

// overlay are the found lines with their places, the places that cannot be worked out, and the rooms behind their walls.
// A line without any place is only among the latter two; check reports places that do not fit their wall.
func overlay(language string, b *building.Building, g *geometry.Result) (result []*geometry.Found, unplaced []geometry.FoundUnplaced, across []geometry.FoundBehind) {
	if len(b.Found) == 0 {
		return nil, nil, nil
	}
	storeyOf, level := map[string]string{}, map[string]float64{} // also of rooms that are only half measured
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			storeyOf[r.ID] = s.ID
		}
	}
	for _, s := range g.Geometry.Storeys {
		if s.Elevation.Value != nil {
			level[s.ID] = *s.Elevation.Value
		}
	}
	locate := NewLocator(b, g)
	rooms := map[string]*geometry.Room{}
	for _, r := range g.Geometry.Rooms {
		rooms[r.ID] = r
	}
	nodes := map[string]*geometry.Node{}
	for _, s := range g.Geometry.Systems {
		for _, n := range s.Nodes {
			nodes[n.ID] = n
		}
	}
	// floor and ceiling of a room, from the corners of the room
	span := func(room string, at geometry.Point3) (floor, top float64) {
		floor, top = math.Inf(1), math.Inf(-1)
		if r := rooms[room]; r != nil {
			for _, facet := range r.Floor.Facets {
				for _, p := range facet {
					floor = min(floor, p[2])
				}
			}
			for _, facet := range r.Ceiling.Facets {
				for _, p := range facet {
					top = max(top, p[2])
				}
			}
		}
		if known, ok := level[storeyOf[room]]; ok && math.IsInf(floor, 0) {
			floor = known
		}
		if math.IsInf(floor, 0) {
			floor = at[2]
		}
		if math.IsInf(top, 0) || top <= floor {
			top = floor + 2500
		}
		return floor, top
	}
	seen, warned := map[geometry.FoundUnplaced]bool{}, map[geometry.FoundBehind]bool{}
	walls := map[string][]string{} // the rooms behind them: many lines are found on the same few walls
	for _, f := range b.Found {
		out := &geometry.Found{ID: f.ID, Number: f.Number(), Kind: f.Kind, Look: f.Look, Color: f.Color, Size: f.Size,
			Live: f.Live, By: f.By, Date: f.Date, Guess: f.Guess, Note: f.Note, OpenStart: f.From == "", OpenEnd: f.To == ""}
		if s := b.System(f.Circuit); s != nil {
			out.Circuit = name(s.Named, b.Config.Locale, f.Circuit)
		}
		end := func(id string) *geometry.FoundPoint {
			n := nodes[id]
			if n == nil {
				return nil
			}
			floor, top := span(n.Room, n.Position)
			return &geometry.FoundPoint{P: n.Position, HeightKnown: n.Determined && n.Provenance != observation.Assumed, Floor: floor, Top: top, Storey: n.Storey, Room: n.Room}
		}
		if p := end(f.From); p != nil {
			out.Points = append(out.Points, p)
		}
		places := locate(f)
		for i, spot := range f.Spots {
			lost := geometry.FoundUnplaced{ID: f.ID, Number: f.Number(), Storey: storeyOf[spot.Room], Room: spot.Room}
			if lost.Storey == "" || slices.ContainsFunc(places, func(p Place) bool { return p.Spot == i }) {
				continue
			}
			lost.RoomName = name(b.Room(spot.Room).Named, language, spot.Room)
			if !seen[lost] {
				seen[lost], unplaced = true, append(unplaced, lost)
			}
			wall := strings.Join(append([]string{spot.Room}, spot.Edge...), " ")
			rooms, known := walls[wall]
			if !known {
				rooms = behind(b, lost.Storey, spot)
				walls[wall] = rooms
			}
			for _, room := range rooms {
				other := geometry.FoundBehind{Room: room, Number: lost.Number, RoomName: lost.RoomName}
				if !warned[other] {
					warned[other], across = true, append(across, other)
				}
			}
		}
		for i, place := range places {
			room := f.Spots[place.Spot].Room
			point := &geometry.FoundPoint{P: place.Point, HeightKnown: place.HeightKnown, Room: room, Storey: storeyOf[room]}
			point.Floor, point.Top = span(room, place.Point)
			if room == "" { // outside there is no floor or ceiling to run between
				point.Floor, point.Top = place.Point[2], place.Point[2]
			}
			if i+1 < len(places) && places[i+1].Spot == place.Spot+1 {
				point.Joined = sameWall(f.Spots[place.Spot], f.Spots[place.Spot+1])
			}
			if !place.HeightKnown {
				point.P[2] = point.Floor
			}
			out.Points = append(out.Points, point)
		}
		if p := end(f.To); p != nil {
			out.Points = append(out.Points, p)
		}
		if len(out.Points) > 0 {
			result = append(result, out)
		}
	}
	return result, unplaced, across
}

const (
	highUp    = 2500.0 // mm above the floor; from here on a line may be at the height of the next storey
	highRoom  = 3000.0 // mm of clear height; a room as high as this may reach the next storey
	nearRoom  = 500.0  // mm in plan from a room: what lies there may be in its walls
	lineSteps = 250.0  // mm between the places at which a piece of a line is looked at
)

// beyondStorey are the rooms of other storeys at a line that was seen high up, above the ceiling of its room or in a hall
// or stairwell through several storeys, or below the floor, when the height of one of the two storeys is missing. With
// both heights a drawing knows whether the line is in the walls there. What lies below the floor reaches no storey above.
func beyondStorey(language string, b *building.Building, g *geometry.Result) []geometry.FoundBehind {
	level := map[string]bool{}
	for _, s := range g.Geometry.Storeys {
		level[s.ID] = s.Elevation.Value != nil
	}
	if len(b.Found) == 0 || !slices.ContainsFunc(b.Storeys, func(s *building.Storey) bool { return !level[s.ID] }) {
		return nil
	}
	rooms, storeyOf := map[string]*geometry.Room{}, map[string]string{}
	for _, r := range g.Geometry.Rooms {
		rooms[r.ID] = r
	}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			storeyOf[r.ID] = s.ID
		}
	}
	below := func(s building.Spot) bool { return s.Room != "" && s.Height != nil && *s.Height < 0 }
	high := func(s building.Spot) bool {
		clear := 0.0
		if r := rooms[s.Room]; r != nil {
			clear = r.ClearHeight.Max
		}
		if r := b.Room(s.Room); r != nil && r.Ceiling.Surface == "none" { // open to what is above
			clear = max(clear, highRoom)
		}
		if s.Room == "" || s.Height == nil {
			return s.Room != "" && clear >= highRoom // it may be anywhere up to the ceiling
		}
		return *s.Height > highUp || clear > 0 && *s.Height > clear
	}
	var result []geometry.FoundBehind
	locate := NewLocator(b, g)
	for _, f := range b.Found {
		places := map[string][]plane.P2{} // in plan, by the room from which they were seen
		under := map[string][]plane.P2{}  // the same for those below its floor
		found := locate(f)
		for i, place := range found {
			spot, at := f.Spots[place.Spot], place.Point.Plan()
			next, to := spot, at
			if i+1 < len(found) && found[i+1].Spot == place.Spot+1 && sameWall(spot, f.Spots[place.Spot+1]) {
				next, to = f.Spots[place.Spot+1], found[i+1].Point.Plan()
			}
			collect := func(list map[string][]plane.P2, counts func(building.Spot) bool) {
				if counts(spot) {
					list[spot.Room] = append(list[spot.Room], at)
				}
				if counts(spot) || counts(next) {
					for d := lineSteps; d < plane.Dist(at, to); d += lineSteps {
						list[spot.Room] = append(list[spot.Room], at.Add(d, plane.Unit(at, to)))
					}
				}
			}
			collect(places, high)
			collect(under, below)
		}
		seenFrom := slices.Collect(maps.Keys(places))
		for room := range under {
			if places[room] == nil {
				seenFrom = append(seenFrom, room)
			}
		}
		slices.Sort(seenFrom)
		for _, s := range b.Storeys {
			for _, r := range s.Rooms {
				for _, from := range seenFrom {
					if storeyOf[from] == s.ID || level[storeyOf[from]] && level[s.ID] {
						continue
					}
					near := places[from]
					if b.StoreyIndex(s.ID) < b.StoreyIndex(storeyOf[from]) {
						near = slices.Concat(near, under[from])
					}
					if len(near) == 0 {
						continue
					}
					ring := plane.Ring(nil)
					if there := rooms[r.ID]; there != nil {
						ring = there.Polygon
					}
					if len(ring) < 3 || slices.ContainsFunc(near, func(p plane.P2) bool { // of a room without a place nobody can tell
						_, off := ring.Nearest(p)
						return off <= nearRoom || ring.Contains(p)
					}) {
						result = append(result, geometry.FoundBehind{Room: r.ID, Number: f.Number(), RoomName: name(b.Room(from).Named, language, from)})
					}
				}
			}
		}
	}
	return result
}

// RoomsAround are the rooms a line was found in and those behind the walls it was seen on, by what the model alone says.
// It names a room too many rather than one too few: along a wall with two rooms behind it, both.
func RoomsAround(b *building.Building, f *building.Found) []string {
	var rooms []string
	for _, spot := range f.Spots {
		for _, s := range b.Storeys {
			if slices.ContainsFunc(s.Rooms, func(r *building.Room) bool { return r.ID == spot.Room }) {
				rooms = append(append(rooms, spot.Room), behind(b, s.ID, spot)...)
			}
		}
	}
	slices.Sort(rooms)
	return slices.Compact(rooms)
}

// behind are the rooms on the other side of the wall on which a line was seen, or of all walls of the room when the model
// has none there. It reads the model, because a wall of a room that is only half measured is not in the geometry.
func behind(b *building.Building, storey string, spot building.Spot) []string {
	var wall []string
	if len(spot.Edge) == 2 {
		wall = stretch(b, spot.Room, spot.Edge)
	}
	var there, all []string
	known := false
	for _, w := range b.Storey(storey).Walls {
		for i, face := range w.Faces {
			if face.Room != spot.Room {
				continue
			}
			var others []string
			for k, other := range w.Faces {
				if k != i && other.Room != "" && other.Room != spot.Room {
					others = append(others, other.Room)
				}
			}
			all = append(all, others...)
			part := stretch(b, spot.Room, face.Edge)
			if part == nil || slices.ContainsFunc(part, func(p string) bool { return slices.Contains(wall, p) }) {
				there, known = append(there, others...), known || part != nil
			}
		}
	}
	if !known {
		there = all
	}
	slices.Sort(there)
	return slices.Compact(there)
}

// stretch is the part of the boundary of a room between two of its points, the way round with fewer corners: every
// piece of it by the point it begins at. It is nil when both ways could be meant.
func stretch(b *building.Building, room string, edge []string) []string {
	ring := b.Room(room).Boundary
	way := func(from, to string) (points []string, corners int) {
		i, j := slices.Index(ring, from), slices.Index(ring, to)
		if i < 0 || j < 0 {
			return nil, 0
		}
		for ; i != j; i = (i + 1) % len(ring) {
			if points = append(points, ring[i]); len(b.Point(ring[i]).On) != 2 {
				corners++
			}
		}
		return points, corners
	}
	forward, a := way(edge[0], edge[1])
	backward, c := way(edge[1], edge[0])
	switch {
	case a < c:
		return forward
	case c < a:
		return backward
	}
	return nil
}

func sameWall(a, b building.Spot) bool {
	return a.Room != "" && a.Room == b.Room && len(a.Edge) == 2 && len(b.Edge) == 2 &&
		slices.Contains(b.Edge, a.Edge[0]) && slices.Contains(b.Edge, a.Edge[1])
}
