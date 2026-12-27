package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What is recorded in the ground around a place, to look at before somebody digs there.

type digData struct {
	survey.DigAnswer
	Building store.Building
	Source   string // of the 3D view
	View     string
	Point    string
	At       string // tapped in the 3D view: x,y,sigma in mm
	Marked   string // the place for the 3D view: x,y,radius in mm
	From     []digFrom
	measured []survey.DigFrom
	Within   string
}

// Listed reports whether the place was chosen in the lists.
func (d digData) Listed() bool { return d.Point != "" || len(d.measured) > 0 }

// Around says which place the answer is about, by the names that people read.
func (d digData) Around(v View) string {
	name := func(id string) string {
		for _, p := range d.Points {
			if p.ID == id || p.Label == id {
				return p.Label
			}
		}
		return id
	}
	if d.At != "" {
		return i18n.T(v.Language, "dig.tapped")
	}
	if d.Point != "" {
		return i18n.T(v.Language, "dig.around", "point", name(d.Point))
	}
	var tapes []string
	for _, f := range d.measured {
		tapes = append(tapes, i18n.T(v.Language, "dig.tape", "distance", v.Metres(f.Distance), "point", name(f.Point)))
	}
	return strings.Join(tapes, ", ")
}

type digFrom struct{ Point, Distance string }

type digText struct{ Title, Away, Depth, Hint string }

// Buried puts something in the ground into words. What nobody measured is said to be so.
func (v View) Buried(b survey.Buried) digText {
	t := func(key string, args ...string) string { return i18n.T(v.Language, key, args...) }
	text := digText{Title: b.Name, Away: t("dig.away", "distance", v.Metres(b.Distance), "sigma", v.Metres(b.Sigma)), Depth: t("dig.depth_unknown")}
	if b.Depth != nil {
		switch {
		case *b.Depth < 20:
			text.Depth = t("dig.surface")
		default:
			text.Depth = t("dig.depth", "depth", v.Metres(*b.Depth))
		}
		if b.DepthSigma != nil && *b.Depth >= 20 {
			text.Depth += " ± " + v.Metres(*b.DepthSigma)
		}
	}
	var hints []string
	if b.Kind == dig.Found {
		hints = append(hints, t("dig.only_seen"))
	}
	if b.Partly {
		hints = append(hints, t("dig.partly"))
	}
	if b.Depth != nil && !b.Measured {
		hints = append(hints, t("dig.not_measured"))
	}
	if b.Rises {
		hints = append(hints, t("dig.rises"))
	}
	if b.BehindStep {
		hints = append(hints, t("dig.behind_step"))
	}
	if !b.Certain {
		hints = append(hints, t("dig.not_certain"))
	}
	if b.State != building.Existing {
		hints = append(hints, t("dig.not_there"))
	}
	text.Hint = strings.Join(hints, " · ")
	return text
}

// Listed joins names.
func (v View) Listed(names []string) string { return strings.Join(names, ", ") }

// metres reads a tape distance of the form in mm.
func metres(text string) (float64, error) {
	v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "m")), ",", ".", 1), 64)
	if err != nil || !(v > 0 && v <= 100) { // more than 100 m were centimetres
		return 0, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_METRES", Args: []string{"value", line(text, 40)}}
	}
	return math.Round(v * 1000), nil
}

// tappedPlace reads x,y,sigma in mm, as app.js writes them.
func tappedPlace(text string) (at *geometry.Point2, sigma float64, err error) {
	parts := strings.Split(text, ",")
	if len(parts) != 3 {
		return nil, 0, digPlace()
	}
	var n [3]float64
	for i, part := range parts {
		if n[i], err = strconv.ParseFloat(part, 64); err != nil || !(math.Abs(n[i]) <= 1e7) { // 10 km
			return nil, 0, digPlace()
		}
	}
	return &geometry.Point2{n[0], n[1]}, n[2], nil
}

func digPlace() error {
	return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_DIG_PLACE"}
}

func (s *Server) digPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	data := digData{Building: b, Source: "/api/v1/buildings/" + b.ID + "/versions/" + b.HeadID + "/geometry", Point: line(q.Get("point"), 200), At: line(q.Get("at"), 60), Within: "1"}
	args := survey.DigPageArgs{DigArgs: survey.DigArgs{Point: data.Point}}
	if data.At != "" {
		if args.At, args.Sigma, err = tappedPlace(data.At); err != nil {
			return err
		}
		if data.Point != "" {
			return digPlace()
		}
	}
	points, distances := q["from"], q["distance"]
	for i := range 3 {
		var f digFrom
		if i < len(points) && i < len(distances) {
			f = digFrom{line(points[i], 200), line(distances[i], 40)}
		}
		data.From = append(data.From, f)
		if f == (digFrom{}) {
			continue
		}
		if data.Point != "" || data.At != "" || f.Point == "" || f.Distance == "" {
			return digPlace() // an answer for one of two places would be taken for the other
		}
		mm, err := metres(f.Distance)
		if err != nil {
			return err
		}
		args.From = append(args.From, survey.DigFrom{Point: f.Point, Distance: mm})
	}
	if len(args.From) == 1 {
		return digPlace()
	}
	data.measured = args.From
	if within := q.Get("within"); within != "" {
		data.Within = line(within, 40)
		if args.Within, err = metres(within); err != nil {
			return err
		}
	}
	content, err := json.Marshal(args)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolGround, Args: content}, false))
	if fault.CodeOf(err) == fault.Ref {
		return digPlace()
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(result.Answer, &data.DigAnswer); err != nil {
		return err
	}
	data.View = "scope=plot&ground=clear&view=top"
	if data.Here != nil {
		data.Marked = fmt.Sprintf("%.0f,%.0f,%.0f", data.Here.At[0], data.Here.At[1], data.Here.Within)
		mark := "&mark="
		for _, f := range data.Here.Found {
			if !f.Partly { // it is not in the 3D view
				data.View, mark = data.View+mark+f.ID, ","
			}
		}
	}
	s.render(w, c, http.StatusOK, "dig", "dig.title", data)
	return nil
}

type digArgs struct {
	target
	survey.DigArgs
}

func (m *client) whatLiesHere(in digArgs) (answerOf, error) {
	a, err := question[digArgs](m, survey.ToolDig, false)(in)
	if err == nil {
		q := url.Values{}
		if in.Point != "" {
			q.Set("point", in.Point)
		}
		for _, f := range in.From {
			q.Add("from", f.Point)
			q.Add("distance", strconv.FormatFloat(f.Distance/1000, 'f', -1, 64))
		}
		a.Remark = "Tell the person the notice, every line whose place is not certain, that a line of the kind \"found\" was seen only in places and its way between them is a guess, that of a line with \"partly\" only that part is known, every depth that is unknown or not measured on site, that a line with \"rises\" comes up to a device here and lies less deep there, and what is in unplaced, with the points that are missing, in elsewhere, with the points that need one more distance, and in passing. An empty list does not mean that the ground is free. Never say that it is safe to dig. The person sees it at " + m.s.page(a.Building.ID, "/dig", q)
	}
	return a, err
}
