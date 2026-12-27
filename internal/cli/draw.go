package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
)

type written struct {
	File  string `json:"file"`
	Title string `json:"title"`
	Scale string `json:"scale,omitempty"` // empty without a drawing
	Size  string `json:"size"`
	// NotMade is why there is no drawing on the sheet.
	NotMade string `json:"not_made,omitempty"`
}

func drawCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	var request draw.Request
	var meta draw.Meta
	var precision float64
	types := strings.Join(draw.Types(), ", ") + "; default: plan; may be given several times"
	flags.Func("type", types, func(text string) error {
		var kind string
		err := oneOf(&kind, draw.Types())(text)
		if err == nil && !slices.Contains(request.Types, kind) {
			request.Types = append(request.Types, kind)
		}
		return err
	})
	all := flags.Bool("all", false, "every type")
	flags.Func("scale", "`1:N` with "+joined(draw.Scales())+"; default by size", func(text string) error {
		value, err := strconv.ParseFloat(strings.TrimPrefix(text, "1:"), 64)
		if err != nil || !slices.Contains(draw.Scales(), value) {
			return errors.New("known scales: " + joined(draw.Scales()))
		}
		request.Scale = value
		return nil
	})
	flags.Func("precision", "round dimensions to this many `mm`, e.g. 1 for a construction drawing; "+
		"default: 5 where measured, otherwise 10", func(text string) error {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || !(value >= 1 && value <= 100) {
			return errors.New("expected 1 to 100 mm")
		}
		precision = value
		return nil
	})
	format := "pdf"
	flags.Func("format", strings.Join(draw.Formats(), ", ")+"; default: pdf", oneOf(&format, draw.Formats()))
	flags.StringVar(&request.Storey, "storey", "", "only this storey, e.g. s-ground")
	flags.BoolVar(&request.Furniture, "furniture", false, "show free objects such as furniture in plans")
	flags.BoolVar(&request.Planned, "planned", false, "also draw planned lines and devices, dash-dotted")
	flags.BoolVar(&request.Battens, "battens", false, "below solar panels, also draw the recorded counter battens and battens")
	flags.StringVar(&request.Field, "field", "", "only this field of solar panels, e.g. e-solar-1; for the type panels")
	flags.Func("show", "`house|plot`: the house alone, or with the plot around it; default: the plot in site plans, otherwise the house",
		oneOf(&request.Show, []string{draw.House, draw.Plot}))
	flags.StringVar(&request.Room, "room", "", "sheet of this room with its walls unrolled, e.g. r-kitchen")
	flags.Func("at", "section line `X,Y,X,Y` in mm; write --at=-500,0,9000,0 for negative numbers", func(text string) error {
		line, err := sectionLine(text)
		request.Section = line
		return err
	})
	out := flags.String("out", "", "`directory` for the files; default: drawings/ in the building")
	flags.StringVar(&meta.Date, "date", "", "`date` for the title block; default: day of the last observation")
	flags.StringVar(&meta.Author, "author", "", "name for the title block")

	return func(ctx context.Context, args []string) (result, error) {
		source, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		g, target, date, err := a.geometryOf(ctx, source)
		if err != nil {
			return result{}, err
		}
		meta.Date = cmp.Or(meta.Date, date)
		m, err := draw.New(ctx, g, cmp.Or(a.lang, g.Locale), precision)
		if err != nil {
			return result{}, err
		}
		switch {
		case *all:
			request.Types = draw.Types()
		case len(request.Types) > 0:
		case request.Room != "":
			request.Types = []string{"room"}
		case request.Section != nil:
			request.Types = []string{"section"}
		default:
			request.Types = []string{"plan"}
		}
		if !slices.ContainsFunc(request.Types, func(x string) bool { return x != "panels" }) {
			request.Planned = true // who asks for panels alone means the planned ones too
		}
		return a.drawAll(ctx, m, request, meta, cmp.Or(*out, target), format)
	}
}

func (a *app) drawAll(ctx context.Context, m *draw.Model, r draw.Request, meta draw.Meta, target, format string) (result, error) {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return result{}, fault.Wrap(fault.IO, target, err)
	}
	total, err := m.Count(r)
	if err != nil {
		return result{}, err
	}
	files := make([]written, total)
	_, err = m.Draw(ctx, r, meta, func(i int, s *draw.Sheet) error {
		var page bytes.Buffer
		if err := s.Write(&page, format); err != nil {
			return err
		}
		file := filepath.Join(target, s.Name+"."+format)
		if err := os.WriteFile(file, page.Bytes(), 0o644); err != nil {
			return fault.Wrap(fault.IO, file, err)
		}
		files[i] = written{File: file, Title: s.Title, Size: s.Size, NotMade: s.NotMade}
		if s.NotMade == "" {
			files[i].Scale = "1:" + strconv.FormatFloat(s.Scale(), 'f', -1, 64)
		}
		return nil
	})
	if err != nil {
		return result{}, err
	}
	lines := make([]string, len(files))
	for i, f := range files {
		if lines[i] = a.t("wrote %s (%s, %s)", f.File, f.Scale, f.Size); f.NotMade != "" {
			lines[i] = a.t("%s only says that the drawing could not be made: %s", f.File, f.NotMade)
		}
	}
	return result{
		data: struct {
			Drawings []written `json:"drawings"`
		}{files},
		lines: lines, next: "print at 100 % and check the scale bar with a ruler",
	}, nil
}

// geometryOf reads a geometry.json or derives a building. It says where the drawings go and, for a building, on which
// day it was observed last.
func (a *app) geometryOf(ctx context.Context, source string) (g *geometry.Geometry, target, date string, err error) {
	if info, err := os.Stat(source); err == nil && info.Mode().IsRegular() {
		data, err := os.ReadFile(source)
		if err != nil {
			return nil, "", "", fault.Wrap(fault.IO, source, err)
		}
		g, err := draw.Parse(data)
		return g, filepath.Join(filepath.Dir(source), "drawings"), "", err
	}
	store, root, err := a.open(source)
	if err != nil {
		return nil, "", "", err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	b, r, err := a.derive(ctx, store)
	if err != nil {
		return nil, "", "", err
	}
	// the way through the file format makes sure that a drawing shows what every other reader gets
	board.AttachIn(cmp.Or(a.lang, b.Config.Locale), b, r)
	data, err := canon.JSON(r.Geometry)
	if err != nil {
		return nil, "", "", err
	}
	g, err = draw.Parse(data)
	return g, filepath.Join(root, "drawings"), lastObserved(b), err
}

// lastObserved is the day of the last observation: from its time, otherwise from the name of its session, such as
// 2026-01-10-a.jsonl. It is empty when no session tells.
func lastObserved(b *building.Building) string {
	last := ""
	note := func(text string) {
		if len(text) < len(time.DateOnly) {
			return
		}
		if day := text[:len(time.DateOnly)]; day > last {
			if _, err := time.Parse(time.DateOnly, day); err == nil {
				last = day
			}
		}
	}
	for _, s := range b.Sessions {
		if len(s.Rows) > 0 {
			note(path.Base(s.Path))
		}
		for _, o := range s.Rows {
			note(o.Time)
		}
	}
	return last
}

func oneOf(target *string, known []string) func(string) error {
	return func(text string) error {
		if !slices.Contains(known, text) {
			return errors.New("known values: " + strings.Join(known, ", "))
		}
		*target = text
		return nil
	}
}

func joined(scales []float64) string {
	result := make([]string, len(scales))
	for i, s := range scales {
		result[i] = strconv.FormatFloat(s, 'f', -1, 64)
	}
	return strings.Join(result, ", ")
}

func sectionLine(text string) (*[2][2]float64, error) {
	parts := strings.Split(text, ",")
	if len(parts) != 4 {
		return nil, errors.New("expected four numbers")
	}
	var line [2][2]float64
	for i, p := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || !(value > -1e9 && value < 1e9) {
			return nil, errors.New("expected four numbers in mm")
		}
		line[i/2][i%2] = value
	}
	if line[0] == line[1] {
		return nil, errors.New("both ends are the same")
	}
	return &line, nil
}
