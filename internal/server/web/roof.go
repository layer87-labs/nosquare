package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// A simple roof typed in by hand, in two steps that work without a script: which roof and how it was measured, then its
// measures. Afterwards the page shows what is known about it, and where each value comes from.

type roofData struct {
	Building store.Building
	Page     *survey.RoofPage
	Step     string // none, other, choose, measures or show
	Obstacle string // of the step none
	Saved    bool
	Problem  string
	Name     string // of the roof that is there

	// choose
	Shapes, Heights []roofOption
	Covers          []solarSide

	// measures
	Input    roofInput
	Title    string
	Again    string // address of the first step
	Sides    []solarSide
	Above    *solarDrawing
	Section  *solarDrawing
	Eaves    roofField
	Second   [2]roofField // ridge or pitch, with one source
	Overhang roofField
	More     []roofField
	Unfold   bool
	Storeys  []solarSide // whose floor the heights can count from
	Floor    string      // the only one
	Lost     string      // values of somebody else that the chosen shape or way to measure does not take over

	// show
	Facts   []roofFact
	Notices []string
	Sloping string
	Windows []windowRow
	Cuts    []cutData // of the eaves, also of a roof that the form cannot show
	Looks   []lookData
}

type roofOption struct {
	Value, Name, About string
	Chosen             bool
	Picture            *solarDrawing
}

type roofField struct {
	Name, Mark, Label, Hint, Value string
	Source                         string // name of the field for where it comes from
	Sources                        []solarSide
	Unit                           string
	Required                       bool
}

type roofFact struct{ Name, Value, Source string }

// roofInput is what the form holds, as it was typed.
type roofInput struct {
	Shape, Heights, Over, From, Side string
	Values, Sources                  map[string]string
	Kept                             map[string]string // the values of the roof that is there, as the form showed them
}

var roofSourceTexts = [][2]string{{"survey", "roof.source_survey"}, {"plan", "roof.source_plan"}, {"assumption", "roof.source_assumption"}}

// roofSource is the name of the field that says where a value comes from. Ridge and pitch share one, as only one is given.
func roofSource(name string) string {
	if name == survey.RoofPitch {
		name = survey.RoofRidge
	}
	return name + "_from"
}

func readRoofInput(form url.Values) roofInput {
	in := roofInput{Shape: line(form.Get("shape"), 20), Heights: line(form.Get("heights"), 20), Over: line(form.Get("over"), 200), From: line(form.Get("from"), 200),
		Side: line(form.Get("side"), 20), Values: map[string]string{}, Sources: map[string]string{}}
	for _, name := range survey.RoofValues {
		in.Values[name] = line(form.Get(name), 20)
		in.Sources[name] = line(form.Get(roofSource(name)), 20)
	}
	return in
}

// roofInputOf fills the form with the roof that is there.
func roofInputOf(a *survey.RoofArgs, language string) roofInput {
	in := roofInput{Shape: a.Shape, Heights: a.Heights, Over: a.Over, From: a.From, Side: a.Eaves, Values: map[string]string{}, Sources: map[string]string{}}
	for name, v := range a.Values {
		in.Values[name], in.Sources[name] = roofNumber(name, v.Value, language), v.Source
	}
	return in
}

// roofNumber is a value as the form has it: centimetres, degrees or percent.
func roofNumber(name string, v float64, language string) string {
	if roofUnit(name) == " cm" {
		v /= 10
	}
	text := strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64) // nothing that somebody has measured is rounded
	if language == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

func (in *roofInput) args() (a survey.RoofArgs, err error) {
	a = survey.RoofArgs{Shape: in.Shape, Heights: in.Heights, Over: in.Over, From: in.From, Eaves: in.Side, Values: map[string]survey.RoofValue{}}
	for _, name := range survey.RoofValues {
		var v *float64
		if roofUnit(name) != " cm" {
			v, err = typed(in.Values[name])
		} else {
			v, err = roofLength(name, in.Values[name], in.Kept)
		}
		if err != nil {
			return a, err
		}
		if v != nil {
			a.Values[name] = survey.RoofValue{Value: *v, Source: in.Sources[name]}
		}
	}
	return a, nil
}

// roofLength reads centimetres. A fraction such as 24.5 is taken where it cannot be metres: an overhang has at most 3 m,
// a height at most 40 m. kept are the texts of the roof that is there; they may come back as they were.
func roofLength(name, text string, kept map[string]string) (*float64, error) {
	v, err := centimetres(text)
	if err == nil {
		return v, nil
	}
	n, wrong := strconv.ParseFloat(strings.Replace(strings.TrimSpace(text), ",", ".", 1), 64)
	least := 10.0
	if name == survey.RoofEaves || name == survey.RoofRidge {
		least = 100
	}
	if wrong != nil || !(n > 0 && n <= 10_000) || n < least && text != kept[name] {
		return nil, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_ROOF_LENGTH", Args: []string{"value", line(strings.TrimSpace(text), 40)}}
	}
	mm := math.Round(n*1e4) / 1e3
	return &mm, nil
}

func (s *Server) roofPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	in := readRoofInput(q)
	page, err := s.askRoof(r, c, b, in.Over)
	if err != nil {
		return err
	}
	if page.Roof != nil && page.Roof.Simple && (in.Shape == "" || in.Shape == page.Roof.Args.Shape && in.Heights == page.Roof.Args.Heights) {
		over := in.Over
		if in = roofInputOf(page.Roof.Args, c.language); over != "" {
			in.Over = over
		}
	}
	return s.showRoof(w, c, b, page, in, q, nil)
}

func (s *Server) askRoof(r *http.Request, c *call, b store.Building, over string) (*survey.RoofPage, error) {
	args, err := json.Marshal(survey.RoofPageArgs{Over: over})
	if err != nil {
		return nil, err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolRoofPage, Args: args}, false))
	if err != nil {
		return nil, err
	}
	var page survey.RoofPage
	return &page, json.Unmarshal(result.Answer, &page)
}

func (s *Server) showRoof(w http.ResponseWriter, c *call, b store.Building, page *survey.RoofPage, in roofInput, q url.Values, problem error) error {
	t := func(key string, pairs ...string) string { return i18n.T(c.language, key, pairs...) }
	d := roofData{Building: b, Page: page, Input: in, Saved: q.Get("saved") != ""}
	status := http.StatusOK
	if problem != nil {
		p := problemOf(problem)
		status, d.Problem = p.Status, p.text(c.language)
		if p.Code == "E_ENTRY" {
			d.Problem = t("roof.not_saved", p.Args...)
		}
	}
	known := roofTitles[in.Shape] != "" && (in.Heights == survey.RoofInside || in.Heights == survey.RoofOutside)
	roof := page.Roof
	if roof != nil {
		d.Name = roof.Name
	}
	switch {
	case roof != nil && !roof.Simple:
		d.Step = "other"
	case roof != nil && (q.Get("change") == "" && problem == nil || !b.CanWrite()):
		d.Step = "show"
		d.present(page, c.language)
	case page.Obstacle != "" || !b.CanWrite():
		d.Step = "none"
		d.Obstacle = t(map[string]string{"": "roof.none", "rooms": "roof.no_rooms", "apart": "roof.apart", "wings": "roof.wings", "height": "roof.no_height"}[page.Obstacle])
	case !known || q.Get("change") == "kind" || page.Over == "":
		d.Step = "choose"
		d.choose(page, c.language)
	default:
		d.Step = "measures"
		d.measures(page, c.language)
	}
	if d.Step == "show" || d.Step == "other" {
		d.Windows = windowRows(page.Windows.Windows, c.language)
		d.cuts(page, c.language)
		d.looks(page, c.language)
	}
	s.render(w, c, status, "roof", "roof.title", d)
	return nil
}

// roofTitles are the shapes that the form knows.
var roofTitles = map[string]string{survey.RoofGable: "roof.gable", survey.RoofHip: "roof.hip", survey.RoofShed: "roof.shed", survey.RoofFlat: "roof.flat"}

func (d *roofData) choose(page *survey.RoofPage, language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	in := d.Input
	for _, x := range []string{survey.RoofGable, survey.RoofHip, survey.RoofShed, survey.RoofFlat} {
		d.Shapes = append(d.Shapes, roofOption{Value: x, Name: t(roofTitles[x]), Chosen: in.Shape == x, Picture: drawSection(x, "", language)})
	}
	for _, x := range [][3]string{{survey.RoofInside, "roof.inside", "roof.inside_about"}, {survey.RoofOutside, "roof.outside", "roof.outside_about"}} {
		d.Heights = append(d.Heights, roofOption{Value: x[0], Name: t(x[1]), About: t(x[2]), Chosen: in.Heights == x[0]})
	}
	for _, x := range page.Covers {
		size := View{Language: language}
		d.Covers = append(d.Covers, solarSide{x.ID, x.Name + "\u00a0· " + size.Area(x.Width/1000, 1) + " × " + size.Area(x.Depth/1000, 1) + " m", x.ID == in.Over})
	}
}

func (d *roofData) measures(page *survey.RoofPage, language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	in, v := d.Input, View{Language: language}
	gable, inside := in.Shape == survey.RoofGable, in.Heights == survey.RoofInside
	pick := func(yes bool, a, b string) string {
		if yes {
			return a
		}
		return b
	}
	flat := in.Shape == survey.RoofFlat
	d.Title = t(roofTitles[in.Shape]) + ", " + t(pick(inside, "roof.title_inside", "roof.title_outside"))
	d.Again = "?" + url.Values{"change": {"kind"}, "shape": {in.Shape}, "heights": {in.Heights}, "over": {in.Over}}.Encode()
	for i, x := range page.Sides {
		name := x.Letter
		if gable {
			if i > 1 {
				break
			}
			name = t("roof.two_sides", "a", x.Letter, "b", page.Sides[i+2].Letter)
		}
		chosen := in.Side == x.Letter || gable && in.Side == page.Sides[(i+2)%4].Letter
		d.Sides = append(d.Sides, solarSide{x.Letter, name + " · " + v.Area(x.Length/1000, 1) + "\u00a0m", chosen})
	}
	d.Above = drawHouse(page)
	d.Section = drawSection(in.Shape, in.Heights, language)

	field := func(name, mark, label, hint string) roofField {
		f := roofField{Name: name, Mark: mark, Label: label, Value: in.Values[name], Source: roofSource(name), Unit: "cm"}
		if name == survey.RoofPitch || name == survey.RoofHipPitch || name == survey.RoofFall {
			f.Unit = strings.TrimSpace(roofUnit(name))
		}
		if hint != "" {
			f.Hint = t(hint)
		}
		for _, x := range roofSourceTexts {
			f.Sources = append(f.Sources, solarSide{x[0], t(x[1]), in.Sources[name] == x[0]})
		}
		return f
	}
	d.Eaves = field(survey.RoofEaves, "1", t("roof.eaves"), pick(inside, "roof.eaves_inside", "roof.eaves_outside"))
	d.Eaves.Required = true
	if flat {
		d.Eaves.Label, d.Eaves.Hint = t("roof.height"), t(pick(inside, "roof.height_inside", "roof.height_outside"))
		d.Second[0] = field(survey.RoofFall, "2", t("roof.fall"), "roof.fall_about")
		d.Overhang = field(survey.RoofOverhang, "3", t("roof.overhang_flat"), "roof.overhang_about")
		d.More = []roofField{field(survey.RoofThickness, "", t("roof.thickness"), pick(inside, "roof.thickness_inside", "roof.thickness_outside"))}
		d.Sides = append(d.Sides, solarSide{"", t("roof.falls_unknown"), in.Side == ""})
	} else {
		d.pitched(field, pick, t)
	}
	if page.Roof != nil && page.Roof.Layered != nil {
		text, from := layeredText(page.Roof.Layered, v, t)
		d.More[len(d.More)-1].Hint = t("roof.thickness_taken", "thickness", text, "from", from)
	}
	if r := page.Roof; r != nil && r.Simple && (r.Args.Shape != in.Shape || r.Args.Heights != in.Heights) {
		var lost []string
		for _, name := range r.Others {
			x := r.Args.Values[name]
			lost = append(lost, valueNames(r.Args.Shape, t)[name]+" "+roofNumber(name, x.Value, language)+roofUnit(name)+" ("+sourceText(x.Source, t)+")")
		}
		if len(lost) > 0 {
			d.Lost = t("roof.lost", "values", strings.Join(lost, ", "))
		}
	}
	d.Unfold = in.Values[survey.RoofSides] != "" || in.Values[survey.RoofHipPitch] != "" || in.Values[survey.RoofThickness] != ""

	if len(page.Storeys) == 0 {
		return
	}
	if inside || len(page.Storeys) == 1 {
		d.Floor = page.Storeys[0].Name
		return
	}
	for _, x := range page.Storeys {
		d.Storeys = append(d.Storeys, solarSide{x.ID, x.Name, x.ID == in.From})
	}
}

// pitched are the measures of a roof that has eaves.
func (d *roofData) pitched(field func(name, mark, label, hint string) roofField, pick func(bool, string, string) string, t func(string, ...string) string) {
	ridge, inside := d.Input.Shape != survey.RoofShed, d.Input.Heights == survey.RoofInside
	d.Second = [2]roofField{field(survey.RoofRidge, "2", t(pick(ridge, "roof.ridge", "roof.high")), pick(inside, pick(ridge, "roof.ridge_inside", "roof.high_inside"), pick(ridge, "roof.ridge_outside", "roof.high_outside"))),
		field(survey.RoofPitch, "3", t("roof.pitch"), "")}
	if d.Input.Values[survey.RoofRidge] == "" && d.Input.Values[survey.RoofPitch] != "" { // the one source belongs to the value that is there
		d.Second[0].Sources = d.Second[1].Sources
	}
	d.Overhang = field(survey.RoofOverhang, "4", t("roof.overhang"), "roof.overhang_about")
	second := field(survey.RoofSides, "", t(pick(ridge, "roof.sides", "roof.sides_shed")), "roof.sides_about")
	if d.Input.Shape == survey.RoofHip {
		second = field(survey.RoofHipPitch, "", t("roof.hip_pitch"), "roof.hip_pitch_about")
		d.Overhang.Label = t("roof.overhang_flat")
	}
	d.More = []roofField{second,
		field(survey.RoofThickness, "", t("roof.thickness"), pick(inside, "roof.thickness_inside", "roof.thickness_outside"))}
}

// layeredText is the thickness that the model takes and where it has it from.
func layeredText(l *survey.Layered, v View, t func(string, ...string) string) (thickness, from string) {
	thickness = v.Area(l.Low/10, 1)
	if l.High > l.Low {
		thickness += "–" + v.Area(l.High/10, 1)
	}
	guessed := l.Basis == "assumed"
	key := "roof.from_layers"
	switch {
	case !l.Known && l.Missing:
		key = "roof.layer_unknown"
	case !l.Known:
		key = "roof.side_unknown"
	case l.Layers && guessed:
		key = "roof.from_layers_guessed"
	case !l.Layers && guessed:
		key = "roof.from_sides_guessed"
	case !l.Layers:
		key = "roof.from_sides"
	}
	return thickness + " cm", t(key)
}

func sourceText(source string, t func(string, ...string) string) string {
	for _, s := range roofSourceTexts {
		if s[0] == source {
			return t(s[1])
		}
	}
	return ""
}

func roofUnit(name string) string {
	switch name {
	case survey.RoofPitch, survey.RoofHipPitch:
		return "°"
	case survey.RoofFall:
		return " %"
	}
	return " cm"
}

// valueNames are the values of a roof as the page calls them.
func valueNames(shape string, t func(string, ...string) string) map[string]string {
	names := map[string]string{survey.RoofEaves: t("roof.eaves"), survey.RoofRidge: t("roof.ridge"), survey.RoofPitch: t("roof.fact_pitch"),
		survey.RoofOverhang: t("roof.overhang"), survey.RoofSides: t("roof.sides"), survey.RoofThickness: t("roof.thickness")}
	switch shape {
	case survey.RoofHip:
		names[survey.RoofHipPitch], names[survey.RoofOverhang] = t("roof.hip_pitch"), t("roof.overhang_flat")
	case survey.RoofShed:
		names[survey.RoofRidge], names[survey.RoofSides] = t("roof.high"), t("roof.sides_shed")
	case survey.RoofFlat:
		names[survey.RoofEaves], names[survey.RoofOverhang], names[survey.RoofFall] = t("roof.height"), t("roof.overhang_flat"), t("roof.fall")
	}
	return names
}

// present says what is known about the roof, and what is not.
func (d *roofData) present(page *survey.RoofPage, language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	r := page.Roof
	a := r.Args
	v := View{Language: language}
	source := func(x survey.RoofValue) string { return sourceText(x.Source, t) }
	add := func(name, value, source string) { d.Facts = append(d.Facts, roofFact{name, value, source}) }
	gable, flat, inside := a.Shape == survey.RoofGable, a.Shape == survey.RoofFlat, a.Heights == survey.RoofInside
	falls := ""
	if i := slices.IndexFunc(page.Sides, func(x survey.RoofEdge) bool { return x.Letter == a.Eaves }); i >= 0 && len(page.Sides) == 4 {
		text := a.Eaves
		if gable {
			text = t("roof.two_sides", "a", page.Sides[min(i, (i+2)%4)].Letter, "b", page.Sides[max(i, (i+2)%4)].Letter)
		}
		if falls = text; !flat && a.Shape != survey.RoofHip {
			add(t("roof.fact_eaves"), text, "")
		}
	}
	names := valueNames(a.Shape, t)
	for _, name := range survey.RoofValues {
		if flat && (name == survey.RoofPitch || name == survey.RoofSides) || a.Shape == survey.RoofHip && name == survey.RoofSides {
			continue
		}
		x, known := a.Values[name]
		unit := roofUnit(name)
		switch {
		case name == survey.RoofThickness && r.Layered != nil:
			text, from := layeredText(r.Layered, v, t)
			if known && !r.Layered.Whole { // it is stored, and something else counts
				from += "; " + t("roof.whole_given", "thickness", roofNumber(name, x.Value, language)+" cm", "source", source(x))
			}
			add(names[name], text, from)
		case known:
			add(names[name], roofNumber(name, x.Value, language)+unit, source(x))
		case name == survey.RoofPitch && r.Pitch > 0:
			add(names[name], v.Area(r.Pitch, 1)+unit, t("roof.computed"))
		case name == survey.RoofFall && flat:
			add(names[name], t("roof.unknown"), t("roof.unknown_fall"))
		case name == survey.RoofHipPitch && a.Shape == survey.RoofHip:
			add(names[name], t("roof.unknown"), t("roof.unknown_hip_pitch"))
		case name == survey.RoofOverhang || name == survey.RoofSides:
			add(names[name], t("roof.unknown"), t("roof.unknown_overhang"))
		case name == survey.RoofThickness:
			add(names[name], t("roof.unknown"), t("roof.unknown_thickness"))
		}
		if name == survey.RoofFall && flat && falls != "" {
			add(t("roof.fact_falls"), falls, "")
		}
	}
	if len(page.Sides) == 4 {
		basis := map[string]string{"survey": "roof.source_survey", "plan": "roof.source_plan"}[page.Basis]
		if basis == "" {
			basis = "roof.house_rough"
		}
		add(t("roof.house"), v.Area(page.Sides[0].Length/1000, 1)+" × "+v.Area(page.Sides[1].Length/1000, 1)+" m", t(basis))
	}
	if r.Moved {
		d.Notices = append(d.Notices, t("roof.moved"))
	}
	if len(r.Against) > 0 {
		key := "roof.against"
		if flat {
			key = "roof.flat_against"
		}
		d.Notices = append(d.Notices, t(key, "rooms", strings.Join(r.Against, ", ")))
	}
	if len(r.Lower) > 0 {
		var rooms []string
		for _, x := range r.Lower {
			rooms = append(rooms, x.Name+" ("+v.Area(x.By/10, 0)+" cm)")
		}
		d.Notices = append(d.Notices, t("roof.lower", "rooms", strings.Join(rooms, ", ")))
	}
	for _, x := range r.Level {
		d.Notices = append(d.Notices, t("roof.level", "room", x.Name, "measured", v.Area(x.Measured/1000, 2), "top", v.Area(x.Top/1000, 2)))
	}
	if len(r.Sloping) > 0 {
		rooms := strings.Join(r.Sloping, ", ")
		if flat {
			d.Notices = append(d.Notices, t("roof.flat_cuts", "rooms", rooms))
		} else if inside { // as it should be
			d.Sloping = t("roof.sloping_inside", "rooms", rooms)
		} else {
			d.Notices = append(d.Notices, t("roof.sloping", "rooms", rooms))
		}
	}
}

func (s *Server) writeRoof(w http.ResponseWriter, r *http.Request, c *call) error {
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
	in := readRoofInput(r.PostForm)
	if slices.ContainsFunc(survey.RoofValues, func(name string) bool { return strings.ContainsAny(in.Values[name], ".,") }) {
		page, err := s.askRoof(r, c, b, in.Over)
		if err != nil {
			return err
		}
		if page.Roof != nil && page.Roof.Simple {
			in.Kept = roofInputOf(page.Roof.Args, c.language).Values
		}
	}
	args, err := in.args()
	if err == nil {
		var data []byte
		if data, err = json.Marshal(args); err != nil {
			return err
		}
		err = s.storeWritten(r, c, b, i18n.T(c.language, "roof.message"), survey.Tool{Name: survey.ToolRoofForm, Args: data, Confirmed: true, Via: "browser"}, false)
	}
	var wrong *Problem
	if errors.As(err, &wrong) && wrong.Status == http.StatusUnprocessableEntity { // what was typed is still there
		page, problem := s.askRoof(r, c, b, in.Over)
		if problem != nil {
			return err
		}
		return s.showRoof(w, c, b, page, in, url.Values{}, err)
	}
	if err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/roof?saved=1")
}

// drawHouse shows the rooms from above with the letters of the four sides.
func drawHouse(page *survey.RoofPage) *solarDrawing {
	if len(page.Sides) != 4 {
		return nil
	}
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, x := range page.Sides {
		for i := range 2 {
			low[i], high[i] = min(low[i], x.From[i]), max(high[i], x.From[i])
		}
	}
	size := math.Max(high[0]-low[0], high[1]-low[1])
	letter := size / 16
	margin := 1.8 * letter
	at := func(x, y float64) [2]float64 { return [2]float64{x - low[0], high[1] - y} }
	d := &solarDrawing{Box: fmt.Sprintf("%.0f %.0f %.0f %.0f", -margin, -margin, high[0]-low[0]+2*margin, high[1]-low[1]+2*margin)}
	var house [][2]float64
	for _, x := range page.Sides {
		house = append(house, at(x.From[0], x.From[1]))
	}
	d.Paths = append(d.Paths, solarPath{"walls", outline(house)})
	for _, r := range page.Rooms {
		ring := make([][2]float64, len(r.Polygon))
		inner, outer := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for i, p := range r.Polygon {
			ring[i] = at(p[0], p[1])
			for k := range 2 {
				inner[k], outer[k] = min(inner[k], ring[i][k]), max(outer[k], ring[i][k])
			}
		}
		d.Paths = append(d.Paths, solarPath{"room", outline(ring)})
		// a name that does not fit into its room is left out
		if n := float64(len([]rune(r.Name))); n > 0 && n*letter*0.45 < outer[0]-inner[0] {
			d.Labels = append(d.Labels, solarLabel{(inner[0] + outer[0]) / 2, (inner[1] + outer[1]) / 2, letter * 0.7, r.Name, "name"})
		}
	}
	for _, o := range page.Openings {
		d.Paths = append(d.Paths, solarPath{"opening", outline([][2]float64{at(o[0][0], o[0][1]), at(o[1][0], o[1][1])})})
	}
	for _, x := range page.Sides {
		from, to := at(x.From[0], x.From[1]), at(x.To[0], x.To[1])
		long := math.Max(math.Hypot(to[0]-from[0], to[1]-from[1]), 1)
		out := [2]float64{-(to[1] - from[1]) / long, (to[0] - from[0]) / long}
		d.Labels = append(d.Labels, solarLabel{(from[0]+to[0])/2 + out[0]*letter, (from[1]+to[1])/2 + out[1]*letter, letter, x.Letter, "letter"})
	}
	return d
}

// drawSection is a cut through a house with a simple roof. heights says between which places the numbers 1 and 2 are
// measured; without it there are no numbers.
func drawSection(shape, heights, language string) *solarDrawing {
	const (
		floor, wall, thick   = 176.0, 12.0, 13.0
		left, right, outside = 62.0, 262.0, 28.0
	)
	slope, knee := 0.72, 62.0
	switch shape {
	case survey.RoofShed:
		slope, knee = 0.36, 52
	case survey.RoofFlat:
		slope, knee = 0.03, 84
	}
	ridge := shape == survey.RoofGable || shape == survey.RoofHip // a cut across the ridge shows no difference
	under := func(x float64) float64 {
		if ridge {
			x = math.Min(x, left+right-x)
		}
		return floor - knee - (x-left-wall)*slope
	}
	top := func(x float64) float64 { return under(x) - thick*math.Hypot(1, slope) }
	highest := top((left + right) / 2)
	if !ridge {
		highest = top(right + outside)
	}
	if shape == survey.RoofFlat && heights != "" {
		highest -= 26 // room for the fall
	} else if shape == survey.RoofFlat {
		highest = 34 // as high as the pictures of the other shapes beside it
	}
	d := &solarDrawing{Box: fmt.Sprintf("20 %.0f 284 %.0f", highest-8, floor+16-(highest-8))}
	add := func(class string, points ...[2]float64) { d.Paths = append(d.Paths, solarPath{class, outline(points)}) }
	line := func(class string, a, b [2]float64) { add(class, a, b) }
	add("walls", [2]float64{left, floor}, [2]float64{left, under(left)}, [2]float64{left + wall, under(left + wall)}, [2]float64{left + wall, floor})
	add("walls", [2]float64{right, floor}, [2]float64{right, under(right)}, [2]float64{right - wall, under(right - wall)}, [2]float64{right - wall, floor})
	add("walls", [2]float64{left, floor}, [2]float64{right, floor}, [2]float64{right, floor + 8}, [2]float64{left, floor + 8})
	from, to, middle := left-outside, right+outside, (left+right)/2
	if shape == survey.RoofHip && heights == "" { // from outside, one sees what makes it a hipped roof
		add("cover", [2]float64{from, under(from)}, [2]float64{middle - 40, top(middle)}, [2]float64{middle + 40, top(middle)}, [2]float64{to, under(to)})
		return d
	}
	if ridge {
		add("cover", [2]float64{from, top(from)}, [2]float64{middle, top(middle)}, [2]float64{to, top(to)}, [2]float64{to, under(to)}, [2]float64{middle, under(middle)}, [2]float64{from, under(from)})
	} else {
		add("cover", [2]float64{from, top(from)}, [2]float64{to, top(to)}, [2]float64{to, under(to)}, [2]float64{from, under(from)})
	}
	if heights == "" {
		return d
	}
	number := func(x, y float64, text string) { d.Labels = append(d.Labels, solarLabel{x, y, 16, text, "letter"}) }
	upright := func(x, upper float64, text string, aside float64) {
		line("mark", [2]float64{x, floor}, [2]float64{x, upper})
		line("mark", [2]float64{x - 5, floor}, [2]float64{x + 5, floor})
		line("mark", [2]float64{x - 5, upper}, [2]float64{x + 5, upper})
		number(x+aside, (floor+upper)/2+8, text)
	}
	overhang := func(text string) { // level, not along the slope
		y := under(from) + 12
		line("mark", [2]float64{from, y}, [2]float64{left, y})
		line("mark", [2]float64{from, y - 5}, [2]float64{from, y + 5})
		line("mark", [2]float64{left, y - 5}, [2]float64{left, y + 5})
		number((from+left)/2, y+14, text)
	}
	if shape == survey.RoofFlat {
		if heights == survey.RoofInside {
			upright(left+wall+4, under(left+wall+4), "1", 12)
		} else {
			upright(left, top(left), "1", wall+13)
		}
		a, b := [2]float64{middle - 34, top(middle-34) - 9}, [2]float64{middle + 34, top(middle+34) - 9} // where the water runs
		line("mark", a, [2]float64{a[0] + 7, a[1] - 5})
		line("mark", a, [2]float64{a[0] + 7, a[1] + 5})
		line("mark", a, b)
		number(b[0]+12, b[1]+1, "2")
		overhang("3")
		return d
	}
	high := middle
	if heights == survey.RoofInside {
		if shape == survey.RoofShed {
			high = right - wall - 4
		}
		upright(left+wall+4, under(left+wall+4), "1", 12)
		upright(high, under(high), "2", -13)
	} else {
		aside := -13.0
		if shape == survey.RoofShed {
			high, aside = right, -wall-13
		}
		upright(left, top(left), "1", wall+13)
		upright(high, top(high), "2", aside)
	}
	// the pitch, between the level and the slope
	x := left + wall + 24
	level, reach := under(x)+1, 40.0
	line("help", [2]float64{x, level}, [2]float64{x + reach + 8, level})
	angle := math.Atan(slope)
	d.Paths = append(d.Paths, solarPath{"arc", fmt.Sprintf("M%.1f %.1fA%.0f %.0f 0 0 0 %.1f %.1f", x+reach, level, reach, reach, x+reach*math.Cos(angle), level-reach*math.Sin(angle))})
	number(x+reach+11, level-8, "3")
	overhang("4")
	return d
}
