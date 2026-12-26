package survey

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// ToolRoofEaves records how the eaves of a roof are cut.
const ToolRoofEaves = "roof_eaves"

// RoofCuts are the eaves of one roof. It can be any roof, also one that the form for simple ones cannot show.
type RoofCuts struct {
	Roof  string     `json:"roof"`
	Name  string     `json:"name"`
	Cut   string     `json:"cut,omitempty"` // what is recorded for all of them: square, plumb or level; empty when nobody has said it
	Eaves []EavesCut `json:"eaves"`
}

// EavesCut is one eaves as the model has it.
type EavesCut struct {
	Edge    [2]string `json:"edge"`           // its points
	Side    int       `json:"side"`           // number of the side of the roof
	Name    string    `json:"name,omitempty"` // which way that side faces, if north is known
	Length  float64   `json:"length"`
	Cut     string    `json:"cut"`
	Assumed bool      `json:"assumed"`
	Stops   bool      `json:"stops,omitempty"` // the wall is nearer than the cut would reach
	Own     bool      `json:"own,omitempty"`   // recorded for this eaves alone
}

// EavesArgs are what ToolRoofEaves takes. An empty cut means that nobody knows it, or for a single eaves that it is like
// the rest. What is not named among Eaves is like the rest too.
type EavesArgs struct {
	Roof  string      `json:"roof"`
	Cut   string      `json:"cut"`
	Eaves []EavesSaid `json:"eaves,omitempty"`
}

// EavesSaid is what somebody has said about one eaves.
type EavesSaid struct {
	Edge [2]string `json:"edge"`
	Cut  string    `json:"cut"`
}

// roofCuts are the roofs that have eaves to cut.
func (j *job) roofCuts(now *state) (roofs []RoofCuts) {
	g, lang := now.result.Geometry, i18n.Language(j.Input.Tool.Language)
	slopes := planning.Slopes(now.b, g, lang)
	for _, r := range g.Roofs {
		e := now.b.Element(r.ID)
		if r.State == building.Removed || e == nil {
			continue
		}
		one := RoofCuts{Roof: r.ID, Name: cmp.Or(e.Names[lang], colorOf(e.Name), i18n.T(lang, "Roof")), Cut: e.EavesCut}
		for i := range r.Planes {
			x := &r.Planes[i]
			for _, c := range x.Eaves {
				a, b := x.Ring[c.Side].Plan(), x.Ring[(c.Side+1)%len(x.Ring)].Plan()
				eaves := EavesCut{Edge: x.Edge(c.Side), Length: plane.R1(plane.Dist(a, b)), Cut: c.Cut, Assumed: c.Assumed, Stops: c.Stops}
				eaves.Own = slices.ContainsFunc(e.Eaves, func(y building.Eaves) bool { return y.At(eaves.Edge[0], eaves.Edge[1]) })
				if k := slices.IndexFunc(slopes, func(s planning.Slope) bool { return s.Roof == r.ID && s.Plane == x.ID }); k >= 0 {
					eaves.Side, eaves.Name = slopes[k].Number, wayOf(slopes[k], lang)
				}
				one.Eaves = append(one.Eaves, eaves)
			}
		}
		if len(one.Eaves) > 0 {
			roofs = append(roofs, one)
		}
	}
	return roofs
}

func (j *job) eavesWrite(ctx context.Context, now *state) (*Result, error) {
	var args EavesArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	roofs := j.roofCuts(now)
	i := slices.IndexFunc(roofs, func(r RoofCuts) bool { return r.Roof == args.Roof })
	if i < 0 {
		return nil, fault.New(fault.Ref, args.Roof, "there is no roof with eaves of this name")
	}
	known := func(cut string) bool { return cut == "" || slices.Contains(building.Cuts, cut) }
	list := nodes()
	for _, x := range args.Eaves {
		if !known(x.Cut) || !slices.ContainsFunc(roofs[i].Eaves, func(y EavesCut) bool { return y.Edge == x.Edge }) {
			return nil, fault.New(fault.Usage, args.Roof, "choose how each eaves is cut")
		}
		if x.Cut != "" {
			list.Items = append(list.Items, fields("edge", x.Edge[:], "cut", x.Cut))
		}
	}
	if !known(args.Cut) {
		return nil, fault.New(fault.Usage, args.Roof, "choose how each eaves is cut")
	}
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	path, elements, at, err := b.find("element", args.Roof)
	if err != nil {
		return nil, err
	}
	roof, e := elements.Items[at], now.b.Element(args.Roof)
	for _, x := range e.Eaves { // one that the model does not cut, such as that of a flat side, stays as somebody has recorded it
		if !slices.ContainsFunc(roofs[i].Eaves, func(y EavesCut) bool { return x.At(y.Edge[0], y.Edge[1]) }) {
			list.Items = append(list.Items, fields("edge", x.Edge, "cut", x.Cut))
		}
	}
	set := func(key string, value *canon.Node, given bool) {
		if given {
			roof.Set(key, value)
		} else {
			roof.Delete(key)
		}
	}
	set("eaves_cut", canon.NewString(args.Cut), args.Cut != "")
	set("eaves", list, len(list.Items) > 0)
	b.dirty[path] = true
	return j.changed(ctx, now, b.write(), Change{NeedsConfirm: !j.Input.Tool.Confirmed})
}

// wayOf is the way a side of the roof faces, empty when nobody knows it: its number says more then.
func wayOf(s planning.Slope, lang string) string {
	name := strings.TrimSuffix(s.Name, " ("+strconv.Itoa(s.Number)+")")
	if name == i18n.T(lang, "sloping side") || name == i18n.T(lang, "flat roof") {
		return ""
	}
	return name
}
