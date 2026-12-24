package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/object"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const maxPicture = 2000 // pixels

func (a *app) paramText(t *object.Template) string {
	var params []string
	for _, p := range t.Params {
		params = append(params, p.Name+"="+canon.FormatNumber(p.Default))
	}
	return strings.Join(params, " ")
}

func objectListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		type template struct {
			Name   string             `json:"name"`
			Title  string             `json:"title"`
			Own    bool               `json:"own"`
			Params map[string]float64 `json:"params"`
			Colors map[string]string  `json:"colors"`
		}
		type placed struct {
			ID     string `json:"id"`
			Object string `json:"object"`
			Room   string `json:"room"`
		}
		all := map[string]*object.Template{}
		for name, t := range object.Library() {
			all[name] = t
		}
		var own []string
		objects := []placed{}
		if store, _, err := a.open(dir); err == nil {
			defer func() { _ = store.Close() }() // only read
			b, err := building.Load(ctx, store, building.Limits{})
			if err != nil {
				return result{}, err
			}
			own = b.Templates()
			for _, name := range own {
				all[name] = b.Template(name)
			}
			for _, e := range b.Elements {
				if e.Object != "" && e.State != building.Removed {
					objects = append(objects, placed{e.ID, e.Object, e.Placement.Host.Room})
				}
			}
		} else if fault.CodeOf(err) != fault.NoBuilding {
			return result{}, err
		}
		templates := []template{}
		var lines []string
		width := 0
		for name := range all {
			width = max(width, len(name))
		}
		for _, name := range slices.Sorted(mapKeys(all)) {
			t := all[name]
			x := template{name, cmp.Or(t.Object.Names[a.lang], t.Object.Name), slices.Contains(own, name), map[string]float64{}, t.Colors}
			for _, p := range t.Params {
				x.Params[p.Name] = p.Default
			}
			templates = append(templates, x)
			lines = append(lines, fmt.Sprintf("%-*s %s: %s", width, name, x.Title, a.paramText(t)))
		}
		for _, o := range objects {
			lines = append(lines, a.t("%s is a %s in %s", o.ID, o.Object, o.Room))
		}
		return result{data: struct {
			Templates []template `json:"templates"`
			Objects   []placed   `json:"objects"`
		}{templates, objects}, lines: lines, next: "nosquare object show <template>, or nosquare object add <template>"}, nil
	}
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func objectShowCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "object show", "the name of a template is missing")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		var text []byte
		if store, _, err := a.open(dir); err == nil {
			defer func() { _ = store.Close() }() // only read
			if data, err := building.ReadFile(ctx, store, object.Dir+filepath.Base(args[0])+".yaml", object.MaxBytes); err == nil {
				text = data
			}
		}
		if text == nil {
			if text, err = object.Source(args[0]); err != nil {
				return result{}, err
			}
		}
		return result{data: struct {
			Template string `json:"template"`
		}{string(text)}, lines: strings.Split(strings.TrimRight(string(text), "\n"), "\n"),
			next: "to change it: nosquare object save <name> <file>"}, nil
	}
}

func objectSaveCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		if len(args) < 2 {
			return result{}, fault.New(fault.Usage, "object save", "give a name and a file, or - for standard input")
		}
		name := args[0]
		if name != strings.ToLower(name) || strings.ContainsAny(name, `/\. _`) || len(name) > 64 {
			return result{}, fault.New(fault.Usage, name, "a template has a name in lowercase with dashes, e.g. kitchen-shelf")
		}
		dir, err := directory(args, 2)
		if err != nil {
			return result{}, err
		}
		in := a.In
		if args[1] != "-" {
			file, err := os.Open(args[1])
			if err != nil {
				return result{}, fault.Wrap(fault.IO, args[1], err)
			}
			defer file.Close()
			in = file
		}
		data, err := io.ReadAll(io.LimitReader(in, object.MaxBytes+1))
		if err != nil {
			return result{}, fault.Wrap(fault.IO, args[1], err)
		}
		path := object.Dir + name + ".yaml"
		t, node, err := object.Parse(data, path)
		if err != nil {
			return result{}, err
		}
		store, root, err := a.open(dir)
		if err != nil {
			return result{}, err
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		if err := store.Write(ctx, path, node.YAML()); err != nil {
			return result{}, fault.Wrap(fault.IO, path, err)
		}
		shape, err := t.Build(nil, nil, false)
		if err != nil {
			return result{}, err
		}
		return result{data: struct {
			File   string `json:"file"`
			Solids int    `json:"solids"`
		}{path, shape.Count()}, lines: []string{a.t("wrote %s", filepath.Join(root, filepath.FromSlash(path))), a.t("%d solids", shape.Count())},
			next: a.t("look at it: nosquare object view %s", name)}, nil
	}
}

// changes are the flags that adding and changing an object share.
type changes struct {
	room, wall, corner           *string
	distance, middle, out, above *string
	turn                         *float64
	mirror                       *string
	name, note                   *string
	source, evidence, by, date   *string
	params                       map[string]furniture.Measure
	colors                       map[string]string
}

func changeFlags(flags *flag.FlagSet) *changes {
	c := &changes{
		room:     flags.String("room", "", "room name or id"),
		wall:     flags.String("wall", "", "corner numbers of the wall it stands against, e.g. 2-3"),
		corner:   flags.String("from-corner", "", "corner the distance is measured from"),
		distance: flags.String("distance", "", "from the corner to the near side; 0: in the corner. Lengths: 2400 (mm), 240cm, 2.4m, estimated ~2400"),
		middle:   flags.String("middle", "", "instead: from the corner to the middle of its back"),
		out:      flags.String("out", "", "gap between the wall and its back"),
		above:    flags.String("above", "", "height of its bottom above the floor"),
		turn:     flags.Float64("turn", 0, "degrees counter-clockwise seen from above; 0: its back is at the wall"),
		mirror:   flags.String("mirror", "", "yes or no: left and right exchanged; default: as the corner needs it"),
		name:     flags.String("name", "", "display name"),
		note:     flags.String("note", "", "remark"),
		source:   flags.String("source", "survey", "of the lengths without ~: survey (measured), plan, statement or assumption"),
		evidence: flags.String("evidence", "", "what it was taken from"),
		by:       flags.String("by", "", "who said or measured it"),
		date:     flags.String("date", today(), "when, as YYYY-MM-DD"),
		params:   map[string]furniture.Measure{}, colors: map[string]string{},
	}
	pairs := func(text string, set func(key, value string) error) error {
		for _, pair := range strings.Split(text, ",") {
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				return fault.New(fault.Usage, pair, "write name=value, several with commas")
			}
			if err := set(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
				return err
			}
		}
		return nil
	}
	flags.Func("set", "sizes and counts, e.g. width=2400,depth=~45cm,shelves=6", func(text string) error {
		return pairs(text, func(key, value string) error {
			m, err := furniture.ParseMeasure(value)
			c.params[key] = m
			return err
		})
	})
	flags.Func("color", "colours, e.g. seat=wood,body=white", func(text string) error {
		return pairs(text, func(key, value string) error { c.colors[key] = value; return nil })
	})
	return c
}

// read turns the flags into a change; given are the names of the flags that were set.
func (c *changes) read(b *survey.Catalogue, given map[string]bool) (furniture.Change, error) {
	out := furniture.Change{
		Name: *c.name, Note: *c.note, Colors: c.colors, Params: c.params,
		Origin: furniture.Origin{Source: *c.source, Evidence: *c.evidence, By: *c.by, Date: *c.date},
	}
	if err := survey.CheckDate(*c.date); err != nil {
		return out, err
	}
	for _, m := range []struct {
		flag   string
		text   string
		target **furniture.Measure
	}{{"distance", *c.distance, &out.Along}, {"middle", *c.middle, &out.Along}, {"out", *c.out, &out.Out}, {"above", *c.above, &out.Above}} {
		if given[m.flag] {
			value, err := furniture.ParseMeasure(m.text)
			if err != nil {
				return out, err
			}
			*m.target = &value
		}
	}
	out.Middle = given["middle"]
	if given["turn"] {
		out.Turn = c.turn
	}
	switch *c.mirror {
	case "":
	case "yes", "no":
		mirror := *c.mirror == "yes"
		out.Mirror = &mirror
	default:
		return out, fault.New(fault.Usage, "--mirror", "is yes or no")
	}
	if *c.room == "" && *c.wall == "" && *c.corner == "" {
		return out, nil
	}
	id, err := roomID(b, *c.room)
	if err != nil {
		return out, err
	}
	rooms := b.Rooms()
	room := rooms[slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == id })]
	wall, err := wallFlag(*c.wall)
	if err != nil {
		return out, err
	}
	out.Room = id
	out.Edge, out.Anchor, err = room.Wall(b.Building.Room(id).Boundary, wall, *c.corner)
	return out, err
}

func visited(flags *flag.FlagSet) map[string]bool {
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	return given
}

func objectAddCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	c := changeFlags(flags)
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "object add", "the name of a template is missing")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, catalogue *survey.Catalogue) (result, error) {
			change, err := c.read(catalogue, visited(flags))
			if err != nil {
				return result{}, err
			}
			if change.Along == nil {
				return result{}, fault.New(fault.Usage, "--distance", "say how far it is from the corner, or --middle for its middle")
			}
			id, err := furniture.Add(ctx, store, catalogue.Building, args[0], change)
			if err != nil {
				return result{}, err
			}
			return a.changed(id, "added %s")
		})
	}
}

func (a *app) changed(id, what string) (result, error) {
	return result{data: struct {
		Object string `json:"object"`
	}{id}, lines: []string{a.t(what, id)}, next: a.t("look at it: nosquare object view %s", id)}, nil
}

func objectSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	c := changeFlags(flags)
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "object set", "the id of an object is missing")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, catalogue *survey.Catalogue) (result, error) {
			change, err := c.read(catalogue, visited(flags))
			if err != nil {
				return result{}, err
			}
			if err := furniture.Set(ctx, store, catalogue.Building, args[0], change); err != nil {
				return result{}, err
			}
			return a.changed(args[0], "changed %s")
		})
	}
}

func objectRemoveCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "object remove", "the id of an object is missing")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, catalogue *survey.Catalogue) (result, error) {
			if err := furniture.Remove(ctx, store, catalogue.Building, args[0]); err != nil {
				return result{}, err
			}
			r, err := a.changed(args[0], "removed %s")
			r.next = "nosquare derive"
			return r, err
		})
	}
}

// tones of the palette in a picture; the viewer has its own for a light and a dark page.
var tones = map[string]color.RGBA{
	"wood": {186, 140, 92, 255}, "light_wood": {222, 190, 148, 255}, "dark_wood": {112, 78, 54, 255}, "white": {240, 240, 238, 255},
	"light_grey": {204, 206, 208, 255}, "grey": {150, 153, 156, 255}, "dark_grey": {84, 88, 92, 255}, "black": {42, 44, 46, 255},
	"metal": {176, 182, 188, 255}, "fabric": {158, 150, 160, 255}, "dark_fabric": {82, 86, 104, 255}, "stone": {178, 172, 162, 255},
	"brick": {170, 98, 78, 255}, "glass": {180, 212, 222, 255}, "green": {112, 150, 96, 255},
}

func objectViewCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	output := flags.String("o", "", "PNG file to write (default: <name>.png in the current directory)")
	turn := flags.Float64("turn", 0, "walk around it: degrees to the right")
	eye := flags.Float64("eye", 0, "height of the eye above the floor in mm; default 1600, for a template a little above it")
	corner := flags.String("corner", "", "look from this corner of the room instead, as numbered by nosquare object walls")
	away := flags.Float64("away", 0, "distance in mm; default: so that it fits")
	size := flags.Int("size", 640, "width in pixels")
	return func(ctx context.Context, args []string) (r result, err error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "object view", "the name of a template or the id of an object is missing")
		}
		if *size < 100 || *size > maxPicture {
			return result{}, fault.New(fault.Usage, "--size", "is between 100 and %d", maxPicture)
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		var faces []picture.Face
		var from *plane.P2
		var box [3]float64
		at, u, floor := plane.P3{}, plane.P2{1, 0}, 0.0
		inRoom, unsure := strings.HasPrefix(args[0], "e-"), false
		if inRoom {
			_, err := a.withResult(1, func(ctx context.Context, d derived, _ []string) (result, error) {
				g := d.r.Geometry
				i := slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == args[0] && e.Object != "" })
				if i < 0 {
					return result{}, fault.New(fault.Ref, args[0], "there is no object with this id")
				}
				e := g.Elements[i]
				at, u, box, unsure = e.Position, e.Direction, e.Size, e.SizeProvenance == observation.Assumed
				n := plane.Left(u)
				middle := at.Plan().Add(box[1]/2, n)
				eyeAt := beside(middle, u, *turn, distanceTo(*away, box))
				if *corner != "" {
					c, err := survey.Open(ctx, d.store)
					if err != nil {
						return result{}, err
					}
					rooms := c.Rooms()
					id, err := cornerOf(rooms[slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == *e.Room })], "--corner", *corner)
					if err != nil {
						return result{}, err
					}
					for _, p := range g.Points {
						if p.ID == id && p.X != nil && p.Y != nil {
							start := plane.P2{*p.X, *p.Y}
							eyeAt = start.Add(min(500, plane.Dist(start, middle)/2), plane.Unit(start, middle))
						}
					}
				}
				from = &eyeAt
				faces, floor = roomFaces(g, e, eyeAt, cmp.Or(*eye, 1600))
				return result{}, nil
			})(ctx, args)
			if err != nil {
				return result{}, err
			}
		} else {
			t := object.Library()[args[0]]
			if store, _, err := a.open(dir); err == nil {
				defer func() { _ = store.Close() }() // only read
				data, err := building.ReadFile(ctx, store, object.Dir+filepath.Base(args[0])+".yaml", object.MaxBytes)
				if err == nil {
					if t, _, err = object.Parse(data, args[0]+".yaml"); err != nil {
						return result{}, err
					}
				}
			}
			if t == nil {
				return result{}, fault.New(fault.Ref, args[0], "there is no such template; nosquare object list shows them")
			}
			shape, err := t.Build(nil, nil, false)
			if err != nil {
				return result{}, err
			}
			box = shape.Size
			for _, p := range shape.Parts {
				for _, s := range p.Solids {
					faces = append(faces, picture.Prism(s.Bottom, s.Top, tones[p.Color])...)
				}
			}
		}
		n := plane.Left(u)
		height := *eye
		if height == 0 {
			height = 1600
			if !inRoom {
				height = box[2]*1.3 + 300
			}
		}
		middle := at.Plan().Add(box[1]/2, n)
		eyeAt := beside(middle, u, *turn, distanceTo(*away, box))
		if from != nil {
			eyeAt = *from
		}
		const ratio = 0.75
		img := picture.Draw(faces, picture.Camera{From: eyeAt.At(floor + height), At: middle.At(at[2] + box[2]*0.45), Angle: 50},
			*size, int(float64(*size)*ratio))
		file := cmp.Or(*output, args[0]+".png")
		out, err := os.Create(file)
		if err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		if err := errors.Join(png.Encode(out, img), out.Close()); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		sizes := a.t("%s wide, %s deep, %s high", mm(&box[0]), mm(&box[1]), mm(&box[2]))
		if unsure {
			sizes += "; " + a.t("at least one measure is assumed or only told")
		}
		return result{data: struct {
			File    string     `json:"file"`
			Box     [3]float64 `json:"box_mm"`
			Assumed bool       `json:"size_assumed,omitempty"`
		}{file, box, unsure}, lines: []string{a.t("wrote %s", file), sizes},
			next: "compare it with the photo; from the side with --turn 40"}, nil
	}
}

// cornerOf finds the point of a room by the number that sheets and lists show.
func cornerOf(room *survey.Room, flag, mark string) (string, error) {
	for p, m := range room.Marks {
		if strings.EqualFold(m, strings.TrimSpace(mark)) {
			return p, nil
		}
	}
	var known []string
	for _, m := range room.Marks {
		known = append(known, m)
	}
	slices.SortFunc(known, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	return "", fault.New(fault.Usage, flag, "%s has no corner %q, only %s", room.Name, mark, strings.Join(known, ", "))
}

func distanceTo(away float64, box [3]float64) float64 {
	return cmp.Or(away, 1.3*max(box[0], box[1], box[2]*1.2)+box[1]/2+300)
}

// beside is where somebody stands who looks at an object: in front of it, then turned around it to the right.
func beside(middle, u plane.P2, turn, distance float64) plane.P2 {
	sin, cos := math.Sincos(turn * math.Pi / 180)
	// facing the wall, u points to the left
	return middle.Add(distance*cos, plane.Left(u)).Add(-distance*sin, u)
}

// inTheWay reports whether a tall thing hides the view.
func inTheWay(solids []geometry.Solid, eye plane.P2, aims []plane.P2, height float64) bool {
	const steps = 50
	return slices.ContainsFunc(solids, func(s geometry.Solid) bool {
		if len(s.Top) == 0 || s.Top[0][2] < height {
			return false
		}
		ring := plane.PlanRing(s.Bottom)
		for _, aim := range aims {
			for i := range steps {
				if ring.Contains(eye.Add(float64(i)/steps, aim.Sub(eye))) {
					return true
				}
			}
		}
		return false
	})
}

// roomFaces are the surfaces of a room and the objects in it, and the height of its floor. Walls between the eye and
// the room are not drawn, nor is anything taller than the eye in front of the object that is looked at.
func roomFaces(g *geometry.Geometry, object *geometry.Element, eye plane.P2, height float64) (faces []picture.Face, low float64) {
	id := *object.Room
	n := plane.Left(object.Direction)
	middle := object.Position.Plan().Add(object.Size[1]/2, n)
	aims := []plane.P2{middle, middle.Add(object.Size[0]*0.4, object.Direction), middle.Add(-object.Size[0]*0.4, object.Direction)}
	wall, floor := color.RGBA{236, 234, 228, 255}, color.RGBA{214, 206, 194, 255}
	for _, r := range g.Rooms {
		if r.ID != id {
			continue
		}
		low = math.Inf(1)
		for _, f := range r.Floor.Facets {
			faces = append(faces, picture.Face{Corners: f, Color: floor, OneSided: true})
			for _, p := range f {
				low = min(low, p[2])
			}
		}
		for i, p := range r.Polygon {
			q := r.Polygon[(i+1)%len(r.Polygon)]
			high := low + r.ClearHeight.Max
			faces = append(faces, picture.Face{Corners: []plane.P3{q.At(low), p.At(low), p.At(high), q.At(high)}, Color: wall, OneSided: true})
		}
	}
	for _, o := range g.Openings {
		if o.Rooms[0] != nil && *o.Rooms[0] == id || o.Rooms[1] != nil && *o.Rooms[1] == id {
			paint := tones["glass"]
			if o.Type != "core:window" {
				paint = tones["light_grey"]
			}
			for i, quad := range [2][4]geometry.Point3{o.QuadInside, o.QuadOutside} {
				if o.Rooms[i] == nil || *o.Rooms[i] != id {
					continue
				}
				// a little in front of the wall
				a, b := quad[0].Plan(), quad[1].Plan()
				n := plane.Left(plane.Unit(a, b))
				order := [4]int{1, 0, 3, 2} // seen from the room only
				for _, r := range g.Rooms {
					if r.ID == id && !r.Polygon.Contains(plane.Mid(a, b).Add(50, n)) {
						n, order = plane.P2{-n[0], -n[1]}, [4]int{0, 1, 2, 3}
					}
				}
				corners := make([]plane.P3, 4)
				for i, k := range order {
					p := quad[k]
					corners[i] = p.Plan().Add(6, n).At(p[2])
				}
				faces = append(faces, picture.Face{Corners: corners, Color: paint, OneSided: true})
			}
		}
	}
	for _, e := range g.Elements {
		if e.Room == nil || *e.Room != id || e.State == building.Removed || e.Type == "core:ceiling_void" {
			continue
		}
		if e != object && inTheWay(slices.Concat(e.Solids, g.ObjectSolids(e)), eye, aims, low+height) {
			continue
		}
		for _, s := range e.Solids {
			faces = append(faces, picture.Prism(s.Bottom, s.Top, tones["light_grey"])...)
		}
		shape := g.Objects[e.Object]
		if shape == nil {
			continue
		}
		solids := g.ObjectSolids(e)
		for _, part := range shape.Parts {
			for range part.Solids {
				faces = append(faces, picture.Prism(solids[0].Bottom, solids[0].Top, tones[part.Color])...)
				solids = solids[1:]
			}
		}
	}
	return faces, low
}

// sillSource is where the height of an opening above the floor comes from. That a door without one stands on the floor is
// no guess.
func sillSource(o *geometry.Opening) observation.Provenance {
	if q := o.SillHeight; q.Value == nil || *q.Value != 0 {
		return q.Provenance
	}
	return observation.Survey
}

// heightSource is where the height comes from that the place of an element counts from: the underside of a beam, also of
// one that it hangs on, or the ceiling. The place itself has a source of its own.
func heightSource(d derived, source func(string, ...string) observation.Provenance, e *geometry.Element) observation.Provenance {
	of := d.b.Element(e.ID)
	switch {
	case of == nil:
	case len(of.Run) > 0:
		return source(e.ID, "underside")
	case of.Placement == nil:
	case of.Placement.Host.Element != "" && (of.Placement.From == "" || of.Placement.From == "underside"):
		return source(of.Placement.Host.Element, "underside")
	case of.Placement.From == "ceiling":
		if i := slices.IndexFunc(d.r.Geometry.Rooms, func(r *geometry.Room) bool { return r.ID == of.Placement.Host.Room }); i >= 0 {
			return d.r.Geometry.Rooms[i].ClearHeight.Provenance
		}
	}
	return observation.Survey
}

// objectWallsCommand says which wall is which, for those who only have a photo.
func objectWallsCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	name := flags.String("room", "", "room name or id (required)")
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		c, err := survey.Open(ctx, d.store)
		if err != nil {
			return result{}, err
		}
		id, err := roomID(c, *name)
		if err != nil {
			return result{}, err
		}
		type thing struct {
			ID    string  `json:"id"`
			From  float64 `json:"from_mm"`
			To    float64 `json:"to_mm"`
			Sill  float64 `json:"sill_mm"`
			Upper float64 `json:"top_mm"`
			Size  bool    `json:"size_assumed,omitempty"`  // width or height, the depth is not listed
			Place bool    `json:"place_assumed,omitempty"` // along the wall or above the floor
		}
		type wall struct {
			Wall   string  `json:"wall"`
			Length float64 `json:"length_mm"`
			Things []thing `json:"things"`
		}
		walls := []wall{}
		source := geometry.Sources(d.b)
		sizeNote, placeNote := a.t("width or height assumed or only told"), a.t("place on the wall or above the floor assumed or only told")
		guess := func(note string, sources ...observation.Provenance) string {
			if observation.Weakest(sources...) == observation.Assumed {
				return note
			}
			return ""
		}
		var lines []string
		rooms := c.Rooms()
		room := rooms[slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == id })]
		for i, p := range room.Corners {
			q := room.Corners[(i+1)%len(room.Corners)]
			from, to := room.Positions[p], room.Positions[q]
			length := plane.Dist(from, to)
			if length < 1 {
				continue
			}
			u := plane.Unit(from, to)
			w := wall{Wall: room.Marks[p] + "-" + room.Marks[q], Length: math.Round(length), Things: []thing{}}
			line := a.t("wall %s, %s long", w.Wall, mm(&w.Length))
			add := func(id string, points []plane.P2, low, high float64, size, place string) {
				start, end := math.Inf(1), math.Inf(-1)
				for _, x := range points {
					if v := x.Sub(from); math.Abs(v.Dot(plane.Left(u))) < 30 {
						start, end = min(start, v.Dot(u)), max(end, v.Dot(u))
					}
				}
				if end-start < 50 || start > length || end < 0 {
					return
				}
				t := thing{id, math.Round(start), math.Round(end), math.Round(low), math.Round(high), size != "", place != ""}
				w.Things = append(w.Things, t)
				line += "; " + a.t("%s from %.0f to %.0f, %.0f to %.0f above the floor", id, t.From, t.To, t.Sill, t.Upper)
				if notes := slices.DeleteFunc([]string{size, place}, func(s string) bool { return s == "" }); len(notes) > 0 {
					line += " (" + strings.Join(notes, "; ") + ")"
				}
			}
			floor := 0.0
			for _, r := range d.r.Geometry.Rooms {
				if r.ID == id && len(r.Floor.Facets) > 0 {
					floor = r.Floor.Facets[0][0][2]
				}
			}
			for _, o := range d.r.Geometry.Openings {
				for side, quad := range [2][4]geometry.Point3{o.QuadInside, o.QuadOutside} {
					if o.Rooms[side] != nil && *o.Rooms[side] == id {
						add(o.ID, []plane.P2{quad[0].Plan(), quad[1].Plan()}, quad[0][2]-floor, quad[3][2]-floor,
							guess(sizeNote, o.Width.Provenance, o.Height.Provenance), guess(placeNote, o.Provenance, sillSource(o)))
					}
				}
			}
			for _, e := range d.r.Geometry.Elements {
				if e.Room == nil || *e.Room != id || e.State == building.Removed || e.Type == "core:ceiling_void" {
					continue
				}
				size := guess(sizeNote, source(e.ID, "width", "height"))
				if e.Lengthwise() { // it lies along the wall with its length, which comes from points
					size = guess(a.t("height assumed or only told"), source(e.ID, "height"))
				}
				back := e.Position.Plan()
				add(e.ID, []plane.P2{back.Add(-e.Size[0]/2, e.Direction), back.Add(e.Size[0]/2, e.Direction)},
					e.Position[2]-floor, e.Position[2]-floor+e.Size[2], size, guess(placeNote, e.Provenance, heightSource(d, source, e)))
			}
			walls, lines = append(walls, w), append(lines, line)
		}
		return result{data: struct {
			Room  string `json:"room"`
			Walls []wall `json:"walls"`
		}{id, walls}, lines: append(lines, a.t("Seen from inside the room the first corner is on the left. Lengths in mm from there.")),
			next: "nosquare object add <template> --room <room> --wall <wall> --from-corner <corner> --distance <length>"}, nil
	})
}
