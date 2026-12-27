package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

// The ground around the house: its height at the corners and points, and under "more" walls, banks and falls. It works
// without a script.

type slopeData struct {
	Building store.Building
	survey.SlopePage
	Picture *solarDrawing
	Known   []slopeLine
	Unknown []string
	Planned []string            // one line for each planned surface whose corners were worked out
	Garden  []survey.SlopePoint // without the corners of the house
	Levels  int                 // points with a height
	Falls   []slopeFall
	Steps   []slopeLine // walls and banks
	Flights []slopeLine // of steps
	Shafts  []slopeLine
	Saved   bool
	Today   string // the last day on which something can have been built
	Try     *roughView
	// PlotArea is the area inside the boundary, and Walls are the sides that can face the street.
	PlotArea *slopeLine
	Walls    []slopeLine
}

type slopeLine struct {
	ID, Name, Text, Source string
	More                   string // a second sentence
	Old                    string // what goes when this planned one is built
	Moved                  string // lines still end at the shaft that stood here before
	Planned                bool
	Wrong                  bool // it is said to be there, and can be taken back
	Off                    bool // steps that cannot be: a hint
	Fixed                  bool // lines end at this shaft, so it was there
	Plain, Level           bool // a garden wall that separates no levels, as far as anybody has said; the ground is as high on both sides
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
	return s.showSlope(w, r, c, b, survey.SlopeTry{})
}

// refusalOfGround leaves a building that is too large to the page of errors, which names the way back.
func refusalOfGround(err error) error {
	if fault.CodeOf(err) == fault.Limit {
		return err
	}
	return refusal(err)
}

// showSlope shows the page, or in its place what somebody wants to see before it is stored.
func (s *Server) showSlope(w http.ResponseWriter, r *http.Request, c *call, b store.Building, try survey.SlopeTry) error {
	args, err := json.Marshal(try)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolSlope, Args: args, Via: "browser"}, false))
	if err != nil {
		return refusalOfGround(err)
	}
	d := slopeData{Building: b, Saved: r.URL.Query().Get("saved") != "", Today: time.Now().UTC().Format(time.DateOnly)}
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
		d.Known = append(d.Known, slopeLine{Name: name, Text: fromFloor(c.language, *p.Below), Source: slopeSource(c.language, p.Source)})
	}
	for _, a := range d.Areas {
		x := slopeFall{slopeLine: slopeLine{ID: a.ID, Name: a.Name, Text: t("slope.fall_unknown"), Planned: a.State == building.Planned}}
		if f := a.Fall; f != nil {
			switch {
			case f.Wanted:
				x.Text = t("slope.fall_wanted", "n", decimal(c.language, f.Percent), "from", a.From, "to", a.To)
				if a.Upper != nil && a.Lower != nil {
					x.Text = t("slope.fall_ends", "n", decimal(c.language, f.Percent), "from", sideText(c.language, a.Upper), "to", sideText(c.language, a.Lower))
				} else if a.From == "" {
					x.Text = t("slope.fall_only", "n", decimal(c.language, f.Percent))
				}
				x.Built = x.Planned
			case f.Direction == nil:
				x.Text, x.Source = t("slope.fall_none"), slopeSource(c.language, observation.Provenance(f.Provenance))
			default:
				x.Text, x.Source = t("slope.fall", "n", decimal(c.language, f.Percent), "from", a.From, "to", a.To), slopeSource(c.language, observation.Provenance(f.Provenance))
			}
		}
		d.Falls = append(d.Falls, x)
		if a.Corners > 0 {
			d.Planned = append(d.Planned, t("slope.worked_out", "name", a.Name, "n", strconv.Itoa(a.Corners)))
		}
	}
	for _, e := range d.SlopePage.Steps {
		x := slopeLine{ID: e.ID, Name: e.Name, Text: t("slope.step_unknown"), Planned: e.State == building.Planned, Wrong: e.State == building.Existing, Plain: e.Open && e.Type == geometry.WallType, Level: e.Level}
		switch {
		case x.Plain && x.Planned:
			continue
		case x.Plain && e.Denied:
			x.Text = t("slope.wall_denied")
		case x.Plain && x.Level:
			x.Text = t("slope.wall_level")
		case x.Plain:
			x.Text = t("slope.wall_unknown")
		case e.Open:
			x.Text = t("slope.step_open")
		case x.Planned:
			x.Text = ""
		}
		if e.Height != nil {
			x.Text = t("slope.step_height", "n", decimal(c.language, *e.Height/10))
			if a, b := e.Ends[0], e.Ends[1]; math.Abs(a.Height-b.Height) >= 10 { // 1 cm
				x.Text = t("slope.step_heights", "n", decimal(c.language, a.Height/10), "at", a.Point, "other", decimal(c.language, b.Height/10), "end", b.Point)
			}
		}
		d.Steps = append(d.Steps, x)
	}
	for _, x := range d.Stairs {
		line := slopeLine{ID: x.ID, Name: x.Name, Text: t("slope.count_unknown"), Planned: x.State == building.Planned, Off: x.Wrong, Old: x.Old}
		if x.Count != nil {
			line.Text = t("slope.count", "n", decimal(c.language, *x.Count))
			if x.Rise != nil {
				line.Text = t("slope.count_rise", "n", decimal(c.language, *x.Count), "rise", decimal(c.language, *x.Rise/10))
			}
			if x.Source != "" {
				line.Source = countSource(c.language, x.Source)
			}
		}
		d.Flights = append(d.Flights, line)
	}
	for _, x := range d.SlopePage.Shafts {
		line := slopeLine{ID: x.ID, Name: x.Name, Text: t("slope.shaft_at", "point", x.Point, "water", x.Water) + " ", Planned: x.State == building.Planned, Fixed: x.Ends, Old: x.Old}
		if x.Moved > 0 {
			line.Moved = t("slope.shaft_moved", "n", strconv.Itoa(x.Moved))
		}
		switch {
		case x.Above == nil:
			line.Text += t("slope.cover_unknown")
		case *x.Above == 0:
			line.Text += t("slope.cover_flush")
		case *x.Above > 0:
			line.Text += t("slope.cover_above", "n", decimal(c.language, *x.Above/10))
		default:
			line.Text += t("slope.cover_below", "n", decimal(c.language, -*x.Above/10))
		}
		if x.Above != nil {
			line.Source = slopeSource(c.language, x.Source)
			if x.Below == nil {
				line.More = t("slope.cover_no_ground")
			} else {
				line.More = t("slope.cover_floor", "height", fromFloor(c.language, *x.Below))
			}
		}
		d.Shafts = append(d.Shafts, line)
	}
	if a := d.Plot.Area; a != nil {
		d.PlotArea = &slopeLine{Text: t("slope.area_inside", "n", decimal(c.language, math.Round(*a))), Source: slopeSource(c.language, d.Plot.Source)}
	}
	for _, x := range d.Plot.Walls {
		d.Walls = append(d.Walls, slopeLine{ID: x.From + "," + x.To, Name: x.From + "–" + x.To + ", " + decimal(c.language, x.Length/1000) + " m"})
	}
	d.Picture = drawGround(&d.SlopePage)
	if d.Plot.Proposal != nil {
		d.Try, d.Picture = roughShown(c.language, r.PostForm, d.Plot.Proposal), drawGround(d.Around())
	}
	if d.Plot.Bank != nil {
		d.Try, d.Picture = bankShown(c.language, r.PostForm, d.Plot.Bank), drawGround(d.BankTry())
	}
	s.render(w, c, http.StatusOK, "slope", "slope.title", d)
	return nil
}

// sideText names what lies at an end of a surface.
func sideText(language string, x *survey.SlopeSide) string {
	switch x.What {
	case survey.SideHouse:
		return i18n.T(language, "slope.side_house")
	case survey.SideBoundary:
		return i18n.T(language, "slope.side_boundary", "name", x.Name)
	case survey.SideNear:
		return i18n.T(language, "slope.side_near", "name", x.Name)
	}
	return x.Name
}

// fromFloor says how far something lies below the floor, mm.
func fromFloor(language string, below float64) string {
	key := "slope.lower"
	if below < 0 {
		key = "slope.higher"
	} else if below == 0 {
		key = "slope.level"
	}
	return i18n.T(language, key, "n", decimal(language, math.Abs(below)/10))
}

// countSource says where a number of steps comes from.
func countSource(language, source string) string {
	switch source {
	case "survey", "statement":
		return i18n.T(language, "slope.counted")
	case "plan":
		return i18n.T(language, "slope.plan")
	}
	return i18n.T(language, "slope.assumption")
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
	type box [4]float64
	var taken []box
	meets := func(b box) bool {
		return slices.ContainsFunc(taken, func(o box) bool { return b[0] < o[2] && b[2] > o[0] && b[1] < o[3] && b[3] > o[1] })
	}
	for _, x := range p.Points {
		at, r := turn([]geometry.Point2{x.At})[0], size/250
		taken = append(taken, box{at[0] - r, at[1] - r, at[0] + r, at[1] + r})
	}
	for _, a := range p.Areas {
		if a.State != building.Planned {
			add("free", a.Ring, true)
		} else if a.Corners > 0 { // its corners are no points of the page
			add("out", a.Ring, true)
		}
	}
	for _, ring := range p.House {
		add("side house", ring, true)
	}
	for _, x := range p.Stairs {
		add("free", x.Ring, true)
	}
	for _, x := range p.Shafts {
		r := size / 90
		add("edge", []geometry.Point2{{x.At[0] - r, x.At[1] - r}, {x.At[0] + r, x.At[1] - r}, {x.At[0] + r, x.At[1] + r}, {x.At[0] - r, x.At[1] + r}}, true)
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
		tall := size / 32
		wide := tall * 0.65 * float64(utf8.RuneCountInString(x.Label))
		near := size / 100
		for _, side := range [][2]float64{{1, -1}, {1, 1}, {-1, -1}, {-1, 1}, {0, -1}, {0, 1}, {1, 0}, {-1, 0}} { // the first free place; without one the name only stands in the list
			middle := [2]float64{at[0] + side[0]*(near+wide/2), at[1] + side[1]*(near+tall/2)}
			b := box{middle[0] - wide/2, middle[1] - tall/2, middle[0] + wide/2, middle[1] + tall/2}
			if meets(b) || b[0] < -size/20 || b[2] > high[0]-low[0]+size/20 {
				continue
			}
			taken = append(taken, b)
			d.Labels = append(d.Labels, solarLabel{middle[0], middle[1], tall, x.Label, class})
			break
		}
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
	if args.Do == survey.SlopeRough && r.PostForm.Get("sure") == "" {
		return s.showSlope(w, r, c, b, survey.SlopeTry{Rough: args.Rough})
	}
	if args.Do == survey.SlopeStep && args.Pitch != "" && r.PostForm.Get("sure") == "" {
		return s.showSlope(w, r, c, b, survey.SlopeTry{Bank: &args})
	}
	if args.Do == survey.SlopeBuilt && args.Day != "" && args.Measured != plot.BothTimes {
		if asked, err := s.askDay(w, r, c, b, args); asked || err != nil {
			return err
		}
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

var writtenLength = regexp.MustCompile(`^([+-]?[0-9]{1,9}(?:\.[0-9]{1,6})?)(mm|cm|m)?$`)

// groundLength reads a length outside in mm: 60, 60 cm, 0,6 m or 600 mm. Without a unit it is in cm. A small number with a
// fraction could be metres, and somebody will dig there: it needs its unit.
func groundLength(text string) (*float64, error) {
	plain := strings.NewReplacer(",", ".", "\u2212", "-", "\u00a0", "", "\u202f", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(text)))
	if plain == "" {
		return nil, nil
	}
	m := writtenLength.FindStringSubmatch(plain)
	refused := &Problem{Status: http.StatusUnprocessableEntity, Code: "E_GROUND_LENGTH", Args: []string{"value", line(text, 40)}}
	if m == nil {
		return nil, refused
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || m[2] == "" && v != math.Trunc(v) && math.Abs(v) < 10 {
		return nil, refused
	}
	v = math.Round(v*map[string]float64{"": 10, "mm": 1, "cm": 10, "m": 1000}[m[2]]*100) / 100
	return &v, nil
}

// slopeForm reads one of the forms.
func slopeForm(form url.Values) (args survey.SlopeArgs, message string, err error) {
	read := func(v *float64, problem error) *float64 {
		if problem != nil && err == nil {
			err = problem
		}
		return v
	}
	length := func(name string) *float64 { return read(groundLength(form.Get(name))) }
	needed := func(v *float64) float64 {
		if v != nil {
			return *v
		}
		if err == nil {
			err = &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", ""}}
		}
		return 0
	}
	args = survey.SlopeArgs{Do: form.Get("do"), Source: form.Get("source")}
	switch args.Do {
	case survey.SlopePlot:
		args.Name = strings.TrimSpace(form.Get("name"))
		args.Points = pointNames(form.Get("points"))
		return args, "slope.message_plot", nil
	case survey.SlopeRough:
		args.Rough, err = roughForm(form)
		return args, "slope.message_rough", err
	case survey.SlopeGround:
		below := needed(length("below"))
		args.Point, args.Below = form.Get("point"), &below
		return args, "slope.message_ground", err
	case survey.SlopeStep:
		args.Kind, args.Name, args.From, args.To = form.Get("kind"), line(form.Get("name"), 80), form.Get("from"), form.Get("to")
		args.House, args.Planned = form.Get("side") == "house", form.Get("planned") != ""
		args.Lower, args.Pitch, args.DownTo = form.Get("edge") == "lower", line(form.Get("pitch"), 20), length("down_to")
		down, away := length("down"), length("away")
		if args.Pitch != "" { // one of the two is computed
			args.Down, args.Away = value(down), value(away)
			return args, "slope.message_step", err
		}
		args.Down, args.Away = needed(down), needed(away)
		return args, "slope.message_step", err
	case survey.SlopeStairs:
		args.Name, args.From, args.To, args.High, args.HighTo = line(form.Get("name"), 80), form.Get("from"), form.Get("to"), form.Get("high"), form.Get("high_to")
		args.Planned, args.Count = form.Get("planned") != "", read(typed(form.Get("count")))
		return args, "slope.message_stairs", err
	case survey.SlopeCount:
		count := needed(read(typed(form.Get("count"))))
		args.Area, args.Count = form.Get("area"), &count
		return args, "slope.message_stairs", err
	case survey.SlopeShaft:
		args.Name, args.Point, args.Water = line(form.Get("name"), 80), form.Get("point"), form.Get("water")
		args.Planned, args.Above = form.Get("planned") != "", length("above")
		return args, "slope.message_shaft", err
	case survey.SlopeCover:
		above := needed(length("above"))
		args.Area, args.Above = form.Get("area"), &above
		return args, "slope.message_shaft", err
	case survey.SlopeFall:
		args.Area, args.From, args.To = form.Get("area"), form.Get("from"), form.Get("to")
		args.Percent, args.Below = needed(read(typed(strings.TrimSuffix(strings.TrimSpace(form.Get("percent")), "%")))), length("below")
		return args, "slope.message_fall", err
	case survey.SlopeBuilt:
		args.Area, args.Day, args.Measured = form.Get("area"), form.Get("day"), form.Get("measured")
		if mark := form.Get("mark"); mark != "" && args.Measured != plot.BothTimes {
			args.Measured += ":" + line(mark, 20)
		}
		if args.Day == "" { // only a shaft has none; a surface without it is refused
			return args, "slope.message_shaft_built", nil
		}
		if form.Get("what") == "steps" {
			return args, "slope.message_stairs_built", nil
		}
		return args, "slope.message_built", nil
	case survey.SlopeLevel, survey.SlopeUneven:
		args.Area = form.Get("area")
		return args, "slope.message_level", nil
	case survey.SlopeRemove:
		args.Area = form.Get("area")
		return args, "slope.message_remove", nil
	}
	return args, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}
