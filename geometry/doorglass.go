package geometry

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	// DoorGlassKey says whether a door has a pane: none, part or full. core.glazing is the kind of glass and says nothing
	// about how much of it there is.
	DoorGlassKey = "core.door_glass"
	doorType     = "core:door"

	leafEdge = 45.0 // what the frame takes on each side
	leafRim  = 60.0 // what is left of a leaf that is all glass
)

// DoorGlassMeasures are the parameters of dimension observations about the pane in a door.
var DoorGlassMeasures = []string{"glass_width", "glass_height", "glass_sill"}

// DoorGlass is the glass in a door.
type DoorGlass struct {
	Kind   string    `json:"kind"` // part or full
	Width  *Quantity `json:"width,omitempty"`
	Height *Quantity `json:"height,omitempty"`
	Sill   *Quantity `json:"sill,omitempty"` // from the lower edge of the door
	// Panes are left, bottom, right and top of each as seen from face 0, from the foot of jamb 0, one per leaf in its
	// middle. Absent when a measure is not known or they do not fit into the door: then nobody knows how it looks.
	Panes [][4]float64 `json:"panes,omitempty"`
}

func (w *work) doorGlass(o *building.Opening, door *Opening) *DoorGlass {
	kind, _ := o.Props[DoorGlassKey].(string)
	if o.Type != doorType || kind != "part" && kind != "full" {
		return nil
	}
	result := &DoorGlass{Kind: kind}
	if kind == "part" {
		result.Width, result.Height, result.Sill = w.dims.get(o.ID, "glass_width"), w.dims.get(o.ID, "glass_height"), w.dims.get(o.ID, "glass_sill")
		if result.Width == nil || result.Height == nil || result.Sill == nil {
			return result
		}
	}
	sashes := o.Sashes
	if len(sashes) == 0 {
		sashes = []building.Sash{{From: 0, To: 1}}
	}
	quad := door.QuadInside
	wide, high := plane.Dist(quad[0].Plan(), quad[1].Plan()), min(quad[3][2]-quad[0][2], quad[2][2]-quad[1][2])
	for _, s := range sashes {
		left, right := max(s.From*wide, leafEdge), min(s.To*wide, wide-leafEdge)
		pane := [4]float64{left + leafRim, leafRim, right - leafRim, high - leafEdge - leafRim}
		if kind == "part" {
			middle, half := (left+right)/2, result.Width.number()/2
			pane = [4]float64{middle - half, result.Sill.number(), middle + half, result.Sill.number() + result.Height.number()}
		}
		if pane[0] < left || pane[2] > right || pane[1] < 0 || pane[3] > high-leafEdge || pane[2]-pane[0] < 1 || pane[3]-pane[1] < 1 {
			result.Panes = nil
			return result
		}
		for i := range pane {
			pane[i] = r1(pane[i])
		}
		result.Panes = append(result.Panes, pane)
	}
	return result
}

// hasDoorGlass reports whether the file has a door with glass.
func (g *Geometry) hasDoorGlass() bool {
	return slices.ContainsFunc(g.Openings, func(o *Opening) bool { return o.Glass != nil })
}
