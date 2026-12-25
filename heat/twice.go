package heat

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/registry"
)

// Alike is by how many mm a layer and a measure may differ and still be the same work.
const Alike = 10.0

// Twice is a planned measure whose insulation counts in addition to a layer that is built. Nobody records when a measure was
// kept or a layer was built, so only a person knows whether both are the same work.
type Twice struct {
	Measure string   `json:"measure"`
	Objects []string `json:"objects"`
	Text    string   `json:"text"`

	layers []Built // one for each object
}

// Built is a layer of insulation that is there.
type Built struct {
	On        string // the wall, slope, floor or ceiling it is recorded at
	Layer     string
	Material  string
	Thickness float64 // mm
}

// Insulated lists the layers of insulation in all walls, roofs, floors and ceilings.
func Insulated(b *building.Building, g *geometry.Geometry) (list []Built) {
	add := func(on string, layers []geometry.WallLayer) {
		for i := range layers {
			if material, ok := insulates(b.Registry, &layers[i]); ok {
				list = append(list, Built{on, layers[i].ID, material, *layers[i].Thickness.Value})
			}
		}
	}
	for _, x := range g.Walls {
		add(x.ID, x.Layers)
	}
	for _, r := range g.Roofs {
		for i := range r.Planes {
			add(r.ID+"/"+r.Planes[i].ID, r.Planes[i].Layers)
		}
	}
	for _, r := range g.Rooms {
		floor, _ := existing(r.Floor)
		add(r.ID+"/floor", floor)
		ceiling, _ := existing(r.Ceiling)
		add(r.ID+"/ceiling", ceiling)
	}
	return list
}

// insulates says whether a layer of known thickness is insulation, and which material it is. What lies between rafters or
// beams is another work than a layer all over them, but between battens it is one.
func insulates(r *registry.Registry, l *geometry.WallLayer) (material string, ok bool) {
	if l.Thickness.Value == nil || l.Function == "rafters" {
		return "", false
	}
	if material = l.Material; l.Ribs() {
		if l.Between == nil {
			return "", false
		}
		material = *l.Between
	}
	known, _ := r.Material(material)
	return material, known.Category == "insulation" || l.Function == "insulation"
}

// twice finds the layers that are at least as thick as one measure. A U-value that somebody has given does not come from the layers, so nothing
// built since is in it. Between rafters or beams nothing goes in a second time, see fits.
func (v *valuer) twice(m *building.Measure, on []*Part) (list []Twice) {
	if m.Insulation == nil || m.Rafters != nil {
		return nil
	}
	for _, p := range on {
		if p.Other == NeighbourHeated || p.U != nil && p.U.Source != Layers {
			continue
		}
		layers := v.layers(p) // from inside to outside
		first := slices.IndexFunc(layers, carrying)
		last := first
		for i := range layers {
			if carrying(layers[i]) {
				last = i
			}
		}
		for i := range layers {
			material, ok := insulates(v.b.Registry, &layers[i])
			if !ok || *layers[i].Thickness.Value < m.Thickness-Alike {
				continue
			}
			if first >= 0 { // on the other side of what carries, it is another work
				switch m.Kind {
				case InsideWall, CeilingBelow, FloorOnTop:
					ok = i < first
				case OutsideWall, TopCeiling, CellarCeiling:
					ok = i > last
				}
			}
			if !ok {
				continue
			}
			built := Built{v.recordedAt(p, &layers[i]), layers[i].ID, material, *layers[i].Thickness.Value}
			at := slices.IndexFunc(list, func(x Twice) bool {
				return x.layers[0].Material == material && x.layers[0].Thickness == built.Thickness
			})
			if at < 0 {
				at, list = len(list), append(list, Twice{Measure: m.ID})
			}
			if x := &list[at]; !slices.Contains(x.layers, built) {
				x.Objects, x.layers = append(x.Objects, p.Object), append(x.layers, built)
			}
		}
	}
	for i := range list {
		x := &list[i]
		name := x.layers[0].Material
		if known, ok := v.b.Registry.Material(name); ok {
			name = cmp.Or(known.Names[i18n.Language(v.lang)], name)
		}
		if name == unnamed {
			name = i18n.T(v.lang, "Insulation")
		}
		cm := func(mm float64) string { return decimal(strconv.FormatFloat(math.Round(mm)/10, 'f', -1, 64), v.lang) }
		x.Text = i18n.T(v.lang, "%s, %s cm: this insulation counts in addition to what is built. %s, %s cm, is built there already. That is right when more is added to it. If it is the same work, remove the measure.",
			MeasureText(m.Kind, v.lang), cm(m.Thickness), name, cm(x.layers[0].Thickness))
	}
	return list
}

func carrying(l geometry.WallLayer) bool { return carries(l.Function) || l.Function == "rafters" }

// recordedAt is where a layer of a part is recorded: that of a floor may be one of the ceiling below it.
func (v *valuer) recordedAt(p *Part, l *geometry.WallLayer) string {
	if p.Kind != Ceiling && p.Kind != Floor {
		return p.Object
	}
	near, far := "ceiling", "floor"
	if p.Kind == Floor {
		near, far = far, near
	}
	if r := v.room(p.Room); r != nil {
		s := r.Ceiling
		if p.Kind == Floor {
			s = r.Floor
		}
		if layers, _ := existing(s); slices.ContainsFunc(layers, func(x geometry.WallLayer) bool {
			return x.ID == l.ID && x.Function == l.Function && x.Material == l.Material
		}) {
			return r.ID + "/" + near
		}
	}
	return p.Beside + "/" + far
}

// New says that these measures were not kept before: what is built was there first, so it is another work.
func (p *Plan) New(kept func(id string) bool) {
	for i := range p.Measures {
		if m := &p.Measures[i]; !kept(m.ID) {
			m.Twice, m.over = nil, nil
		}
	}
}

// same are those that are as thick as the measure. A thicker one may have been there for ever, so without a change that
// built it nobody is asked about it.
func same(list []Twice, m *building.Measure) (result []Twice) {
	for _, x := range list {
		if x.layers[0].Thickness <= m.Thickness+Alike {
			result = append(result, x)
		}
	}
	return result
}

// Again lists what counts twice only since a change: before are the layers of insulation from before it. What was built may be
// thicker than it was planned.
func (e *Envelope) Again(before []Built) (list []Twice) {
	if e.Plan == nil {
		return nil
	}
	for _, m := range e.Plan.Measures {
		for _, x := range m.over {
			fresh := Twice{Measure: x.Measure, Text: x.Text}
			for i, layer := range x.layers {
				if !slices.Contains(before, layer) {
					fresh.Objects, fresh.layers = append(fresh.Objects, x.Objects[i]), append(fresh.layers, layer)
				}
			}
			if len(fresh.Objects) > 0 {
				list = append(list, fresh)
			}
		}
	}
	return list
}
