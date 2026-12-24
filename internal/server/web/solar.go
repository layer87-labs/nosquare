package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
)

// Solar panels on the roof: choose a side, choose a panel, see how many fit. It is part of the plan and works without
// a script.

type solarData struct {
	Building store.Building
	Roofs    []solarSide
	Above    *solarDrawing // the roofs from above with the numbers of their sides
	Fields   []solarField
	Usual    solarForm
	Note     string
	Changed  bool
}

type solarSide struct {
	Value, Name string
	Chosen      bool
}

// solarForm is what the fields of a form hold, in mm and W.
type solarForm struct {
	ID, Width, Length, Power, Gap, Edge, Clearance string
	Lying                                          bool
	Sides                                          []solarSide
}

type solarField struct {
	planning.Field
	Title, Total string
	Basis        string // where the measures of the roof come from
	Around       string
	Picture      *solarDrawing
	Form         solarForm
	Rows         []solarRow
}

type solarRow struct {
	Row    int
	Places []solarPlace
}

type solarPlace struct {
	Value  string // row and column
	Column int
	Out    bool // left out by somebody
}

type solarDrawing struct {
	Box    string
	Paths  []solarPath
	Labels []solarLabel
}

type solarPath struct{ Class, D string }

type solarLabel struct {
	X, Y, Size  float64
	Text, Class string
}

func outline(points [][2]float64) string {
	var b strings.Builder
	for i, p := range points {
		b.WriteString(map[bool]string{true: "M", false: "L"}[i == 0])
		fmt.Fprintf(&b, "%.0f %.0f", p[0], p[1])
	}
	return b.String() + "Z"
}

// drawSide draws a side of the roof with its panels. Up is up the slope.
func drawSide(p *planning.Picture) *solarDrawing {
	const margin = 700
	turn := func(ring [][2]float64) [][2]float64 {
		result := make([][2]float64, len(ring))
		for i, at := range ring {
			result[i] = [2]float64{at[0], p.Size[1] - at[1]}
		}
		return result
	}
	d := &solarDrawing{Box: fmt.Sprintf("%d -100 %.0f %.0f", -margin, p.Size[0]+margin+100, p.Size[1]+200)}
	d.Paths = append(d.Paths, solarPath{"side", outline(turn(p.Outline))})
	for _, ring := range p.KeptFree {
		d.Paths = append(d.Paths, solarPath{"free", outline(turn(ring))})
	}
	rows := map[int]bool{}
	add := func(places []planning.PanelPlace, class string) {
		for _, x := range places {
			a, b := x.At, [2]float64{x.At[0] + x.Size[0], x.At[1] + x.Size[1]}
			d.Paths = append(d.Paths, solarPath{class, outline(turn([][2]float64{a, {b[0], a[1]}, b, {a[0], b[1]}}))})
			y, size := p.Size[1]-(a[1]+b[1])/2, math.Min(x.Size[0], x.Size[1])/2.6
			d.Labels = append(d.Labels, solarLabel{(a[0] + b[0]) / 2, y, size, strconv.Itoa(x.Column), class})
			if !rows[x.Row] {
				rows[x.Row] = true
				d.Labels = append(d.Labels, solarLabel{-margin / 2, y, size, strconv.Itoa(x.Row), ""})
			}
		}
	}
	add(p.Panels, "panel")
	add(p.Without, "out")
	return d
}

func drawAbove(sides []survey.RoofSide) *solarDrawing {
	if len(sides) < 2 {
		return nil // nothing to choose between
	}
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, s := range sides {
		for _, p := range s.Ring {
			for n := range 2 {
				low[n], high[n] = min(low[n], p[n]), max(high[n], p[n])
			}
		}
	}
	size := math.Max(high[0]-low[0], high[1]-low[1])
	d := &solarDrawing{Box: fmt.Sprintf("%.0f %.0f %.0f %.0f", -size/50, -size/50, high[0]-low[0]+size/25, high[1]-low[1]+size/25)}
	for _, s := range sides {
		ring := make([][2]float64, len(s.Ring))
		var middle [2]float64
		for i, p := range s.Ring {
			ring[i] = [2]float64{p[0] - low[0], high[1] - p[1]}
			middle[0] += ring[i][0] / float64(len(ring))
			middle[1] += ring[i][1] / float64(len(ring))
		}
		d.Paths = append(d.Paths, solarPath{"side", outline(ring)})
		d.Labels = append(d.Labels, solarLabel{middle[0], middle[1], size / 16, strconv.Itoa(s.Number), ""})
	}
	return d
}

func (s *Server) solarPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolRoof, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	var answer survey.RoofAnswer
	if err := json.Unmarshal(result.Answer, &answer); err != nil {
		return err
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	local := func(v float64, digits int) string {
		text := strconv.FormatFloat(v, 'f', digits, 64)
		if c.language == "de" {
			text = strings.ReplaceAll(text, ".", ",")
		}
		return text
	}
	sides := func(roof, plane string) []solarSide {
		var result []solarSide
		for _, x := range answer.Roofs {
			name := fmt.Sprintf("%d · %s · %s m² · %s°", x.Number, strings.TrimSuffix(x.Name, fmt.Sprintf(" (%d)", x.Number)), local(x.Area, 0), local(x.Pitch, 0))
			result = append(result, solarSide{x.Roof + " " + x.Plane, name, x.Roof == roof && x.Plane == plane})
		}
		return result
	}
	d := solarData{Building: b, Roofs: sides("", ""), Above: drawAbove(answer.Above), Note: i18n.T(c.language, "solar.note"), Changed: r.URL.Query().Get("saved") != ""}
	d.Usual = solarForm{Width: number(planning.UsualWidth), Length: number(planning.UsualLength), Power: number(planning.UsualPower),
		Gap: number(planning.UsualGap), Edge: number(planning.UsualEdge), Clearance: number(planning.UsualClearance), Sides: d.Roofs}
	for _, f := range answer.Panels {
		x := solarField{Field: f, Title: f.Where, Around: strings.Join(f.KeptFree, ", ")}
		if f.Name != "" {
			x.Title = f.Name + " · " + f.Where
		}
		switch {
		case !f.Known:
			x.Total = i18n.T(c.language, "solar.unknown")
		case f.Count == 0:
			x.Total = i18n.T(c.language, "solar.none_fit")
		case f.Count == 1:
			x.Total = i18n.T(c.language, "solar.count_one")
		default:
			x.Total = i18n.T(c.language, "solar.count", "n", strconv.Itoa(f.Count))
		}
		if f.Kilowatts != nil && f.Count > 0 {
			x.Total += " · " + local(*f.Kilowatts, 1) + " kWp"
		}
		if f.Known {
			x.Basis = roofBasis(c.language, f.Basis)
		}
		x.Form = solarForm{ID: f.ID, Width: number(f.Width), Length: number(f.Length), Gap: number(f.Gap), Edge: number(f.Edge),
			Clearance: number(f.Clearance), Lying: !f.Upright, Sides: sides(f.Roof, f.Plane)}
		if f.Power != nil {
			x.Form.Power = number(*f.Power)
		}
		if p := answer.Pictures[f.ID]; p != nil {
			x.Picture = drawSide(p)
			x.Rows = solarRows(p)
		}
		d.Fields = append(d.Fields, x)
	}
	s.render(w, c, http.StatusOK, "solar", "solar.title", d)
	return nil
}

// roofBasis says where the measures of the roof come from; a number of panels is worth no more than they are.
func roofBasis(language string, basis geometry.Provenance) string {
	switch basis {
	case observation.Survey:
		return i18n.T(language, "solar.basis_survey")
	case observation.Plan:
		return i18n.T(language, "solar.basis_plan")
	}
	return i18n.T(language, "solar.basis_assumed")
}

// solarRows lists the places from the top row down, as they are drawn.
func solarRows(p *planning.Picture) []solarRow {
	places := map[int]map[int]bool{}
	top, right := 0, 0
	for out, list := range map[bool][]planning.PanelPlace{false: p.Panels, true: p.Without} {
		for _, x := range list {
			if places[x.Row] == nil {
				places[x.Row] = map[int]bool{}
			}
			places[x.Row][x.Column] = out
			top, right = max(top, x.Row), max(right, x.Column)
		}
	}
	var result []solarRow
	for row := top; row > 0; row-- {
		if places[row] == nil {
			continue
		}
		line := solarRow{Row: row}
		for column := 1; column <= right; column++ {
			if out, ok := places[row][column]; ok {
				line.Places = append(line.Places, solarPlace{fmt.Sprintf("%d,%d", row, column), column, out})
			}
		}
		result = append(result, line)
	}
	return result
}

func (s *Server) writeSolar(w http.ResponseWriter, r *http.Request, c *call) error {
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
	request, key, err := solarRequest(r)
	if err != nil {
		return err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, key), survey.Tool{Name: survey.ToolPlanning, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/solar?saved=1")
}

func solarRequest(r *http.Request) (request planning.Request, message string, err error) {
	form := r.PostForm
	switch id := form.Get("id"); form.Get("do") {
	case "remove":
		request.Remove = []string{id}
		return request, "planning.message_remove", nil
	case "built":
		request.Built = []string{id}
		return request, "planning.message_built", nil
	case "single":
		p := &planning.Panels{ID: id}
		for name, list := range map[string]*[][2]int{"take": &p.TakeAway, "put": &p.PutBack} {
			for _, value := range form[name] {
				row, column, _ := strings.Cut(value, ",")
				a, err1 := strconv.Atoi(row)
				b, err2 := strconv.Atoi(column)
				if err1 != nil || err2 != nil {
					return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
				}
				*list = append(*list, [2]int{a, b})
			}
		}
		request.Panels = p
		return request, "solar.message", nil
	case "lay":
		roof, plane, _ := strings.Cut(form.Get("side"), " ")
		upright := form.Get("lying") == ""
		p := &planning.Panels{ID: id, Roof: roof, Plane: plane, Upright: &upright}
		for name, field := range map[string]**float64{"width": &p.Width, "length": &p.Length, "power": &p.Power, "gap": &p.Gap, "edge": &p.Edge, "clearance": &p.Clearance} {
			text := strings.ReplaceAll(strings.TrimSpace(form.Get(name)), ",", ".")
			if text == "" {
				if name == "power" && id != "" {
					p.Clear = []string{"power"}
				}
				continue
			}
			v, problem := strconv.ParseFloat(text, 64)
			if problem != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return request, "", &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", line(text, 40)}}
			}
			*field = &v
		}
		request.Panels = p
		return request, "solar.message", nil
	}
	return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}

// Panel gives a form for panels the words of the page.
func (v View) Panel(f solarForm) any {
	return struct {
		Page View
		Form solarForm
	}{v, f}
}
