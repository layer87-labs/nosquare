package web

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/planning"
)

// The shutters of all windows as a list to print, and a form for one of them. It works without a script.

type shutterData struct {
	survey.ShuttersAnswer
	Building    store.Building
	Storeys     []shutterStorey
	Unknown     int // windows of which nobody has said whether there is a shutter
	Gaps        int // windows a measure is missing at
	Rows        []shutterRow
	Form        *shutterForm
	Saved, Plan bool
}

type shutterStorey struct {
	Name string
	Rows []shutterRow
}

type shutterRow struct {
	survey.ShutterWindow
	Title, Text, Drive string
	Given              []shutterMeasure // motor and cable as somebody entered them
	Planning, None     bool
	Measures           []shutterMeasure
	Extremes           []string
}

type shutterMeasure struct{ Param, Name, Value, Source string }

type shutterChoice struct {
	Value, Name, About string
	Chosen             bool
}

// shutterField asks for one measure. Its class says when it is wanted, see app.css; a browser that cannot tell shows all.
type shutterField struct{ Param, Name, Class, Before, Forget string }

type shutterForm struct {
	shutterRow
	Kinds, States, Boxes, Accesses, Drives, Sides, Froms []shutterChoice
	Widths, Sizes                                        []shutterField
	Others                                               []shutterRow
	Roof, CanMotor                                       bool
	Driven                                               bool // it has a motor already, or is to get one
}

func (s *Server) shuttersPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	args := survey.ShuttersArgs{}
	if b.CanWrite() {
		args.Opening = line(r.URL.Query().Get("edit"), 200)
	}
	content, err := json.Marshal(args)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolShutters, Args: content}, false))
	if err != nil {
		return err
	}
	data := shutterData{Building: b, Saved: r.URL.Query().Has("saved"), Plan: r.URL.Query().Has("motor")}
	if err := json.Unmarshal(result.Answer, &data.ShuttersAnswer); err != nil {
		return err
	}
	for param, name := range data.Names { // on the measuring sheet they are written small
		if first, size := utf8.DecodeRuneInString(name); size > 0 {
			data.Names[param] = string(unicode.ToUpper(first)) + name[size:]
		}
	}
	for _, x := range data.Windows {
		row := data.row(x, c.language)
		if !x.Recorded && strings.Contains(x.Type, "window") {
			data.Unknown++
		}
		if len(x.Missing) > 0 {
			data.Gaps++
		}
		data.Rows = append(data.Rows, row)
		if n := len(data.Storeys); n == 0 || data.Storeys[n-1].Name != x.Storey {
			data.Storeys = append(data.Storeys, shutterStorey{Name: x.Storey})
		}
		last := &data.Storeys[len(data.Storeys)-1]
		last.Rows = append(last.Rows, row)
	}
	if data.Edit != nil {
		data.Form = data.form(c.language)
	}
	s.render(w, c, http.StatusOK, "shutters", "shutters.title", data)
	return nil
}

// what a measure comes from, in words; whoever writes another source gets the last one
var shutterSource = map[string]string{"survey": "shutters.from_survey", "lidar": "shutters.from_survey", "photo": "shutters.from_photo",
	"plan": "shutters.from_plan", "statement": "shutters.from_statement", "assumption": "shutters.from_assumed"}

// when a measure is wanted: the same as Shutter.Wanted, but for what is chosen in the form right now
var shutterFieldClass = map[string]string{"reveal_depth_outside": "reveal", "room_above": "above", "room_left": "beside", "room_right": "beside",
	"shutter_box_height": "boxsize", "shutter_box_depth": "boxsize", "shutter_box_width": "rare"}

// what a layperson sees of each kind
var shutterAbout = map[string]string{"roller": "shutters.about_roller", "blind": "shutters.about_blind", "screen": "shutters.about_screen",
	"hinged": "shutters.about_hinged", "sliding": "shutters.about_sliding"}

func (d *shutterData) word(key, value string) string {
	for _, x := range d.Choices[key] {
		if x.Type == value {
			return x.Name
		}
	}
	return value
}

func millimetres(v float64, language string) string {
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if language == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

func (d *shutterData) row(x survey.ShutterWindow, language string) shutterRow {
	row := shutterRow{ShutterWindow: x}
	title := []string{}
	if x.Number > 0 {
		title = append(title, i18n.T(language, "shutters.number", "n", strconv.Itoa(x.Number)))
	}
	for _, text := range []string{x.Name, x.Room, x.Kind} {
		if text != "" && (text != x.Kind || x.Name == "") {
			title = append(title, text)
		}
	}
	row.Title = strings.Join(title, " · ")
	shutter := x.Shutter
	if shutter == nil {
		row.None = x.Recorded
		return row
	}
	row.Planning = shutter.State == building.Planned
	what := []string{d.word(geometry.ShutterKey, shutter.Kind)}
	if shutter.HasBox() {
		if shutter.Box != "" {
			what = append(what, i18n.T(language, "shutters.box")+": "+d.word(geometry.ShutterBoxKey, shutter.Box))
		} else {
			what = append(what, i18n.T(language, "shutters.box_unknown"))
		}
		if shutter.Access != "" {
			what = append(what, i18n.T(language, "shutters.opens")+": "+d.word(geometry.ShutterAccessKey, shutter.Access))
		}
	}
	row.Text = strings.Join(what, " · ")
	if shutter.Drive != "" {
		row.Drive = d.word(geometry.ShutterDriveKey, shutter.Drive)
	} else if shutter.HasBox() {
		row.Drive = i18n.T(language, "shutters.drive_unknown")
	}
	if shutter.Side != "" {
		row.Drive = strings.TrimPrefix(row.Drive+", "+i18n.T(language, map[string]string{"left": "shutters.side_left", "right": "shutters.side_right"}[shutter.Side]), ", ")
	}
	for _, x := range []shutterMeasure{{Name: i18n.T(language, "shutters.motor_data"), Value: x.MotorData}, {Name: i18n.T(language, "shutters.cable_data"), Value: x.CableData}} {
		if x.Value != "" {
			x.Source = d.word(geometry.ShutterMotorFromKey, row.DataFrom)
			row.Given = append(row.Given, x)
		}
	}
	for _, param := range geometry.ShutterMeasures {
		if q, ok := shutter.Measures[param]; ok && q.Value != nil {
			row.Measures = append(row.Measures, shutterMeasure{param, d.Names[param], millimetres(*q.Value, language), i18n.T(language, shutterSource[x.Sources[param]])})
		} else if slices.Contains(x.Missing, param) {
			row.Measures = append(row.Measures, shutterMeasure{param, d.Names[param], "?", ""})
		}
	}
	sized := func(v float64, source string) string {
		text := millimetres(v, language) + " mm"
		if from := shutterSource[source]; from != "shutters.from_survey" {
			text += " (" + i18n.T(language, from) + ")"
		}
		return text
	}
	for side, text := range map[string]string{"width": "shutters.extreme_width", "height": "shutters.extreme_height"} {
		if e := x.Extremes[side]; e != nil && e.Smallest != e.Largest {
			row.Extremes = append(row.Extremes, i18n.T(language, text, "low", sized(e.Smallest, e.SmallestSource), "high", sized(e.Largest, e.LargestSource)))
		}
	}
	slices.Sort(row.Extremes)
	return row
}

func (d *shutterData) form(language string) *shutterForm {
	f := &shutterForm{shutterRow: d.row(*d.Edit, language), Roof: d.Edit.Type == geometry.RoofWindowType}
	// a field has one line, and a browser drops line breaks without a space: with one in their place the text comes back as it was
	for _, text := range []*string{&f.MotorData, &f.CableData} {
		*text = strings.Join(strings.Fields(*text), " ")
	}
	now := geometry.Shutter{State: building.Existing}
	if f.Shutter != nil {
		now = *f.Shutter
	} else if f.None {
		now.Kind = "none"
	}
	choices := func(key, chosen string, left ...string) (result []shutterChoice) {
		for _, x := range d.Choices[key] {
			if !slices.Contains(left, x.Type) {
				result = append(result, shutterChoice{Value: x.Type, Name: x.Name, Chosen: x.Type == chosen})
			}
		}
		return result
	}
	f.Kinds = choices(geometry.ShutterKey, now.Kind, "roller_electric") // says the same as a roller with a motor
	for i, x := range f.Kinds {
		if x.Value == "none" {
			f.Kinds[i].Name = i18n.T(language, "shutters.nothing")
		} else if about := shutterAbout[x.Value]; about != "" {
			f.Kinds[i].About = i18n.T(language, about)
		}
	}
	f.States = choices(geometry.ShutterStateKey, string(now.State))
	f.Boxes = choices(geometry.ShutterBoxKey, now.Box)
	f.Accesses = choices(geometry.ShutterAccessKey, now.Access)
	f.Drives = choices(geometry.ShutterDriveKey, now.Drive)
	f.Sides = choices(geometry.ShutterSideKey, now.Side)
	f.Froms = choices(geometry.ShutterMotorFromKey, f.DataFrom)
	if !f.Roof {
		for _, param := range geometry.ShutterMeasures {
			m := shutterField{Param: param, Name: d.Names[param], Class: cmp.Or(shutterFieldClass[param], "opening")}
			if q, ok := now.Measures[param]; ok && q.Value != nil {
				m.Class += " known"
				m.Before = i18n.T(language, "shutters.before", "value", millimetres(*q.Value, language), "source", i18n.T(language, shutterSource[f.Sources[param]]))
				m.Forget = i18n.T(language, "shutters.forget")
			}
			if strings.HasPrefix(param, "outside_width_") {
				f.Widths = append(f.Widths, m)
			} else {
				f.Sizes = append(f.Sizes, m)
			}
		}
	}
	for _, x := range d.Rows {
		if x.ID != f.ID {
			f.Others = append(f.Others, x)
		}
	}
	f.CanMotor, f.Driven = f.Shutter != nil && !f.Roof && f.Motor == "", now.Drive == "motor"
	return f
}

func (s *Server) writeShutter(w http.ResponseWriter, r *http.Request, c *call) error {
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
	form := r.PostForm
	if form.Get("head") != b.HeadID {
		return store.ErrConflict
	}
	tool, message, back, args := survey.ToolShutter, "shutters.message", "saved", any(nil)
	if form.Get("do") == "motor" {
		tool, message, back = survey.ToolPlanning, "shutters.message_motor", "motor"
		args, err = motorForm(form)
	} else {
		args, err = shutterFormOf(form)
	}
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, message), survey.Tool{Name: tool, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/shutters?"+back+"=1#"+url.PathEscape(form.Get("opening")))
}

func shutterFormOf(form url.Values) (*survey.ShutterArgs, error) {
	args := &survey.ShutterArgs{Opening: form.Get("opening"), Also: form["also"], Kind: form.Get("kind"), State: form.Get("state"), Box: form.Get("box"),
		Access: form.Get("access"), Drive: form.Get("drive"), Side: form.Get("side"),
		Motor: form.Get("motor"), Cable: form.Get("cable"), From: form.Get("from"), Source: form.Get("source"), Forget: form["forget"], All: form.Has("all"), Measures: map[string]float64{}}
	if args.Kind == "" {
		return nil, &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	}
	for _, param := range geometry.ShutterMeasures {
		value, err := typed(form.Get(param))
		if err != nil {
			return nil, err
		}
		if value != nil {
			args.Measures[param] = *value
		}
	}
	return args, nil
}

// motorForm plans the motor of a shutter, with a cable when it is said where that comes from.
func motorForm(form url.Values) (*planning.Request, error) {
	height, err := typed(form.Get("height"))
	if err != nil {
		return nil, err
	}
	place := planning.Place{Opening: form.Get("opening"), Height: height}
	if from := form.Get("from"); from != "" {
		return &planning.Request{Line: &planning.Line{Type: "elec:cable", From: planning.End{Node: from}, To: planning.End{Type: geometry.ShutterMotorType, Place: place}}}, nil
	}
	return &planning.Request{Device: &planning.Device{Type: geometry.ShutterMotorType, Place: place}}, nil
}
