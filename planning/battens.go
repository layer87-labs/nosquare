package planning

import (
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// Battens are the counter battens and battens recorded below a field of panels, among the layers of the roof.
type Battens struct {
	*geometry.Battens
	Text []string `json:"text"` // the same in sentences, with what nobody has entered
	// Missing is true when a measure or the layers themselves are to be entered on the page with the layers of the roof.
	Missing bool `json:"missing,omitempty"`
}

const (
	battensEnter = "What is missing is entered with the layers of the roof."

	thick, noThickness = "%s mm thick (%s)", "thickness not entered"
	wide, noWidth      = "%s mm wide (%s)", "width not entered"
	apart, noSpacing   = "%s mm from one to the next (%s)", "spacing not entered"
)

func battensOf(g *geometry.Geometry, id, lang string) *Battens {
	found := geometry.BattensUnder(g, id)
	if found == nil {
		return nil
	}
	result := &Battens{Battens: found}
	say := func(text string, args ...any) { result.Text = append(result.Text, i18n.T(lang, text, args...)) }
	if !found.Layers {
		result.Missing = true
		say("Counter battens and battens: the layers of this side of the roof are not entered.")
		say(battensEnter)
		return result
	}
	measure := func(q geometry.Quantity, known, unknown string) string {
		if q.Value == nil {
			result.Missing = true
			return i18n.T(lang, unknown)
		}
		return i18n.T(lang, known, canon.FormatNumber(*q.Value), i18n.T(lang, sourceText[q.Provenance]))
	}
	parts := func(b *geometry.Batten) []string {
		return []string{measure(b.Thickness, thick, noThickness), measure(b.Width, wide, noWidth)}
	}
	if b := found.Counter; b == nil {
		say("Counter battens: the layers of this roof have none.")
	} else {
		words := parts(b)
		if b.Spacing.Value != nil {
			words = append(words, measure(b.Spacing, apart, noSpacing))
		}
		if b.Placed == geometry.OnRafters {
			say("Counter battens: %s. They lie on the rafters, and their places are taken from those recorded there.", strings.Join(words, ", "))
		} else {
			say("Counter battens: %s. They lie on the rafters, and none are recorded below the panels, so nobody knows their places.", strings.Join(words, ", "))
		}
	}
	if b := found.Battens; b == nil {
		say("Battens: the layers of this roof have none.")
	} else if words := append(parts(b), measure(b.Spacing, apart, noSpacing)); b.Placed == geometry.FromLowerEdge {
		say("Battens: %s. They are counted from the lower edge of the roof: where the first one lies is not recorded.", strings.Join(words, ", "))
	} else {
		say("Battens: %s.", strings.Join(words, ", "))
	}
	if result.Missing {
		say(battensEnter)
	}
	return result
}

// Drawable says whether the sheet has a place for some of them.
func (b *Battens) Drawable() bool {
	return b != nil && slices.ContainsFunc([]*geometry.Batten{b.Counter, b.Battens.Battens}, func(x *geometry.Batten) bool { return x != nil && len(x.Strips) > 0 })
}
