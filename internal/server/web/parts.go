package web

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What is built in: a list, and a form for one thing at a time. It works without a script.

type partsData struct {
	survey.PartsAnswer
	Building store.Building
	Saved    string   // the id of what was changed, or 1
	Own      []string // names in words of what the building has a template of its own for
	Objects  []partRow
	Doors    []partRow
	Devices  []partRow
	Others   []partRow
	Form     *partForm
}

// partRow is one thing in the list.
type partRow struct {
	ID, Title, Text, Open string
	Blank                 bool // nobody has said anything about it
}

// said and blank part a list, so that it does not repeat for every door that nothing is known.
func said(rows []partRow) []partRow {
	return slices.DeleteFunc(slices.Clone(rows), func(x partRow) bool { return x.Blank })
}

func blank(rows []partRow) []partRow {
	return slices.DeleteFunc(slices.Clone(rows), func(x partRow) bool { return !x.Blank })
}

// Opens reports whether a folded list has to be open, because what was just changed is in it.
func (d partsData) Opens(rows []partRow) bool {
	return slices.ContainsFunc(rows, func(x partRow) bool { return x.ID == d.Saved })
}

func (d partsData) DoorsSaid() []partRow    { return said(d.Doors) }
func (d partsData) DoorsBlank() []partRow   { return blank(d.Doors) }
func (d partsData) DevicesSaid() []partRow  { return said(d.Devices) }
func (d partsData) DevicesBlank() []partRow { return blank(d.Devices) }

type partField struct{ Name, Label, Hint, Value, Before string }

type partChoice struct {
	Value, Name string
	Chosen      bool
}

// partSelect asks for a property.
type partSelect struct {
	Key, Label string
	Choices    []partChoice
	Known      bool // it cannot become unknown again
}

type partForm struct {
	Title, ID, Template string
	New, CanRemove      bool
	About               string
	Rooms               []partRoom // to choose the wall from
	Main, More          []partField
	Selects             []partSelect
	Pane                bool // the measures count for a pane only
	Gutter              *partSelect
	NoSource            bool // the choice itself is the statement
}

type partRoom struct {
	Name  string
	Walls []partChoice
}

// partMain are the measures of a template asked for at once, the others are behind "More".
var partMain = map[string][]string{
	"steps": {"width", "depth", "height", "risers"}, "partition": {"depth", "width", "height"}, "shower-screen": {"depth", "height"}, "terrace-roof": {"width", "depth", "height"},
}

// a gutter is there or not, which is no measure
const partGutter = "gutter"

// partLabels are the names of the measures; "template/measure" is for one that means something else there.
var partLabels = map[string]string{
	"width": "parts.width", "depth": "parts.depth", "height": "parts.height",
	"risers": "parts.risers", "landing": "parts.landing", "steps/depth": "parts.steps_depth",
	"partition/width": "parts.partition_width", "partition/depth": "parts.partition_depth",
	"shower-screen/width": "parts.shower_screen_width", "shower-screen/depth": "parts.shower_screen_depth",
	"terrace-roof/height": "parts.terrace_roof_height", "drop": "parts.drop", "posts": "parts.posts",
	"rafters": "parts.rafters", "timber": "parts.timber", partGutter: "parts.gutter",
	"glass_width": "parts.glass_width", "glass_height": "parts.glass_height", "glass_sill": "parts.glass_sill",
	"plumb.bowls": "parts.plumb.bowls", "plumb.taps": "parts.plumb.taps", "elec.detects": "parts.elec.detects",
}

var partAbout = map[string]string{
	"steps": "parts.about_steps", "partition": "parts.about_partition",
	"shower-screen": "parts.about_shower_screen", "terrace-roof": "parts.about_terrace_roof",
}

func partLabel(language, template, param string) string {
	return i18n.T(language, cmp.Or(partLabels[template+"/"+param], partLabels[param]))
}

func (s *Server) partsPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolParts, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	d := partsData{Building: b, Saved: line(r.URL.Query().Get("saved"), 200)}
	if err := json.Unmarshal(result.Answer, &d.PartsAnswer); err != nil {
		return err
	}
	d.rows(c.language)
	if b.CanWrite() {
		d.Form = d.form(line(r.URL.Query().Get("add"), 40), line(r.URL.Query().Get("edit"), 200), c.language)
	}
	s.render(w, c, http.StatusOK, "parts", "parts.title", d)
	return nil
}

func (d *partsData) choice(key, value string) string {
	for _, x := range d.Choices[key] {
		if x.Type == value {
			return x.Name
		}
	}
	return value
}

func (d *partsData) rows(language string) {
	t := func(key string) string { return i18n.T(language, key) }
	for _, x := range d.Templates {
		if x.Own {
			d.Own = append(d.Own, x.Type)
		}
	}
	for _, x := range d.Placed {
		row := partRow{ID: x.ID, Title: x.Name}
		if x.Room != "" {
			row.Title += " · " + x.Room
		}
		var known, open []string
		for _, p := range d.template(x.Template).Params {
			label, v := partLabel(language, x.Template, p.Name), x.Sizes[p.Name]
			switch {
			case v.Source == "":
				open = append(open, label)
			case p.Name == partGutter:
				known = append(known, label+": "+t(map[bool]string{true: "parts.yes", false: "parts.no"}[v.Value > 0]))
			default:
				known = append(known, label+": "+d.value(p.Name, v, language))
			}
		}
		row.Text, row.Open = strings.Join(known, " · "), strings.Join(open, ", ")
		d.Objects = append(d.Objects, row)
	}
	for _, x := range d.PartsAnswer.Doors {
		row := partRow{ID: x.ID, Title: doorTitle(x, language), Blank: x.Glass == "" && len(x.Sizes) == 0}
		if x.Glass != "" {
			row.Text = t("parts.glass") + ": " + d.choice(geometry.DoorGlassKey, x.Glass)
		} else if !row.Blank {
			row.Text = t("parts.glass_unknown")
		}
		if x.Glass == "part" || x.Glass == "full" {
			switch {
			case x.Shown:
			case x.Glass == "part" && len(x.Sizes) < len(geometry.DoorGlassMeasures):
				row.Open = t("parts.glass_size")
			default:
				row.Text += " · " + t("parts.glass_misfit")
			}
		}
		d.Doors = append(d.Doors, row)
	}
	for _, x := range d.PartsAnswer.Devices {
		row := partRow{ID: x.ID, Title: x.Kind}
		if x.Name != "" {
			row.Title = x.Name
		}
		if x.Room != "" {
			row.Title += " · " + x.Room
		}
		var known []string
		for _, key := range deviceKeys(x.Type) {
			if v := x.Values[key]; v != "" {
				known = append(known, t(partLabels[key])+": "+d.choice(key, v))
			}
		}
		row.Text, row.Blank = strings.Join(known, " · "), len(known) == 0
		d.Devices = append(d.Devices, row)
	}
	for _, x := range d.PartsAnswer.Others {
		d.Others = append(d.Others, partRow{ID: x.ID, Title: x.Name + " · " + x.Room, Text: t(partFixed(x.Fixed))})
	}
}

func partFixed(fixed bool) string {
	if fixed {
		return "parts.fixed"
	}
	return "parts.loose"
}

func doorTitle(x survey.PartDoor, language string) string {
	title := x.Name
	if title == "" {
		title = i18n.T(language, "parts.door")
	}
	if len(x.Rooms) > 0 {
		title += " · " + strings.Join(x.Rooms, " / ")
	}
	return title
}

func deviceKeys(kind string) []string {
	if kind == "elec:detector" {
		return []string{"elec.detects"}
	}
	return []string{"plumb.bowls", "plumb.taps"}
}

func (d *partsData) template(name string) survey.PartTemplate {
	if i := slices.IndexFunc(d.Templates, func(t survey.PartTemplate) bool { return t.Name == name }); i >= 0 {
		return d.Templates[i]
	}
	return survey.PartTemplate{}
}

// value is a measure with its unit; numbers of things have none.
func (d *partsData) value(param string, v survey.PartValue, language string) string {
	text := millimetres(v.Value, language)
	if !isNumber(param) {
		text += " mm"
	}
	if v.Source == "assumption" {
		text = "~ " + text
	}
	return text
}

// limits says what can be entered.
func limits(p survey.PartParam, language string) string {
	unit := " mm"
	if p.Whole {
		unit = ""
	}
	return i18n.T(language, "parts.limits", "min", millimetres(p.Min, language), "max", millimetres(p.Max, language)+unit)
}

func isNumber(param string) bool { return param == "risers" || param == "posts" || param == "rafters" }

func (d *partsData) form(add, edit, language string) *partForm {
	t := func(key string, args ...string) string { return i18n.T(language, key, args...) }
	template, sizes, f := add, map[string]survey.PartValue{}, &partForm{ID: edit, New: edit == ""}
	if i := slices.IndexFunc(d.Placed, func(x survey.PartObject) bool { return x.ID == edit }); i >= 0 {
		template, sizes, f.CanRemove = d.Placed[i].Template, d.Placed[i].Sizes, true
		f.Title = d.Objects[i].Title
	}
	if x := d.template(template); x.Name != "" && !x.Own {
		if f.New {
			f.Title = x.Type
		}
		f.Template, f.About = x.Name, t(partAbout[x.Name])
		for _, p := range x.Params {
			v := sizes[p.Name]
			if p.Name == partGutter {
				now := ""
				if v.Source != "" {
					now = millimetres(v.Value, language)
				}
				f.Gutter = &partSelect{Known: now != "", Key: partGutter, Label: partLabel(language, template, p.Name), Choices: choices(now, partChoice{Value: "1", Name: t("parts.yes")}, partChoice{Value: "0", Name: t("parts.no")})}
				continue
			}
			field := partField{Name: p.Name, Label: partLabel(language, template, p.Name), Hint: limits(p, language)}
			if v.Source != "" {
				field.Before = t("parts.before", "value", d.value(p.Name, v, language))
			}
			if slices.Contains(partMain[template], p.Name) {
				f.Main = append(f.Main, field)
			} else {
				f.More = append(f.More, field)
			}
		}
		slices.SortStableFunc(f.Main, func(a, b partField) int {
			return slices.Index(partMain[template], a.Name) - slices.Index(partMain[template], b.Name)
		})
		if template == "terrace-roof" {
			f.More = append(f.More, partField{Name: "lower", Label: t("parts.lower"), Hint: t("parts.lower_hint")})
		}
		for _, w := range d.Walls {
			if template == "terrace-roof" && !w.Outside {
				continue
			}
			if n := len(f.Rooms); n == 0 || f.Rooms[n-1].Name != w.Storey+" · "+w.Name {
				f.Rooms = append(f.Rooms, partRoom{Name: w.Storey + " · " + w.Name})
			}
			name := t("parts.wall", "wall", w.Wall, "length", millimetres(w.Length, language))
			if len(w.Openings) > 0 {
				name += " · " + strings.Join(w.Openings, ", ")
			}
			last := &f.Rooms[len(f.Rooms)-1]
			last.Walls = append(last.Walls, partChoice{Value: w.Room + " " + w.Wall, Name: name})
		}
		return f
	}
	if i := slices.IndexFunc(d.PartsAnswer.Doors, func(x survey.PartDoor) bool { return x.ID == edit }); i >= 0 {
		x := d.PartsAnswer.Doors[i]
		f.Title, f.Pane = d.Doors[i].Title, true
		var all []partChoice
		for _, c := range d.Choices[geometry.DoorGlassKey] {
			all = append(all, partChoice{Value: c.Type, Name: c.Name})
		}
		f.Selects = []partSelect{{Key: geometry.DoorGlassKey, Label: t("parts.glass"), Choices: choices(x.Glass, all...)}}
		for _, param := range geometry.DoorGlassMeasures {
			field := partField{Name: param, Label: t(partLabels[param])}
			if v, ok := x.Sizes[param]; ok {
				field.Before = t("parts.before", "value", d.value(param, v, language))
			}
			f.More = append(f.More, field)
		}
		return f
	}
	if i := slices.IndexFunc(d.PartsAnswer.Devices, func(x survey.PartDevice) bool { return x.ID == edit }); i >= 0 {
		x := d.PartsAnswer.Devices[i]
		f.Title = d.Devices[i].Title
		for _, key := range deviceKeys(x.Type) {
			var all []partChoice
			for _, c := range d.Choices[key] {
				all = append(all, partChoice{Value: c.Type, Name: c.Name})
			}
			if all == nil {
				for _, n := range []string{"1", "2", "3", "4"} {
					all = append(all, partChoice{Value: n, Name: n})
				}
			}
			f.Selects = append(f.Selects, partSelect{Key: key, Label: t(partLabels[key]), Choices: choices(x.Values[key], all...)})
		}
		return f
	}
	if i := slices.IndexFunc(d.PartsAnswer.Others, func(x survey.PartOther) bool { return x.ID == edit }); i >= 0 {
		f.Title, f.About, f.NoSource = d.Others[i].Title, t("parts.fixed_about"), true
		now := map[bool]string{true: "yes", false: "no"}[d.PartsAnswer.Others[i].Fixed]
		f.Selects = []partSelect{{Key: "fixed", Label: t("parts.fixed_label"), Known: true, Choices: choices(now, partChoice{Value: "no", Name: t("parts.loose")}, partChoice{Value: "yes", Name: t("parts.fixed")})}}
		return f
	}
	return nil
}

// choices marks the one that was chosen.
func choices(now string, all ...partChoice) []partChoice {
	for i := range all {
		all[i].Chosen = all[i].Value == now
	}
	return all
}

func (s *Server) writePart(w http.ResponseWriter, r *http.Request, c *call) error {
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
	args, err := partFormOf(form)
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	message := "parts.message"
	if args.Remove {
		message = "parts.message_removed"
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, message), survey.Tool{Name: survey.ToolPart, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	to := "/buildings/" + b.ID + "/parts?saved="
	if id := form.Get("id"); id != "" && !args.Remove {
		return redirect(w, r, to+url.QueryEscape(id)+"#"+url.PathEscape(id))
	}
	return redirect(w, r, to+"1")
}

func partFormOf(form url.Values) (*survey.PartArgs, error) {
	args := &survey.PartArgs{Template: form.Get("template"), ID: form.Get("id"), Remove: form.Get("do") == "remove", Source: form.Get("source"),
		Sizes: map[string]float64{}, Values: map[string]string{}}
	if args.ID != "" {
		args.Template = ""
	}
	if fixed := form.Get("fixed"); fixed == "yes" || fixed == "no" {
		args.Fixed = new(fixed == "yes")
	}
	args.Room, args.Wall, _ = strings.Cut(form.Get("wall"), " ")
	for name, target := range map[string]**float64{"distance": &args.Distance, "lower": &args.Lower} {
		value, err := typed(form.Get(name))
		if err != nil {
			return nil, err
		}
		*target = value
	}
	for name := range form {
		param, ok := strings.CutPrefix(name, "size_")
		if !ok {
			continue
		}
		value, err := typed(form.Get(name))
		if err != nil {
			return nil, err
		}
		if value != nil {
			args.Sizes[param] = *value
		}
	}
	for _, key := range []string{geometry.DoorGlassKey, "elec.detects", "plumb.bowls", "plumb.taps"} {
		if form.Has(key) {
			args.Values[key] = form.Get(key)
		}
	}
	return args, nil
}
