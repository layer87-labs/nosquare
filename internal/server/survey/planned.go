package survey

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/radio"
)

// The plan of a building: see package planning.
const (
	ToolPlanning = "planning"      // changes it
	ToolPlanned  = "planned"       // what is planned, what it needs and what it would run into
	ToolDrafting = "drafting_page" // the same, with what a page needs to draw on
)

// ToolRoof answers with the planned solar panels and pictures of them.
const ToolRoof = "solar_page"

// RoofAnswer is what ToolRoof answers.
type RoofAnswer struct {
	planning.Plan
	Above    []RoofSide                   `json:"above"`
	Pictures map[string]*planning.Picture `json:"pictures"`        // by the id of the field
	Next     [][][]float64                `json:"next,omitempty"`  // buildings next door
	Trees    [][]float64                  `json:"trees,omitempty"` // x, y, radius
	North    *float64                     `json:"north,omitempty"`
}

// RoofSide is a plane of a roof seen from above.
type RoofSide struct {
	Number int         `json:"number"`
	Ring   [][]float64 `json:"ring"`
}

// ToolSun answers with the shade on the planned solar panels alone, for the 3D view.
const ToolSun = "sun"

// shade is planning.Sun with its panics kept for the log.
func (j *job) shade(ctx context.Context, b *building.Building, g *geometry.Geometry, lang string) (*planning.Sunshine, error) {
	sun, err := planning.Sun(ctx, b, g, lang)
	if err == nil {
		j.caught(sun.Defects...)
	}
	return sun, err
}

func (j *job) sun(ctx context.Context, now *state) (*Result, error) {
	sun, err := j.shade(ctx, now.b, now.result.Geometry, j.Input.Tool.Language)
	if err != nil {
		return nil, err
	}
	return answered(sun)
}

func (j *job) roof(ctx context.Context, now *state) (*Result, error) {
	g := now.result.Geometry
	a := RoofAnswer{Plan: planning.List(now.b, g, j.Input.Tool.Language), Above: []RoofSide{}, Pictures: map[string]*planning.Picture{}}
	for _, s := range a.Roofs {
		for _, r := range g.Roofs {
			for _, x := range r.Planes {
				if r.ID == s.Roof && x.ID == s.Plane {
					a.Above = append(a.Above, RoofSide{s.Number, xy(x.Ring)})
				}
			}
		}
	}
	for _, f := range a.Panels {
		if p := planning.PictureOf(g, f.ID); p != nil {
			a.Pictures[f.ID] = p
		}
	}
	var err error
	if a.Sun, err = j.shade(ctx, now.b, g, j.Input.Tool.Language); err != nil {
		return nil, err
	}
	a.Overview.Shade(g, a.Sun)
	for _, f := range a.Sun.Fields {
		if p := a.Pictures[f.ID]; p != nil {
			p.Shade(f)
		}
	}
	for _, x := range g.Around {
		if x.Type == geometry.TreeType {
			a.Trees = append(a.Trees, []float64{x.Position[0], x.Position[1], x.Size[0] / 2})
		}
		for _, s := range x.Solids {
			a.Next = append(a.Next, xy(s.Bottom))
		}
	}
	a.North = g.Building.North
	return answeredWithin(a, visibleJSON, planBytes)
}

// mostRafters are the bytes for single rafters in an answer.
const mostRafters = answerBytes / 3

// PlannedAnswer is what ToolPlanned answers.
type PlannedAnswer struct {
	planning.Plan
	Findings    []check.Finding  `json:"findings"`
	Things      map[string]Thing `json:"things,omitempty"` // what the findings are about, for a page
	Places      []*check.Place   `json:"places,omitempty"` // of the findings, in their order; nil when two lines do not meet there
	LineTypes   []Choice         `json:"line_types,omitempty"`
	DeviceTypes []Choice         `json:"device_types,omitempty"`
	Floors      []Floor          `json:"floors,omitempty"`
}

// Choice is a type that can be planned, in words.
type Choice struct {
	Type   string `json:"type"`
	System string `json:"system,omitempty"` // of a line that can belong to several kinds of system
	Name   string `json:"name"`
	Color  string `json:"color,omitempty"` // of the trade
}

// Thing is what a finding is about, as far as a sentence and a plan need it.
type Thing struct {
	Kind  string       `json:"kind"` // planned, line, found, door, window, passage, member or tree
	Name  string       `json:"name,omitempty"`
	Rooms string       `json:"rooms,omitempty"`
	To    string       `json:"to,omitempty"` // the device a line leads to
	Floor string       `json:"floor"`        // the floor it is shown on, "" the plot
	At    [][2]float64 `json:"at,omitempty"`
}

// Floor is one storey, or the plot with the id "", as far as a plan needs it.
type Floor struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Rooms    []FloorRoom    `json:"rooms"`
	Walls    [][][]float64  `json:"walls,omitempty"` // footprints, in mm
	Openings []FloorOpening `json:"openings,omitempty"`
	Outlines [][][]float64  `json:"outlines,omitempty"` // on the plot: boundary, house, areas
	Trees    [][]float64    `json:"trees,omitempty"`    // x, y, radius of the crown
	Devices  []FloorDevice  `json:"devices"`
	Lines    []FloorLine    `json:"lines"`
	Ground   bool           `json:"ground,omitempty"` // the storey from which one steps into the garden
}

// FloorOpening is a door, a window or a passage as a plan shows it.
type FloorOpening struct {
	Kind    string          `json:"kind"` // door, window or passage
	Polygon [][]float64     `json:"polygon"`
	Leaves  [][3][2]float64 `json:"leaves,omitempty"` // hinge, closed, open
}

type FloorRoom struct {
	Name    string      `json:"name"`
	Polygon [][]float64 `json:"polygon"`
}

type FloorDevice struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Name    string  `json:"name"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Planned bool    `json:"planned,omitempty"`
	Color   string  `json:"color,omitempty"`
}

type FloorLine struct {
	ID      string       `json:"id"`
	Type    string       `json:"type"`
	Name    string       `json:"name,omitempty"`
	Planned bool         `json:"planned,omitempty"`
	System  string       `json:"system,omitempty"` // type of its system
	Color   string       `json:"color,omitempty"`
	Size    string       `json:"size,omitempty"`
	Conduit string       `json:"conduit,omitempty"`
	From    string       `json:"from"`
	To      string       `json:"to"`
	Points  []FloorPoint `json:"points"`
}

// FloorPoint is a place a line runs through. Height is above the floor, depth below the terrain.
type FloorPoint struct {
	ID     string   `json:"id,omitempty"` // of the point or node, to say what was measured there
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Height *float64 `json:"height,omitempty"`
	Depth  *float64 `json:"depth,omitempty"`
	Out    bool     `json:"outside,omitempty"` // it lies on the plot
}

func (j *job) planned(ctx context.Context, now *state) (*Result, error) {
	lang := j.Input.Tool.Language
	a := PlannedAnswer{Plan: planning.List(now.b, now.result.Geometry, lang), Findings: []check.Finding{}}
	planned := map[string]bool{}
	for _, id := range planning.Planned(now.b) {
		planned[id] = true
	}
	for _, f := range now.found {
		if f.Rule == "line_size_unreadable" && len(a.Plan.Lines) > 0 {
			a.Findings = append(a.Findings, f)
		} else if slices.ContainsFunc(f.Objects, func(id string) bool { return planned[id] }) &&
			(strings.HasPrefix(f.Rule, "planned_") || f.Rule == "line_shallow" || f.Rule == "line_near_tree" || f.Rule == "position_missing") {
			a.Findings = append(a.Findings, f)
		}
	}
	if j.Input.Tool.Name == ToolDrafting {
		name := func(kind, category string) string {
			names := now.b.Registry.Describe(kind, category).Names
			if n := names[i18n.Language(lang)]; n != "" {
				return n
			}
			return names["en"]
		}
		for _, t := range planning.LineTypes() {
			for i, system := range planning.Systems(t) {
				words := name(t, "segment")
				if len(planning.Systems(t)) > 1 {
					words += " · " + name(system, "system")
				}
				if i == 0 {
					system = ""
				}
				color := now.b.Registry.Describe(planning.Systems(t)[i], "system").Color
				a.LineTypes = append(a.LineTypes, Choice{t, system, words, colorOf(color)})
			}
		}
		for _, t := range now.b.Registry.Types() {
			if discipline, _, _ := strings.Cut(t.Type, ":"); t.Category == "node" && (discipline == "elec" || discipline == "net" || discipline == "plumb" || discipline == "hvac") {
				a.DeviceTypes = append(a.DeviceTypes, Choice{Type: t.Type, Name: name(t.Type, "node")})
			}
		}
		slices.SortFunc(a.DeviceTypes, func(x, y Choice) int { return strings.Compare(x.Name, y.Name) })
		a.Floors = floors(now.b, now.result.Geometry, lang, name)
		a.Things = things(now.b, now.result.Geometry, lang, name, a.Findings)
		for _, f := range a.Findings {
			a.Places = append(a.Places, f.Place)
		}
		return answeredWithin(a, visibleJSON, planBytes)
	}
	if len(a.Panels) > 0 {
		var err error
		if a.Sun, err = j.shade(ctx, now.b, now.result.Geometry, lang); err != nil {
			return nil, err
		}
		a.Overview.Shade(now.result.Geometry, a.Sun)
	}
	if err := a.Shorten(mostRafters, lang); err != nil {
		return nil, err
	}
	return answered(a)
}

func xy(p []geometry.Point3) [][]float64 {
	result := make([][]float64, len(p))
	for i, at := range p {
		result[i] = []float64{at[0], at[1]}
	}
	return result
}

func floors(b *building.Building, g *geometry.Geometry, lang string, name func(string, string) string) []Floor {
	said := func(names map[string]string, fallback *string, or string) string {
		if n := names[i18n.Language(lang)]; n != "" {
			return harmlessText(n)
		}
		if fallback != nil && *fallback != "" {
			return harmlessText(*fallback)
		}
		return or
	}
	color := func(system string) string { return colorOf(b.Registry.Describe(system, "system").Color) }
	var result []Floor
	storeys := slices.Clone(g.Storeys)
	slices.SortFunc(storeys, func(a, b *geometry.Storey) int { return a.Order - b.Order })
	level := map[string]*float64{}
	index := map[string]int{}
	for _, s := range storeys {
		level[s.ID] = s.Elevation.Value
		index[s.ID] = len(result)
		result = append(result, Floor{Ground: s.Order == 0 && g.Site != nil, ID: s.ID, Name: said(s.Names, s.Name, s.ID), Rooms: []FloorRoom{}, Devices: []FloorDevice{}, Lines: []FloorLine{}})
	}
	for _, r := range g.Rooms {
		if i, ok := index[r.Storey]; ok && r.State != building.Removed && len(r.Polygon) > 2 {
			room := FloorRoom{Name: said(r.Names, r.Name, "")}
			for _, p := range r.Polygon {
				room.Polygon = append(room.Polygon, []float64{p[0], p[1]})
			}
			result[i].Rooms = append(result[i].Rooms, room)
		}
	}
	for _, w := range g.Walls {
		if i, ok := index[w.Storey]; ok && w.State != building.Removed {
			for _, ring := range w.Footprint {
				var points [][]float64
				for _, p := range ring {
					points = append(points, []float64{p[0], p[1]})
				}
				result[i].Walls = append(result[i].Walls, points)
			}
		}
	}
	for _, o := range g.Openings {
		if i, ok := index[o.Storey]; ok && o.State != building.Removed {
			opening := FloorOpening{Kind: openingKind(o.Type),
				Polygon: xy([]geometry.Point3{o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0]})}
			if opening.Kind == "door" {
				opening.Leaves = draw.DoorLeaves(o)
			}
			result[i].Openings = append(result[i].Openings, opening)
		}
	}
	plot := Floor{Name: i18n.T(lang, "Plot"), Rooms: []FloorRoom{}, Devices: []FloorDevice{}, Lines: []FloorLine{}}
	if g.Site != nil {
		for _, s := range storeys {
			if s.Order == 0 && len(s.Outline) > 2 {
				var ring [][]float64
				for _, p := range s.Outline {
					ring = append(ring, []float64{p[0], p[1]})
				}
				plot.Outlines = append(plot.Outlines, ring)
			}
		}
		if g.Site.Boundary != nil {
			plot.Outlines = append(plot.Outlines, xy(g.Site.Boundary.Ring))
		}
		for _, a := range g.Site.Areas {
			if a.State != building.Removed {
				plot.Outlines = append(plot.Outlines, xy(a.Ring))
			}
		}
		for _, o := range g.Site.Objects {
			if o.Type == "site:tree" && o.State != building.Removed {
				plot.Trees = append(plot.Trees, []float64{o.Position[0], o.Position[1], o.Size[0] / 2})
			}
		}
	}
	floating := g.Floating()
	nodes := map[string]*geometry.Node{}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			nodes[n.ID] = n
			// the neutral end of a planned line is an open end, not a device somebody chose
			if n.State == building.Removed || !n.Determined || n.Surface != nil || strings.HasPrefix(n.ID, planning.OpenEnd) {
				continue
			}
			device := FloorDevice{ID: n.ID, Type: n.Type, Name: said(n.Names, n.Name, name(n.Type, "node")), X: n.Position[0], Y: n.Position[1], Planned: n.State == building.Planned, Color: color(s.Type)}
			if i, ok := index[n.Storey]; ok {
				result[i].Devices = append(result[i].Devices, device)
			}
			if n.Ground != nil {
				plot.Devices = append(plot.Devices, device)
			}
		}
	}
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			if x.State == building.Removed || len(x.Polyline) < 2 {
				continue
			}
			from, _, _ := strings.Cut(x.From, "/")
			to, _, _ := strings.Cut(x.To, "/")
			floors := floating.Along(x)
			line := func(floor *float64) FloorLine {
				l := FloorLine{ID: x.ID, Type: x.Type, Name: said(x.Names, x.Name, ""), Planned: x.State == building.Planned, System: s.Type, Color: color(s.Type), From: from, To: to}
				l.Conduit, _ = x.Props["site.conduit"].(string)
				if sizes, ok := x.Size.([]any); ok && len(sizes) == 1 {
					l.Size = harmlessText(fmt.Sprint(sizes[0]))
				}
				for i, at := range x.Polyline {
					p := FloorPoint{X: at[0], Y: at[1]}
					switch {
					case i == 0:
						p.ID = from
					case i == len(x.Polyline)-1:
						p.ID = to
					case i < len(x.Points) && x.Points[i] != nil:
						p.ID = *x.Points[i]
					}
					if i < len(x.Ground) && x.Ground[i] != nil {
						p.Depth, p.Out = x.Ground[i].Depth, true
					} else if floor != nil && floors[i] == "" {
						h := at[2] - *floor
						p.Height = &h
					}
					l.Points = append(l.Points, p)
				}
				return l
			}
			for _, storey := range x.Storeys {
				if i, ok := index[storey]; ok {
					result[i].Lines = append(result[i].Lines, line(level[storey]))
				}
			}
			if len(x.Ground) > 0 && slices.ContainsFunc(x.Ground, func(p *geometry.Ground) bool { return p != nil }) {
				plot.Lines = append(plot.Lines, line(new(float64)))
			}
		}
	}
	if g.Site != nil {
		result = append(result, plot)
	}
	return result
}

func (j *job) planning(ctx context.Context, now *state) (*Result, error) {
	var args PlanSteps
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	// all that is needed of the old geometry, which goes before the new one is computed
	before := &geometry.Result{Geometry: &geometry.Geometry{Solar: now.result.Geometry.Solar}}
	asks := j.Input.Tool.Via == "browser" && !j.Input.Tool.Confirmed
	var fields []planning.Field
	if asks && len(before.Geometry.Solar) > 0 {
		fields = planning.List(now.b, now.result.Geometry, j.Input.Tool.Language).Panels
	}
	steps := args.Steps
	if len(steps) == 0 {
		steps = []PlanStep{{Request: args.Request}}
	}
	figures := figuresOf(now.result.Geometry, steps)
	files, done, names, err := j.planSteps(ctx, now, steps)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Names: names}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	if len(steps) > 1 {
		done = lasting(done, now.b, after.b)
	}
	for _, part := range []struct {
		what string
		ids  []string
	}{{"planned", done.Created}, {"dropped", done.Removed}, {"built", done.Built}} {
		if len(part.ids) > 0 {
			c.Remarks = append(c.Remarks, fmt.Sprintf("%s: %s", part.what, strings.Join(part.ids, ", ")))
		}
	}
	is := figuresOf(after.result.Geometry, steps)
	for _, key := range slices.Sorted(maps.Keys(figures)) {
		if is[key] == nil {
			c.Remarks = append(c.Remarks, fmt.Sprintf("no longer recorded, because it was left out: %s (was %v)", key, figures[key]))
		}
	}
	losses := planning.Losses(now.b, before, after.result, done.Created, j.Input.Tool.Language)
	if asks && len(losses) > 0 {
		return nil, costs(losses, fields, j.Input.Tool.Language)
	}
	for _, x := range losses {
		c.Remarks = append(c.Remarks, x.String(j.Input.Tool.Language))
	}
	if j.Input.Tool.Via != "browser" {
		if c.Panels, err = j.panelsNow(ctx, after, steps, before.Geometry.Solar); err != nil {
			return nil, err
		}
	}
	return j.changedTo(ctx, now, after, c)
}

// figuresOf are the radio figures of the devices a change is about. A band is given as a whole: a figure left out of it is
// not known any more.
func figuresOf(g *geometry.Geometry, steps []PlanStep) map[string]any {
	figures := map[string]any{}
	asked := map[string]bool{}
	for _, s := range steps {
		if s.Radio != nil && s.Radio.Device != "" {
			asked[s.Radio.Device] = true
		}
	}
	if len(asked) == 0 {
		return figures
	}
	keys := []string{radio.MeantKey}
	for _, b := range radio.Bands() {
		keys = append(keys, radio.PowerKey(b.ID), radio.GainKey(b.ID))
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			for _, key := range keys {
				if v := n.Props[key]; asked[n.ID] && v != nil {
					name := key
					if len(asked) > 1 {
						name += " of " + n.ID
					}
					figures[name] = v
				}
			}
		}
	}
	return figures
}

// PanelsChange is what read_plan would say about a field of solar panels after a change.
type PanelsChange struct {
	Fields []planning.Field    `json:"fields"`
	Sun    []planning.FieldSun `json:"sun,omitempty"`
	// SunMissing names what is not recorded and needed for the shade: latitude, north.
	SunMissing []string `json:"sun_missing,omitempty"`
	// SunWithout says which things cast no shade in these numbers, or one of an assumed size.
	SunWithout []string `json:"sun_without,omitempty"`
	Note       string   `json:"note"`
}

// panelsNow describes the fields that were changed. One without any panel is refused: there would be nothing to store.
func (j *job) panelsNow(ctx context.Context, after *state, steps []PlanStep, was []*geometry.SolarField) (*PanelsChange, error) {
	lang := j.Input.Tool.Language
	asked := map[string]int{} // the last step about a field
	layout := map[string]bool{}
	for i, s := range steps {
		if p := s.Panels; p != nil && s.id != "" {
			asked[s.id] = i
			layout[s.id] = layout[s.id] || p.ID == "" || p.Roof != "" || p.Plane != "" || p.Width != nil || p.Length != nil || p.Upright != nil ||
				p.Gap != nil || p.Edge != nil || p.Clearance != nil
		}
	}
	if len(asked) == 0 {
		return nil, nil
	}
	list := planning.List(after.b, after.result.Geometry, lang)
	c := &PanelsChange{Note: list.PanelsNote}
	for _, f := range list.Panels {
		step, ok := asked[f.ID]
		if !ok {
			continue
		}
		had := slices.ContainsFunc(was, func(x *geometry.SolarField) bool { return x.ID == f.ID && len(x.Panels) > 0 })
		if f.Count == 0 && len(f.Without) == 0 && (layout[f.ID] || had) { // else only the name or power of an empty field changes
			return nil, inStep(noPanels(f, list, lang), step, len(steps))
		}
		c.Fields = append(c.Fields, f)
	}
	sun, err := j.shade(ctx, after.b, after.result.Geometry, lang)
	if err != nil {
		return nil, err
	}
	c.SunMissing = sun.Missing
	for _, x := range []struct {
		text  string
		names []string
	}{{planning.UncountedText, sun.Uncounted}, {planning.OpenText, sun.Open}, {planning.LeftOutText, sun.LeftOut}, {planning.GuessedText, sun.Guessed}} {
		if len(x.names) > 0 {
			c.SunWithout = append(c.SunWithout, i18n.T(lang, x.text, harmlessText(planning.Names(lang, x.names))))
		}
	}
	for _, f := range sun.Fields {
		if _, ok := asked[f.ID]; ok {
			c.Sun = append(c.Sun, f)
		}
	}
	return c, nil
}

// noPanels says why not a single panel lies in a field.
func noPanels(f planning.Field, list planning.Plan, lang string) error {
	switch {
	case f.TooMany:
		return fault.New(fault.Usage, "panels", "no panel is planned: the building would have more panels than the program can lay")
	case !f.Known:
		return fault.New(fault.Usage, "panels", "no panel is planned: the place of the roof is not known yet")
	}
	area := 0.0
	if i := slices.IndexFunc(list.Roofs, func(s planning.Slope) bool { return s.Roof == f.Roof && s.Plane == f.Plane }); i >= 0 {
		area = list.Roofs[i].Area
	}
	across, up := f.Length, f.Width
	if f.Upright {
		across, up = up, across
	}
	free := slices.Clone(f.KeptFree)
	for _, x := range list.Panels {
		if x.ID != f.ID && x.Roof == f.Roof && x.Plane == f.Plane && x.Count > 0 {
			free = append(free, x.Title(lang))
		}
	}
	if len(free) == 0 {
		return fault.New(fault.Usage, "panels", "no panel fits, so there is nothing to store. This side of the roof has %.1f m²; a panel takes %.0f mm along it and %.0f mm up, and stays %.0f mm away from its edges",
			area, across, up, f.Edge)
	}
	return fault.New(fault.Usage, "panels", "no panel fits, so there is nothing to store. This side of the roof has %.1f m²; a panel takes %.0f mm along it and %.0f mm up, stays %.0f mm away from its edges and goes around: %s",
		area, across, up, f.Edge, harmlessText(planning.Names(lang, free)))
}

// costs are the lines a person reads before a change takes panels from a field. The page names it as its card does.
func costs(losses []planning.Loss, fields []planning.Field, lang string) error {
	var list fault.List
	for _, x := range losses {
		name := harmlessText(x.Name)
		if i := slices.IndexFunc(fields, func(f planning.Field) bool { return f.ID == x.ID }); i >= 0 {
			name = harmlessText(fields[i].Title(lang))
		}
		if x.TooMany {
			list = append(list, fault.New(fault.Expectation, x.ID, "%s: no panels any more, %d before. The building would have more panels than the program can lay", name, x.Before))
		} else {
			list = append(list, fault.New(fault.Expectation, x.ID, "%s: %d panels instead of %d", name, x.After, x.Before))
		}
	}
	return list
}

func colorOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func openingKind(kind string) string {
	switch {
	case strings.Contains(kind, "window") || strings.Contains(kind, "skylight"):
		return "window"
	case strings.Contains(kind, "door") || strings.Contains(kind, "gate"):
		return "door"
	}
	return "passage"
}

// things describes what the findings name.
func things(b *building.Building, g *geometry.Geometry, lang string, name func(string, string) string, findings []check.Finding) map[string]Thing {
	wanted := map[string]bool{}
	for _, f := range findings {
		for _, id := range f.Objects {
			wanted[id] = true
		}
	}
	result := map[string]Thing{}
	given := func(names map[string]string, fallback *string) string {
		return harmlessText(cmp.Or(names[i18n.Language(lang)], colorOf(fallback)))
	}
	rooms := map[string]string{}
	for _, r := range g.Rooms {
		rooms[r.ID] = given(r.Names, r.Name)
	}
	points := func(p ...geometry.Point3) (at [][2]float64) {
		for _, x := range p {
			at = append(at, [2]float64{x[0], x[1]})
		}
		return at
	}
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			if !wanted[x.ID] {
				continue
			}
			t := Thing{Kind: "line", Name: given(x.Names, x.Name), Rooms: name(x.Type, "segment"), At: points(x.Polyline...)}
			if x.State == building.Planned {
				t.Kind = "planned"
				end, _, _ := strings.Cut(x.To, "/")
				if n := b.Node(end); n != nil && !strings.HasPrefix(end, planning.OpenEnd) {
					t.To = harmlessText(cmp.Or(n.Names[i18n.Language(lang)], colorOf(n.Name), name(n.Type, "node")))
				}
			}
			if len(x.Storeys) > 0 && !slices.ContainsFunc(x.Ground, func(p *geometry.Ground) bool { return p != nil }) {
				t.Floor = x.Storeys[0]
			}
			result[x.ID] = t
		}
	}
	for _, o := range g.Openings {
		if !wanted[o.ID] {
			continue
		}
		t := Thing{Kind: openingKind(o.Type), Name: given(o.Names, o.Name), Floor: o.Storey, At: points(o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0])}
		var between []string
		for _, id := range o.Rooms {
			if id != nil && rooms[*id] != "" {
				between = append(between, rooms[*id])
			}
		}
		t.Rooms = strings.Join(between, " – ")
		result[o.ID] = t
	}
	for _, e := range g.Elements {
		if !wanted[e.ID] || len(e.Solids) == 0 {
			continue
		}
		t := Thing{Kind: "member", Name: given(e.Names, e.Name), Rooms: name(e.Type, "element")}
		for _, x := range e.Solids {
			t.At = append(t.At, points(x.Bottom...)...)
		}
		if len(e.Storeys) > 0 {
			t.Floor = e.Storeys[0]
		}
		result[e.ID] = t
	}
	if g.Site != nil {
		for _, o := range g.Site.Objects {
			if wanted[o.ID] {
				result[o.ID] = Thing{Kind: "tree", Name: given(o.Names, o.Name), At: points(o.Position)}
			}
		}
		for _, f := range g.Site.Found {
			if wanted[f.ID] {
				result[f.ID] = Thing{Kind: "found", At: points(f.Spots...)}
			}
		}
	}
	shown := *g
	board.Attach(b, &geometry.Result{Geometry: &shown})
	for _, f := range shown.Found {
		if wanted[f.ID] {
			t := Thing{Kind: "found", Name: strconv.Itoa(f.Number)}
			for _, p := range f.Points {
				t.At, t.Floor = append(t.At, points(p.P)...), p.Storey
			}
			result[f.ID] = t
		}
	}
	return result
}

// Middle is where to look for a thing that is no line.
func (t Thing) Middle() (at [2]float64, known bool) {
	for _, p := range t.At {
		at[0], at[1] = at[0]+p[0]/float64(len(t.At)), at[1]+p[1]/float64(len(t.At))
	}
	return at, len(t.At) > 0
}

// sideOf is what the side of the roof is called on which a field of panels lies, with a number where there are more fields.
func sideOf(b *building.Building, g *geometry.Geometry, field, lang string) string {
	i := slices.IndexFunc(g.Solar, func(f *geometry.SolarField) bool { return f.ID == field })
	if i < 0 {
		return ""
	}
	on, name := g.Solar[i].OnRoof, field
	for _, s := range planning.Slopes(b, g, lang) {
		if s.Roof == on.Roof && s.Plane == on.Plane {
			name = s.Name
		}
	}
	number, all := 0, 0
	for k, f := range g.Solar {
		if f.OnRoof == on {
			all++
			if k <= i {
				number++
			}
		}
	}
	if all > 1 {
		name += " " + strconv.Itoa(number)
	}
	return name
}
