package cli

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const (
	digHere   = "nosquare-dig-here" // the name of the place while it is computed
	atSurface = 20.0                // mm
)

// digCommand answers which lines are recorded around a place.
func digCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	place := declarePlace(flags)
	within := &furniture.Measure{Value: dig.Within}
	measureFlag(flags, &within, "within", "how far around, e.g. 2m (default 1m)")
	at := flags.String("at", "", "a point of the plot, or x,y in m from the origin of the building")
	return func(ctx context.Context, args []string) (result, error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		if (*at != "") == place.given() {
			return result{}, fault.New(fault.Usage, "dig", "say where: --at with a point, or --from A=4.20m --from B=6.80m, or --line A,B --along 2m --out 3m")
		}
		if !(within.Value > 0 && within.Value <= dig.MaxWithin) {
			return result{}, fault.New(fault.Usage, "--within", "is between 0 and %v m", dig.MaxWithin/1000)
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			g := c.Derived.Geometry
			where, err := a.digPlace(ctx, store, c, *at, place)
			if err != nil {
				return result{}, err
			}
			house, _ := plot.House(g)
			answer := dig.At(g, where, within.Value, house)
			answer.Beside(g, plot.TwoPlaces(c.Building, c.Derived))
			answer.Notice = a.t(dig.Notice)
			return result{data: answer, lines: a.digLines(answer, g), next: "nosquare view shows it: see-through ground (G), then click"}, nil
		})
	}
}

// digPlace finds the place to dig: a known point, coordinates, or measurements that are tried without storing them.
func (a *app) digPlace(ctx context.Context, store building.Reader, c *survey.Catalogue, at string, place *placeFlags) (dig.Place, error) {
	g, id := c.Derived.Geometry, ""
	if at != "" {
		if x, y, ok := strings.Cut(at, ","); ok {
			px, errX := strconv.ParseFloat(strings.TrimSpace(x), 64)
			py, errY := strconv.ParseFloat(strings.TrimSpace(y), 64)
			if errX != nil || errY != nil || !(max(px, -px, py, -py) < 10_000) {
				return dig.Place{}, fault.New(fault.Usage, "--at", "coordinates are two numbers in m, e.g. 4.2,-3.5")
			}
			return dig.Place{At: geometry.Point2{px * 1000, py * 1000}, Certain: true}, nil
		}
		var err error
		if id, err = plot.NewPlaces(g).Find(at); err != nil {
			return dig.Place{}, err
		}
	} else {
		change, err := plot.Begin(c.Building, g, furniture.Origin{Date: today()})
		if err != nil {
			return dig.Place{}, err
		}
		if id, _, err = change.Point(digHere, "", nil); err != nil {
			return dig.Place{}, err
		}
		if err := place.measure(change, g, id); err != nil {
			return dig.Place{}, err
		}
		trial := plot.NewTrial(store)
		if _, err := change.Write(ctx, trial, today()+plotSession); err != nil {
			return dig.Place{}, err
		}
		b, err := building.Load(ctx, trial, building.Limits{})
		if err != nil {
			return dig.Place{}, err
		}
		tried, err := geometry.Derive(ctx, b, geometry.Options{})
		if err != nil {
			return dig.Place{}, err
		}
		g = tried.Geometry
	}
	for _, p := range g.Points {
		if p.ID == id && p.X != nil && p.Y != nil {
			return dig.Place{At: geometry.Point2{*p.X, *p.Y}, Sigma: number(p.SigmaXY), Certain: p.Determined}, nil
		}
	}
	return dig.Place{}, fault.New(fault.Ref, cmp.Or(at, "dig"), "this place is not known yet: give two or better three distances")
}

func (a *app) digLines(x dig.Answer, g *geometry.Geometry) []string {
	lines := []string{a.t("recorded within %s of this place (± %s):", metres(x.Within), metres(x.Sigma))}
	if !x.Certain {
		lines = append(lines, a.t("WARNING another place fits these measurements as well; measure one more distance before you rely on this"))
	}
	if x.House {
		lines = append(lines, a.t("WARNING this place is inside the house; only lines in the garden are looked at"))
	}
	names := a.digNames(g, x)
	guessed := false
	for _, b := range x.Found {
		depth := a.t("depth unknown")
		if b.Depth != nil {
			depth = metres(*b.Depth)
			if b.DepthSource != observation.Survey {
				depth, guessed = "~ "+depth, true
			}
			if b.DepthSigma != nil {
				depth += " ± " + metres(*b.DepthSigma)
			}
			if depth = a.t("%s deep", depth); *b.Depth < atSurface {
				depth = a.t("reaches the surface")
			}
		}
		line := fmt.Sprintf("  %s ± %s  %s  %s (%s)", metres(b.Distance), metres(b.Sigma), depth, cmp.Or(names[b.ID], b.ID), b.ID)
		if b.Kind == dig.Found {
			line += ", " + a.t("seen only in places; nobody knows where it leads")
		}
		if b.Partly {
			line += ", " + a.t("only this part is known; nobody has measured where the rest runs")
		}
		if b.Rises {
			line += ", " + a.t("comes up to a device here and lies less deep on the way there")
		}
		if b.BehindStep {
			line += ", " + a.t("a wall or bank lies in between: the depth counts from the ground above the line, not from here")
		}
		if !b.Certain {
			line += ", " + a.t("place not certain")
		}
		if b.State != building.Existing {
			line += ", " + a.t(string(b.State))
		}
		lines = append(lines, line)
	}
	if len(x.Found) == 0 && len(x.Unplaced) == 0 && len(x.Passing) == 0 && len(x.Elsewhere) == 0 {
		lines = append(lines, "  "+a.t("nothing; a line that nobody recorded may still be there"))
	}
	if len(x.Unplaced) > 0 {
		lines = append(lines, a.t("WARNING recorded in the garden, but nobody has measured where, or only for a part; it may lie here as well:"))
		for _, u := range x.Unplaced {
			line := fmt.Sprintf("  %s (%s)", names[u.ID], u.ID)
			if len(u.Missing) > 0 {
				line += ", " + a.t("no place yet: %s", strings.Join(a.missing(g, u.Missing), ", "))
			}
			lines = append(lines, line)
		}
	}
	if len(x.Elsewhere) > 0 {
		lines = append(lines, a.t("WARNING drawn further away, but a second place fits the measurements; it may lie here as well:"))
		for _, u := range x.Elsewhere {
			lines = append(lines, fmt.Sprintf("  %s (%s), %s", names[u.ID], u.ID, a.t("one more distance settles it: %s", strings.Join(a.missing(g, u.Missing), ", "))))
		}
	}
	if len(x.Passing) > 0 {
		lines = append(lines, a.t("WARNING somebody came across these lines nearby; nobody knows where they lead, maybe through here:"))
		for _, b := range x.Passing {
			lines = append(lines, "  "+a.t("%s, seen %s away", fmt.Sprintf("%s (%s)", names[b.ID], b.ID), metres(b.Distance)))
		}
	}
	if guessed {
		lines = append(lines, a.t("~ was not measured on site but taken from a plan or assumed"))
	}
	return append(lines, x.Notice)
}

// digNames calls a line by its system and where it leads, like the 3D view.
func (a *app) digNames(g *geometry.Geometry, x dig.Answer) map[string]string {
	lang, names, nodes := a.lang, map[string]string{}, map[string]string{}
	found := func(id string) { names[id] = a.t("found line %s", strings.TrimPrefix(id, "found-")) }
	for _, b := range x.Found {
		if b.Kind == dig.Found {
			found(b.ID)
		}
	}
	for _, b := range x.Passing {
		found(b.ID)
	}
	for _, u := range slices.Concat(x.Unplaced, x.Elsewhere) {
		if u.Kind == dig.Found {
			found(u.ID)
		}
	}
	kind := func(t string) string { return cmp.Or(g.Types[t].Names[lang], g.Types[t].Names["en"], t) }
	for _, s := range g.Systems {
		names[s.ID] = nameIn(s.Named, lang, kind(s.Type))
		for _, n := range s.Nodes {
			nodes[n.ID] = nameIn(n.Named, lang, kind(n.Type))
			names[n.ID] = nodes[n.ID]
		}
	}
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			to, _, _ := strings.Cut(x.To, "/")
			names[x.ID] = nameIn(x.Named, lang, nameIn(s.Named, lang, kind(s.Type))+" → "+cmp.Or(nodes[to], to))
		}
	}
	for _, u := range x.Unplaced {
		names[u.ID] = nameIn(u.Named, lang, cmp.Or(names[u.ID], names[u.System], kind(u.Type)))
	}
	if g.Site != nil {
		for _, t := range g.Site.Trenches {
			names[t.ID] = nameIn(t.Named, lang, kind(t.Type))
		}
	}
	return names
}

// missing says which points and devices have to be measured, and in which room.
func (a *app) missing(g *geometry.Geometry, places []geometry.MissingPlace) []string {
	var out []string
	for _, m := range places {
		text := nameIn(m.Named, a.lang, m.ID)
		for _, r := range g.Rooms {
			if r.ID == m.Room {
				text += " (" + nameIn(r.Named, a.lang, r.ID) + ")"
			}
		}
		out = append(out, text)
	}
	return out
}
