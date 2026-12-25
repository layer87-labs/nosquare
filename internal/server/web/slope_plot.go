package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/plot"
)

// roughView is a rough boundary or a bank before it is stored: how it came about, and what was typed in, to be sent again.
type roughView struct {
	Do, Title, About, Later, Save string
	Facts                         []slopeLine
	Notes                         []string
	Before                        string // the boundary that would go
	Typed                         []slopeLine
}

var roughFields = []string{"area_m2", "width", "street", "wall", "left"}

// outsideMetres reads a length in metres, or in the unit that stands behind it.
func outsideMetres(text string) (*float64, error) {
	text = strings.TrimSpace(text)
	if text != "" && text[len(text)-1] >= '0' && text[len(text)-1] <= '9' {
		text += "m"
	}
	return groundLength(text)
}

func roughForm(form url.Values) (*survey.SlopeGuess, error) {
	guess := &survey.SlopeGuess{Replace: form.Get("replace") != ""}
	area := strings.ToLower(strings.TrimSpace(form.Get("area_m2")))
	for _, unit := range []string{"m²", "m2", "qm"} {
		area = strings.TrimSpace(strings.TrimSuffix(area, unit))
	}
	v, err := typed(area)
	if err != nil {
		return nil, err
	}
	missing := &Problem{Status: http.StatusUnprocessableEntity, Code: "E_NUMBER", Args: []string{"value", ""}}
	if v == nil {
		return nil, missing
	}
	guess.Area = *v
	for _, x := range []struct {
		name   string
		target *float64
	}{{"width", &guess.Width}, {"street", &guess.Street}} {
		v, err := outsideMetres(form.Get(x.name))
		if err != nil {
			return nil, err
		}
		if v == nil {
			return nil, missing
		}
		*x.target = *v
	}
	if guess.Left, err = outsideMetres(form.Get("left")); err != nil {
		return nil, err
	}
	guess.Wall[0], guess.Wall[1], _ = strings.Cut(form.Get("wall"), ",")
	return guess, nil
}

// pointNames reads the names of points, one after the other.
func pointNames(text string) (names []string) {
	for name := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func roughShown(language string, form url.Values, p *plot.Proposal) *roughView {
	t := func(key string, args ...string) string { return i18n.T(language, key, args...) }
	m := func(mm float64) string {
		text := strconv.FormatFloat(mm/1000, 'f', 2, 64)
		if language == "de" {
			text = strings.ReplaceAll(text, ".", ",")
		}
		return text
	}
	v := &roughView{Do: survey.SlopeRough, Title: t("slope.rough_title"), About: t("slope.rough_guess"), Save: t("slope.rough_save"),
		Later: t("slope.rough_later", "points", strings.Join(p.Names[:], ", ")), Before: strings.Join(p.Before, ", ")}
	add := func(name, text string) {
		v.Facts = append(v.Facts, slopeLine{Name: t(name), Text: strings.ReplaceAll(text, " m", "\u00a0m")})
	}
	add("slope.depth", t("slope.depth_how", "area", decimal(language, p.Area), "width", m(p.Width), "depth", m(p.Depth)))
	add("slope.behind", t("slope.behind_how", "depth", m(p.Depth), "street", m(p.Street), "house", m(p.House[1]), "behind", m(p.Behind)))
	add("slope.beside", t("slope.beside_how", "left", m(p.Left), "right", m(p.Right)))
	if p.Stay {
		v.Notes = append(v.Notes, t("slope.rough_stay"))
	}
	if p.Middle {
		v.Notes = append(v.Notes, t("slope.middle"))
	}
	if len(p.Outside) > 0 {
		v.Notes = append(v.Notes, t("slope.beyond", "points", strings.Join(p.Outside, ", ")))
	}
	v.Notes = append(v.Notes, t("slope.rough_sigma", "n", decimal(language, p.Sigma/1000)))
	for _, name := range roughFields {
		v.Typed = append(v.Typed, slopeLine{Name: name, Text: line(form.Get(name), 40)})
	}
	return v
}

func value(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

var bankFields = []string{"kind", "from", "to", "edge", "side", "down", "away", "pitch", "name", "source", "planned"}

// bankShown says what was computed for a bank before it is stored.
func bankShown(language string, form url.Values, b *plot.Sloped) *roughView {
	t := func(key string, args ...string) string { return i18n.T(language, key, args...) }
	v := &roughView{Do: survey.SlopeStep, Title: t("slope.bank_title"), About: t("slope.bank_about"), Save: t("slope.step_save"),
		Later: t("slope.bank_later", "points", b.Names[0]+", "+b.Names[1])}
	add := func(name string, mm float64, computed bool) {
		text := decimal(language, mm/10) + "\u00a0cm"
		if computed {
			text = t("slope.bank_computed", "value", text, "off", decimal(language, b.Sigma/10)+"\u00a0cm")
		}
		v.Facts = append(v.Facts, slopeLine{Name: t(name), Text: text})
	}
	v.Facts = append(v.Facts, slopeLine{Name: t("slope.pitch"), Text: decimal(language, b.Percent) + "\u00a0% = " + decimal(language, b.Degrees) + "°"})
	add("slope.bank_away", b.Away[0], b.Computed == "away")
	add("slope.bank_height", b.Down[0], b.Computed == "down")
	v.Notes = append(v.Notes, t("slope.bank_sigma"))
	for _, name := range bankFields {
		if text := line(form.Get(name), 80); text != "" {
			v.Typed = append(v.Typed, slopeLine{Name: name, Text: text})
		}
	}
	return v
}
