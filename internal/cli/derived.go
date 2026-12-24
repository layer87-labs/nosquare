package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/network"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
	"github.com/layer87-labs/nosquare/viewer"
)

// derived is a building with its result.
type derived struct {
	lang  string
	store *storage.Dir
	root  string
	b     *building.Building
	r     *geometry.Result
}

// withResult makes a command of a function that needs a derived building. before is the number of arguments in front
// of the directory.
func (a *app) withResult(before int, run func(context.Context, derived, []string) (result, error)) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		dir, err := directory(args, before)
		if err != nil {
			return result{}, err
		}
		store, root, err := a.open(dir)
		if err != nil {
			return result{}, err
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		b, g, err := a.derive(ctx, store)
		if err != nil {
			return result{}, err
		}
		b.Config.Locale = a.lang // --lang, else the building's own
		return run(ctx, derived{a.lang, store, root, b, g}, args)
	}
}

func (a *app) derive(ctx context.Context, store building.Reader) (*building.Building, *geometry.Result, error) {
	start := time.Now()
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		return nil, nil, err
	}
	loaded := time.Now()
	g, err := geometry.Derive(ctx, b, geometry.Options{})
	if err != nil {
		return nil, nil, err
	}
	a.log.DebugContext(ctx, "derived", "building", b.Info.ID, "observations", len(b.Observations),
		"load", loaded.Sub(start), "derive", time.Since(loaded))
	return b, g, nil
}

func (d derived) title() string {
	if d.b.Info.Name != nil {
		return *d.b.Info.Name
	}
	return filepath.Base(d.root)
}

func (d derived) findings(ctx context.Context) ([]check.Finding, error) {
	stored, err := geometry.StoredHash(ctx, d.store)
	if err != nil {
		return nil, err
	}
	found, err := check.Run(ctx, d.b, d.r, stored)
	for i := range found {
		found[i] = found[i].In(d.lang)
	}
	return found, err
}

type counts struct {
	Storeys  int `json:"storeys"`
	Rooms    int `json:"rooms"`
	Walls    int `json:"walls"`
	Openings int `json:"openings"`
	Elements int `json:"elements"`
	Systems  int `json:"systems"`
}

func deriveCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		if err := d.r.Write(ctx, d.store); err != nil {
			return result{}, err
		}
		g := d.r.Geometry
		n := counts{len(g.Storeys), len(g.Rooms), len(g.Walls), len(g.Openings), len(g.Elements), len(g.Systems)}
		target := filepath.Join(d.root, filepath.FromSlash(geometry.GeometryPath))
		return result{
			data: struct {
				File   string `json:"file"`
				Counts counts `json:"counts"`
			}{target, n},
			lines: []string{a.t("wrote %s", target), a.t(
				"%d storeys, %d rooms, %d walls, %d openings, %d elements, %d systems",
				n.Storeys, n.Rooms, n.Walls, n.Openings, n.Elements, n.Systems)},
			next: "nosquare check",
		}, nil
	})
}

func checkCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		found, err := d.findings(ctx)
		if err != nil {
			return result{}, err
		}
		r := result{next: check.NextStep(found, survey.TextsFor(d.b.Config.Locale)), data: struct {
			Findings []check.Finding `json:"findings"`
		}{found}}
		contradictions, open := 0, 0
		for _, f := range found {
			if f.Severity == check.Error {
				contradictions, r.code = contradictions+1, 1
			} else if f.Status == check.Open {
				open++
			}
			r.lines = append(r.lines, fmt.Sprintf("%-7s %-9s %s: %s: %s",
				a.t(string(f.Severity)), a.t(string(f.Status)), f.Rule, strings.Join(f.Objects, ", "), f.Message))
			if f.Class == check.Anomaly && f.Status == check.Open && f.Value != nil {
				r.lines = append(r.lines, "        "+a.t("if it is really so: %s", "nosquare confirm "+f.ID+` --by <name> --statement "..."`))
			}
		}
		r.lines = append(r.lines, a.t("%d contradiction(s), %d other open finding(s)", contradictions, open))
		return r, nil
	})
}

func statusCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		found, err := d.findings(ctx)
		if err != nil {
			return result{}, err
		}
		measures, err := advice.Next(ctx, d.b, d.r, 3)
		if err != nil {
			return result{}, err
		}
		texts := survey.TextsFor(d.b.Config.Locale)
		p := check.Survey(d.b, d.r, found, measures)
		surveyed, undetermined := 0, 0
		for _, room := range p.Rooms {
			if room.Provenance == observation.Survey {
				surveyed++
			}
			if !room.Determined {
				undetermined++
			}
		}
		lines := []string{
			texts.Get("status_rooms", "rooms", strconv.Itoa(len(p.Rooms)),
				"surveyed", strconv.Itoa(surveyed), "undetermined", strconv.Itoa(undetermined)),
		}
		for _, s := range d.b.Storeys {
			if q, ok := p.Quality.Storeys[s.ID]; ok {
				lines = append(lines, s.ID+": "+graded(texts, q, solve.DrawingStorey))
			}
		}
		for _, s := range d.b.Storeys {
			for _, r := range s.Rooms {
				if q := p.Quality.Rooms[r.ID]; q.Grade != solve.Drawing {
					lines = append(lines, r.ID+": "+graded(texts, q, solve.DrawingRoom))
				}
			}
		}
		for _, m := range p.NextMeasures {
			lines = append(lines, texts.Get("status_helps", "what", m.What))
		}
		lines = append(lines, texts.Get("status_counts", "measurements", strconv.Itoa(p.Measurements),
			"assumptions", strconv.Itoa(p.Assumptions), "findings", strconv.Itoa(len(p.OpenFindings))))
		for _, q := range p.Questions {
			lines = append(lines, texts.Get("status_question", "question", q))
		}
		next := p.Next
		if next == texts.Get("next_nothing") { // that text points here
			next = texts.Get("next_done")
		}
		return result{data: p, lines: lines, next: next}, nil
	})
}

func traceCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	run := a.withResult(1, func(_ context.Context, d derived, args []string) (result, error) {
		found, err := network.Connections(d.r.Geometry, args[0])
		if err != nil {
			return result{}, err
		}
		r := result{next: "nosquare status", data: struct {
			ID      string               `json:"id"`
			Systems []network.Connection `json:"systems"`
		}{args[0], found}}
		for _, c := range found {
			var nodes []string
			for i := 0; i < len(c.Path); i += 2 { // between them are the segments
				nodes = append(nodes, c.Path[i])
			}
			valves := a.t("no shut-off valve recorded")
			if len(c.ShutOff) > 0 {
				valves = a.t("shut off with %s", strings.Join(c.ShutOff, ", "))
			}
			r.lines = append(r.lines, c.System+": "+cmp.Or(strings.Join(nodes, " > "), a.t("no way to the source")), "  "+valves)
		}
		return r, nil
	})
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "", "the id of a node or segment is missing, e.g. n-kitchen-sink")
		}
		return run(ctx, args)
	}
}

func exportCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	target := flags.String("output", "", "file to write (default: <building>.html in the current directory)")
	return a.withResult(0, func(_ context.Context, d derived, _ []string) (result, error) {
		board.Attach(d.b, d.r)
		data, err := canon.JSON(d.r.Geometry)
		if err != nil {
			return result{}, err
		}
		page, err := viewer.Page(d.title(), d.b.Config.Locale, a.fixed, data)
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, filepath.Base(d.root)+".html")
		if err := os.WriteFile(file, page, 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		return result{
			data: struct {
				File  string `json:"file"`
				Bytes int    `json:"bytes"`
			}{file, len(page)},
			lines: []string{a.t("wrote %s (%.1f MB)", file, float64(len(page))/1e6)},
			next:  "open the file in a browser; it needs no network",
		}, nil
	})
}

// graded is a grade with the reason why it is not good enough for a drawing.
func graded(texts survey.Texts, q geometry.Grade, limit float64) string {
	grade := texts.Get("grade_" + q.Grade)
	switch {
	case q.Grade == solve.Drawing:
		return grade
	case q.Sigma == nil:
		return grade + texts.Get("because_open")
	case *q.Sigma > limit:
		return grade + texts.Get("because_sigma", "sigma", strconv.Itoa(int(math.Ceil(*q.Sigma))),
			"limit", strconv.Itoa(int(limit)))
	}
	return grade + texts.Get("because_height")
}
