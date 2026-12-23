package building

import (
	"context"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/object"
)

const (
	categoryBuilding = "building"
	categoryStorey   = "storey"
	categoryBuildUp  = "build_up"
	categoryAxis     = "axis"
	categoryPoint    = "point"
	categoryRoom     = "room"
	categoryWall     = "wall"
	categoryOpening  = "opening"
	categoryElement  = "element"
	categorySystem   = "system"
	categoryNode     = "node"
	categorySegment  = "segment"
	categoryControl  = "control"
	categoryFitting  = "fitting"
	categoryPlot     = "plot"
)

var prefixes = map[string]string{
	categoryStorey: "s-", categoryRoom: "r-", categoryPoint: "p-", categoryWall: "w-", categoryOpening: "op-",
	categoryElement: "e-", categoryNode: "n-", categorySegment: "g-", categorySystem: "sys-", categoryBuildUp: "b-",
	categoryControl: "c-", categoryAxis: "ax-", categoryBuilding: "bldg-",
	categoryFitting: "fit-", categoryPlot: "plot-",
}

func (l *loader) add(category, id string, object any, file, owner string) {
	known, exists := l.b.index[id]
	switch {
	case exists:
		l.problems = append(l.problems, fault.New(fault.DuplicateID, file, "%s is already used in %s", id, known.file))
	case !strings.HasPrefix(id, prefixes[category]):
		l.problems = append(l.problems, fault.New(fault.Ref, file+" ("+id+")",
			"id of a %s starts with '%s'", category, prefixes[category]))
	default:
		l.b.index[id] = entry{category, object, file, owner}
	}
}

func (l *loader) points(points []*Point, file, owner string) {
	for _, p := range points {
		l.add(categoryPoint, p.ID, p, file, owner)
	}
	l.b.Points = append(l.b.Points, points...)
}

type storeyFile struct {
	Storey struct {
		ID           string     `json:"id"`
		Outline      []string   `json:"outline"`
		OutlineParts [][]string `json:"outline_parts"`
	} `json:"storey"`
	Points   []*Point   `json:"points"`
	Rooms    []*Room    `json:"rooms"`
	Walls    []*Wall    `json:"walls"`
	Openings []*Opening `json:"openings"`
}

// objects turns the files into typed objects and indexes them by id.
func (l *loader) objects(ctx context.Context) error {
	described := map[string]int{}
	for _, f := range l.b.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := l.file(f, described); err != nil {
			return err
		}
	}
	if len(l.b.index) > l.limits.Objects {
		return fault.New(fault.Limit, "model", "more than %d objects", l.limits.Objects)
	}
	for _, s := range l.b.Storeys {
		if n := described[s.ID]; n != 1 {
			l.problems = append(l.problems, fault.New(fault.Ref, "model/building.yaml",
				"%s needs exactly one file under model/storeys, found %d", s.ID, n))
		}
	}
	return l.problems.Err()
}

func (l *loader) file(f File, described map[string]int) error {
	b := l.b
	if f.Path == l.configFile {
		return l.decode(f, &b.Config)
	}
	switch dir, _, _ := strings.Cut(strings.TrimPrefix(f.Path, "model/"), "/"); dir {
	case "building.yaml":
		content := struct {
			Building *Info       `json:"building"`
			Storeys  *[]*Storey  `json:"storeys"`
			BuildUps *[]*BuildUp `json:"build_ups"`
			Grid     *[]*Axis    `json:"grid"`
			Points   []*Point    `json:"points"`
		}{Building: &b.Info, Storeys: &b.Storeys, BuildUps: &b.BuildUps, Grid: &b.Grid}
		if err := l.decode(f, &content); err != nil {
			return err
		}
		l.add(categoryBuilding, b.Info.ID, &b.Info, f.Path, "")
		for i, s := range b.Storeys {
			b.storeyIndex[s.ID] = i
			l.add(categoryStorey, s.ID, s, f.Path, "")
		}
		for _, u := range b.BuildUps {
			l.add(categoryBuildUp, u.ID, u, f.Path, "")
		}
		for _, a := range b.Grid {
			l.add(categoryAxis, a.ID, a, f.Path, "")
		}
		l.points(content.Points, f.Path, "")
	case "storeys":
		var content storeyFile
		if err := l.decode(f, &content); err != nil {
			return err
		}
		id := content.Storey.ID
		described[id]++
		l.points(content.Points, f.Path, id)
		for _, r := range content.Rooms {
			l.add(categoryRoom, r.ID, r, f.Path, id)
		}
		for _, w := range content.Walls {
			l.add(categoryWall, w.ID, w, f.Path, id)
		}
		for _, o := range content.Openings {
			l.add(categoryOpening, o.ID, o, f.Path, id)
		}
		if s := b.Storey(id); s == nil {
			l.problems = append(l.problems, fault.New(fault.Ref, f.Path, "%s is not listed in model/building.yaml", id))
		} else {
			s.Outline, s.OutlineParts = content.Storey.Outline, content.Storey.OutlineParts
			s.Rooms, s.Walls, s.Openings = content.Rooms, content.Walls, content.Openings
		}
	case "elements":
		var content struct {
			Points   []*Point   `json:"points"`
			Elements []*Element `json:"elements"`
		}
		if err := l.decode(f, &content); err != nil {
			return err
		}
		l.points(content.Points, f.Path, "")
		for _, e := range content.Elements {
			l.add(categoryElement, e.ID, e, f.Path, "")
		}
		b.Elements = append(b.Elements, content.Elements...)
	case "systems":
		var content struct {
			System   *System    `json:"system"`
			Points   []*Point   `json:"points"`
			Nodes    []*Node    `json:"nodes"`
			Segments []*Segment `json:"segments"`
			Controls []Control  `json:"controls"`
		}
		if err := l.decode(f, &content); err != nil {
			return err
		}
		s := content.System
		s.Nodes, s.Segments, s.Controls = content.Nodes, content.Segments, content.Controls
		l.add(categorySystem, s.ID, s, f.Path, "")
		l.points(content.Points, f.Path, s.ID)
		for _, n := range s.Nodes {
			l.add(categoryNode, n.ID, n, f.Path, s.ID)
		}
		for _, g := range s.Segments {
			l.add(categorySegment, g.ID, g, f.Path, s.ID)
		}
		for i := range s.Controls {
			l.add(categoryControl, s.Controls[i].ID, &s.Controls[i], f.Path, s.ID)
		}
		b.Systems = append(b.Systems, s)
	case "plot.yaml":
		return l.plot(f)
	case "fittings.yaml":
		var content struct {
			Fittings []Fitting `json:"fittings"`
		}
		if err := l.decode(f, &content); err != nil {
			return err
		}
		for i := range content.Fittings {
			l.add(categoryFitting, content.Fittings[i].ID, &content.Fittings[i], f.Path, "")
		}
		b.Fittings = append(b.Fittings, content.Fittings...)
	case "bindings":
		var content struct {
			Bindings []Binding `json:"bindings"`
		}
		if err := l.decode(f, &content); err != nil {
			return err
		}
		b.Bindings = append(b.Bindings, content.Bindings...)
	case "objects":
		t, err := object.Decode(f.Root, f.Path)
		if err != nil {
			l.problems = append(l.problems, fault.All(err)...)
			return nil
		}
		b.templates[t.Name] = t
	}
	return nil
}
