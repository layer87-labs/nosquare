package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// A room typed in by hand: where it goes, its sizes, its doors and windows. Afterwards the person is where the
// measuring sheet for it is.

// usualOuter is the thickness in cm that the form suggests for the walls to the outside.
const usualOuter = 30

type roomData struct {
	Building store.Building
	Storeys  []survey.OutlineStorey
	First    bool   // the building has no room yet
	Storey   string // chosen; empty: the page asks where the room goes
	Beside   *sketch
	Shared   bool // Beside is on the same storey, so they share a wall
	Between  int  // cm, what the form begins with
	Outer    int
	More     []int // doors and windows after the first, one at a time
}

func (s *Server) roomPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	args, err := json.Marshal(survey.LinesPageArgs{LinesArgs: survey.LinesArgs{Room: line(q.Get("beside"), 200)}})
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolSeen, Args: args}, false))
	if err != nil {
		return err
	}
	var page survey.LinesPage
	if err := json.Unmarshal(result.Answer, &page); err != nil {
		return err
	}
	data := roomData{Building: b, Storeys: page.Storeys, First: true, Between: 12, Outer: usualOuter, More: []int{2, 3, 4, 5, 6}, Beside: drawRoom(page.Room)}
	for _, storey := range page.Storeys {
		data.First = data.First && len(storey.Rooms) == 0
		if storey.ID == q.Get("storey") {
			data.Storey = storey.ID
			data.Shared = page.Room != nil && slices.ContainsFunc(storey.Rooms, func(o survey.OutlineRoom) bool { return o.ID == page.Room.ID })
		}
	}
	s.render(w, c, http.StatusOK, "room", "rooms.title", data)
	return nil
}

func (s *Server) writeRoom(w http.ResponseWriter, r *http.Request, c *call) error {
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
	args, err := roomForm(r.PostForm)
	if err != nil {
		return err
	}
	content, err := json.Marshal(args)
	if err != nil {
		return err
	}
	message := i18n.T(c.language, "rooms.message", "name", args.Name)
	if err := s.storeWritten(r, c, b, message, survey.Tool{Name: survey.ToolRoom, Args: content, Confirmed: true, Via: "browser"}, true); err != nil {
		return err
	}
	var made survey.Change
	if err := json.Unmarshal(c.answer, &made); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/sheets?new="+url.QueryEscape(made.Room.ID))
}

func roomForm(form url.Values) (args survey.RoomArgs, err error) {
	// the first length that is not one is the problem to show
	length := func(text string) float64 {
		mm, problem := centimetres(text)
		if problem != nil && err == nil {
			err = problem
		}
		if mm == nil {
			return 0
		}
		return *mm
	}
	optional := func(text string) *float64 {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		mm := length(text)
		return &mm
	}
	args = survey.RoomArgs{Storey: form.Get("storey"), Name: line(form.Get("name"), 100), Beside: form.Get("beside"), Wall: form.Get("wall"),
		Width: length(form.Get("width")), Depth: length(form.Get("depth")), Height: length(form.Get("height")),
		Outer: length(form.Get("outer")), Between: length(form.Get("between")), FromEnd: form.Get("from") == "end"}
	args.Usual = args.Outer == 10*usualOuter // left as it was
	shift, beyond := strings.CutPrefix(strings.TrimSpace(form.Get("shift")), "-")
	if args.Shift = length(shift); beyond {
		args.Shift = -args.Shift
	}
	if corner := form.Get("corner"); corner != "" {
		args.Cut = &survey.RoomCut{Corner: corner, Width: length(form.Get("cut_width")), Depth: length(form.Get("cut_depth"))}
	}
	for i := 1; i <= 6; i++ {
		field := func(name string) string { return form.Get(name + strconv.Itoa(i)) }
		if field("width") == "" && field("height") == "" && field("along") == "" && field("sill") == "" {
			continue
		}
		args.Openings = append(args.Openings, survey.RoomOpening{Kind: field("kind"), Wall: field("in"), Width: length(field("width")), Height: length(field("height")),
			Sill: optional(field("sill")), Along: optional(field("along"))})
	}
	return args, err
}
