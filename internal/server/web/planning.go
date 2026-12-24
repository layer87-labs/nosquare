package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/planning"
)

type planningData struct {
	Building store.Building
	Data     string // for the script: what there is to draw on, and the words
	Lines    []planningLine
	Devices  []planning.Piece
	Panels   []planning.Field
	Material []planningSum
	Findings []planningFinding
	Note     string
	Changed  bool
}

type planningSum struct {
	What     string
	Quantity string
}

type planningLine struct {
	planning.Run
	Length   string
	Measures []planningMeasure // what can be measured when it is built
}

type planningMeasure struct {
	Field, Label, Value string
}

type planningFinding struct {
	Message string
	Show    string // floor|x|y of the place, "" when nobody can say
}

// finding says in words what a planned line meets, and where that is.
func finding(language string, f check.Finding, things map[string]survey.Thing, number func(float64) string) planningFinding {
	words := func(key string, pairs ...string) string { return i18n.T(language, "planning."+key, pairs...) }
	var a, b survey.Thing
	if len(f.Objects) > 0 {
		a = things[f.Objects[0]]
	}
	if len(f.Objects) > 1 {
		b = things[f.Objects[1]]
	}
	subject := cmp.Or(a.Name, a.Rooms, words("a_line"))
	if a.Name == "" && a.To != "" {
		subject = words("line_to", "kind", subject, "to", a.To)
	}
	var other string
	switch b.Kind {
	case "line", "planned":
		if b.Name != "" {
			other = words("thing_line", "name", b.Name)
		} else {
			other = words("thing_unnamed_line", "kind", b.Rooms)
		}
	case "found":
		other = words("thing_found", "n", cmp.Or(b.Name, "?"))
	case "door", "window", "passage":
		other = strings.TrimSpace(words("thing_"+b.Kind) + " " + cmp.Or(b.Name, b.Rooms))
	case "member":
		other = words("thing_member", "kind", cmp.Or(b.Name, b.Rooms))
	case "tree":
		other = words("thing_tree")
		if b.Name != "" {
			other += " (" + b.Name + ")"
		}
	}
	result := planningFinding{Message: subject + ": " + f.Message}
	value := ""
	if f.Value != nil {
		value = number(*f.Value)
	}
	if _, ok := i18n.Lookup(language, "planning.says_"+f.Rule); ok && other != "" {
		result.Message = words("says_"+f.Rule, "line", subject, "other", other, "mm", value)
	}
	at, known := survey.Meeting(a, b)
	floor := b.Floor
	if b.Kind == "line" || b.Kind == "found" {
		floor = cmp.Or(a.Floor, b.Floor)
	}
	if !known && len(a.At) > 0 {
		at, floor, known = a.At[len(a.At)/2], a.Floor, true
	}
	if known {
		result.Show = fmt.Sprintf("%s|%.0f|%.0f", floor, at[0], at[1])
	}
	return result
}

// the words of the script
var planningTexts = []string{"draw_line", "draw_device", "kind", "device", "size", "name", "conduit", "height", "depth", "points",
	"start", "end", "no_device", "remove_point", "undo", "cancel", "save", "tap", "tap_device", "change_line", "height_short", "depth_short", "floor",
	"zoom_in", "zoom_out", "fit", "quick", "not_here", "more", "others", "various", "open_end"}

func (s *Server) planningPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolDrafting, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	var answer survey.PlannedAnswer
	if err := json.Unmarshal(result.Answer, &answer); err != nil {
		return err
	}
	words := map[string]string{}
	for _, key := range planningTexts {
		words[key] = i18n.T(c.language, "planning."+key)
	}
	data, err := json.Marshal(map[string]any{"floors": answer.Floors, "types": answer.LineTypes, "devices": answer.DeviceTypes, "text": words,
		"write": b.CanWrite(), "building": b.ID, "saved": r.URL.Query().Get("saved") != ""})
	if err != nil {
		return err
	}
	d := planningData{Building: b, Data: string(data), Devices: answer.Devices, Panels: answer.Panels, Note: answer.Note, Changed: r.URL.Query().Get("saved") != ""}
	number := func(v float64) string {
		text := strconv.FormatFloat(v, 'f', -1, 64)
		if c.language == "de" {
			text = strings.ReplaceAll(text, ".", ",")
		}
		return text
	}
	for _, m := range answer.Material {
		d.Material = append(d.Material, planningSum{m.What, number(m.Quantity) + " " + i18n.T(c.language, map[string]string{"m": "planning.unit_m", "pcs": "planning.unit_pcs"}[m.Unit])})
	}
	for _, run := range answer.Lines {
		line := planningLine{Run: run, Length: number(run.Metres)}
		for _, floor := range answer.Floors {
			for _, l := range floor.Lines {
				if l.ID != run.ID {
					continue
				}
				for i, p := range l.Points {
					field, value, key := "", p.Height, "planning.height_at"
					if p.Out || floor.ID == "" {
						value, key, field = p.Depth, "planning.depth_at", "d."
					} else {
						field = "h."
					}
					if p.ID == "" || slices.ContainsFunc(line.Measures, func(m planningMeasure) bool { return strings.HasSuffix(m.Field, "."+p.ID) }) {
						continue
					}
					m := planningMeasure{Field: field + p.ID, Label: i18n.T(c.language, key, "n", strconv.Itoa(i+1))}
					if value != nil {
						m.Value = strconv.FormatFloat(*value/10, 'f', -1, 64)
					}
					line.Measures = append(line.Measures, m)
				}
			}
		}
		d.Lines = append(d.Lines, line)
	}
	for _, f := range answer.Findings {
		d.Findings = append(d.Findings, finding(c.language, f, answer.Things, number))
	}
	s.render(w, c, http.StatusOK, "planning", "planning.title", d)
	return nil
}

func (s *Server) writePlanning(w http.ResponseWriter, r *http.Request, c *call) error {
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
	request, key, err := planningForm(r)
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
	return redirect(w, r, "/buildings/"+b.ID+"/planning?saved=1")
}

// planningForm reads what one of the forms of the page asks for, and the words for the history.
func planningForm(r *http.Request) (request planning.Request, message string, err error) {
	form := r.PostForm
	switch form.Get("do") {
	case "line":
		request.Line = &planning.Line{}
		if err := json.Unmarshal([]byte(form.Get("request")), request.Line); err != nil {
			return request, "", broken(err)
		}
		return request, "planning.message_line", nil
	case "device":
		request.Device = &planning.Device{}
		if err := json.Unmarshal([]byte(form.Get("request")), request.Device); err != nil {
			return request, "", broken(err)
		}
		return request, "planning.message_device", nil
	case "remove":
		request.Remove = []string{form.Get("id")}
		return request, "planning.message_remove", nil
	case "discard":
		if form.Get("sure") == "" {
			return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
		}
		request.Discard = true
		return request, "planning.message_discard", nil
	case "built":
		request.Built = form["id"] // one, or all of them
		for name := range form {
			kind, point, ok := strings.Cut(name, ".")
			if !ok || kind != "h" && kind != "d" {
				continue
			}
			value, problem := centimetres(form.Get(name))
			if problem != nil {
				return request, "", problem
			}
			if value == nil {
				continue
			}
			m := planning.Measure{Point: point, Height: value}
			if kind == "d" {
				m.Height, m.Depth = nil, value
			}
			request.Measured = append(request.Measured, m)
		}
		slices.SortFunc(request.Measured, func(a, b planning.Measure) int { return strings.Compare(a.Point, b.Point) })
		return request, "planning.message_built", nil
	}
	return request, "", &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}
