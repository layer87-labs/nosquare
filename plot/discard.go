package plot

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
)

// discard takes something planned out of the model together with all that hangs on it: what was measured or said about
// it, the points that a course has worked out for it, and its links to other programs. A point that somebody measured,
// or that something else stands on, stays. The version before keeps everything.
func (c *Change) discard(id string) error {
	if by := standsOn(c.b, id); by != "" {
		return fault.New(fault.Usage, id, "%s stands on it; take that away first", by)
	}
	points, err := WorkedOut(c.b, c.g)
	if err != nil {
		return err
	}
	c.gone = map[string]bool{id: true}
	for point, of := range points {
		if of == id {
			c.gone[point] = true
		}
	}
	for _, list := range []string{"elements", "points"} {
		if l := c.root.Get(list); l != nil {
			l.Items = slices.DeleteFunc(l.Items, func(x *canon.Node) bool { return c.gone[x.Get("id").Text] })
		}
	}
	c.model = true
	for _, f := range c.b.Files {
		if !strings.HasPrefix(f.Path, "model/bindings/") || !slices.ContainsFunc(itemsOf(f.Root, "bindings"), c.bound) {
			continue
		}
		file, err := c.file(f.Path)
		if err != nil {
			return err
		}
		l := file.root.Get("bindings")
		l.Items = slices.DeleteFunc(l.Items, c.bound)
		c.use(file)
	}
	return nil
}

func (c *Change) bound(x *canon.Node) bool {
	target := x.Get("target")
	return target != nil && c.gone[target.Text]
}

// standsOn returns something of the building that cannot be without an element.
func standsOn(b *building.Building, id string) string {
	elements := b.Elements
	if b.Plot != nil {
		elements = slices.Concat(elements, b.Plot.Elements)
	}
	for _, e := range elements {
		if e.ID != id && (e.Around == id || e.Panels != nil && e.Panels.Roof == id || e.Placement != nil && e.Placement.Host.Element == id) {
			return e.ID
		}
	}
	for _, s := range b.Systems {
		for _, n := range s.Nodes {
			if n.Placement != nil && n.Placement.Host.Element == id {
				return n.ID
			}
		}
	}
	return ""
}

// withoutGone are the files of measurements without the rows about what was taken away. A row that replaced one of them
// and is about something else no longer names it.
func (c *Change) withoutGone(ctx context.Context, store building.Store) (files []*other, err error) {
	rows := map[string]bool{}
	for _, s := range c.b.Sessions {
		for _, o := range s.Rows {
			if slices.ContainsFunc(o.Mentioned(), func(id string) bool { return c.gone[id] }) {
				rows[o.ID] = true
			}
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	for _, s := range c.b.Sessions {
		if !slices.ContainsFunc(s.Rows, func(o *observation.Observation) bool { return rows[o.ID] || rows[o.Supersedes] }) {
			continue
		}
		before, err := building.ReadFile(ctx, store, s.Path, building.DefaultLimits.FileBytes)
		if err != nil {
			return nil, err
		}
		var kept []byte
		for line := range bytes.Lines(before) {
			if len(bytes.TrimSpace(line)) > 0 {
				row, err := canon.ParseJSON(line, s.Path)
				if err != nil {
					return nil, err
				}
				if id := row.Get("id"); id != nil && rows[id.Text] {
					continue
				}
				if old := row.Get("supersedes"); old != nil && rows[old.Text] {
					row.Delete("supersedes")
					line = canon.JSONL([]*canon.Node{row})
				}
			}
			kept = append(kept, line...)
		}
		files = append(files, &other{path: s.Path, before: before, lines: kept})
	}
	return files, nil
}

// WorkedOut returns the points of which nothing is known but the place that a course worked out for a planned surface,
// each with the id of that surface. Nobody has marked them outside, and nothing else is there.
func WorkedOut(b *building.Building, g *geometry.Geometry) (map[string]string, error) {
	at := map[string][]string{} // by surface
	for _, o := range b.Rows() {
		if of, is := strings.CutPrefix(o.Note, computedNote); is && o.Kind == observation.Coordinate {
			if e := b.Element(of); e != nil && e.State == building.Planned {
				at[of] = append(at[of], o.At)
			}
		}
	}
	if len(at) == 0 {
		return nil, nil
	}
	c, err := Begin(b, g, furniture.Origin{})
	if err != nil {
		return nil, err
	}
	points := map[string]string{}
	for surface, ids := range at {
		taken := c.taken(c.element(surface))
		for _, id := range ids {
			if taken.usable(id) {
				points[id] = surface
			}
		}
	}
	return points, nil
}
