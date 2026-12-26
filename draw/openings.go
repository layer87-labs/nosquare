package draw

import (
	"math"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func outer(o *geometry.Opening) bool { return o.Rooms[0] == nil || o.Rooms[1] == nil }

func (p *plan) drawOpenings() {
	for _, o := range p.m.openingsOn(p.id) {
		in, out := flatQuad(o.QuadInside), flatQuad(o.QuadOutside)
		w := p.m.wall[o.Wall]
		if !shown(w.State) {
			continue
		}
		above := p.style("A-ABOVE", "thin", "above", o.ID)
		_, high := p.high[o.ID]
		if !high && (p.z < o.QuadInside[0][2] || p.z >= o.QuadInside[2][2]) {
			// completely above or below the cut: the wall is solid here
			for _, l := range []line{{in[0], in[1]}, {out[0], out[1]}, {in[0], out[0]}, {in[1], out[1]}} {
				p.line(above, l...)
			}
			continue
		}
		switch p.m.symbol(o.Type) {
		case "core:window":
			p.window(o, w)
		case "core:door":
			p.door(o)
		default:
			p.line(above, in[0], in[1])
			p.line(above, out[0], out[1])
		}
	}
}

func flatQuad(q [4]p3) [4]p2 {
	var result [4]p2
	for i, x := range q {
		result[i] = x.Plan()
	}
	return result
}

// sashesOf are the recorded sashes, or one that fills the opening.
func sashesOf(o *geometry.Opening, kind string, hinge *int) []building.Sash {
	if len(o.Sashes) > 0 {
		return o.Sashes
	}
	return []building.Sash{{From: 0, To: 1, Kind: kind, Hinge: hinge}}
}

// panesOf are the panes in a door as parts of its width and height; none when nobody knows their size.
func panesOf(o *geometry.Opening) [][4]float64 {
	if o.Glass == nil {
		return nil
	}
	q := o.QuadInside
	width, height := plane.Dist3(q[0], q[1]), plane.Dist3(q[1], q[2])
	var result [][4]float64
	for _, x := range o.Glass.Panes {
		result = append(result, [4]float64{x[0] / width, x[1] / height, x[2] / width, x[3] / height})
	}
	return result
}

// pane is the part of a sash inside its frame; f is the width of the frame as a part of the opening.
func pane(s building.Sash, f float64) (from, to float64) {
	from, to = s.From+f/2, s.To-f/2
	if s.From == 0 {
		from = f
	}
	if s.To == 1 {
		to = 1 - f
	}
	return from, to
}

func (p *plan) window(o *geometry.Opening, w *geometry.Wall) {
	a, b := flatQuad(o.QuadInside), flatQuad(o.QuadOutside)
	pen := "visible"
	if p.base {
		pen = "thin"
	}
	p.line(p.style("A-WINDOW", pen, "", o.ID), a[0], a[1])
	p.line(p.style("A-WINDOW", pen, "", o.ID), b[0], b[1])
	depth, middle := plane.Dist(a[0], b[0]), p.m.glazing(w)
	frame := min(80, depth*0.6) / max(depth, 1) / 2
	on := func(along, across float64) p2 {
		return side{side{a[0], b[0]}.at(across), side{a[1], b[1]}.at(across)}.at(along)
	}
	style := p.style("A-WINDOW", "thin", "", o.ID)
	if p.Scale > 100 {
		p.line(style, on(0, middle), on(1, middle))
		return
	}
	f := min(70/max(plane.Dist(a[0], a[1]), 1), 0.2)
	p.ring(style, white, on(0, middle-frame), on(1, middle-frame), on(1, middle+frame), on(0, middle+frame))
	for _, s := range sashesOf(o, "", nil) {
		from, to := pane(s, f)
		for _, x := range []float64{from, to} {
			p.line(style, on(x, middle-frame), on(x, middle+frame))
		}
		p.line(p.style("A-WINDOW", "dim", "", o.ID), on(from, middle), on(to, middle))
	}
}

func (p *plan) door(o *geometry.Opening) {
	in, out := flatQuad(o.QuadInside), flatQuad(o.QuadOutside)
	if outer(o) || p.stepAt(o) {
		p.line(p.style("A-DOOR", "thin", "", o.ID), in[0], in[1])
		p.line(p.style("A-DOOR", "thin", "", o.ID), out[0], out[1])
	}
	pen := "visible"
	if p.base {
		pen = "thin"
	}
	leaves := doorLeaves(o)
	for _, l := range leaves {
		width := plane.Dist(l.hinge, l.closed)
		thick := p2{}.Add(40/width, l.closed.Sub(l.hinge))
		p.ring(p.style("A-DOOR", pen, "", o.ID), "", l.hinge, l.open, l.open.Add(1, thick), l.hinge.Add(1, thick))
		from, to := angleOf(l.closed.Sub(l.hinge)), angleOf(l.open.Sub(l.hinge))
		if settled(remainder(to-from, 360)) > 180 {
			from, to = to, from
		}
		p.arc(l.hinge, width, from, to, p.style("A-DOOR", "dim", "", o.ID), "")
		sweep := Arc{Center: l.hinge, Radius: width, Start: from, End: from + remainder(to-from, 360)}
		p.takeRing(append(ring{l.hinge}, sweep.points()...), 0.7, 0)
	}
	if len(leaves) == 0 {
		p.line(p.style("A-DOOR", "visible", "", o.ID), plane.Mid(in[0], out[0]), plane.Mid(in[1], out[1]))
	}
}

// stepAt reports whether the floors on both sides of a door differ in height.
func (p *plan) stepAt(o *geometry.Opening) bool {
	var levels []float64
	for _, id := range o.Rooms {
		if id == nil || p.m.room[*id] == nil {
			continue
		}
		if z, ok := p.m.floorLevel(p.m.room[*id]); ok {
			levels = append(levels, z)
		}
	}
	return len(levels) == 2 && math.Abs(levels[0]-levels[1]) >= 15
}

// openingLabels writes the height of sills and the size of inner doors.
func (p *plan) openingLabels() {
	if p.Scale > 100 {
		return
	}
	height := p.mm(p.textHeight())
	for _, o := range p.m.openingsOn(p.id) {
		in, out := flatQuad(o.QuadInside), flatQuad(o.QuadOutside)
		here, there := plane.Mid(in[0], in[1]), plane.Mid(out[0], out[1])
		width := plane.Dist(in[0], in[1])
		u, inward := plane.Unit(in[0], in[1]), plane.Unit(there, here)
		angle := upright(angleOf(u))
		away := p.mm(0.9 + p.textHeight()/2)
		type start struct{ at, into p2 }
		starts := []start{{here, inward}}
		var text string
		var spots []spot
		within := false
		if outer(o) {
			sill := value(o.SillHeight)
			if p.m.symbol(o.Type) != "core:window" || sill < 20 {
				continue
			}
			text = p.m.t.word["sill"] + " " + p.Numbers.metres(sill, step(of(o.SillHeight)))
		} else {
			by := step(of(o.Width), of(o.Height))
			text = p.Numbers.metres(value(o.Width), by) + "/" + p.Numbers.metres(value(o.Height), by)
			starts = append(starts, start{there, p2{-inward[0], -inward[1]}})
			if o.Swing != nil && *o.Swing == 0 {
				starts[0], starts[1] = starts[1], starts[0]
			}
			if plane.Dist(in[0], out[0]) >= p.mm(p.textHeight()+0.3) && textWidth(text, height, false) < width {
				spots, within = []spot{{plane.Mid(here, there), text, angle}}, true
			}
		}
		for _, extra := range []float64{0, 1.4} {
			for _, s := range starts {
				for _, shift := range []float64{0, 0.15, -0.15, 0.35, -0.35, 0.8, -0.8} {
					if !within {
						at := s.at.Add(away+extra*height, s.into).Add(shift*width, u)
						spots = append(spots, spot{at, text, angle})
					}
				}
			}
		}
		if outer(o) { // no space inside: in front of the window
			spots = append(spots, spot{there.Add(-away-p.mm(0.3), inward), text, angle})
		}
		p.place(spots, lettering{style: p.style("A-OPENING-TEXT", "thin", "", o.ID), mask: true, apart: true})
	}
}

// glazing is where the frame sits across the wall: at the outer edge of the structure, otherwise in the middle.
func (m *Model) glazing(w *geometry.Wall) float64 {
	insulated, end := false, -1.0
	for _, b := range m.layers[w.ID] {
		switch b.layer.Function {
		case "insulation":
			insulated = true
		case "structure":
			end = b.end
		}
	}
	if insulated && end >= 0 {
		return min(0.8, max(0.2, end))
	}
	return 0.5
}

// leaf of a door in plan.
type leaf struct{ hinge, closed, open p2 }

// DoorLeaves is each leaf of a door seen from above: its hinge, where it rests closed and where it rests open.
func DoorLeaves(o *geometry.Opening) [][3][2]float64 {
	var result [][3][2]float64
	for _, l := range doorLeaves(o) {
		result = append(result, [3][2]float64{l.hinge, l.closed, l.open})
	}
	return result
}

func doorLeaves(o *geometry.Opening) []leaf {
	if o.Hinge == nil || o.Swing == nil || *o.Swing < 0 || *o.Swing > 1 {
		return nil
	}
	quads := [2][4]p2{flatQuad(o.QuadInside), flatQuad(o.QuadOutside)}
	here, there := quads[*o.Swing], quads[1-*o.Swing]
	n := plane.Unit(there[0], here[0])
	var turning []building.Sash
	for _, s := range o.Sashes {
		if s.Kind == "turn" || s.Kind == "tilt_turn" {
			turning = append(turning, s)
		}
	}
	if len(turning) == 0 {
		turning = []building.Sash{{From: 0, To: 1, Hinge: o.Hinge}}
	}
	var result []leaf
	for _, s := range turning {
		whole := side{here[0], here[1]}
		l := leaf{hinge: whole.at(s.From), closed: whole.at(s.To)}
		hinge := o.Hinge
		if s.Hinge != nil {
			hinge = s.Hinge
		}
		if *hinge != 0 {
			l.hinge, l.closed = l.closed, l.hinge
		}
		width := plane.Dist(l.hinge, l.closed)
		if width == 0 {
			continue
		}
		// square to the leaf, on the side it opens to
		square := plane.Left(plane.Unit(l.hinge, l.closed))
		if square.Dot(n) < 0 {
			square = p2{-square[0], -square[1]}
		}
		l.open = l.hinge.Add(width, square)
		result = append(result, l)
	}
	return result
}
