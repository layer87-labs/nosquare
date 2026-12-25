package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// Roof windows typed in by hand, in two steps that work without a script: from where the window was measured, then its
// four measures.

type windowData struct {
	Building store.Building
	Step     string // none, place, measures or fixed: one that the form can only remove
	Window   string // empty: a new one
	Title    string
	Problem  string

	// place
	Inside, Outside []solarSide
	Above           *solarDrawing

	// measures
	Place   string
	Where   string
	About   string
	Short   bool // the overhang is not known
	Section *solarDrawing
	Fields  []roofField
	Sources []solarSide
	Mixed   bool // the window that is there has its measures from several sources, and the form has one for all
}

type windowRow struct{ ID, Name, Where, Size, At, Problem, Panels string }

// windowInput is what the form holds, as it was typed.
type windowInput struct {
	Window, Place, Source string
	Values                map[string]string
}

func readWindowInput(form url.Values) windowInput {
	in := windowInput{Window: line(form.Get("window"), 200), Place: line(form.Get("place"), 600), Source: line(form.Get("source"), 20), Values: map[string]string{}}
	for _, name := range survey.WindowMeasures {
		in.Values[name] = line(form.Get(name), 20)
	}
	return in
}

// windowInputOf fills the form with the window that is there. Values from several sources leave open which one counts.
func windowInputOf(w *survey.RoofWindow, language string) windowInput {
	in := windowInput{Window: w.ID, Place: w.Place, Values: map[string]string{}}
	for i, name := range survey.WindowMeasures {
		v, ok := w.Values[name]
		if ok {
			in.Values[name] = roofNumber(name, v.Value, language)
		}
		if i == 0 {
			in.Source = v.Source
		} else if in.Source != v.Source {
			in.Source = ""
		}
	}
	return in
}

func (in *windowInput) args(kept map[string]string) (a survey.WindowArgs, err error) {
	a = survey.WindowArgs{Window: in.Window, Place: in.Place, Source: in.Source, Values: map[string]float64{}}
	for _, name := range survey.WindowMeasures {
		v, err := roofLength(name, in.Values[name], kept)
		if err != nil {
			return a, err
		}
		if v != nil {
			a.Values[name] = *v
		}
	}
	return a, nil
}

// windowRows are the roof windows for the page of the roof.
func windowRows(windows []survey.RoofWindow, language string) (rows []windowRow) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	for _, w := range windows {
		value := func(name string) string {
			if v, ok := w.Values[name]; ok {
				return roofNumber(name, v.Value, language)
			}
			return "?"
		}
		row := windowRow{ID: w.ID, Name: w.Name, Where: strings.Join(slices.DeleteFunc([]string{w.Room, w.Side}, func(s string) bool { return s == "" }), ", ")}
		if w.Planned {
			row.Name += " (" + t("roofwindow.planned") + ")"
		}
		if len(w.Values) > 0 {
			sources := map[string]bool{}
			for _, v := range w.Values {
				sources[v.Source] = true
			}
			row.Size = t("roofwindow.size", "width", value(survey.WindowWidth), "height", value(survey.WindowHeight))
			for _, s := range roofSourceTexts {
				if sources[s[0]] {
					row.Size += ", " + t(s[1])
				}
			}
		}
		if w.Place != "" {
			key := "roofwindow.at_outside"
			if w.Inside {
				key = "roofwindow.at_inside"
			}
			row.At = t(key, "left", value(survey.WindowLeft), "below", value(survey.WindowBelow))
		}
		if !w.Lies {
			row.Problem = t("roofwindow.nowhere")
		}
		if len(w.Panels) > 0 {
			row.Panels = t("roofwindow.panels", "names", strings.Join(w.Panels, ", "))
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *Server) windowPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	page, err := s.askWindows(r, c, b)
	if err != nil {
		return err
	}
	in := readWindowInput(r.URL.Query())
	if in.Window != "" {
		i := slices.IndexFunc(page.Windows, func(x survey.RoofWindow) bool { return x.ID == in.Window })
		if i < 0 {
			return store.ErrNotFound
		}
		in = windowInputOf(&page.Windows[i], c.language)
	}
	return s.showWindow(w, c, b, page, in, nil)
}

func (s *Server) askWindows(r *http.Request, c *call, b store.Building) (*survey.RoofWindows, error) {
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolRoofWindows}, false))
	if err != nil {
		return nil, err
	}
	var page survey.RoofWindows
	return &page, json.Unmarshal(result.Answer, &page)
}

func (s *Server) showWindow(w http.ResponseWriter, c *call, b store.Building, page *survey.RoofWindows, in windowInput, problem error) error {
	t := func(key string, pairs ...string) string { return i18n.T(c.language, key, pairs...) }
	v := View{Language: c.language}
	d := windowData{Building: b, Window: in.Window, Title: t("roofwindow.new"), Place: in.Place}
	status := http.StatusOK
	if problem != nil {
		p := problemOf(problem)
		status, d.Problem = p.Status, p.text(c.language)
		if p.Code == "E_ENTRY" {
			d.Problem = t("roof.not_saved", p.Args...)
		}
	}
	if i := slices.IndexFunc(page.Windows, func(x survey.RoofWindow) bool { return x.ID == in.Window }); in.Window != "" && i >= 0 {
		d.Title = page.Windows[i].Name
	}
	at := slices.IndexFunc(page.Places, func(x survey.WindowPlace) bool { return x.ID == in.Place })
	where := func(p *survey.WindowPlace) string {
		length := v.Area(p.Length/1000, 2)
		text := t("roofwindow.side", "n", fmt.Sprint(p.Side))
		if p.Inside {
			text = t("roofwindow.wall", "room", p.Room, "n", fmt.Sprint(p.Side), "length", length)
		}
		if p.Name != "" {
			text += ", " + p.Name
		}
		return text
	}
	switch {
	case in.Window != "" && at < 0:
		d.Step = "fixed"
	case len(page.Places) == 0:
		d.Step = "none"
	case at < 0:
		d.Step = "place"
		d.Above = windowsAbove(page, nil)
		for i := range page.Places {
			p := &page.Places[i]
			x := solarSide{Value: p.ID, Name: where(p)}
			if p.Inside {
				d.Inside = append(d.Inside, x)
			} else {
				d.Outside = append(d.Outside, x)
			}
		}
	default:
		p := &page.Places[at]
		d.Step, d.Where, d.Short = "measures", where(p), page.Short && !p.Inside
		d.About = t("roofwindow.start_outside")
		left, below := [2]string{t("roofwindow.left_outside"), t("roofwindow.left_outside_about")}, [2]string{t("roofwindow.below_outside"), t("roofwindow.below_outside_about")}
		if p.Inside {
			d.About = t("roofwindow.start_inside")
			left, below = [2]string{t("roofwindow.left_inside"), t("roofwindow.left_inside_about")}, [2]string{t("roofwindow.below_inside"), t("roofwindow.below_inside_about")}
		}
		if i := slices.IndexFunc(page.Windows, func(x survey.RoofWindow) bool { return x.ID == in.Window }); i >= 0 {
			sources := map[string]bool{}
			for _, x := range page.Windows[i].Values {
				sources[x.Source] = true
			}
			d.Mixed = len(sources) > 1
		}
		d.Above, d.Section = windowsAbove(page, p), drawWindow(p.Inside)
		for i, x := range [][3]string{{survey.WindowWidth, t("roofwindow.width")}, {survey.WindowHeight, t("roofwindow.height"), t("roofwindow.height_about")},
			{survey.WindowLeft, left[0], left[1]}, {survey.WindowBelow, below[0], below[1]}} {
			d.Fields = append(d.Fields, roofField{Name: x[0], Mark: fmt.Sprint(i + 1), Label: x[1], Hint: x[2], Value: in.Values[x[0]], Unit: "cm", Required: true})
		}
		for _, x := range roofSourceTexts {
			d.Sources = append(d.Sources, solarSide{Value: x[0], Name: t(x[1]), Chosen: x[0] == in.Source})
		}
	}
	s.render(w, c, status, "roofwindow", "roofwindow.title", d)
	return nil
}

func (s *Server) writeWindow(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 {
		return &Problem{Status: http.StatusLengthRequired, Code: "E_LENGTH"}
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return err
	}
	defer leave()
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	if r.PostForm.Get("head") != b.HeadID {
		return store.ErrConflict
	}
	in := readWindowInput(r.PostForm)
	remove := r.PostForm.Get("do") == "remove"
	var kept map[string]string
	if !remove && in.Window != "" && slices.ContainsFunc(survey.WindowMeasures, func(name string) bool { return strings.ContainsAny(in.Values[name], ".,") }) {
		page, err := s.askWindows(r, c, b)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(page.Windows, func(x survey.RoofWindow) bool { return x.ID == in.Window }); i >= 0 {
			kept = windowInputOf(&page.Windows[i], c.language).Values
		}
	}
	args, message := survey.WindowArgs{Window: in.Window, Remove: true}, "roofwindow.removed"
	if !remove {
		args, err = in.args(kept)
		message = "roofwindow.message"
	}
	if err == nil {
		var data []byte
		if data, err = json.Marshal(args); err != nil {
			return err
		}
		err = s.storeWritten(r, c, b, i18n.T(c.language, message), survey.Tool{Name: survey.ToolRoofWindow, Args: data, Confirmed: true, Via: "browser"}, false)
	}
	var wrong *Problem
	if errors.As(err, &wrong) && wrong.Status == http.StatusUnprocessableEntity { // what was typed is still there
		page, problem := s.askWindows(r, c, b)
		if problem != nil {
			return err
		}
		return s.showWindow(w, c, b, page, in, err)
	}
	if err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/roof?saved=1#windows")
}

// windowsAbove shows the sides of the roof from above with their numbers, and the edge that a window is measured from
// with a dot where it begins.
func windowsAbove(page *survey.RoofWindows, place *survey.WindowPlace) *solarDrawing {
	d, low, high := drawSides(page.Sides)
	if d == nil || place == nil {
		return d
	}
	at := func(p [2]float64) [2]float64 { return [2]float64{p[0] - low[0], high[1] - p[1]} }
	from, to := at(place.From), at(place.To)
	dot := math.Max(high[0]-low[0], high[1]-low[1]) / 50
	d.Paths = append(d.Paths, solarPath{"edge", outline([][2]float64{from, to})},
		solarPath{"start", fmt.Sprintf("M%.0f %.0fa%.0f %.0f 0 1 0 %.0f 0a%.0f %.0f 0 1 0 %.0f 0Z", from[0]-dot, from[1], dot, dot, 2*dot, dot, dot, -2*dot)})
	return d
}

// drawWindow is a roof window as somebody sees it who stands before it, with the numbers of its measures.
func drawWindow(inside bool) *solarDrawing {
	const (
		left, right, top = 40.0, 280.0, 20.0
		a, b             = 160.0, 214.0 // the sides of the window
		upper, lower     = 46.0, 104.0
	)
	eaves, floor := 150.0, 150.0
	if inside {
		eaves, floor = 128, 168
	}
	d := &solarDrawing{Box: fmt.Sprintf("24 12 272 %.0f", floor+6-12)}
	add := func(class string, points ...[2]float64) { d.Paths = append(d.Paths, solarPath{class, outline(points)}) }
	number := func(x, y float64, text string) { d.Labels = append(d.Labels, solarLabel{x, y, 16, text, "letter"}) }
	level := func(from, to, y float64) {
		add("mark", [2]float64{from, y}, [2]float64{to, y})
		add("mark", [2]float64{from, y - 5}, [2]float64{from, y + 5})
		add("mark", [2]float64{to, y - 5}, [2]float64{to, y + 5})
	}
	upright := func(x, from, to float64) {
		add("mark", [2]float64{x, from}, [2]float64{x, to})
		add("mark", [2]float64{x - 5, from}, [2]float64{x + 5, from})
		add("mark", [2]float64{x - 5, to}, [2]float64{x + 5, to})
	}
	add("walls", [2]float64{left, top}, [2]float64{right, top}, [2]float64{right, eaves}, [2]float64{left, eaves})
	if inside {
		add("room", [2]float64{left, eaves}, [2]float64{right, eaves}, [2]float64{right, floor}, [2]float64{left, floor})
	}
	add("room", [2]float64{a, upper}, [2]float64{b, upper}, [2]float64{b, lower}, [2]float64{a, lower})
	level(a, b, upper-8)
	number(b+12, upper-8, "1")
	upright(b+10, upper, lower)
	number(b+24, (upper+lower)/2, "2")
	near, y := a, (upper+lower)/2
	if !inside {
		near, y = (a+b)/2, lower+10
	}
	level(left, near, y)
	number((left+a)/2, y-13, "3")
	upright(b-12, lower, floor)
	number(b+2, (lower+floor)/2+4, "4")
	return d
}
