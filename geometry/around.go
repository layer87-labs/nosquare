package geometry

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Around is a building or a tree next door. It throws shade and is part of nothing else.
type Around struct {
	ID string `json:"id"`
	building.Named
	Type     string         `json:"type"`
	Position Point3         `json:"position"`
	Size     [3]float64     `json:"size"` // of a tree: crown, trunk, height
	Solids   []Solid        `json:"solids"`
	State    building.State `json:"state"`
	Props    map[string]any `json:"props"`
}

// Crown is the middle and half the size of the crown of a tree, as it is drawn too.
func Crown(at Point3, size [3]float64) (middle, half Point3) {
	up := min(size[0]/2, size[2]*0.38)
	return Point3{at[0], at[1], at[2] + size[2] - up}, Point3{size[0] / 2, size[0] / 2, up}
}

func (w *work) around() {
	ground := w.dims.number(w.b.Info.ID, "ground", 0)
	for _, e := range w.b.Elements {
		s := e.Shade
		if s == nil || e.State == building.Removed {
			continue
		}
		w.At(e.ID)
		w.addition(NotComputed, e.ID, func() {
			x := &Around{ID: e.ID, Named: e.Named, Type: e.Type, Solids: []Solid{}, State: e.State.Or(), Props: e.Props}
			if s.At != nil {
				x.Position, x.Size = Point2(*s.At).At(ground).Round(), [3]float64{s.Crown, max(100, s.Crown/15), s.Height}
				w.out.Around = append(w.out.Around, x)
				return
			}
			ring := make(plane.Ring, len(s.Outline))
			for i, p := range s.Outline {
				ring[i] = p
			}
			if !ring.Simple() || len(ring) < 3 {
				w.skip(e.ID, "area_impossible", e.ID)
				return
			}
			low, high := ring.Bounds()
			x.Position, x.Size = plane.Mid(low, high).At(ground).Round(), [3]float64{r1(high[0] - low[0]), r1(high[1] - low[1]), s.Height}
			if s.Eaves == nil || len(ring) != 4 {
				x.Solids = append(x.Solids, w.flatPrism("body", counterClockwise(ring), ground, ground+s.Height))
				w.out.Around = append(w.out.Around, x)
				return
			}
			if s.Ridge == "second" {
				ring = append(slices.Clone(ring[1:]), ring[0])
			}
			// the ridge runs along the first side, over the middles of the two others
			a, b := plane.Mid(ring[1], ring[2]), plane.Mid(ring[3], ring[0])
			eaves, ridge := ground+*s.Eaves, ground+s.Height
			for _, half := range [][4]Point2{{ring[0], ring[1], a, b}, {ring[2], ring[3], b, a}} {
				bottom, top := make([]Point3, 4), make([]Point3, 4)
				for i, p := range half {
					bottom[i], top[i] = p.At(ground), p.At([]float64{eaves, eaves, ridge, ridge}[i])
				}
				if plane.Ring(half[:]).DoubleArea() < 0 {
					slices.Reverse(bottom)
					slices.Reverse(top)
				}
				x.Solids = append(x.Solids, w.prism("body", bottom, top))
			}
			w.out.Around = append(w.out.Around, x)
		})
	}
}
