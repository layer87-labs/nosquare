package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/observation"
)

// The ground around the house: its height at the corners and points, and under "more" walls, banks and falls. It works
// without a script.

type slopeData struct {
	Building store.Building
	survey.SlopePage
	Picture *solarDrawing
	Known   []slopeLine
	Unknown []string
	Garden  []survey.SlopePoint // without the corners of the house
	Levels  int                 // points with a height
	Falls   []slopeFall
	Steps   []slopeLine // walls and banks
	Saved   bool
}

type slopeLine struct {
	ID, Name, Text, Source string
	Planned                bool
}

type slopeFall struct {
	slopeLine
	Built bool // can be said to be built
}

func (s *Server) slopePage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolSlope, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	d := slopeData{Building: b, Saved: r.URL.Query().Get("saved") != ""}
	if err := json.Unmarshal(result.Answer, &d.SlopePage); err != nil {
		return err
	}
	t := func(key string, args ...string) string { return i18n.T(c.language, key, args...) }
	for _, p := range d.Points {
		name := p.Label
		if p.Corner {
			name = t("dig.corner", "name", p.Label)
		} else {
			d.Garden = append(d.Garden, p)
		}
		if p.Below == nil {
			d.Unknown = append(d.Unknown, name)
			continue
		}
		d.Levels++
		key := "slope.lower"
		if *p.Below < 0 {
			key = "slope.higher"
		} else if *p.Below == 0 {
			key = "slope.level"
		}
		d.Known = append(d.Known, slopeLine{Name: name, Text: t(key, "n", decimal(c.language, math.Abs(*p.Below)/10)), Source: slopeSource(c.language, p.Source)})
	}
	for _, a := range d.Areas {
		x := slopeFall{slopeLine: slopeLine{ID: a.ID, Name: a.Name, Text: t("slope.fall_unknown"), Planned: a.State == building.Planned}}
		if f := a.Fall; f != nil {
			switch {
			case f.Wanted:
				x.Text = t("slope.fall_wanted", "n", decimal(c.language, f.Percent), "from", a.From, "to", a.To)
				x.Built = x.Planned
			case f.Direction == nil:
				x.Text, x.Source = t("slope.fall_none"), slopeSource(c.language, observation.Provenance(f.Provenance))
			default:
				x.Text, x.Source = t("slope.fall", "n", decimal(c.language, f.Percent)), slopeSource(c.language, observation.Provenance(f.Provenance))
			}
		}
		d.Falls = append(d.Falls, x)
	}
	for _, e := range d.SlopePage.Steps {
		x := slopeLine{ID: e.ID, Name: e.Name, Text: t("slope.step_unknown"), Planned: e.State == building.Planned}
		if x.Planned {
			x.Text = ""
		}
		if e.Height != nil {
			x.Text = t("slope.step_height", "n", decimal(c.language, *e.Height/10))
		}
		d.Steps = append(d.Steps, x)
	}
	d.Picture = drawGround(&d.SlopePage)
	s.render(w, c, http.StatusOK, "slope", "slope.title", d)
	return nil
}

func slopeSource(language string, source observation.Provenance) string {
	switch source {
	case observation.Survey:
		return i18n.T(language, "slope.survey")
	case observation.Plan:
		return i18n.T(language, "slope.plan")
	}
	return i18n.T(language, "slope.assumption")
}

// decimal writes a number with at most one digit behind the point, the way the language does.
func decimal(language string, v float64) string {
	text := strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
	if language == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

// drawGround draws the plot from above, with the names of the points.
func drawGround(p *survey.SlopePage) *solarDrawing {
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	seen := func(points ...geometry.Point2) {
		for _, at := range points {
			for n := range 2 {
				low[n], high[n] = min(low[n], at[n]), max(high[n], at[n])
			}
		}
	}
	for _, ring := range p.House {
		seen(ring...)
	}
	seen(p.Boundary...)
	for _, x := range p.Points {
		seen(x.At)
	}
	size := math.Max(high[0]-low[0], high[1]-low[1])
	if !(size > 0) || math.IsInf(size, 0) {
		return nil
	}
	d := &solarDrawing{Box: fmt.Sprintf("%.0f %.0f %.0f %.0f", -size/20, -size/20, high[0]-low[0]+size/10, high[1]-low[1]+size/10)}
	turn := func(points []geometry.Point2) [][2]float64 {
		result := make([][2]float64, len(points))
		for i, at := range points {
			result[i] = [2]float64{at[0] - low[0], high[1] - at[1]}
		}
		return result
	}
	add := func(class string, points []geometry.Point2, closed bool) {
		if len(points) > 1 {
			line := outline(turn(points))
			if !closed {
				line = strings.TrimSuffix(line, "Z")
			}
			d.Paths = append(d.Paths, solarPath{class, line})
		}
	}
	add("out", p.Boundary, true)
	for _, a := range p.Areas {
		if a.State != building.Planned {
			add("free", a.Ring, true)
		}
	}
	for _, ring := range p.House {
		add("side house", ring, true)
	}
	for _, e := range p.Steps {
		add("edge", e.Top, false)
		add("out", e.Foot, false)
	}
	for _, x := range p.Points {
		at := turn([]geometry.Point2{x.At})[0]
		class := "letter"
		if x.Below == nil {
			class = ""
		}
		r := size / 250
		d.Paths = append(d.Paths, solarPath{"north", outline([][2]float64{{at[0] - r, at[1]}, {at[0], at[1] - r}, {at[0] + r, at[1]}, {at[0], at[1] + r}})})
		d.Labels = append(d.Labels, solarLabel{at[0] + size/45, at[1] - size/45, size / 32, x.Label, class})
	}
	return d
}

func (s *Server) writeSlope(w http.ResponseWriter, r *http.Request, c *call) error {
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
	args, message, err := slopeForm(r.PostForm)
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, message), survey.Tool{Name: survey.ToolSlopeForm, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/ground?saved=1")
}

// slopeForm reads one of the forms. Heights and lengths are typed in cm.
func slopeForm(form url.Values) (args survey.SlopeArgs, message string, err error) {
	number := func(name string, factor float64) *float64 {
		v, problem := typed(form.Get(name))
		if problem != nil && err == nil {
			err = problem
		}
		if v == nil {
			return nil
		}
		*v = math.Round(*v*factor*100) / 100
		return v
	}
	value := func(name string, factor float64) float64 {
		if v := number(name, factor); v != nil {
			return *v
		}
		if err == nil {
			err = &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", ""}}
		}
		return 0
	}
	args = survey.SlopeArgs{Do: form.Get("do"), Source: form.Get("source")}
	switch args.Do {
	case survey.SlopeGround:
		below := value("below", 10)
		args.Point, args.Below = form.Get("point"), &below
		return args, "slope.message_ground", err
	case survey.SlopeStep:
		args.Kind, args.Name, args.From, args.To = form.Get("kind"), line(form.Get("name"), 80), form.Get("from"), form.Get("to")
		args.House, args.Planned = form.Get("side") == "house", form.Get("planned") != ""
		args.Down, args.DownTo, args.Away = value("down", 10), number("down_to", 10), value("away", 10)
		return args, "slope.message_step", err
	case survey.SlopeFall:
		args.Area, args.From, args.To = form.Get("area"), form.Get("from"), form.Get("to")
		args.Percent, args.Below = value("percent", 1), number("below", 10)
		return args, "slope.message_fall", err
	case survey.SlopeBuilt:
		args.Area, args.Day = form.Get("area"), form.Get("day")
		return args, "slope.message_built", nil
	case survey.SlopeRemove:
		args.Area = form.Get("area")
		return args, "slope.message_remove", nil
	}
	return args, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}
