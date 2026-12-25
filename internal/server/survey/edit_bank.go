package survey

import (
	"context"
	"fmt"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/survey"
)

// Bank is a slope between two levels of which somebody knows the pitch. Lengths are texts as people give them.
type Bank struct {
	Edge     [2]string `json:"edge" jsonschema:"two points of the plot, the ends of the edge that is known; the ground there should have its height"`
	Is       string    `json:"is" jsonschema:"upper or lower: which edge that is"`
	Pitch    string    `json:"pitch" jsonschema:"with its unit: 35 % or 20°"`
	Distance string    `json:"distance,omitempty" jsonschema:"level distance to the other edge, e.g. 4m; then the height is computed"`
	Height   string    `json:"height,omitempty" jsonschema:"height from the lower to the upper edge, e.g. 1.5m; then the distance is computed"`
	Points   []string  `json:"points,omitempty" jsonschema:"instead of distance or height: two points that are there for the other edge and have no height yet; their heights are computed"`
	Lower    string    `json:"lower_side,omitempty" jsonschema:"house or away: whether the lower ground lies towards the house or away from it; needed without points"`
	Name     string    `json:"name,omitempty"`
	Source   string    `json:"source,omitempty" jsonschema:"where distance or height comes from: survey (measured), plan, statement (default) or assumption"`
	Planned  bool      `json:"planned,omitempty"`
}

// addBank adds a bank and says what was computed.
func (j *job) addBank(ctx context.Context, e *editor, k *Bank) (remarks []string, err error) {
	if k == nil {
		return nil, fault.New(fault.Usage, "", "bank is missing")
	}
	s := plot.Step{Kind: "bank", Name: k.Name, From: k.Edge[0], To: k.Edge[1], Up: k.Is == "lower", Other: k.Points, Planned: k.Planned}
	if k.Is != "upper" && k.Is != "lower" {
		return nil, fault.New(fault.Usage, "is", "say whether this is the upper or the lower edge: upper or lower")
	}
	if len(k.Points) == 0 && k.Lower != "house" && k.Lower != "away" {
		return nil, fault.New(fault.Usage, "lower_side", "say on which side the ground is lower: house or away")
	}
	if s.Pitch, err = plot.ParsePitch(k.Pitch); err != nil {
		return nil, err
	}
	s.Told = strings.TrimSpace(k.Pitch)
	for _, x := range []struct {
		text   string
		target *furniture.Measure
	}{{k.Distance, &s.Away}, {k.Height, &s.Down[0]}} {
		if x.text == "" {
			continue
		}
		if *x.target, err = furniture.ParseMeasure(x.text); err != nil {
			return nil, err
		}
	}
	source := k.Source
	switch source {
	case "":
		source = "statement"
	case "survey", "plan", "statement", "assumption":
	default:
		return nil, fault.New(fault.Usage, "source", "a value is measured, from a plan, or a guess")
	}
	err = j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		g := catalogue.Derived.Geometry
		change, err := plot.Begin(catalogue.Building, g, furniture.Origin{Source: source, By: j.Input.Tool.By, Date: j.Input.Tool.day()})
		if err != nil {
			return err
		}
		if len(k.Points) == 0 {
			left, err := houseIsLeft(g, change.Places, s.From, s.To)
			if err != nil {
				return err
			}
			s.Left = left == (k.Lower == "house")
		}
		id, h, err := change.Bank(s)
		if err != nil {
			return err
		}
		remarks = bankRemarks(id, h)
		heights := groundHeights(catalogue.Building, g)
		for i, name := range k.Edge {
			if _, known := heights[find(change, k.Edge[i])]; !known {
				remarks = append(remarks, fmt.Sprintf("The ground at %s has no height yet. Until it is measured, nobody knows how high this bank lies.", name))
			}
		}
		_, err = change.Write(ctx, store, j.Input.Tool.day()+"-plot")
		return err
	})
	return remarks, err
}

func bankRemarks(id string, h *plot.Sloped) []string {
	each := func(v [2]float64) string {
		if v[0] == v[1] {
			return metres(v[0]) + " m"
		}
		return metres(v[0]) + " m and " + metres(v[1]) + " m at the two ends"
	}
	text := fmt.Sprintf("%s: pitch %.1f %% = %.1f°, level distance %s, height %s.", id, h.Percent, h.Degrees, each(h.Away), each(h.Down))
	what := "The height was computed from the pitch and the distance"
	if h.Computed == "away" {
		what = "The distance was computed from the pitch and the height"
	}
	return []string{text, fmt.Sprintf("%s, not measured: it may be off by %s m or more, with 2° assumed for the pitch. It is stored as an assumption with a note.", what, metres(h.Sigma)),
		fmt.Sprintf("The other edge runs from %s to %s. Measured heights there replace the computed ones.", strings.TrimSpace(h.Names[0]), strings.TrimSpace(h.Names[1]))}
}
