package survey

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/planning"
)

// The plan of a building: see package planning.
const (
	ToolPlanning = "planning"      // changes it
	ToolPlanned  = "planned"       // what is planned, what it needs and what it would run into
	ToolDrafting = "drafting_page" // the same, with what a page needs to draw on
)

// PlannedAnswer is what ToolPlanned answers.
type PlannedAnswer struct {
	planning.Plan
	Findings    []check.Finding `json:"findings"`
	LineTypes   []Choice        `json:"line_types,omitempty"`
	DeviceTypes []Choice        `json:"device_types,omitempty"`
	Floors      []Floor         `json:"floors,omitempty"`
}

// Choice is a type that can be planned, in words.
type Choice struct {
	Type   string `json:"type"`
	System string `json:"system,omitempty"` // of a line that can belong to several kinds of system
	Name   string `json:"name"`
}

// Floor is one storey, or the plot with the id "", as far as a plan needs it.
type Floor struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Rooms    []FloorRoom   `json:"rooms"`
	Openings [][][]float64 `json:"openings,omitempty"` // the footprint of each, in mm
	Outlines [][][]float64 `json:"outlines,omitempty"` // on the plot: boundary, house, areas
	Trees    [][]float64   `json:"trees,omitempty"`    // x, y, radius of the crown
	Devices  []FloorDevice `json:"devices"`
	Lines    []FloorLine   `json:"lines"`
	Ground   bool          `json:"ground,omitempty"` // the storey from which one steps into the garden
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
}

type FloorLine struct {
	ID      string       `json:"id"`
	Type    string       `json:"type"`
	Name    string       `json:"name,omitempty"`
	Planned bool         `json:"planned,omitempty"`
	System  string       `json:"system,omitempty"` // type of its system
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

func (j *job) planned(_ context.Context, now *state) (*Result, error) {
	lang := j.Input.Tool.Language
	a := PlannedAnswer{Plan: planning.List(now.b, now.result.Geometry, lang), Findings: []check.Finding{}}
	planned := map[string]bool{}
	for _, id := range planning.Planned(now.b) {
		planned[id] = true
	}
	for _, f := range now.found {
		if slices.ContainsFunc(f.Objects, func(id string) bool { return planned[id] }) &&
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
				a.LineTypes = append(a.LineTypes, Choice{t, system, words})
			}
		}
		for _, t := range now.b.Registry.Types() {
			if discipline, _, _ := strings.Cut(t.Type, ":"); t.Category == "node" && (discipline == "elec" || discipline == "net" || discipline == "plumb" || discipline == "hvac") {
				a.DeviceTypes = append(a.DeviceTypes, Choice{Type: t.Type, Name: name(t.Type, "node")})
			}
		}
		slices.SortFunc(a.DeviceTypes, func(x, y Choice) int { return strings.Compare(x.Name, y.Name) })
		a.Floors = floors(now.b, now.result.Geometry, lang, name)
		return answeredWith(a, visibleJSON)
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
	var result []Floor
	storeys := slices.Clone(g.Storeys)
	slices.SortFunc(storeys, func(a, b *geometry.Storey) int { return a.Order - b.Order })
	level := map[string]float64{}
	index := map[string]int{}
	for _, s := range storeys {
		if s.Elevation.Value != nil {
			level[s.ID] = *s.Elevation.Value
		}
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
	for _, o := range g.Openings {
		if i, ok := index[o.Storey]; ok && o.State != building.Removed {
			result[i].Openings = append(result[i].Openings, xy([]geometry.Point3{o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0]}))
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
	nodes := map[string]*geometry.Node{}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			nodes[n.ID] = n
			if n.State == building.Removed || !n.Determined || n.Surface != nil {
				continue
			}
			device := FloorDevice{ID: n.ID, Type: n.Type, Name: said(n.Names, n.Name, name(n.Type, "node")), X: n.Position[0], Y: n.Position[1], Planned: n.State == building.Planned}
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
			line := func(floor float64) FloorLine {
				l := FloorLine{ID: x.ID, Type: x.Type, Name: said(x.Names, x.Name, ""), Planned: x.State == building.Planned, System: s.Type, From: from, To: to}
				l.Conduit, _ = x.Props["site.conduit"].(string)
				if sizes, ok := x.Props["core.size"].([]any); ok && len(sizes) == 1 {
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
					} else {
						h := at[2] - floor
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
				plot.Lines = append(plot.Lines, line(0))
			}
		}
	}
	if g.Site != nil {
		result = append(result, plot)
	}
	return result
}

func (j *job) planning(ctx context.Context, now *state) (*Result, error) {
	var args planning.Request
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	day, _, _ := strings.Cut(j.Input.Tool.Time, "T")
	if day == "" {
		day = time.Now().UTC().Format(time.DateOnly)
	}
	files, done, err := planning.Apply(now.b, now.result.Geometry, now.files, args, day)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed}
	for _, part := range []struct {
		what string
		ids  []string
	}{{"planned", done.Created}, {"dropped", done.Removed}, {"built", done.Built}} {
		if len(part.ids) > 0 {
			c.Remarks = append(c.Remarks, fmt.Sprintf("%s: %s", part.what, strings.Join(part.ids, ", ")))
		}
	}
	return j.changed(ctx, now, files, c)
}
