package survey

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/survey"
)

// The plot itself: its name, its boundary, and a rough boundary from the few things people know.

// RoughPlot is what people know about a plot that nobody has measured. Lengths are texts as people give them.
type RoughPlot struct {
	Area    float64   `json:"area_m2" jsonschema:"area of the whole plot in m², as the person says it"`
	Width   string    `json:"width" jsonschema:"width along the street: 20000 (mm), 20m"`
	Street  string    `json:"to_street" jsonschema:"distance from the wall of the house to the edge at the street"`
	Wall    [2]string `json:"wall" jsonschema:"the two corners of the house at the ends of the wall that faces the street: letters as on the sheet of the plot, or ids. If you do not know them, give any two: the refusal lists every wall with its letters and its length, ask the person by that"`
	Left    string    `json:"left,omitempty" jsonschema:"distance from the house to the left edge, as seen from the street; without it the house is put in the middle, which is a guess"`
	Replace bool      `json:"replace,omitempty" jsonschema:"the plot has a boundary and the person has agreed that the guess replaces it"`
}

func (r *RoughPlot) read(note string) (rough plot.Rough, err error) {
	rough = plot.Rough{Area: r.Area, Wall: r.Wall, Replace: r.Replace, Note: note}
	for _, x := range []struct {
		text   string
		target *float64
	}{{r.Width, &rough.Width}, {r.Street, &rough.Street}} {
		m, err := furniture.ParseMeasure(x.text)
		if err != nil {
			return rough, err
		}
		*x.target = m.Value
	}
	if r.Left != "" {
		m, err := furniture.ParseMeasure(r.Left)
		if err != nil {
			return rough, err
		}
		rough.Left = &m.Value
	}
	return rough, nil
}

// roughPlot proposes a boundary and says how it came about.
func (j *job) roughPlot(ctx context.Context, e *editor, r *RoughPlot) (remarks []string, err error) {
	if r == nil {
		return nil, fault.New(fault.Usage, "", "rough_plot is missing")
	}
	rough, err := r.read(roughNote)
	if err != nil {
		return nil, err
	}
	err = j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		g := catalogue.Derived.Geometry
		change, err := plot.Begin(catalogue.Building, g, furniture.Origin{Source: "assumption", By: j.Input.Tool.By, Date: j.Input.Tool.day()})
		if err != nil {
			return err
		}
		if plot.Outwards(g, find(change, r.Wall[0]), find(change, r.Wall[1])) == 0 {
			var walls []string
			for _, w := range plot.Walls(g) {
				walls = append(walls, fmt.Sprintf("%s-%s (%s m)", w.From, w.To, metres(w.Length)))
			}
			return fault.New(fault.Usage, "wall", "ask which wall of the house faces the street, one of %s", strings.Join(walls, ", "))
		}
		p, err := change.Propose(rough)
		if err != nil {
			return err
		}
		remarks = roughRemarks(p)
		_, err = change.Write(ctx, store, j.Input.Tool.day()+"-plot")
		return err
	})
	return remarks, err
}

func find(c *plot.Change, name string) string {
	id, _ := c.Places.Find(name)
	return id
}

const legalNote = "This is no survey and says nothing about the legal boundary."

const roughNote = "guessed from area, width and distance to the street, as a rectangle parallel to the house"

func metres(mm float64) string { return strings.TrimSuffix(fmt.Sprintf("%.2f", mm/1000), ".00") }

func roughRemarks(p *plot.Proposal) []string {
	where := fmt.Sprintf("%s m to the left of the house and %s m to its right, as seen from the street", metres(p.Left), metres(p.Right))
	if p.Middle {
		where += "; nobody has said where the house stands, so it was put in the middle"
	}
	remarks := []string{
		fmt.Sprintf("The boundary is a guess, not measured: a rectangle parallel to the house. Real plots often differ. Each corner may be off by %s m or more.", metres(p.Sigma)),
		fmt.Sprintf("Depth: %s m² / %s m = %s m.", fmt.Sprintf("%.10g", p.Area), metres(p.Width), metres(p.Depth)),
		fmt.Sprintf("Behind the house: %s m - %s m to the street - %s m from that wall to the back of the house = %s m.", metres(p.Depth), metres(p.Street), metres(p.House[1]), metres(p.Behind)),
		"Beside the house: " + where + ".",
		legalNote,
		fmt.Sprintf("Corners %s, from the left at the street around to the left at the back. Measured distances to a corner replace the guess.", strings.Join(p.Names[:], ", ")),
	}
	if len(p.Before) > 0 {
		remarks = append(remarks, fmt.Sprintf("It replaces the boundary %s.", strings.Join(p.Before, ", ")))
		if p.Stay {
			remarks = append(remarks, "The points of that boundary stay on the plot, the guess gets new ones.")
		}
	}
	if len(p.Outside) > 0 {
		remarks = append(remarks, fmt.Sprintf("These known points would lie outside the guessed boundary: %s. One of the values is wrong, or the plot is no such rectangle.", strings.Join(p.Outside, ", ")))
	}
	return remarks
}

// byName takes the letters of the sheet of the plot for the points of a boundary too, as rough_plot does, also those of
// points that an earlier step has added.
func (e *editor) byName(now *state, values json.RawMessage) (json.RawMessage, error) {
	var all map[string]json.RawMessage
	var boundary []string
	if json.Unmarshal(values, &all) != nil || json.Unmarshal(all["boundary"], &boundary) != nil || boundary == nil {
		return values, nil
	}
	_, root, err := e.plotFile("plot")
	if err != nil {
		return nil, err
	}
	places := plot.NewPlaces(now.result.Geometry)
	if points := root.Get("points"); points != nil {
		for _, x := range points.Items {
			id := text(x, "id")
			places.Name(id, id)
			if label := text(x, "label"); label != "" {
				places.Name(label, id)
			}
		}
	}
	for i, name := range boundary {
		if !places.Has(name) {
			return nil, fault.New(fault.Ref, "boundary", "there is no point %s. Take the letter from the sheet of the plot, or the id. A new point has to be added before the boundary", name)
		}
		id, err := places.Find(name)
		if err != nil {
			return nil, err
		}
		boundary[i] = id
	}
	points, err := json.Marshal(boundary)
	if err != nil {
		return nil, err
	}
	all["boundary"] = points
	return json.Marshal(all)
}

// setPlot changes what describes the plot as a whole. A merge patch takes nothing else into the file.
func (e *editor) setPlot(id string, values *canon.Node) error {
	path, root, err := e.plotFile(cmp.Or(id, "plot"))
	if err != nil {
		return err
	}
	if root == nil {
		return fault.New(fault.Ref, "plot", "there is no %s %q", "plot", id)
	}
	if name := values.Get("name"); name != nil && len([]rune(name.Text)) > longestPlot {
		return fault.New(fault.Usage, "name", "a name has up to %d characters", longestPlot)
	}
	if name := values.Get("name"); name != nil && name.Kind != canon.Null && (strings.TrimSpace(name.Text) == "" || strings.ContainsFunc(name.Text, unicode.IsControl)) {
		return fault.New(fault.Usage, "name", "a name is one line and not blank")
	}
	target := root.Get("plot")
	if given := values.Get("id"); given != nil && given.Text != text(target, "id") {
		return fault.New(fault.Usage, "", "an id cannot be changed; add a new object and remove the old one")
	}
	merge(target, values)
	e.dirty[path] = true
	return nil
}

const longestPlot = 80 // characters of its name

// around says where the boundary runs, so that a preview shows it for a new plot too.
func (e *editor) around(before []string) []string {
	root := e.roots[plot.File]
	if root == nil || root.Get("plot").Get("boundary") == nil {
		return []string{"The plot has no boundary."}
	}
	var points []string
	for _, x := range root.Get("plot").Get("boundary").Items {
		points = append(points, x.Text)
	}
	remarks := []string{fmt.Sprintf("The boundary runs along %s and back to the first. %s", strings.Join(points, ", "), legalNote)}
	if len(before) > 0 && !slices.Equal(before, points) {
		remarks = append(remarks, fmt.Sprintf("It replaces the boundary %s, whose points stay on the plot.", strings.Join(before, ", ")))
	}
	return remarks
}

// changedPlot is changed for a boundary: one that crosses itself is refused, and one that leaves out the house is named.
func (j *job) changedPlot(ctx context.Context, now *state, files map[string][]byte, c Change) (*Result, error) {
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	if err := crossed(after); err != nil {
		return nil, err
	}
	if plot.HouseBeyond(after.result.Geometry) {
		c.Remarks = append(c.Remarks, "The house, or a part of it, lies outside this boundary. Ask the person whether that is right: often a wrong point is in it.")
	}
	if lost := unplaced(after); len(lost) > 0 {
		c.Remarks = append(c.Remarks, "The boundary has no area yet, because these points have no place: "+some(lost)+". Measure each from two or more known points.")
	}
	return j.changedTo(ctx, now, after, c)
}

func boundaryOf(b *building.Building) []string {
	if b.Plot == nil {
		return nil
	}
	return b.Plot.Boundary
}
