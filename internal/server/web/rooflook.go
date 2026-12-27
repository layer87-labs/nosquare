package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What a roof looks like, on its page: what it is covered with, how its eaves and verges are clad, and its colour. It works
// for every roof, also for one that the form for simple ones cannot show.

type lookData struct {
	Roof      string
	Name      string // only where there are several roofs
	Called    string // the covering, when it is changed elsewhere
	Shared    bool
	Flat      bool
	Coverings lookGroup
	Trims     lookGroup
	Colors    lookGroup
	Own       string // a colour that is none of these
	// under "More"
	Below, Materials, TrimColors []solarSide
	OwnTrim                      string
	Edges                        []lookEdge
	Unfold, UnfoldEdges          bool
}

// lookGroup are the choices for one field of the form.
type lookGroup struct {
	Field   string
	Choices []lookChoice
}

type lookChoice struct {
	solarSide
	Fill  string // of a small picture
	Lines string // in it, 64 by 40
}

type lookEdge struct {
	Value   string // its two points
	Name    string
	Hint    string
	Choices []solarSide
}

// trimValue is a trim as a choice of the form names it. A choice that is there already keeps what else is recorded with it.
func trimValue(t building.Trim) string {
	return strings.Join([]string{t.Front, t.Below, t.Material, t.Color}, "|")
}

func trimOf(value string) (t building.Trim, ok bool) {
	x := strings.Split(value, "|")
	if value == "" {
		return t, true
	}
	if len(x) != 4 {
		return t, false
	}
	return building.Trim{Front: x[0], Below: x[1], Material: x[2], Color: x[3]}, true
}

// trimKinds are the choices for an edge. open is one whose rafters can be seen.
var trimKinds = []struct {
	name  string
	trim  building.Trim
	fill  string
	lines string
}{
	{"wood", building.Trim{Front: building.TrimWood}, "#b98d5a", "M0 13H64M0 27H64"},
	{"metal", building.Trim{Front: building.TrimMetal}, "#a9b0b5", "M20 0V40M44 0V40"},
	{"plaster", building.Trim{Front: building.TrimPlaster}, "#efeeec", ""},
	{"open", building.Trim{Front: building.TrimNone, Below: building.BelowOpen}, "#e3c79b", "M6 0H16V28L6 34ZM27 0H37V28L27 34ZM48 0H58V28L48 34Z"},
}

func kindOfTrim(t building.Trim) string {
	switch {
	case t.Below == building.BelowOpen:
		return "open"
	case t.Front == building.TrimNone:
		return ""
	}
	return t.Front
}

// coveringLines are the small pictures of the coverings.
var coveringLines = map[string]string{
	"clay tiles":              "M0 12q4 5 8 0t8 0 8 0 8 0 8 0 8 0 8 0 8 0M0 26q4 5 8 0t8 0 8 0 8 0 8 0 8 0 8 0 8 0M8 0V40M24 0V40M40 0V40M56 0V40",
	"concrete roof tiles":     "M0 13H64M0 27H64M10 0V40M26 0V40M42 0V40M58 0V40",
	"slate":                   "M0 10H64M0 20H64M0 30H64M12 0V10M36 0V10M60 0V10M24 10V20M48 10V20M12 20V30M36 20V30M60 20V30M24 30V40M48 30V40",
	"standing seam zinc":      "M10 0V40M32 0V40M54 0V40",
	"standing seam aluminium": "M10 0V40M32 0V40M54 0V40",
	"bitumen sheet":           "M0 20H64",
	"gravel":                  "M6 8h2M20 5h2M34 10h2M50 6h2M12 20h2M28 18h2M44 22h2M58 18h2M6 32h2M22 34h2M36 30h2M52 34h2",
	"green roof":              "M8 14l3-7 3 7M28 32l3-7 3 7M48 16l3-7 3 7M12 36l3-7 3 7",
}

var coveringFills = map[string]string{"clay tiles": "#a9563d", "concrete roof tiles": "#7a5a4e", "slate": "#565c66", "standing seam zinc": "#8a9299", "standing seam aluminium": "#a4abb1", "bitumen sheet": "#5b5d61", "gravel": "#a9a69e", "green roof": "#7f9b62"}

// colorFills are the colours that the choices show; the 3D view has its own shades of them.
var colorFills = map[string]string{"red": "#a94f3a", "brown": "#6f4b3a", "anthracite": "#45494f", "grey": "#8b9096", "green": "#5f7557", "white": "#f4f4f2"}

var (
	trimTexts = map[string]string{building.TrimWood: "roof.trim_wood", building.TrimMetal: "roof.trim_metal", building.TrimPlaster: "roof.trim_plaster", "open": "roof.trim_open"}
	// colorTexts are the names of building.Colors.
	colorTexts = map[string]string{"red": "roof.color_red", "brown": "roof.color_brown", "anthracite": "roof.color_anthracite", "grey": "roof.color_grey", "green": "roof.color_green", "white": "roof.color_white"}
	edgeTexts  = map[string]string{"eaves": "roof.edge_eaves", "verge": "roof.edge_verge"}
	boxTexts   = map[string]string{geometry.BoxNoRoom: "roof.box_room", geometry.BoxOpening: "roof.box_opening"}
)

func (d *roofData) looks(page *survey.RoofPage, language string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	v := View{Language: language}
	for _, r := range page.Looks {
		one := lookData{Roof: r.Roof, Shared: r.Shared, Flat: r.Flat, Called: cmp.Or(r.Called, t("roof.look_unknown")),
			Coverings: lookGroup{Field: "covering"}, Trims: lookGroup{Field: "trim"}, Colors: lookGroup{Field: "color"}}
		if len(page.Looks) > 1 {
			one.Name = r.Name
		}
		if r.Mixed {
			one.Coverings.Choices = append(one.Coverings.Choices, lookChoice{solarSide: solarSide{Value: "keep", Name: t("roof.look_mixed"), Chosen: true}})
		}
		known := r.Covering == ""
		for _, m := range r.Offered {
			known = known || m.ID == r.Covering
			one.Coverings.Choices = append(one.Coverings.Choices, lookChoice{solarSide{"=" + m.ID, m.Name, m.ID == r.Covering}, coveringFills[m.ID], coveringLines[m.ID]})
		}
		if !known {
			one.Coverings.Choices = append(one.Coverings.Choices, lookChoice{solarSide: solarSide{Value: "keep", Name: r.Called, Chosen: true}})
		}
		one.Coverings.Choices = append(one.Coverings.Choices, lookChoice{solarSide: solarSide{Value: "=", Name: t("roof.look_unknown"), Chosen: r.Covering == "" && !r.Mixed}})

		now := kindOfTrim(r.Trim)
		for _, k := range trimKinds {
			choice := lookChoice{solarSide{trimValue(k.trim), t(trimTexts[k.name]), k.name == now}, k.fill, k.lines}
			if choice.Chosen {
				choice.Value = trimValue(building.Trim{Front: r.Trim.Front, Below: k.trim.Below})
			}
			one.Trims.Choices = append(one.Trims.Choices, choice)
		}
		front := ""
		if now == "" && r.Trim.Front != "" { // recorded as nothing in front, and nobody has said more
			front = trimValue(building.Trim{Front: r.Trim.Front})
		}
		one.Trims.Choices = append(one.Trims.Choices, lookChoice{solarSide: solarSide{front, t("roof.look_unknown"), now == ""}})

		one.Colors.Choices = []lookChoice{{solarSide: solarSide{"", t("roof.color_material"), r.Color == ""}}}
		for _, x := range building.Colors {
			if x != "white" || r.Color == x {
				one.Colors.Choices = append(one.Colors.Choices, lookChoice{solarSide{x, t(colorTexts[x]), r.Color == x}, colorFills[x], ""})
			}
		}
		if strings.HasPrefix(r.Color, "#") {
			one.Own = r.Color
			one.Colors.Choices = append(one.Colors.Choices, lookChoice{solarSide{r.Color, t("roof.color_own"), true}, r.Color, ""})
		}

		list := func(now, none string, values ...string) []solarSide {
			all := []solarSide{{"", t(none), now == ""}}
			for _, x := range values {
				all = append(all, solarSide{x, t(map[string]string{building.BelowSlope: "roof.below_slope", building.BelowLevel: "roof.below_level"}[x]), x == now})
			}
			return all
		}
		one.Below = list(r.Trim.Below, "roof.look_unknown", building.BelowSlope, building.BelowLevel)
		one.Materials = []solarSide{{"", t("roof.material_same"), r.Trim.Material == ""}}
		for _, x := range []string{building.TrimWood, building.TrimMetal, building.TrimPlaster} {
			one.Materials = append(one.Materials, solarSide{x, t(trimTexts[x]), r.Trim.Material == x})
		}
		one.TrimColors = []solarSide{{"", t("roof.color_material"), r.Trim.Color == ""}}
		for _, x := range building.Colors {
			one.TrimColors = append(one.TrimColors, solarSide{x, t(colorTexts[x]), r.Trim.Color == x})
		}
		if strings.HasPrefix(r.Trim.Color, "#") {
			one.OwnTrim = r.Trim.Color
			one.TrimColors = append(one.TrimColors, solarSide{r.Trim.Color, t("roof.color_own"), true})
		}
		one.Unfold = r.Trim.Below == building.BelowSlope || r.Trim.Below == building.BelowLevel || r.Trim.Material != "" || r.Trim.Color != "" || one.Own != ""
		for _, e := range r.Edges {
			x := lookEdge{Value: e.Edge[0] + " " + e.Edge[1], Name: t(edgeTexts[e.Kind]) + " · " + t("roofwindow.side", "n", fmt.Sprint(e.Side))}
			if e.Name != "" {
				x.Name += ", " + e.Name
			}
			x.Name += " · " + v.Area(e.Length/1000, 1) + "\u00a0m"
			if e.Instead != "" {
				x.Hint = t(boxTexts[e.Instead])
			}
			x.Choices = []solarSide{{"", t("roof.cut_like"), e.Own == nil}}
			own := building.Trim{}
			if e.Own != nil {
				own, one.Unfold, one.UnfoldEdges = *e.Own, true, true
			}
			found := e.Own == nil
			for _, k := range trimKinds {
				choice := solarSide{trimValue(k.trim), t(trimTexts[k.name]), e.Own != nil && k.name == kindOfTrim(own)}
				if choice.Chosen {
					choice.Value, found = trimValue(own), true
				}
				x.Choices = append(x.Choices, choice)
			}
			if !found {
				x.Choices = append(x.Choices, solarSide{trimValue(own), t("roof.trim_other"), true})
			}
			one.Edges = append(one.Edges, x)
		}
		d.Looks = append(d.Looks, one)
	}
}

func (s *Server) writeLook(w http.ResponseWriter, r *http.Request, c *call) error {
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
	args, err := readLook(r.PostForm)
	if err != nil {
		return err
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if err := s.storeWritten(r, c, b, i18n.T(c.language, "roof.look_message"), survey.Tool{Name: survey.ToolRoofLook, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/roof?saved=1")
}

// readLook reads the form. A colour of its own counts before one that was chosen from the list.
func readLook(form url.Values) (survey.LookArgs, error) {
	color := func(own, chosen string) string {
		text := strings.ToLower(line(form.Get(own), 20))
		if text == "" {
			if chosen = line(form.Get(chosen), 20); strings.HasPrefix(chosen, "#") {
				return "" // its field was emptied
			}
			return chosen
		}
		if !strings.HasPrefix(text, "#") {
			text = "#" + text
		}
		return text
	}
	args := survey.LookArgs{Roof: line(form.Get("roof"), 200), Color: color("own_color", "color")}
	if covering, ok := strings.CutPrefix(form.Get("covering"), "="); ok {
		covering = line(covering, 200)
		args.Covering = &covering
	}
	var ok bool
	if args.Trim, ok = trimOf(line(form.Get("trim"), 100)); !ok {
		return args, broken(errors.New("a trim without its parts"))
	}
	if args.Trim.Below == "" {
		args.Trim.Below = line(form.Get("below"), 20)
	}
	args.Trim.Material, args.Trim.Color = line(form.Get("material"), 20), color("own_trim_color", "trim_color")
	edges, trims := form["edge"], form["edge_trim"]
	if len(edges) != len(trims) {
		return args, broken(fmt.Errorf("%d edges with %d trims", len(edges), len(trims)))
	}
	for i, x := range edges {
		points := strings.Split(x, " ")
		trim, ok := trimOf(trims[i])
		if !ok || len(points) != 2 || slices.Contains(points, "") {
			return args, broken(errors.New("an edge without its two points or its trim"))
		}
		args.Edges = append(args.Edges, survey.LookSaid{Edge: [2]string{points[0], points[1]}, Trim: trim})
	}
	return args, nil
}
