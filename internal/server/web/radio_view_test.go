package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The button takes the loss as it is written there, and what it sends is read back as the same number.
func TestTheButtonForOneWallSpeaksTheLanguageOfThePage(t *testing.T) {
	a := &survey.RadioAnswer{Band: "wlan_5", Measured: &survey.RadioCompared{Values: 3, Walls: []survey.OddOne{{ID: "w-a", Name: "Wand", Loss: 33.5}}}}
	for language, want := range map[string]string{"de": "33,5", "en": "33.5"} {
		d := radioView(language, store.Building{}, a, survey.RadioArgs{}, false)
		if d.Walls[0].Told != want {
			t.Errorf("%s: %s", language, d.Walls[0].Told)
		}
		r, _, err := radioRequest(language, url.Values{"do": {"wall"}, "id": {"w-a"}, "range": {"5"}, "db": {d.Walls[0].Told}})
		if err != nil || *r.Radio.Losses[0].DB != 33.5 {
			t.Errorf("%s: %v", language, err)
		}
	}
}

// What the comparison says stands there in the order in which it matters, with the largest difference.
func TestTheComparisonNamesTheLargestDifference(t *testing.T) {
	two, nine := 2.0, 9.0
	a := &survey.RadioAnswer{Band: "wlan_5", Measured: &survey.RadioCompared{Values: 4, Before: &two, MostBefore: &nine, After: &two, MostAfter: &nine, Less: 6, Rest: -4}}
	text := strings.Join(radioView("de", store.Building{}, a, survey.RadioArgs{}, false).Compared, "\n")
	for _, want := range []string{"typisch 2 dB auseinander, höchstens 9 dB", "typisch 2 dB und höchstens 9 dB", "Es kommt weniger an, als die Karte zeigt, typisch etwa 6 dB.", "um 4 dB schwächer"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in %s", want, text)
		}
	}
}

// A correction that would make the map worse is said to be left out, and the number of signals that do not count is
// the whole number, not that of the list.
func TestWhatIsLeftOutIsSaid(t *testing.T) {
	two, nine := 2.0, 9.0
	a := &survey.RadioAnswer{Band: "wlan_5", AllUnused: 100, Unused: make([]survey.RadioMeasured, 50),
		Measured: &survey.RadioCompared{Values: 7, Before: &two, MostBefore: &nine, After: &nine, MostAfter: &nine, Dropped: true}}
	d := radioView("de", store.Building{}, a, survey.RadioArgs{}, false)
	if text := strings.Join(d.Compared, "\n"); !strings.Contains(text, "typisch 9 dB daneben. Die Karte lässt sie weg.") || strings.Contains(text, "Mit der Korrektur") {
		t.Error(text)
	}
	if d.AllUnused != 100 || len(d.Unused) != 50 {
		t.Error(d.AllUnused, len(d.Unused))
	}
}

// The source of the example is stored as it was, although the page shows it in its own language.
func TestTheSourceOfTheExampleStays(t *testing.T) {
	r, _, err := radioRequest("de", url.Values{"do": {"figures"}, "id": {"n-a"}, "source": {"für dieses Beispiel erfunden"}, "power.wlan_5": {"20"}})
	if err != nil || r.Radio.Source != inventedSource {
		t.Errorf("%v %v", r.Radio, err)
	}
}
