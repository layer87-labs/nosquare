package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/devices"
)

func TestDevices(t *testing.T) {
	list, err := devices.Read(os.DirFS("../../devices/testdata/catalogue"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := (&app{lang: "en"}).devices(list, "WLAN access point")
	want := `example-works-sample-one  Example Works Sample One
    210 x 210 x 45 mm (width, depth, height); 0.7 kg; PoE+, draws up to 20 W; only for indoors
    WLAN 2.4 GHz (the sheet does not say where): power 20 dBm without the antenna; antenna gain 3 dBi
    WLAN 5 GHz (EU): power 23 dBm without the antenna; antenna gain 5 dBi
    WLAN 5 GHz (US): power 26 dBm without the antenna; antenna gain 5 dBi
    WLAN 6 GHz (US): power 24 dBm without the antenna; antenna gain unknown
    https://example.org/sheets/sample-one.pdf, read on 2026-12-24
example-works-sample-one-garden  Example Works Sample One Garden (no longer sold)
    also for outdoors
    WLAN 5 GHz (the sheet does not say where): power 30 dBm, with or without the antenna is not known; antenna gain 9 dBi
    not known: size, weight, power supply
    https://example.org/sheets/sample-one-garden.pdf, read on 2026-12-24`
	if got := strings.Join(r.lines, "\n"); err != nil || r.code != 0 || got != want {
		t.Errorf("%d %v\n%s", r.code, err, got)
	}
	later := devices.Device{Kind: "hvac:heat_pump", Figures: &canon.Node{Kind: canon.Map}}
	if lines := (&app{lang: "de"}).device(later); len(lines) != 2 || lines[0] != "Werte dieser Art stehen bisher nur in --json" ||
		lines[1] != "nicht bekannt: Größe, Gewicht, Stromversorgung, ob es nach draußen darf" {
		t.Errorf("a kind without text output: %q", lines)
	}
	if r, err := (&app{lang: "de"}).devices(list, "Backofen"); err != nil || r.code != exitNothing || r.lines[0] != "kein Gerät in der Liste passt" {
		t.Errorf("%d %v %q", r.code, err, r.lines)
	}
	if code, _, text := runMain(t, "", "devices", strings.Repeat("x", 300), "--lang", "de"); code != 2 || !strings.Contains(text, "höchstens 200 Zeichen in einer Suche") {
		t.Errorf("a long search: %d %s", code, text)
	}
}
