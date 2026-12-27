package web

import (
	"encoding/json"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What goes out through walls, roof and windows, roughly. One question per screen: which rooms are cold, what is behind
// the walls, how warm it is; then the result, and from there each part with its U-value and what insulation would change.

// Screens of the page.
const (
	heatRooms        = "rooms"
	heatBeyond       = "beyond"
	heatTemperatures = "temperatures"
	heatResult       = "result"
	heatPart         = "part"
)

type heatData struct {
	survey.HeatAnswer
	Building     store.Building
	Step         string
	Changed      bool
	Storeys      []heatStorey
	Sides        []heatLine // whose other side can be said
	Temperatures []heatField
	Lines, Open  []heatLine // with a figure, and without one
	Next         *heatLine  // the largest part without a U-value
	Kept         []heatMeasure
	Compared     []heatChange

	Part   *heatLine
	Values *survey.Typical
	Same   []heatLine // other parts of the same kind
	Ways   []heatKind // of insulating this part
	Form   heatForm
	Tried  *heatMeasure
	Missed []string // materials without a conductivity
	Later  *heatLater
}

// heatLater is insulation that is recorded beside the U-value of a part, and goes when a new value does not name it.
type heatLater struct {
	Form  heatForm // as it is recorded
	Text  string   // its thickness
	Mixed bool     // not everything in the part has the same
}

type heatStorey struct {
	Name  string
	Rooms []heatRoom
}

type heatRoom struct {
	ID, Name string
	Cold     bool
}

type heatKind struct {
	Value, Name string
	Chosen      bool
}

type heatField struct{ Name, Label, Hint, Value string }

type heatLine struct {
	*heat.Group
	Figure, Value, Size, Without string
	Share                        int        // of the largest one, in percent
	Kinds                        []heatKind // what can be on the other side
	Later                        string     // thickness of insulation that was put on later, in another part of the same kind
}

type heatChange struct{ Name, Before, After, Saved string } // Saved instead of the other two

type heatForm struct{ Kind, Thickness, Conductivity, U, Share, Wood string }

type heatMeasure struct {
	heat.Outcome
	Size    string
	Nothing bool // it saves nothing, because it is as warm behind it
	Unknown string
}

func (s *Server) heatPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	d := heatData{Building: b, Step: q.Get("step"), Changed: q.Get("saved") != ""}
	args := survey.HeatPageArgs{Step: line(d.Step, 20)}
	part := line(q.Get("part"), 200)
	if q.Get("way") != "" {
		d.Form = heatForm{line(q.Get("way"), 40), line(q.Get("thickness"), 12), line(q.Get("conductivity"), 12), line(q.Get("u"), 12), line(q.Get("share"), 12), line(q.Get("wood"), 12)}
		m, err := d.Form.measure(part)
		if err != nil {
			return err
		}
		args.Try = []survey.MeasureArgs{m}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolHeatPage, Args: raw}, false))
	if code := fault.CodeOf(err); code == fault.Usage || code == fault.Ref {
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_ENTRY", Args: []string{"reason", fault.All(err)[0].Message}}
	} else if err != nil {
		return err
	}
	if err := json.Unmarshal(result.Answer, &d.HeatAnswer); err != nil {
		return err
	}
	if d.Envelope == nil || d.Said == nil {
		return &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	}
	d.lines(c.language)
	if part != "" {
		if err := d.part(part, c.language); err != nil {
			return err
		}
	} else {
		d.steps(c.language)
	}
	s.render(w, c, http.StatusOK, "heat", "heat.title", d)
	return nil
}

// steps chooses the screen and skips questions that this house does not have.
func (d *heatData) steps(lang string) {
	for i := range d.Lines {
		if d.Lines[i].Group.Open {
			d.Sides = append(d.Sides, d.Lines[i])
		}
	}
	for i := range d.Open {
		if d.Open[i].Group.Open {
			d.Sides = append(d.Sides, d.Open[i])
		}
	}
	slices.SortStableFunc(d.Sides, func(a, b heatLine) int { return strings.Compare(a.ID, b.ID) })
	for i := range d.Sides {
		d.Sides[i].Kinds = beyondKinds(d.Sides[i].Group, lang)
	}
	nothing := len(d.Unsaid) == len(d.Rooms)
	switch {
	case d.Step == heatRooms || d.Step == heatBeyond || d.Step == heatTemperatures || d.Step == heatResult:
	case !d.Building.CanWrite():
		d.Step = heatResult
	case nothing:
		d.Step = heatRooms
	case d.Said.Temperatures == nil:
		d.Step = heatBeyond
	default:
		d.Step = heatResult
	}
	if d.Step == heatBeyond && !slices.ContainsFunc(d.Sides, func(x heatLine) bool { return x.Other == heat.Unknown || x.Group.Said || x.Group.Assumed }) {
		d.Step = heatTemperatures
	}
	d.temperatures(lang)
	if d.Step == heatTemperatures && len(d.Temperatures) == 0 {
		d.Step = heatResult
	}
	if d.Step == heatRooms {
		names := map[string]int{}
		for _, r := range d.Rooms {
			i, ok := names[r.Storey]
			if !ok {
				i = len(d.Storeys)
				names[r.Storey] = i
				d.Storeys = append(d.Storeys, heatStorey{Name: d.Floors[r.Storey]})
			}
			d.Storeys[i].Rooms = append(d.Storeys[i].Rooms, heatRoom{r.ID, r.Name, r.Heated != nil && !*r.Heated})
		}
	}
	if d.Plan != nil {
		for _, x := range d.Plan.Measures {
			d.Kept = append(d.Kept, measureText(x, lang))
		}
		for _, x := range d.Plan.Groups {
			if x.Before.Watts != x.After.Watts {
				change := heatChange{Name: x.Name, Before: unbroken(x.Before.Figure), After: unbroken(x.After.Figure)}
				if x.Small {
					change.Saved = unbroken(x.Text)
				}
				d.Compared = append(d.Compared, change)
			}
		}
	}
}

// unbroken keeps number and unit on one line.
func unbroken(text string) string { return strings.ReplaceAll(text, " W", "\u00a0W") }

// beyondKinds are the answers to what lies on the other side. Where Nosquare assumes the outside, that comes first, and not
// known is an answer of its own.
func beyondKinds(x *heat.Group, lang string) (kinds []heatKind) {
	list, chosen := append([]string{heat.Unknown}, building.BeyondKinds...), x.Other
	if x.Assumable {
		list = append([]string{survey.Assumed}, list...)
	}
	if x.Assumed {
		chosen = survey.Assumed
	}
	for _, is := range list {
		kinds = append(kinds, heatKind{is, i18n.T(lang, "heat.beyond_"+is), is == chosen})
	}
	return kinds
}

// temperatures lists those that matter for this house, with what has been said.
func (d *heatData) temperatures(lang string) {
	t := d.Said.Temperatures
	if t == nil {
		t = &building.Temperatures{}
	}
	for _, x := range []struct {
		name  string
		value *float64
	}{{"inside", t.Inside}, {"outside", t.Outside}, {"loft", t.Loft}, {"unheated", t.Unheated}, {"ground", t.Ground}, {"neighbour", t.Neighbour}} {
		if x.value == nil && !slices.Contains(d.Needs, x.name) {
			continue
		}
		f := heatField{Name: x.name, Label: i18n.T(lang, "heat.temperature_"+x.name), Hint: i18n.T(lang, "heat.temperature_"+x.name+"_about")}
		if x.value != nil {
			f.Value = number(*x.value, lang)
		}
		d.Temperatures = append(d.Temperatures, f)
	}
}

func number(v float64, lang string) string {
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if lang == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

// lines puts the parts of the house into words, those that lose most first.
func (d *heatData) lines(lang string) {
	most := 0.0
	for i := range d.Groups {
		most = max(most, d.Groups[i].Watts.High)
	}
	for i := range d.Groups {
		x := &d.Groups[i]
		l := heatLine{Group: x, Size: number(math.Round(x.Area*10)/10, lang) + " m²"}
		if x.U != nil {
			l.Value = heat.UText(x.U, lang)
		}
		var why []string
		for _, m := range x.Missing {
			if !slices.Contains(d.Needs, m.Why) { // temperatures are missing for the whole house
				why = append(why, m.Text)
			}
		}
		l.Without = strings.Join(why, ", ")
		if !x.Known() {
			d.Open = append(d.Open, l)
			continue
		}
		l.Figure = unbroken(x.Sum.Figure)
		if most > 0 {
			l.Share = int(math.Round(100 * max(x.Watts.High, 0) / most))
		}
		d.Lines = append(d.Lines, l)
	}
	slices.SortStableFunc(d.Lines, func(a, b heatLine) int { return compare(b.Watts.High, a.Watts.High) })
	slices.SortStableFunc(d.Open, func(a, b heatLine) int { return compare(b.Area, a.Area) })
	for _, l := range slices.Concat(d.Open, d.Lines) {
		if l.WithoutU > 0 && l.Other != heat.NeighbourHeated {
			d.Next = &l
			break
		}
	}
}

func compare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// countsTwice reports whether a change that was just stored may have built what is still planned in the heat loss.
func (c *call) countsTwice() bool {
	var change struct {
		Twice []heat.Twice `json:"counts_twice"`
	}
	return json.Unmarshal(c.answer, &change) == nil && len(change.Twice) > 0
}

func measureText(x heat.Outcome, lang string) heatMeasure {
	m := heatMeasure{Outcome: x}
	switch {
	case x.Insulation != nil:
		m.Size = number(x.Thickness/10, lang) + " cm · " + number(x.Conductivity, lang) + " W/(m·K)"
	case x.U != 0:
		m.Size = number(x.U, lang) + " W/(m²·K)"
	}
	if x.Without > 0 {
		m.Unknown = number(math.Round(x.Without*10)/10, lang) + " m²"
	}
	m.Nothing = x.Area > 0 && x.Without == 0 && x.Before.Watts == (heat.Range{})
	return m
}

func (d *heatData) part(id, lang string) error {
	for _, l := range slices.Concat(d.Lines, d.Open) {
		if l.ID == id {
			d.Part = &l
		}
	}
	if d.Part == nil {
		return store.ErrNotFound
	}
	d.Step, d.Part.Kinds, d.Values, d.Missed = heatPart, beyondKinds(d.Part.Group, lang), d.Usual[d.Part.Kind], d.Material[id]
	if u := d.Part.U; u != nil && (u.Source == heat.Recorded || u.Source == heat.Layers) {
		d.Values = nil // what the house itself says comes before a typical value
	}
	d.Later = d.later(d.Part.Object, lang)
	for _, l := range slices.Concat(d.Lines, d.Open) {
		if l.Kind == d.Part.Kind && l.ID != id {
			if x := d.later(l.Object, lang); x != nil {
				l.Later = x.Text
			}
			d.Same = append(d.Same, l)
		}
	}
	slices.SortStableFunc(d.Same, func(a, b heatLine) int { return strings.Compare(a.ID, b.ID) })
	for _, kind := range d.Fits[id] {
		d.Ways = append(d.Ways, heatKind{kind, heat.MeasureText(kind, lang), kind == d.Form.Kind})
	}
	if d.Form.Kind != "" && d.Plan != nil && len(d.Plan.Measures) == 1 {
		m := measureText(d.Plan.Measures[0], lang)
		d.Tried = &m
	}
	return nil
}

// Counted reports whether the total says anything: walls against a heated neighbour alone do not.
func (d heatData) Counted() bool {
	return d.Total.Known() && (d.Total.Watts.High > 0 || d.Total.Without == 0)
}

// Colder reports whether temperatures are the next thing to ask for. Those of a loft or a cellar can wait.
func (d heatData) Colder() bool {
	return len(d.Needs) > 0 && (d.Next == nil && !d.Behind() || slices.Contains(d.Needs, "inside") || slices.Contains(d.Needs, "outside"))
}

// Behind reports whether what lies behind some wall or ceiling is the next thing to ask for: nobody has said it, not even that
// it is not known.
func (d heatData) Behind() bool {
	return slices.ContainsFunc(d.Sides, func(x heatLine) bool { return x.Other == heat.Unknown && !x.Group.Said })
}

// TooLow reports whether the figure is too low for sure. A side of which nobody knows what lies behind may belong to a heated
// house, and then nothing goes through.
func (d heatData) TooLow() bool {
	open := 0.0
	for _, m := range d.Total.Missing {
		if m.Why == heat.NoOther {
			open = m.Area
		}
	}
	return d.Total.Without-open > 0.05
}

// Partly says why some of the part has no U-value while the rest has one.
func (d heatData) Partly() (list []heat.Missing) {
	for _, m := range d.Part.Missing {
		if slices.Contains([]string{heat.NoU, heat.NoFilling, heat.NoSum, heat.NoAir, heat.NoSpace, heat.NoCarrier, heat.TwoSided}, m.Why) {
			list = append(list, m)
		}
	}
	return list
}

// Glass reports whether the part is one of windows.
func (d heatData) Glass() bool { return d.Part.Kind == heat.Window || d.Part.Kind == heat.RoofWindow }

// NewWindows reports whether this part gets new windows and no insulation.
func (d heatData) NewWindows() bool { return len(d.Ways) == 1 && d.Ways[0].Value == heat.NewWindows }

// Rafters reports whether insulation can lie between them.
func (d heatData) Rafters() bool {
	return len(d.Ways) > 0 && (d.Ways[0].Value == heat.OnRoof || d.Deck())
}

// Deck reports whether the part is a floor or ceiling.
func (d heatData) Deck() bool { return d.Part.Kind == heat.Floor || d.Part.Kind == heat.Ceiling }

// OneDeck is the query for the layers of the part, when it is that of a single room.
func (d heatData) OneDeck() template.URL {
	if len(d.Part.Object) != 1 {
		return ""
	}
	room, part, _ := strings.Cut(d.Part.Object[0], "/")
	return template.URL(url.Values{"room": {room}, "part": {part}}.Encode())
}

// measure reads what is to be tried. Lengths are in cm, shares in percent.
func (f heatForm) measure(part string) (m survey.MeasureArgs, err error) {
	m = survey.MeasureArgs{Kind: f.Kind, Objects: []string{part}}
	for _, x := range []struct {
		text  string
		to    *float64
		times float64
	}{{f.Thickness, &m.Thickness, 10}, {f.Conductivity, &m.Conductivity, 1}, {f.U, &m.U, 1}, {f.Share, &m.Share, 0.01}, {f.Wood, &m.Wood, 1}} {
		v, err := typed(x.text)
		if err != nil {
			return m, err
		}
		if v != nil {
			*x.to = math.Round(*v*x.times*1e6) / 1e6
		}
	}
	return m, nil
}

func (s *Server) writeHeat(w http.ResponseWriter, r *http.Request, c *call) error {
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
	request, key, next, err := heatRequest(r.PostForm)
	if err != nil {
		return err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, key), survey.Tool{Name: survey.ToolWriteHeat, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/heat?saved=1&step="+next)
}

func heatRequest(form url.Values) (request survey.WriteHeatArgs, message, next string, err error) {
	parts := form["part"]
	bad := &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	switch form.Get("do") {
	case "rooms":
		var warm, cold []string
		for _, id := range form["room"] {
			if slices.Contains(form["cold"], id) {
				cold = append(cold, id)
			} else {
				warm = append(warm, id)
			}
		}
		for heated, ids := range map[bool][]string{true: warm, false: cold} {
			if len(ids) > 0 {
				request.Rooms = append(request.Rooms, survey.RoomsHeated{Rooms: ids, Heated: heated})
			}
		}
		if len(request.Rooms) == 0 {
			return request, "", "", bad
		}
		return request, "heat.message_rooms", heatBeyond, nil
	case "beyond":
		if len(parts) == 0 || len(parts) != len(form["is"]) {
			return request, "", "", bad
		}
		for i, id := range parts {
			request.Beyond = append(request.Beyond, survey.BeyondArgs{Objects: []string{id}, Is: form["is"][i]})
		}
		return request, "heat.message_beyond", heatTemperatures, nil
	case "temperatures":
		t := &building.Temperatures{}
		for name, to := range map[string]**float64{"inside": &t.Inside, "outside": &t.Outside, "loft": &t.Loft, "unheated": &t.Unheated, "ground": &t.Ground, "neighbour": &t.Neighbour} {
			if *to, err = typed(form.Get(name)); err != nil {
				return request, "", "", err
			}
			if *to == nil && form.Has(name) { // an empty field takes back what was there
				request.Forget = append(request.Forget, name)
			}
		}
		request.Temperatures = t
		return request, "heat.message_temperatures", heatResult, nil
	case "value":
		return heatValue(form)
	case "keep":
		m, err := heatForm{form.Get("way"), form.Get("thickness"), form.Get("conductivity"), form.Get("u"), form.Get("share"), form.Get("wood")}.measure(form.Get("part"))
		request.Measures = []survey.MeasureArgs{m}
		return request, "heat.message_measure", heatResult, err
	case "drop":
		request.Drop = []string{form.Get("id")}
		return request, "heat.message_drop", heatResult, nil
	}
	return request, "", "", bad
}

func heatValue(form url.Values) (request survey.WriteHeatArgs, message, next string, err error) {
	v := survey.ValueArgs{Objects: append(slices.Clone(form["part"]), form["also"]...)}
	added := heatForm{Thickness: form.Get("thickness"), Conductivity: form.Get("conductivity")}
	a, err := added.measure("")
	if err != nil {
		return request, "", "", err
	}
	v.Thickness, v.Conductivity = a.Thickness, a.Conductivity
	for name, to := range map[string]*float64{"u": &v.U, "to": &v.To} {
		x, err := typed(form.Get(name))
		if err != nil {
			return request, "", "", err
		}
		if x != nil {
			*to = *x
		}
	}
	if place := form.Get("typical"); place != "" {
		v.Typical = &heat.Choice{} // what cannot be read is no value of the list, and is refused as such
		if c, ok := heat.TypicalValues().At(heat.TypicalValues().Source.ID + "/" + place); ok {
			v.Typical = &c
		}
	}
	for i, material := range form["material"] {
		if i >= len(form["lambda"]) {
			break
		}
		x, err := typed(form["lambda"][i])
		if err != nil {
			return request, "", "", err
		}
		if x != nil {
			request.Materials = append(request.Materials, building.Conductivity{Material: material, Conductivity: *x})
		}
	}
	v.Remove = form.Get("remove") != ""
	// The form comes with the insulation that is recorded. Sent back as it was, without a new value, it says nothing new.
	added.Thickness, added.Conductivity = strings.TrimSpace(added.Thickness), strings.TrimSpace(added.Conductivity)
	untouched := added == heatForm{Thickness: form.Get("thickness_was"), Conductivity: form.Get("conductivity_was")}
	if len(request.Materials) == 0 || v.U != 0 || v.To != 0 || !untouched || len(form["also"]) > 0 && added != (heatForm{}) || v.Typical != nil || v.Remove {
		request.Values = []survey.ValueArgs{v}
	}
	return request, "heat.message_value", heatResult, nil
}

// Number writes a number the way the language does.
func (v View) Number(x float64) string { return number(x, v.Language) }

// Unbroken keeps the numbers and units of a text on one line.
func (v View) Unbroken(text string) string { return unbroken(text) }

// exact is a number as a form takes it back.
func exact(v float64, lang string) string {
	text := strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
	if lang == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

// later is the insulation that is recorded for some objects beside their U-value, or nil.
func (d *heatData) later(objects []string, lang string) *heatLater {
	var found []building.Insulation
	covered := 0
	for _, v := range d.Said.Values {
		if v.Added == nil {
			continue
		}
		if n := len(slices.DeleteFunc(slices.Clone(objects), func(o string) bool { return !slices.Contains(v.Objects, o) })); n > 0 {
			covered += n
			if !slices.Contains(found, *v.Added) {
				found = append(found, *v.Added)
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	var sizes []string
	for _, x := range found {
		if size := number(x.Thickness/10, lang) + " cm"; !slices.Contains(sizes, size) {
			sizes = append(sizes, size)
		}
	}
	later := &heatLater{Text: strings.Join(sizes, ", "), Mixed: len(found) > 1 || covered < len(objects)}
	if !later.Mixed {
		later.Form = heatForm{Thickness: exact(found[0].Thickness/10, lang), Conductivity: exact(found[0].Conductivity, lang)}
	}
	return later
}

// Later is the page with the insulation in the form that is recorded beside the present U-value, and not with what was
// typed into the form for trying.
func (v View) Later() View {
	if d, ok := v.Data.(heatData); ok {
		d.Form = heatForm{}
		if d.Later != nil {
			d.Form = d.Later.Form
		}
		v.Data = d
	}
	return v
}
