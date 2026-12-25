package web

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The layers of a roof typed in by hand, from outside to inside. Every button sends the whole form, so that it works
// without a script. What a change does to the roof and the rooms is shown before anything is stored.

const (
	layerRows    = 30 // as many as the tool takes
	layerBlanks  = 3  // rows of a roof whose layers nobody has named
	layerActions = "above below up down remove"
)

type layersData struct {
	Building store.Building
	Page     *survey.LayersPage
	Input    layersInput
	Rows     []layerRow
	Saved    bool
	Twice    bool // a measure of the heat loss may be what was just entered
	Problem  string
	Today    string
	Notices  []string
	Total    layerField
	Whole    string // the total as text, for somebody who may only read
	Ways     []roofOption
	Kept     string // name of the chosen way
	Effect   []roofFact
	Remarks  []string
	Form     bool
	Sides    []layersSide
	Address  string        // of the page, for its links
	Figure   *layersFigure // the layers that are there, or before and after
	Plan     *layersData   // the plan of the roof: its name, picture, facts and remarks
	Clashes  []string      // what was recorded after the plan and what it would replace
	Planning bool          // the form holds the plan, not what is built
	CanPlan  bool          // what is shown could be kept as a plan
}

// layersSide is a side of the roof, or all that have the same layers.
type layersSide struct {
	Name, State, Address string
	Chosen               bool
}

// layersInput is what the form holds, as it was typed.
type layersInput struct {
	Roof, Side, Stays, Total, TotalFrom string
	Layers                              []layerInput // from outside to inside
	Plan                                bool         // it began with the plan of the roof
}

type layerInput struct{ ID, Kind, Material, Thickness, From, Between, Width, Spacing, RibsFrom string }

type layerField struct {
	Name, Value, Source string
	Sources             []solarSide
}

type layerRow struct {
	layerInput
	Number      int
	Title       string
	Kinds       []solarSide
	Sources     []solarSide
	RibsSources []solarSide
	First, Last bool
	Open        bool
	Facts       string // for somebody who may only read
	Known       string
}

var layerSourceTexts = [][2]string{{"survey", "roof.source_survey"}, {"plan", "roof.source_plan"}, {"statement", "layers.source_statement"}, {"assumption", "roof.source_assumption"}}

func readLayersInput(form url.Values) layersInput {
	in := layersInput{Roof: line(form.Get("roof"), 100), Side: line(form.Get("side"), 100), Stays: line(form.Get("stays"), 20), Total: line(form.Get("total"), 20), TotalFrom: line(form.Get("total_from"), 20), Plan: form.Get("plan") != ""}
	at := func(name string, i int) string {
		if values := form[name]; i < len(values) {
			return clean(values[i], 1000) // long enough for what came with the files
		}
		return ""
	}
	for i := range min(len(form["kind"]), layerRows+1) { // one more than the tool takes, so that it refuses them
		in.Layers = append(in.Layers, layerInput{at("id", i), at("kind", i), at("material", i), at("thickness", i), at("from", i), at("between", i), at("width", i), at("spacing", i), at("ribs_from", i)})
	}
	return in
}

// layerNumber is a value in mm as the form has it, and where it comes from.
func layerNumber(v *survey.RoofValue, language string) (value, source string) {
	if v == nil {
		return "", ""
	}
	value = strconv.FormatFloat(math.Round(v.Value*1e4)/1e4, 'f', -1, 64)
	if language == "de" {
		value = strings.Replace(value, ".", ",", 1)
	}
	return value, v.Source
}

// layersInputOf fills the form with the layers that are there.
func layersInputOf(page *survey.LayersPage, language string) layersInput {
	in := layersInput{Roof: page.Roof, Side: page.Side}
	in.Total, in.TotalFrom = layerNumber(page.Total, language)
	for _, l := range slices.Backward(page.Layers) {
		x := layerInput{ID: l.ID, Kind: l.Function, Material: l.Material, Between: l.Between}
		x.Thickness, x.From = layerNumber(l.Thickness, language)
		x.Width, x.RibsFrom = layerNumber(l.Width, language)
		var from string
		if x.Spacing, from = layerNumber(l.Spacing, language); x.RibsFrom == "" {
			x.RibsFrom = from
		}
		in.Layers = append(in.Layers, x)
	}
	if len(in.Layers) == 0 {
		in.Layers = make([]layerInput, layerBlanks)
	}
	return in
}

// planned is the page with the layers of the plan in place of those that are built, for the form.
func planned(page *survey.LayersPage) *survey.LayersPage {
	x := *page
	x.Side, x.Layers, x.Total = page.Plan.Side, page.Plan.Layers, page.Plan.Total
	return &x
}

func (l *layerInput) ribs() bool {
	return slices.Contains([]string{"rafters", "battens", "counter_battens", "joists"}, l.Kind)
}

// args are what was typed. A value that is as it was keeps its source, also where one field asks for that of two values.
func (in *layersInput) args(page *survey.LayersPage, language string) (a survey.LayersArgs, err error) {
	a = survey.LayersArgs{Roof: in.Roof, Side: in.Side, Stays: in.Stays, Layers: []survey.RoofLayer{}}
	value := func(text, source string) *survey.RoofValue {
		v, wrong := typed(text)
		if wrong != nil && err == nil {
			err = wrong
		}
		if v == nil {
			return nil
		}
		return &survey.RoofValue{Value: *v, Source: source}
	}
	a.Total = value(in.Total, in.TotalFrom)
	if in.Plan && page.Plan != nil {
		page = planned(page)
	}
	shown := layersInputOf(page, language)
	for _, l := range slices.Backward(in.Layers) {
		if l == (layerInput{}) {
			continue // a row that nobody has filled in
		}
		x := survey.RoofLayer{ID: l.ID, Function: l.Kind, Material: l.Material, Thickness: value(l.Thickness, l.From)}
		if l.ribs() {
			x.Between, x.Width, x.Spacing = l.Between, value(l.Width, l.RibsFrom), value(l.Spacing, l.RibsFrom)
			i := slices.IndexFunc(shown.Layers, func(s layerInput) bool { return s.ID == l.ID && l.ID != "" })
			k := slices.IndexFunc(page.Layers, func(s survey.RoofLayer) bool { return s.ID == l.ID && l.ID != "" })
			if i >= 0 && k >= 0 && shown.Layers[i].RibsFrom == l.RibsFrom {
				if shown.Layers[i].Width == l.Width {
					x.Width = page.Layers[k].Width
				}
				if shown.Layers[i].Spacing == l.Spacing {
					x.Spacing = page.Layers[k].Spacing
				}
			}
		}
		a.Layers = append(a.Layers, x)
	}
	return a, err
}

// arrange does what a button of a row asks for.
func (in *layersInput) arrange(do string) bool {
	what, number, _ := strings.Cut(do, ":")
	i, err := strconv.Atoi(number)
	if err != nil || i < 0 || i >= len(in.Layers) || !slices.Contains(strings.Fields(layerActions), what) {
		return false
	}
	switch what {
	case "above", "below":
		if len(in.Layers) < layerRows {
			if what == "below" {
				i++
			}
			in.Layers = slices.Insert(in.Layers, i, layerInput{})
		}
	case "up", "down":
		k := i - 1
		if what == "down" {
			k = i + 1
		}
		if k >= 0 && k < len(in.Layers) {
			in.Layers[i], in.Layers[k] = in.Layers[k], in.Layers[i]
		}
	case "remove":
		if in.Layers = slices.Delete(in.Layers, i, i+1); len(in.Layers) == 0 {
			in.Layers = []layerInput{{}}
		}
	}
	return true
}

func (s *Server) layersPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	page, err := s.askLayers(r, c, b, survey.LayersPageArgs{Roof: line(r.URL.Query().Get("roof"), 100), Side: line(r.URL.Query().Get("side"), 100)})
	if err != nil {
		return err
	}
	if page.Roof == "" {
		return redirect(w, r, "/buildings/"+b.ID+"/roof")
	}
	in := layersInputOf(page, c.language)
	if x := page.Plan; r.URL.Query().Get("plan") != "" && x != nil && len(x.Layers) > 0 && b.CanWrite() {
		if x.Side != page.Side { // the form is about the side that the plan is about
			if page, err = s.askLayers(r, c, b, survey.LayersPageArgs{Roof: page.Roof, Side: x.Side}); err != nil {
				return err
			}
		}
		in = layersInputOf(planned(page), c.language)
		in.Stays, in.Plan = x.Stays, true
	}
	return s.showLayers(w, c, http.StatusOK, layersData{Building: b, Page: page, Input: in, Saved: r.URL.Query().Get("saved") != "", Twice: r.URL.Query().Get("twice") != ""}, nil)
}

func (s *Server) askLayers(r *http.Request, c *call, b store.Building, args survey.LayersPageArgs) (*survey.LayersPage, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolLayersPage, Args: data, Via: "browser"}, false))
	if err != nil {
		return nil, refusal(err)
	}
	var page survey.LayersPage
	return &page, json.Unmarshal(result.Answer, &page)
}

func (s *Server) writeLayers(w http.ResponseWriter, r *http.Request, c *call) error {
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
	in, do := readLayersInput(r.PostForm), r.PostForm.Get("do")
	page, err := s.askLayers(r, c, b, survey.LayersPageArgs{Roof: in.Roof, Side: in.Side})
	if err != nil {
		return err
	}
	if page.Roof == "" {
		return store.ErrNotFound
	}
	if do == "like" { // the side gets the layers of the roof again; what that changes is shown like everything else
		in.Layers, in.Total, in.TotalFrom = nil, "", ""
	}
	if in.arrange(do) {
		return s.showLayers(w, c, http.StatusOK, layersData{Building: b, Page: page, Input: in}, nil)
	}
	args, err := in.args(page, c.language)
	message := "layers.message"
	switch do {
	case "keep":
		args.Plan, message = survey.PlanKeep, "layers.plan_message"
	case "drop":
		args, err, message = survey.LayersArgs{Roof: in.Roof, Plan: survey.PlanDrop}, nil, "layers.plan_dropped"
	case "save":
		if in.Plan {
			args.Plan, message = survey.PlanDone, "layers.plan_done"
		}
	}
	if err == nil && slices.Contains([]string{"save", "keep", "drop"}, do) {
		var data []byte
		if data, err = json.Marshal(args); err != nil {
			return err
		}
		err = s.storeWritten(r, c, b, i18n.T(c.language, message), survey.Tool{Name: survey.ToolLayersForm, Args: data, Confirmed: true, Via: "browser"}, false)
		if err == nil {
			q := url.Values{"roof": {in.Roof}, "saved": {"1"}}
			if in.Side != "" {
				q.Set("side", in.Side)
			}
			if c.countsTwice() {
				q.Set("twice", "1")
			}
			return redirect(w, r, "/buildings/"+b.ID+"/roof/layers?"+q.Encode())
		}
	}
	if err == nil && do != "drop" {
		if in.Plan {
			args.Plan = survey.PlanDone // so that the page can say what the plan replaces
		}
		var tried *survey.LayersPage
		if tried, err = s.askLayers(r, c, b, survey.LayersPageArgs{Draft: &args}); err == nil {
			page = tried
		}
	}
	var wrong *Problem
	if err != nil && !(errors.As(err, &wrong) && wrong.Status == http.StatusUnprocessableEntity) {
		return err
	}
	status := http.StatusOK
	if err != nil {
		status = http.StatusUnprocessableEntity
	}
	return s.showLayers(w, c, status, layersData{Building: b, Page: page, Input: in}, err) // what was typed is still there
}

// refusal is a problem that the person can solve in the form.
func refusal(err error) error {
	if code := fault.CodeOf(err); code == fault.Usage || code == fault.Ref || code == fault.Exists || code == fault.Limit {
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_ENTRY", Args: []string{"reason", fault.All(err)[0].Message}}
	}
	return err
}

func (s *Server) showLayers(w http.ResponseWriter, c *call, status int, d layersData, problem error) error {
	t := func(key string, pairs ...string) string { return i18n.T(c.language, key, pairs...) }
	if problem != nil {
		p := problemOf(problem)
		if d.Problem = p.text(c.language); p.Code == "E_ENTRY" {
			d.Problem = t("roof.not_saved", p.Args...)
		}
	}
	d.present(c.language)
	s.render(w, c, status, "rooflayers", "layers.title", d)
	return nil
}

func (d *layersData) present(language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	v, page, in := View{Language: language}, d.Page, d.Input
	d.Form = d.Building.CanWrite() && !page.Shared
	d.Today = thicknessText(page.Thick, v, t)
	d.sides(t)
	d.Planning = in.Plan
	if page.Plan != nil && page.Effect == nil && !d.Planning {
		d.Plan = d.plan(v, t)
	}
	if d.Planning && page.Plan != nil {
		if page.Plan.Changed {
			d.Notices = append(d.Notices, t("layers.plan_changed"))
		}
		if d.Clashes = d.clashes(page.Plan.Clashes, language, t); page.Effect != nil {
			d.Clashes = d.clashes(page.Effect.Clashes, language, t)
		}
	}
	if page.Like {
		d.Notices = append(d.Notices, t("layers.like"))
	}
	if page.Shared && d.Building.CanWrite() {
		d.Notices = append(d.Notices, t("layers.shared"))
	}
	if page.Others {
		d.Notices = append(d.Notices, t("layers.others"))
	}
	if text := d.contradiction(page.Thick, v, t); text != "" {
		d.Notices = append(d.Notices, text)
	}
	sources := func(chosen string) (list []solarSide) {
		for _, x := range layerSourceTexts {
			list = append(list, solarSide{x[0], t(x[1]), x[0] == chosen})
		}
		return list
	}
	said := func(source string) string {
		for _, x := range layerSourceTexts {
			if x[0] == source {
				return t(x[1])
			}
		}
		return ""
	}
	d.Total = layerField{Name: "total", Value: in.Total, Source: "total_from", Sources: sources(in.TotalFrom)}
	if page.Total != nil {
		value, source := layerNumber(page.Total, language)
		d.Whole = value + "\u00a0mm (" + said(source) + ")"
	}
	typed := in.Layers
	if len(typed) == 0 {
		typed = make([]layerInput, layerBlanks)
	}
	for i, l := range typed {
		row := layerRow{layerInput: l, Number: i + 1, First: i == 0, Last: i == len(typed)-1, Sources: sources(l.From), RibsSources: sources(l.RibsFrom),
			Open: l.Between != "" || l.Width != "" || l.Spacing != ""}
		for _, k := range page.Kinds {
			row.Kinds = append(row.Kinds, solarSide{k.ID, k.Name, k.ID == l.Kind})
			if k.ID == l.Kind {
				row.Title = k.Name
			}
		}
		if !d.Form {
			row.readable(t, said)
		}
		d.Rows = append(d.Rows, row)
	}
	// Nobody can say what a change does to a roof of which nobody has said what it is made of.
	if len(page.Layers) > 0 {
		for _, x := range [][3]string{{"", "layers.is", "layers.is_about"}, {survey.RoofOutside, "layers.inside", "layers.inside_about"}, {survey.RoofInside, "layers.outside", "layers.outside_about"}} {
			d.Ways = append(d.Ways, roofOption{Value: x[0], Name: t(x[1]), About: t(x[2]), Chosen: in.Stays == x[0]})
		}
	}
	if page.Effect != nil {
		d.effect(v, t)
		if after, err := in.args(page, language); err == nil {
			if len(after.Layers) == 0 && in.Side != "" {
				after.Layers = page.Base
				d.Remarks = append(d.Remarks, t("layers.like_again"))
				if page.Total != nil {
					value, _ := layerNumber(page.Total, language)
					d.Remarks = append(d.Remarks, t("layers.like_total", "total", value))
				}
			}
			d.CanPlan = in.Stays != "" && len(page.Layers) > 0 && len(after.Layers) > 0
			f := drawLayers([]string{t("layers.before"), t("layers.after")}, [][]survey.RoofLayer{page.Layers, after.Layers}, page, language)
			d.Figure = &f
		}
	} else if len(page.Layers) > 0 {
		f := drawLayers([]string{""}, [][]survey.RoofLayer{page.Layers}, page, language)
		d.Figure = &f
	}
}

// plan is what the page says about the plan of the roof.
func (d *layersData) plan(v View, t func(string, ...string) string) *layersData {
	x := d.Page.Plan
	page := *d.Page
	if page.Side, page.Effect = x.Side, x.Effect; x.Side != d.Page.Side {
		page.Layers = x.Today
	}
	p := &layersData{Building: d.Building, Page: &page, Problem: x.Problem}
	p.Form = len(x.Layers) > 0 && d.Building.CanWrite()
	name := map[string]string{survey.RoofOutside: "layers.inside", survey.RoofInside: "layers.outside"}[x.Stays]
	if name != "" {
		p.Kept = t(name)
	}
	if x.Side != "" {
		p.Kept += " · " + t("layers.side", "side", x.Side)
	}
	p.Clashes = p.clashes(x.Clashes, v.Language, t)
	if x.Changed {
		p.Notices = append(p.Notices, t("layers.plan_changed"))
	}
	if x.Effect != nil {
		p.effect(v, t)
		f := drawLayers([]string{t("layers.before"), t("layers.after")}, [][]survey.RoofLayer{page.Layers, x.Layers}, &page, v.Language)
		p.Figure = &f
	}
	return p
}

// clashes says what was recorded after the plan and is not what the plan has.
func (d *layersData) clashes(list []survey.PlanClash, language string, t func(string, ...string) string) (lines []string) {
	kind := func(id string) string {
		for _, k := range d.Page.Kinds {
			if k.ID == id {
				return k.Name
			}
		}
		return id
	}
	said := func(v *survey.RoofValue, text string) string {
		var parts []string
		if text != "" {
			parts = append(parts, text)
		}
		if v != nil {
			number, source := layerNumber(v, language)
			for _, x := range layerSourceTexts {
				if x[0] == source {
					source = t(x[1])
				}
			}
			parts = append(parts, number+"\u00a0mm ("+source+")")
		}
		if len(parts) == 0 {
			return t("roof.unknown")
		}
		return strings.Join(parts, ", ")
	}
	what := map[string]string{"thickness": "layers.clash_thickness", "width": "layers.clash_width", "spacing": "layers.clash_spacing", "material": "layers.material", "between": "layers.between", "function": "layers.what"}
	for _, c := range list {
		if c.What == "function" {
			c.Is, c.Then = kind(c.Is), kind(c.Then)
		}
		name := kind(c.Function)
		if c.Layer == "" {
			name = t(d.either("layers.clash_roof", "layers.clash_side"))
		}
		switch c.What {
		case "new":
			lines = append(lines, t("layers.clash_new", "layer", name, "today", said(c.Today, c.Is)))
		case "gone":
			lines = append(lines, t("layers.clash_gone", "layer", name, "planned", said(c.Planned, c.Then)))
		case "order":
			lines = append(lines, t("layers.clash_order"))
		default:
			lines = append(lines, t("layers.clash", "layer", name, "what", t(what[c.What]), "today", said(c.Today, c.Is), "planned", said(c.Planned, c.Then)))
		}
	}
	return lines
}

// sides are the choices for a roof of which not everything is built in the same way.
func (d *layersData) sides(t func(string, ...string) string) {
	page := d.Page
	address := func(side string) string {
		q := url.Values{"roof": {page.Roof}}
		if side != "" {
			q.Set("side", side)
		}
		return "/buildings/" + d.Building.ID + "/roof/layers?" + q.Encode()
	}
	d.Address = address(page.Side)
	if len(page.Sides) < 2 {
		return
	}
	d.Sides = append(d.Sides, layersSide{Name: t("layers.side_all"), Address: address(""), Chosen: page.Side == ""})
	for _, x := range page.Sides {
		state := t("layers.side_like")
		if x.Own {
			state = t("layers.side_own")
		}
		d.Sides = append(d.Sides, layersSide{Name: t("layers.side", "side", x.ID), State: state, Address: address(x.ID), Chosen: page.Side == x.ID})
	}
}

// either is the text about the roof, or that about a single side.
func (d *layersData) either(roof, side string) string {
	if d.Page.Side != "" {
		return side
	}
	return roof
}

// readable is a layer as one line of a list.
func (r *layerRow) readable(t func(string, ...string) string, said func(string) string) {
	parts := []string{r.Material}
	if r.Material == "" {
		parts[0] = t("layers.no_material")
	}
	if r.ribs() && r.Between != "" {
		parts = append(parts, t("layers.fact_between", "material", r.Between))
	}
	if r.Width != "" {
		parts = append(parts, t("layers.fact_width", "width", r.Width))
	}
	if r.Spacing != "" {
		parts = append(parts, t("layers.fact_spacing", "spacing", r.Spacing))
	}
	r.Facts, r.Known = strings.Join(parts, ", "), t("roof.unknown")
	if r.Thickness != "" {
		r.Known = r.Thickness + "\u00a0mm (" + said(r.From) + ")"
	}
}

func thicknessText(x survey.LayersThick, v View, t func(string, ...string) string) string {
	if !x.Known {
		return t("roof.unknown")
	}
	text := v.Area(x.Low/10, 1)
	if x.High > x.Low {
		text += "–" + v.Area(x.High/10, 1)
	}
	text += "\u00a0cm"
	if x.Basis == "assumed" {
		text += " (" + t("layers.not_measured") + ")"
	}
	return text
}

// contradiction names layers that do not add up to the thickness given for the whole that counts here: that of the roof,
// or that of the side. The page of the roof does not speak about that of a single side.
func (d *layersData) contradiction(x survey.LayersThick, v View, t func(string, ...string) string) string {
	if x.Sum == nil || x.Whole == nil || d.Page.Side == "" && !x.OfRoof {
		return ""
	}
	key := "layers.contradict_side"
	if x.OfRoof {
		key = "layers.contradict"
	}
	sum, _ := layerNumber(&survey.RoofValue{Value: *x.Sum}, v.Language)
	total, _ := layerNumber(&survey.RoofValue{Value: *x.Whole}, v.Language)
	return t(key, "sum", sum, "total", total)
}

// effect says what the draft changes.
func (d *layersData) effect(v View, t func(string, ...string) string) {
	e := d.Page.Effect
	for _, w := range d.Ways {
		if w.Chosen {
			d.Kept = w.Name
		}
	}
	change := func(before, after string) string {
		if before == after {
			return after
		}
		return before + " → " + after
	}
	d.Effect = append(d.Effect, roofFact{t("roof.thickness"), change(thicknessText(e.Before, v, t), thicknessText(e.After, v, t)), ""})
	side := func(name string, by *float64) {
		text := t("layers.stays")
		switch {
		case by == nil:
			text = t("roof.unknown")
		case *by >= 0.5:
			text = t("layers.higher", "by", v.Area(*by/10, 1))
		case *by <= -0.5:
			text = t("layers.lower", "by", v.Area(-*by/10, 1))
		}
		d.Effect = append(d.Effect, roofFact{name, text, ""})
	}
	side(t("layers.side_outside"), e.Outside)
	side(t("layers.side_inside"), e.Inside)
	heights := func(x [2]float64) string {
		text := v.Area(x[0]/1000, 2)
		if x[1]-x[0] >= 5 {
			text += "–" + v.Area(x[1]/1000, 2)
		}
		return text + "\u00a0m"
	}
	var fixed []string
	for _, r := range e.Rooms {
		note := ""
		if r.Fixed {
			note, fixed = t("layers.room_computed"), append(fixed, r.Name)
		}
		d.Effect = append(d.Effect, roofFact{t("layers.room", "room", r.Name), change(heights(r.Before), heights(r.After)), note})
	}
	if len(fixed) > 0 {
		d.Remarks = append(d.Remarks, t("layers.room_fixed", "rooms", strings.Join(fixed, ", ")))
	}
	if e.Withdrawn != nil {
		value, _ := layerNumber(e.Withdrawn, v.Language)
		d.Remarks = append(d.Remarks, t(d.either("layers.withdrawn", "layers.withdrawn_side"), "total", value))
	}
	if text := d.contradiction(e.After, v, t); text != "" {
		d.Remarks = append(d.Remarks, text)
	}
	if !e.After.Known {
		d.Remarks = append(d.Remarks, t("layers.after_unknown"))
	}
}
