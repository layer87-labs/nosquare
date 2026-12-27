package planning

import (
	"cmp"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Outside is one planned surface, garage, tree or another thing on the plot. Trenches belong to the lines in them.
type Outside struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Type    string   `json:"type"`
	Kind    string   `json:"kind"`                // the type in words
	Area    *float64 `json:"area_m2,omitempty"`   // of a surface or a building, seen from above
	Length  *float64 `json:"length_mm,omitempty"` // of a fence, wall, kerb or bank
	Surface string   `json:"surface,omitempty"`   // as it was entered
	// Unplaced is true while a point it needs has no place.
	Unplaced bool `json:"no_place_yet,omitempty"`
}

func outside(b *building.Building, g *geometry.Geometry, lang string, kind func(name, category string) string) (all []Outside) {
	if b.Plot == nil {
		return nil
	}
	type size struct{ area, length *float64 }
	placed := map[string]size{}
	if g.Site != nil {
		for _, a := range g.Site.Areas {
			placed[a.ID] = size{area: a.Area.Value}
		}
		for _, x := range g.Site.Barriers {
			placed[x.ID] = size{length: &x.Length}
		}
		for _, x := range g.Site.Banks {
			placed[x.ID] = size{length: &x.Length}
		}
		for _, x := range g.Site.Objects {
			s := size{}
			if len(x.Ring) > 2 {
				s.area = new(plane.Round(plane.PlanRing(x.Ring).SquareMetres(), 2))
			}
			placed[x.ID] = s
		}
	}
	for _, e := range b.Plot.Elements {
		if e.State != building.Planned || e.Type == geometry.TrenchType {
			continue
		}
		s, there := placed[e.ID]
		x := Outside{ID: e.ID, Name: cmp.Or(e.Names[i18n.Language(lang)], value(e.Name)), Type: e.Type, Kind: kind(e.Type, "element"),
			Area: s.area, Length: s.length, Unplaced: !there}
		x.Surface, _ = e.Props["site.surface"].(string)
		all = append(all, x)
	}
	return all
}
