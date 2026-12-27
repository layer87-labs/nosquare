package planning

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/survey"
)

// Note is shown wherever a plan is shown, printed or handed out.
const Note = "A planning aid, not a design: dimensions are not guaranteed and nothing is sized or checked against any standard. Have electrical, gas and structural work checked by a professional, and look for lines before you drill or dig."

// straight is said of a line whose way nobody has drawn yet, wherever its length is shown.
const straight = "straight line only, way not drawn yet"

// Run is one planned line.
type Run struct {
	ID      string  `json:"id"`
	Name    string  `json:"name,omitempty"`
	Type    string  `json:"type"`
	Kind    string  `json:"kind"` // the type in words
	Size    string  `json:"size,omitempty"`
	Given   string  `json:"given,omitempty"` // what somebody knows about the cable of a shutter motor, as it was entered
	Conduit string  `json:"conduit,omitempty"`
	From    string  `json:"from"`
	To      string  `json:"to"`
	Metres  float64 `json:"metres"` // as drawn, without any reserve
	Known   bool    `json:"known"`  // false: an end or a point has no place yet, or a storey no height
	// Straight is a line whose way nobody has drawn yet: Metres is the distance of its ends, and the cable will be longer.
	Straight bool   `json:"way_not_drawn,omitempty"`
	Remark   string `json:"remark,omitempty"` // that in words
}

// Piece is one planned device.
type Piece struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Type  string `json:"type"`
	Kind  string `json:"kind"`
	Where string `json:"where,omitempty"`
	// Given is what somebody knows about the motor of a shutter, as it was entered.
	Given string `json:"given,omitempty"`
	// Assumed is a place the program chose, because only the window was named.
	Assumed bool `json:"place_assumed,omitempty"`
}

// Sum is one line of the material of a plan.
type Sum struct {
	What     string  `json:"what"`
	Quantity float64 `json:"quantity"`
	Unit     string  `json:"unit"` // m or pcs; lines of unknown length are counted, and What says so
	// Straight is the sum of lines whose way nobody has drawn, apart from the others.
	Straight bool `json:"way_not_drawn,omitempty"`
}

// Plan is everything that is planned in a building.
type Plan struct {
	Lines    []Run     `json:"lines"`
	Devices  []Piece   `json:"devices"`
	Panels   []Field   `json:"panels"`
	Roofs    []Slope   `json:"roofs"`                 // where panels could lie
	Sides    []Side    `json:"sides,omitempty"`       // of the house, to say where something stands beside it
	Outside  []Outside `json:"on_the_plot,omitempty"` // planned surfaces, garages, trees and the like
	Around   []Next    `json:"around,omitempty"`      // buildings and trees next door, which only cast shade
	Material []Sum     `json:"material"`
	Note     string    `json:"note"`
	// PanelsNote is there when panels are planned.
	PanelsNote string `json:"panels_note,omitempty"`
	// Sun is what Sun finds out. It takes a moment and is not there when nobody asked.
	Sun *Sunshine `json:"sun,omitempty"`
	// RaftersLeftOut says why the fields have no single rafters, see Shorten.
	RaftersLeftOut string `json:"rafters_left_out,omitempty"`
	// Overview adds up all solar panels, those that are there too, by the sides of the roofs.
	Overview *Overview `json:"panels_overview,omitempty"`
	// Unplaced names the windows in a roof of which nobody knows where in it they are, so that planned panels do not go
	// around them.
	Unplaced []string `json:"unplaced_windows,omitempty"`
}

// UnplacedText is said beside the panels for every window in Unplaced.
const UnplacedText = "nobody knows where in the roof this window is, so panels may lie on it: %s"

// unplaced are the roof windows that have no place in the derived roof, for example because they were measured from a floor
// whose height is not known.
func unplaced(b *building.Building, g *geometry.Geometry, lang string) (names []string) {
	for _, e := range b.Elements {
		if e.Type == geometry.RoofWindowType && len(e.Planes) == 0 && e.State != building.Removed &&
			!slices.ContainsFunc(g.Elements, func(x *geometry.Element) bool { return x.ID == e.ID && x.On != nil }) {
			names = append(names, nameOf(b, e.ID, lang))
		}
	}
	return names
}

// List is the planned part of a building in one language.
func List(b *building.Building, g *geometry.Geometry, lang string) Plan {
	p := Plan{Lines: []Run{}, Devices: []Piece{}, Roofs: Slopes(b, g, lang), Material: []Sum{}, Note: i18n.T(lang, Note)}
	kind := func(name, category string) string {
		names := b.Registry.Describe(name, category).Names
		return cmp.Or(names[i18n.Language(lang)], names["en"], name)
	}
	rooms := map[string]string{}
	for _, r := range g.Rooms {
		rooms[r.ID] = cmp.Or(r.Names[i18n.Language(lang)], value(r.Name), r.ID)
	}
	nodes := map[string]*geometry.Node{}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			nodes[n.ID] = n
		}
	}
	called := func(id string) string {
		n := nodes[id]
		if strings.HasPrefix(id, OpenEnd) {
			if n != nil && rooms[n.Room] != "" {
				return i18n.T(lang, "open end") + " (" + rooms[n.Room] + ")"
			}
			return i18n.T(lang, "open end")
		}
		if n == nil {
			if m := b.Node(id); m != nil {
				return cmp.Or(m.Names[i18n.Language(lang)], value(m.Name), kind(m.Type, "node"))
			}
			return id
		}
		name := cmp.Or(n.Names[i18n.Language(lang)], value(n.Name), kind(n.Type, "node"))
		if room := rooms[n.Room]; room != "" {
			name += " (" + room + ")"
		}
		return name
	}
	windows := map[string]string{} // for the motors of shutters, several of which can be in one room
	for id, number := range survey.OpeningNumbers(b) {
		windows[id] = i18n.T(lang, "no. %d on the measuring sheet", number)
	}
	// what somebody knows about the motor of a shutter or its cable, and from where
	given := func(node *building.Node, key string) string {
		if node == nil || node.Type != geometry.ShutterMotorType {
			return ""
		}
		of, _ := node.Props[geometry.ShutterMotorOf].(string)
		props, _ := b.Props(of)
		text := property.Said(props[key])
		if from := property.Text(b.Registry, geometry.ShutterMotorFromKey, props[geometry.ShutterMotorFromKey], i18n.Language(lang)); text != "" && from != "" {
			text += " (" + from + ")"
		}
		return text
	}
	floating := g.Floating()
	// how long a line is on the way to or from a storey of unknown height is not known either
	rises := func(floors []string) bool { return len(slices.Compact(floors)) > 1 }
	lengths := map[string]*geometry.Segment{}
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			lengths[x.ID] = x
		}
	}
	type item struct {
		what, unit string
		straight   bool
	}
	sums := map[item]float64{}
	for _, system := range b.Systems {
		for _, x := range system.Segments {
			if x.State != building.Planned {
				continue
			}
			run := Run{ID: x.ID, Name: cmp.Or(x.Names[i18n.Language(lang)], value(x.Name)), Type: x.Type, Kind: kind(x.Type, "segment"),
				From: called(node(x.From)), To: called(node(x.To)), Size: size(x.Props["core.size"])}
			run.Given = cmp.Or(given(b.Node(node(x.From)), geometry.ShutterCableKey), given(b.Node(node(x.To)), geometry.ShutterCableKey))
			run.Conduit, _ = x.Props["site.conduit"].(string)
			if run.Straight, _ = x.Props[WayNotDrawn].(bool); run.Straight {
				run.Remark = i18n.T(lang, straight)
			}
			if derived := lengths[x.ID]; derived != nil && !rises(floating.Along(derived)) {
				run.Metres, run.Known = math.Round(derived.Length/10)/100, true
			}
			needed := []string{strings.TrimSpace(run.Kind + " " + cmp.Or(run.Size, run.Given))}
			if run.Conduit != "" {
				needed = append(needed, i18n.T(lang, "Empty conduit")+" "+run.Conduit)
			}
			for _, what := range needed {
				if run.Known {
					sums[item{what, "m", run.Straight}] += run.Metres
				} else {
					// to buy all the same: as many as there are, because nobody can say how many metres
					sums[item{what + ", " + i18n.T(lang, "length not known"), "pcs", false}]++
				}
			}
			p.Lines = append(p.Lines, run)
		}
		for _, n := range system.Nodes {
			// a neutral end of a line is not something to buy
			if n.State != building.Planned || strings.HasPrefix(n.ID, OpenEnd) {
				continue
			}
			piece := Piece{ID: n.ID, Name: cmp.Or(n.Names[i18n.Language(lang)], value(n.Name)), Type: n.Type, Kind: kind(n.Type, "node"), Given: given(n, geometry.ShutterMotorKey)}
			if derived := nodes[n.ID]; derived != nil {
				piece.Where = rooms[derived.Room]
			}
			if of, _ := n.Props[geometry.ShutterMotorOf].(string); windows[of] != "" {
				piece.Where = strings.TrimPrefix(piece.Where+", "+windows[of], ", ")
			}
			if derived := nodes[n.ID]; n.Type == geometry.ShutterMotorType && (derived == nil || derived.Provenance != observation.Survey) {
				piece.Assumed = true
				piece.Where = strings.TrimPrefix(piece.Where+", "+i18n.T(lang, "place assumed"), ", ")
			}
			sums[item{strings.TrimSpace(piece.Kind + " " + piece.Given), "pcs", false}]++
			p.Devices = append(p.Devices, piece)
		}
	}
	p.Outside = outside(b, g, lang, kind)
	p.Panels, p.Overview = fields(b, g, lang, p.Roofs), overviewOf(b, g, lang, p.Roofs)
	if len(p.Roofs) > 0 {
		p.Sides = Sides(g, lang)
		p.Around = around(b, p.Sides, lang)
	}
	if len(p.Panels) > 0 {
		p.Unplaced = unplaced(b, g, lang)
	}
	for _, f := range p.Panels {
		p.PanelsNote = i18n.T(lang, PanelsNote)
		if f.Count == 0 {
			continue
		}
		what := fmt.Sprintf("%s %.0f × %.0f mm", kind(geometry.SolarType, "element"), f.Width, f.Length)
		if f.Power != nil {
			what += fmt.Sprintf(", %g W", *f.Power)
		}
		sums[item{what, "pcs", false}] += float64(f.Count)
	}
	for key, n := range sums {
		if key.straight {
			key.what += ", " + i18n.T(lang, straight)
		}
		p.Material = append(p.Material, Sum{key.what, math.Round(n*100) / 100, key.unit, key.straight})
	}
	slices.SortFunc(p.Material, func(a, b Sum) int { return cmp.Or(cmp.Compare(a.Unit, b.Unit), cmp.Compare(a.What, b.What)) })
	return p
}

func size(v any) string {
	v, _ = geometry.Sizes(v)
	sizes, _ := v.([]any)
	var parts []string
	for _, x := range sizes {
		parts = append(parts, fmt.Sprint(x))
	}
	return strings.Join(parts, " × ")
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
