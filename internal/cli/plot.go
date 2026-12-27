package cli

import (
	"bytes"
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const plotSession = "-plot"

func originFlags(flags *flag.FlagSet) func() (furniture.Origin, error) {
	source := flags.String("source", "survey", "survey, plan, photo, statement or assumption")
	evidence := flags.String("evidence", "", "file or link that shows it")
	by := flags.String("by", "", "who measured")
	date := flags.String("date", today(), "day of the measurements")
	return func() (furniture.Origin, error) {
		return furniture.Origin{Source: *source, Evidence: *evidence, By: *by, Date: *date}, survey.CheckDate(*date)
	}
}

// lengthOutside reads a length with its unit. Without one 0.8 could be metres and 60 centimetres, and somebody digs by it.
func lengthOutside(text string) (furniture.Measure, error) {
	m, err := furniture.ParseMeasure(text)
	if text = strings.TrimSpace(text); err == nil && !strings.HasSuffix(text, "m") {
		err = fault.New(fault.Usage, text, "needs its unit, e.g. 60cm or 4.20m")
	}
	return m, err
}

// measureFlag declares a length that may be missing.
func measureFlag(flags *flag.FlagSet, target **furniture.Measure, name, about string) {
	flags.Func(name, about, func(text string) error {
		m, err := lengthOutside(text)
		*target = &m
		return err
	})
}

func (a *app) changePlot(ctx context.Context, dir string, origin func() (furniture.Origin, error), do func(*plot.Change, *survey.Catalogue) (string, []string, error)) (result, error) {
	from, err := origin()
	if err != nil {
		return result{}, err
	}
	return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
		change, err := plot.Begin(c.Building, c.Derived.Geometry, from)
		if err != nil {
			return result{}, err
		}
		id, lines, err := do(change, c)
		if err != nil {
			return result{}, err
		}
		if _, err := change.Write(ctx, store, from.Date+plotSession); err != nil {
			return result{}, err
		}
		after, err := survey.Open(ctx, store)
		if err != nil {
			return result{}, err
		}
		data := struct {
			ID    string       `json:"id"`
			Point *plot.Survey `json:"point,omitempty"`
		}{ID: id}
		if found := plot.Points(after.Building, after.Derived); len(found) > 0 {
			if i := slices.IndexFunc(found, func(p plot.Survey) bool { return p.ID == id }); i >= 0 {
				data.Point = &found[i]
				lines = append(lines, a.plotPoint(found[i]))
			}
		}
		for _, f := range after.Findings(a.lang) {
			if f.Outside {
				lines = append(lines, fmt.Sprintf("%-7s %s", a.t(f.Severity), f.Message))
			}
		}
		return result{data: data, lines: lines, next: "nosquare plot list"}, nil
	})
}

func (a *app) plotPoint(p plot.Survey) string {
	switch {
	case p.At == nil:
		return a.t("%s: no place yet, measure from two or better three points", p.Name)
	case p.Estimated:
		return a.t("%s: the place is estimated, about ± %s; distances measured from two or better three corners of the house make it exact", p.Name, metres(p.Sigma))
	case p.Perhaps:
		return a.t("%s: perhaps a second place fits the measurements as well. The one that fits your estimate is shown. A third distance tells which", p.Name)
	case !p.Determined && !p.Two:
		return a.t("%s: there is only one place, but it is not exact, about ± %s; one more distance from a corner of the house helps", p.Name, metres(p.Sigma))
	case p.Two && p.Other != nil:
		place := func(at geometry.Point2) string { return fmt.Sprintf("%.2f, %.2f", at[0]/1000, at[1]/1000) }
		return a.t("%s: two places fit the measurements, %s and %s (in m). The first one is shown, because it is nearer to the estimate. A third distance tells which", p.Name, place(*p.At), place(*p.Other))
	case p.Two:
		return a.t("%s: two places are possible, or it hangs on such a point; measure one more distance", p.Name)
	case p.Checked:
		return a.t("%s: placed to ± %s, the measurements check each other", p.Name, metres(p.Sigma))
	}
	return a.t("%s: placed to ± %s, but no measurement checks the others; one more distance would", p.Name, metres(p.Sigma))
}

func nameIn(n building.Named, lang, otherwise string) string {
	if n.Name == nil {
		return cmp.Or(n.Names[lang], otherwise)
	}
	return cmp.Or(n.Names[lang], *n.Name)
}

func number(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func metres(mm float64) string { return fmt.Sprintf("%.2f m", mm/1000) }

// placeFlags are the ways to say where a point lies.
type placeFlags struct {
	from                    []distanceFrom
	line                    *string
	along, out, left, right *furniture.Measure
}

type distanceFrom struct {
	point string
	m     furniture.Measure
}

func declarePlace(flags *flag.FlagSet) *placeFlags {
	p := &placeFlags{line: flags.String("line", "", "two points, e.g. A,B: the line of a wall from which --along and --out, --left or --right count")}
	flags.Func("from", "distance from a corner or point, e.g. A=7.26m; repeatable, three are best", func(text string) error {
		name, value, ok := strings.Cut(text, "=")
		if !ok {
			return fault.New(fault.Usage, "--from", "is a point and a length, e.g. A=7.26m")
		}
		m, err := lengthOutside(value)
		p.from = append(p.from, distanceFrom{name, m})
		return err
	})
	measureFlag(flags, &p.along, "along", "from the first point of --line towards the second")
	measureFlag(flags, &p.out, "out", "square to a wall of the house, away from it")
	measureFlag(flags, &p.left, "left", "square to --line, to its left")
	measureFlag(flags, &p.right, "right", "square to --line, to its right")
	return p
}

func (p *placeFlags) given() bool {
	return len(p.from) > 0 || *p.line != "" || p.along != nil || p.out != nil || p.left != nil || p.right != nil
}

// measure records where a point lies.
func (p *placeFlags) measure(c *plot.Change, g *geometry.Geometry, id string) error {
	for _, f := range p.from {
		other, err := c.Places.Find(f.point)
		if err != nil {
			return err
		}
		if err := c.Distance(other, id, f.m); err != nil {
			return err
		}
	}
	if *p.line != "" {
		return besideWall(c, g, id, list(*p.line), p.along, p.out, p.left, p.right)
	}
	if p.along != nil || p.out != nil || p.left != nil || p.right != nil {
		return fault.New(fault.Usage, "--line", "say from which wall or line, e.g. --line A,B")
	}
	return nil
}

func plotPointCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	origin := originFlags(flags)
	kind := flags.String("kind", "", "boundary_stone, or site for any other point (default)")
	on := flags.String("on", "", "two points on whose line it lies, e.g. a post in a fence: S1,S2")
	place := declarePlace(flags)
	var below, depth *furniture.Measure
	measureFlag(flags, &below, "below-floor", "how far the terrain lies below the floor of the ground storey")
	measureFlag(flags, &depth, "depth", "how deep the lines lie here: terrain to the top of the pipe or cable")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "plot point", "the name of the point is missing, e.g. S1")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.changePlot(ctx, dir, origin, func(c *plot.Change, now *survey.Catalogue) (string, []string, error) {
			if corner, err := c.Places.Find(args[0]); err == nil && !c.Outside(corner) && below != nil && depth == nil && !place.given() && *kind == "" && *on == "" {
				id, err := c.Ground(args[0], *below)
				return id, []string{a.t("changed %s", id)}, err
			}
			id, added, err := c.Point(args[0], *kind, list(*on))
			if err != nil {
				return "", nil, err
			}
			if err := place.measure(c, now.Derived.Geometry, id); err != nil {
				return "", nil, err
			}
			if below != nil {
				c.Level(id, plot.GroundStorey(now.Building), *below)
			}
			if depth != nil {
				c.Depth(id, *depth)
			}
			text := "changed %s"
			if added {
				text = "added %s"
			}
			return id, []string{a.t(text, id)}, nil
		})
	}
}

// besideWall turns what was measured along a wall and square to it into an observation.
func besideWall(c *plot.Change, g *geometry.Geometry, id string, line []string, along, out, left, right *furniture.Measure) error {
	if len(line) != 2 {
		return fault.New(fault.Usage, "--line", "needs two points, e.g. A,B")
	}
	a, err := c.Places.Find(line[0])
	if err != nil {
		return err
	}
	b, err := c.Places.Find(line[1])
	if err != nil {
		return err
	}
	given := 0
	value := furniture.Measure{}
	for _, m := range []struct {
		m    *furniture.Measure
		sign float64
	}{{left, 1}, {right, -1}, {out, 0}} {
		if m.m == nil {
			continue
		}
		given++
		sign := m.sign
		if sign == 0 {
			if sign = plot.Outwards(g, a, b); sign == 0 {
				return fault.New(fault.Usage, "--out", "counts from a wall of the house; for another line use --left or --right")
			}
		}
		value = furniture.Measure{Value: sign * m.m.Value, Estimated: m.m.Estimated}
	}
	if given != 1 {
		return fault.New(fault.Usage, "--line", "needs one of --out, --left and --right")
	}
	c.Beside(id, a, b, along, value)
	return nil
}

func plotAddCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	origin := originFlags(flags)
	name := flags.String("name", "", "what you call it, e.g. Rose bed")
	points := flags.String("points", "", "the points it stands on: around an area, along a line, or the one of a tree (required)")
	closed := flags.Bool("closed", false, "a fence, wall or trench that returns to its first point")
	planned := flags.Bool("planned", false, "it is not there yet")
	foot := flags.String("foot", "", "of a garden wall or bank between two levels: the points of its lower edge; --points is the upper one")
	steps := flags.Int("steps", 0, "of steps outside: how many; the first two of the four points are the lower edge")
	sizes := map[string]*furniture.Measure{}
	about := map[string]string{
		"height": "of a fence, wall, hedge, gate, tree or outbuilding", "width": "thickness of a wall or hedge, width of a trench",
		"depth": "of a trench: terrain to the top of the lines", "crown": "diameter of a tree above", "trunk": "diameter of a tree below",
	}
	for _, size := range plot.Sizes {
		flags.Func(size, about[size], func(text string) error {
			m, err := lengthOutside(text)
			sizes[size] = &m
			return err
		})
	}
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "plot add", "say what it is, e.g. lawn, fence, gate, tree or trench")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.changePlot(ctx, dir, origin, func(c *plot.Change, _ *survey.Catalogue) (string, []string, error) {
			state := building.State("")
			if *planned {
				state = building.Planned
			}
			given := map[string]furniture.Measure{}
			for k, m := range sizes {
				given[k] = *m
			}
			id, err := c.Element(args[0], *name, list(*points), *closed, state, given)
			if err == nil && *foot != "" {
				err = c.Foot(id, list(*foot))
			}
			if err == nil && *steps != 0 {
				if args[0] != "steps" || *steps < 1 || *steps > 100 {
					return "", nil, fault.New(fault.Usage, "--steps", "only steps have a number, from 1 to 100")
				}
				c.Property(id, "site.steps", canon.NewNumber(float64(*steps)))
			}
			return id, []string{a.t("added %s", id)}, err
		})
	}
}

func plotFallCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	origin := originFlags(flags)
	from := flags.String("from", "", "the point at the upper end (required)")
	to := flags.String("to", "", "the point it falls towards (required)")
	percent := flags.Float64("percent", -1, "how much it falls, cm per metre (required)")
	var below *furniture.Measure
	measureFlag(flags, &below, "below-floor", "how far the new surface lies below the floor of the ground storey at --from; without it: as high as the ground there")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 || *percent < 0 {
			return result{}, fault.New(fault.Usage, "plot fall", "name the area and --percent, e.g. e-driveway --from E4 --to E1 --percent 2.5")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.changePlot(ctx, dir, origin, func(c *plot.Change, _ *survey.Catalogue) (string, []string, error) {
			var height *float64
			if below != nil {
				up := -below.Value
				height = &up
			}
			id, err := c.Fall(args[0], *from, *to, *percent, height)
			return id, []string{a.t("changed %s", id), a.t("where water runs, how steep something may be and whether a wall or bank holds is not calculated; ask a professional")}, err
		})
	}
}

func plotBuiltCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	origin := originFlags(flags)
	since := flags.String("since", today(), "the day from which on the new surface or the new steps are there")
	measured := flags.String("measured", "", "when something was measured there on that very day: before:MARK or after:MARK the work, as the refusal says, or both")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "plot built", "name the planned surface, steps or shaft that is there now")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.changePlot(ctx, dir, origin, func(c *plot.Change, _ *survey.Catalogue) (string, []string, error) {
			err := c.Built(args[0], *since, *measured)
			next := a.t("measure the new ground at the points of the lines: until then nobody knows how deep they lie")
			switch {
			case c.IsShaft(args[0]):
				next = a.t("measure how far its cover lies above or below the ground. Lines at a shaft that stood there still end at that one, check names them")
			case c.AreSteps(args[0]):
				next = a.t("measure the ground at the four corners and at the points of the lines: until then nobody knows how high a step is, or how deep the lines lie")
			}
			return args[0], []string{a.t("changed %s", args[0]), next}, err
		})
	}
}

func plotBoundaryCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	name := flags.String("name", "", "what you call the plot")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "plot boundary", "say which points it goes around, e.g. S1,S2,S3,S4")
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		origin := func() (furniture.Origin, error) { return furniture.Origin{Date: today()}, nil }
		return a.changePlot(ctx, dir, origin, func(c *plot.Change, _ *survey.Catalogue) (string, []string, error) {
			if *name != "" {
				if err := c.Name(*name); err != nil {
					return "", nil, err
				}
			}
			return "", []string{a.t("the plot goes around %s", args[0])}, c.Boundary(list(args[0]))
		})
	}
}

func plotListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (result, error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		return a.withCatalogue(ctx, dir, func(_ *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			g := c.Derived.Geometry
			_, corners := plot.House(g)
			points := plot.Points(c.Building, c.Derived)
			lines := []string{a.t("corners of the house, clockwise as seen from above:")}
			for _, k := range corners {
				lines = append(lines, fmt.Sprintf("  %-3s %s (%s, %s)", k.Mark, k.Point, metres(k.At[0]), metres(k.At[1])))
			}
			for _, p := range points {
				line := a.plotPoint(p)
				if len(p.From) > 0 {
					line += "; " + a.t("well measured from %s", strings.Join(p.From, ", "))
				}
				lines = append(lines, line)
			}
			type element struct {
				ID    string  `json:"id"`
				Type  string  `json:"type"`
				Name  string  `json:"name"`
				Area  float64 `json:"area_m2,omitempty"`
				Along float64 `json:"length_mm,omitempty"`
			}
			elements := []element{}
			if g.Site != nil {
				kit := plane.NewKit(ctx)
				now := g.Today(kit)
				for _, x := range g.Site.Areas {
					elements = append(elements, element{ID: x.ID, Type: x.Type, Name: nameIn(x.Named, a.lang, x.Type), Area: number(now.Area(x))})
				}
				if kit.Err() != nil {
					return result{}, kit.Err()
				}
				for _, x := range g.Site.Barriers {
					elements = append(elements, element{ID: x.ID, Type: x.Type, Name: nameIn(x.Named, a.lang, x.Type), Along: x.Length})
				}
				for _, x := range g.Site.Banks {
					elements = append(elements, element{ID: x.ID, Type: x.Type, Name: nameIn(x.Named, a.lang, x.Type), Along: x.Length})
				}
				for _, x := range g.Site.Trenches {
					elements = append(elements, element{ID: x.ID, Type: x.Type, Name: nameIn(x.Named, a.lang, x.Type), Along: x.Length})
				}
				for _, x := range g.Site.Objects {
					elements = append(elements, element{ID: x.ID, Type: x.Type, Name: nameIn(x.Named, a.lang, x.Type)})
				}
			}
			for _, e := range elements {
				size := ""
				switch {
				case e.Area > 0:
					size = fmt.Sprintf(", %.1f m²", e.Area)
				case e.Along > 0:
					size = ", " + metres(e.Along)
				}
				lines = append(lines, fmt.Sprintf("  %-18s %s%s", e.ID, e.Name, size))
			}
			next := "nosquare plan --plot"
			if len(points) == 0 {
				next = "nosquare plan --plot, or nosquare plot point S1 --from A=7.26m --from B=9.10m --from C=12.40m"
			}
			return result{data: struct {
				Corners  []plot.Corner `json:"corners"`
				Points   []plot.Survey `json:"points"`
				Elements []element     `json:"elements"`
			}{append([]plot.Corner{}, corners...), append([]plot.Survey{}, points...), elements}, lines: lines, next: next}, nil
		})
	}
}

// plotSheet writes the measuring sheet for outdoors.
func (a *app) plotSheet(ctx context.Context, dir, output, date string, all bool) (result, error) {
	return a.withCatalogue(ctx, dir, func(store *storage.Dir, root string, c *survey.Catalogue) (result, error) {
		var document bytes.Buffer
		sheet, err := c.PlotSheet(&document, c.Building.Config.Locale, date, all)
		if err != nil {
			return result{}, err
		}
		if output == "" {
			name := "sheets/" + date + "-" + sheet.ID + ".pdf"
			output, err = filepath.Join(root, name), store.Write(ctx, name, document.Bytes())
		} else {
			err = os.WriteFile(output, document.Bytes(), 0o644)
		}
		if err != nil {
			return result{}, fault.Wrap(fault.IO, output, err)
		}
		if err := sheet.Save(ctx, store); err != nil {
			return result{}, err
		}
		return result{data: struct {
			File   string `json:"file"`
			Sheet  string `json:"sheet"`
			Pages  int    `json:"pages"`
			Fields int    `json:"fields"`
		}{output, sheet.ID, sheet.Pages, len(sheet.Fields)},
			lines: []string{a.t("wrote %s", output), a.t("sheet %s: %d fields on %d pages", sheet.ID, len(sheet.Fields), sheet.Pages)},
			next:  "fill it in, then nosquare obs import <file.pdf>"}, nil
	})
}
