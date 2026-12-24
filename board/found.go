package board

import (
	"math"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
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
	return func(f *building.Found) []Place { return locate(b, points, f) }
}

func locate(b *building.Building, points map[string]*geometry.Point, f *building.Found) []Place {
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
					place.Point[2], place.HeightKnown = *z, true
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
		if floor := points[from].ZFloor; floor != nil && s.Height != nil {
			place.Point[2], place.HeightKnown = math.Round(*floor+*s.Height), true
		}
		result = append(result, place)
	}
	return result
}

// OnWall says whether a distance from a corner still lies on a wall of that length, a little measuring error allowed.
func OnWall(length, along float64) bool { return along >= -50 && along <= length+50 }
