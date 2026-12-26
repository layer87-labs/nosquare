package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// How the eaves of a roof are cut, on the page of the roof under "More". It works for every roof, also for one that the
// form for simple ones cannot show.

type cutData struct {
	Roof    string
	Name    string // only where there are several roofs
	Choices []solarSide
	Eaves   []cutEaves
	Unfold  bool // one of them is recorded by itself
}

type cutEaves struct {
	Value   string // its two points
	Name    string
	Now     string // as the model has it
	Choices []solarSide
}

var cutTexts = map[string]string{building.CutSquare: "roof.cut_square", building.CutPlumb: "roof.cut_plumb", building.CutLevel: "roof.cut_level"}

func (d *roofData) cuts(page *survey.RoofPage, language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	v := View{Language: language}
	choices := func(none, now string) []solarSide {
		all := []solarSide{{Value: "", Name: t(none), Chosen: now == ""}}
		for _, x := range building.Cuts {
			all = append(all, solarSide{Value: x, Name: t(cutTexts[x]), Chosen: x == now})
		}
		return all
	}
	for _, r := range page.Cuts {
		one := cutData{Roof: r.Roof, Choices: choices("roof.cut_unknown", r.Cut)}
		if len(page.Cuts) > 1 {
			one.Name = r.Name
		}
		for _, e := range r.Eaves {
			x := cutEaves{Value: e.Edge[0] + " " + e.Edge[1], Name: t("roofwindow.side", "n", fmt.Sprint(e.Side)), Now: t(cutTexts[e.Cut])}
			if e.Name != "" {
				x.Name += ", " + e.Name
			}
			x.Name += " · " + v.Area(e.Length/1000, 1) + "\u00a0m"
			if e.Assumed {
				x.Now += ", " + t("roof.cut_assumed")
			}
			if e.Stops {
				x.Now += ", " + t("roof.cut_stops")
			}
			own := ""
			if e.Own {
				own, one.Unfold = e.Cut, true
			}
			x.Choices = choices("roof.cut_like", own)
			one.Eaves = append(one.Eaves, x)
		}
		d.Cuts = append(d.Cuts, one)
	}
}

func (s *Server) writeEaves(w http.ResponseWriter, r *http.Request, c *call) error {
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
	args, err := readEaves(r.PostForm)
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, "roof.cut_message"), survey.Tool{Name: survey.ToolRoofEaves, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/roof?saved=1")
}

// readEaves reads the cut of the whole roof, and one for each eaves in the order of the form.
func readEaves(form url.Values) (survey.EavesArgs, error) {
	args := survey.EavesArgs{Roof: line(form.Get("roof"), 200), Cut: line(form.Get("cut"), 20)}
	edges, cuts := form["edge"], form["eaves_cut"]
	if len(edges) != len(cuts) {
		return args, broken(fmt.Errorf("%d eaves with %d cuts", len(edges), len(cuts)))
	}
	for i, x := range edges {
		from, to, ok := strings.Cut(x, " ")
		if !ok {
			return args, broken(errors.New("an eaves without its two points"))
		}
		args.Eaves = append(args.Eaves, survey.EavesSaid{Edge: [2]string{from, to}, Cut: cuts[i]})
	}
	return args, nil
}
