package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The layers of a floor or ceiling typed in by hand, from the surface in the room into the structure. The rows are those of
// the layers of a roof.

type floorLayersData struct {
	Building store.Building
	Page     *survey.FloorLayersPage
	Rows     []layerRow
	Also     []floorLayersRoom // rooms that may be built in the same way
	Saved    bool
	Twice    bool // a measure of the heat loss may be what was just entered
	Problem  string
	Form     bool
	Slab     string // mm
}

type floorLayersRoom struct {
	survey.FloorLayersRoom
	Layers int // that are there already
	Chosen bool
}

func (s *Server) floorLayersPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	page, err := s.askFloorLayers(r, c, b, line(q.Get("room"), 100), line(q.Get("part"), 100))
	if err != nil {
		return err
	}
	return s.showFloorLayers(w, c, http.StatusOK, floorLayersData{Building: b, Page: page, Saved: q.Get("saved") != "", Twice: q.Get("twice") != ""}, floorLayersInput(page, c.language), nil, nil)
}

func (s *Server) askFloorLayers(r *http.Request, c *call, b store.Building, room, part string) (*survey.FloorLayersPage, error) {
	data, err := json.Marshal(survey.FloorLayersArgs{Room: room, Part: part})
	if err != nil {
		return nil, err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolFloorLayersPage, Args: data, Via: "browser"}, false))
	if err != nil {
		return nil, refusal(err)
	}
	var page survey.FloorLayersPage
	return &page, json.Unmarshal(result.Answer, &page)
}

func turned[T any](list []T) []T {
	list = slices.Clone(list)
	slices.Reverse(list)
	return list
}

// floorLayersInput fills the form with the layers that are there. A roof begins outside, a floor or ceiling in the room.
func floorLayersInput(page *survey.FloorLayersPage, language string) []layerInput {
	return layersInputOf(&survey.LayersPage{Layers: turned(page.Layers)}, language).Layers
}

func (s *Server) writeFloorLayers(w http.ResponseWriter, r *http.Request, c *call) error {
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
	room, part, also := line(r.PostForm.Get("room"), 100), line(r.PostForm.Get("part"), 100), []string{}
	for _, id := range r.PostForm["also"] {
		also = append(also, line(id, 100))
	}
	page, err := s.askFloorLayers(r, c, b, room, part)
	if err != nil {
		return err
	}
	if page.Room == "" {
		return store.ErrNotFound
	}
	in := readLayersInput(r.PostForm)
	if !in.arrange(r.PostForm.Get("do")) {
		var typed []survey.RoofLayer
		if typed, err = floorLayersOf(in.Layers, page, c.language); err == nil {
			var data []byte
			if data, err = json.Marshal(survey.FloorLayersArgs{Room: room, Part: part, Layers: typed, Also: also}); err != nil {
				return err
			}
			err = s.storeWritten(r, c, b, i18n.T(c.language, "floors.message"), survey.Tool{Name: survey.ToolFloorLayersForm, Args: data, Confirmed: true, Via: "browser"}, false)
			if err == nil {
				q := url.Values{"room": {room}, "part": {part}, "saved": {"1"}}
				if c.countsTwice() {
					q.Set("twice", "1")
				}
				return redirect(w, r, "/buildings/"+b.ID+"/floors?"+q.Encode())
			}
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
	return s.showFloorLayers(w, c, status, floorLayersData{Building: b, Page: page}, in.Layers, also, err) // what was typed is still there
}

// floorLayersOf are the rows that somebody has filled in, in the order of the form.
func floorLayersOf(rows []layerInput, page *survey.FloorLayersPage, language string) ([]survey.RoofLayer, error) {
	args, err := (&layersInput{Layers: turned(rows)}).args(&survey.LayersPage{Layers: page.Layers}, language)
	return args.Layers, err
}

func (s *Server) showFloorLayers(w http.ResponseWriter, c *call, status int, d floorLayersData, rows []layerInput, also []string, problem error) error {
	t := func(key string, pairs ...string) string { return i18n.T(c.language, key, pairs...) }
	if problem != nil {
		p := problemOf(problem)
		if d.Problem = p.text(c.language); p.Code == "E_ENTRY" {
			d.Problem = t("roof.not_saved", p.Args...)
		}
	}
	d.Form = d.Building.CanWrite() && !d.Page.Roof
	d.Slab, _ = layerNumber(d.Page.Slab, c.language)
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
	for i, l := range rows {
		row := layerRow{layerInput: l, Number: i + 1, First: i == 0, Last: i == len(rows)-1, Sources: sources(l.From), RibsSources: sources(l.RibsFrom),
			Open: l.ribs() || l.Between != "" || l.Width != "" || l.Spacing != ""}
		for _, k := range d.Page.Kinds {
			if row.Kinds = append(row.Kinds, solarSide{k.ID, k.Name, k.ID == l.Kind}); k.ID == l.Kind {
				row.Title = k.Name
			}
		}
		if !d.Form {
			row.readable(t, said)
		}
		d.Rows = append(d.Rows, row)
	}
	for _, storey := range d.Page.Storeys {
		if !slices.ContainsFunc(storey.Rooms, func(x survey.FloorLayersRoom) bool { return x.ID == d.Page.Room }) {
			continue
		}
		for _, x := range storey.Rooms {
			if x.ID == d.Page.Room || d.Page.Part == "ceiling" && x.Roof {
				continue
			}
			room := floorLayersRoom{x, x.Floor, slices.Contains(also, x.ID)}
			if d.Page.Part == "ceiling" {
				room.Layers = x.Ceiling
			}
			d.Also = append(d.Also, room)
		}
	}
	s.render(w, c, status, "floorlayers", "floors.title", d)
	return nil
}
