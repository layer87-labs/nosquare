package survey

// One value as a person writes it: number, unit, qualifier; and whether it can be true. The sheet asks for
// centimetres, people also write metres. Which one is meant follows from the expected value, and every such
// reading is reported so that it can be read back.

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var unitFactor = map[string]float64{"mm": 1, "cm": 10, "m": 1000}

const (
	// ApproxSigma is the standard deviation in mm of a value given as approximate.
	ApproxSigma = 30.0
	minWindow   = 100.0
)

// Ranges are the bounds in mm outside of which a value is nonsense, whatever is known about the building.
var ranges = map[string][2]float64{
	"side": {100, 40000}, "diagonal": {100, 60000}, "section": {10, 40000}, "width": {200, 6000},
	"cross": {200, 6000}, "height": {200, 8000}, "underside": {1000, 6000}, "opening_height": {300, 4000},
	"sill": {0, 2500}, "bow": {-300, 300}, "thickness": {30, 1500}, "beam_size": {20, 1000}, "spacing": {200, 2000},
	"niche": {0, 6000}, "stair": {0, 10000}, "slab": {50, 800}, "storey": {1500, 8000}, "step": {-800, 800}, "level": {-60, 60}, "lean": {-100, 100},
	groupShutterOpening: {200, 6000}, groupShutterSpace: {0, 3000}, groupShutterBox: {50, 800},
	groupTape: {300, 100000}, groupLevel: {-20000, 20000}, groupDepth: {0, 5000},
}

var signedGroups = map[string]bool{"bow": true, "step": true, "level": true, "lean": true, groupLevel: true}

// values of these groups are always written in centimetres
var alwaysCM = signedGroups

const (
	approxPattern  = `~|≈|ca\.?|circa|etwa|ungefähr|approx\.?|about`
	blockedPattern = `b|bl|blocked|blockiert|verstellt|möbel|bis möbel|bis schrank|bis zum möbel|to furniture|>=|≥|>|mind\.?`
)

var (
	cellPattern = regexp.MustCompile(`^((?:` + approxPattern + `|>=|≥|>|mind\.?)\s*)?` +
		`([-+−]?\s*\d{1,7}(?:[.,]\d{1,6})?)?` +
		`\s*(mm|cm|m)?` +
		`\s*(` + approxPattern + `|` + blockedPattern + `)?\s*$`)
	approxOnly = regexp.MustCompile(`^(?:` + approxPattern + `)$`)
)

// Cell is what one field says.
type Cell struct {
	Number    *float64
	Unit      string
	Qualifier string // approx, bound (true length >= value), blocked (no value), skip
}

// ParseCell reads a field. False: not understood, ask.
func ParseCell(text string) (Cell, bool) {
	text = strings.ToLower(strings.TrimSpace(norm.NFC.String(text)))
	switch text {
	case "x", "-", "–", "skip", "entfällt":
		return Cell{Qualifier: "skip"}, true
	}
	m := cellPattern.FindStringSubmatch(text)
	if m == nil || (m[2] == "" && m[4] == "") {
		return Cell{}, false
	}
	cell := Cell{Unit: m[3]}
	for _, mark := range []string{m[1], m[4]} {
		if mark = strings.TrimSpace(mark); mark == "" {
			continue
		}
		if approxOnly.MatchString(mark) && cell.Qualifier != "bound" {
			cell.Qualifier = "approx"
		} else {
			cell.Qualifier = "bound"
		}
	}
	if m[2] == "" {
		return Cell{Qualifier: "blocked"}, cell.Qualifier == "bound"
	}
	number, err := strconv.ParseFloat(strings.NewReplacer("−", "-", " ", "", ",", ".").Replace(m[2]), 64)
	if err != nil {
		return Cell{}, false
	}
	cell.Number = &number
	return cell, true
}

// window is how far a value may be from the expected one before somebody has to look at it.
func window(item *Item, sigma float64) float64 {
	spread := 3 * math.Hypot(sigma, item.ExpectedSigma)
	return max(min(300, max(0.15*math.Abs(*item.Expected), minWindow)), min(spread, 600))
}

func fits(item *Item, mm, sigma float64, lowerBound bool) bool {
	bounds := ranges[item.Group]
	if !signedGroups[item.Group] && mm < 0 {
		return false
	}
	if lowerBound {
		if item.Expected == nil {
			return mm <= bounds[1]
		}
		return mm <= *item.Expected+window(item, sigma)
	}
	if mm < bounds[0] || mm > bounds[1] {
		return false
	}
	return item.Expected == nil || math.Abs(mm-*item.Expected) <= window(item, sigma)
}

// readCell returns the value in mm and the unit it was read in. An explicit unit wins; otherwise the unit that fits.
func readCell(item *Item, cell Cell, sigma float64, rowUnit string) (float64, string) {
	number := *cell.Number
	if cell.Unit != "" {
		return number * unitFactor[cell.Unit], cell.Unit
	}
	units := []string{rowUnit}
	for _, u := range []string{"cm", "m"} {
		if u != rowUnit {
			units = append(units, u)
		}
	}
	if item.Group == groupTape { // across a garden people read metres off the tape
		units = []string{"m", "cm"}
	} else if alwaysCM[item.Group] || item.Group == groupDepth || (item.Expected == nil && math.Abs(number) >= 30) { // nobody writes 45 metres
		units = []string{"cm"}
	}
	for _, unit := range units {
		if mm := number * unitFactor[unit]; fits(item, mm, sigma, cell.Qualifier == "bound") {
			return mm, unit
		}
	}
	if item.Group == groupTape {
		return number * unitFactor["m"], "m"
	}
	return number * 10, "cm"
}

// hint says why a value probably is wrong: "unit" (factor of ten), "digits" (two swapped) or "".
func hint(item *Item, mm, sigma float64) string {
	for _, factor := range []float64{10, 0.1, 100, 0.01} {
		if fits(item, mm*factor, sigma, false) && (item.Expected != nil || factor == 10 || factor == 0.1) {
			return "unit"
		}
	}
	if item.Expected == nil {
		return ""
	}
	digits := strconv.FormatFloat(math.Round(math.Abs(mm)), 'f', 0, 64)
	for i := 0; i+1 < len(digits); i++ {
		swapped := digits[:i] + digits[i+1:i+2] + digits[i:i+1] + digits[i+2:]
		if v, err := strconv.ParseFloat(swapped, 64); err == nil && swapped != digits && fits(item, v, sigma, false) {
			return "digits"
		}
	}
	return ""
}
