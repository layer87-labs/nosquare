package quantity

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// Proposal is what a dictated sentence would record; nothing is written from it without a yes.
type Proposal struct {
	Entries []building.Fitting `json:"entries"`
	// Unknown are the parts that were not understood. As long as there are any, there are no entries.
	Unknown []string `json:"unknown,omitempty"`
	NoRoom  bool     `json:"no_room,omitempty"`
}

// Ask is the question to the person, empty when the sentence is clear.
func (p *Proposal) Ask(lang string) string {
	switch {
	case len(p.Unknown) > 0:
		return i18n.T(lang, "I did not understand: %s. What is it?", strings.Join(p.Unknown, ", "))
	case p.NoRoom:
		return i18n.T(lang, "In which room?")
	}
	return ""
}

type word struct {
	pattern *regexp.Regexp
	kind    string
	key     string
	value   string
	gangs   int
}

func w(pattern, kind, key, value string, gangs int) word {
	return word{regexp.MustCompile(`^(?:` + pattern + `)$`), kind, key, value, gangs}
}

const socket, sw, outlet, detector = "elec:socket", "elec:switch", "net:outlet", "elec:detector"

var vocabulary = []word{
	w(`(single )?sockets?|(einfach[- ]?)?steckdosen?`, socket, "", "", 1),
	w(`double sockets?|doppel[- ]?steckdosen?|zweifach[- ]?steckdosen?`, socket, "", "", 2),
	w(`triple sockets?|dreifach[- ]?steckdosen?`, socket, "", "", 3),
	w(`outdoor sockets?|au(ß|ss)ensteckdosen?`, socket, "core.socket_kind", "outdoor", 1),
	w(`usb[- ]sockets?|usb[- ]steckdosen?`, socket, "core.socket_kind", "usb", 1),
	w(`switch(es)?|schalter`, sw, "", "", 1),
	w(`(single rockers?|single[- ]rocker switch(es)?)|einzelwippen?|ausschalter`, sw, "core.switch_kind", "single", 1),
	w(`(double rockers?|double[- ]rocker switch(es)?)|doppelwippen?|serienschalter`, sw, "core.switch_kind", "series", 1),
	w(`two[- ]way switch(es)?|wechselschalter`, sw, "core.switch_kind", "two_way", 1),
	w(`intermediate switch(es)?|kreuzschalter`, sw, "core.switch_kind", "intermediate", 1),
	w(`push[- ]buttons?|taster`, sw, "core.switch_kind", "push", 1),
	w(`dimmers?`, sw, "core.switch_kind", "dimmer", 1),
	w(`blind switch(es)?|jalousie(schalter|taster)|rollladen(schalter|taster)`, sw, "core.switch_kind", "blind", 1),
	w(`data outlets?|netzwerkdosen?|datendosen?|lan[- ]dosen?`, outlet, "core.outlet_kind", "data", 1),
	w(`aerial (socket|outlet)s?|tv sockets?|antennendosen?|fernsehdosen?`, outlet, "core.outlet_kind", "aerial", 1),
	w(`phone sockets?|telefondosen?`, outlet, "core.outlet_kind", "phone", 1),
	w(`detectors?|melder`, detector, "", "", 1),
	w(`smoke (detector|alarm)s?|rauch(warn)?melder`, detector, "elec.detects", "smoke", 1),
	w(`heat detectors?|(hitze|w(ä|ae)rme)melder`, detector, "elec.detects", "heat", 1),
	w(`(co|carbon monoxide) (detector|alarm)s?|(co-|kohlenmonoxid)melder`, detector, "elec.detects", "carbon_monoxide", 1),
	w(`gas detectors?|gasmelder`, detector, "elec.detects", "gas", 1),
	w(`(water|leak) detectors?|wassermelder`, detector, "elec.detects", "water", 1),
	w(`motion detectors?|bewegungsmelder`, detector, "elec.detects", "motion", 1),
	w(`radiators?|heizk(ö|oe)rper`, "hvac:radiator", "", "", 1),
	w(`lamps?|lights?|luminaires?|lampen?|leuchten?`, "elec:luminaire", "", "", 1),
	w(`recessed spotlights?|spotlights?|einbaustrahler|spots?`, "elec:spotlight", "", "", 1),
}

var numbers = map[string]int{
	"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12,
	"ein": 1, "eine": 1, "einen": 1, "zwei": 2, "drei": 3, "vier": 4, "fünf": 5, "sechs": 6, "sieben": 7, "acht": 8, "neun": 9, "zehn": 10, "elf": 11, "zwölf": 12,
}

var (
	separator = regexp.MustCompile(`\s*(?:,|;|\s\+\s|\sand\s|\sund\s|\splus\s|\ssowie\s)\s*`)
	preamble  = regexp.MustCompile(`^(?:(?:in|im)\s+)?(?:(?:the|der|dem|die|das)\s+)?`)
)

const maxDictation = 2000

// Parse reads a sentence like "kitchen: three double sockets, one double rocker". It returns nil when the sentence is
// about something else: a room in front with a colon, or at least one part that is a number and a known thing.
func Parse(text string, b *building.Building) *Proposal {
	text = strings.ToLower(strings.TrimRight(strings.TrimSpace(text), ".!"))
	if text == "" || len(text) > maxDictation {
		return nil
	}
	rooms := roomNames(b)
	room, named := "", false
	rest := text
	if before, after, ok := strings.Cut(text, ":"); ok {
		room, named, rest = rooms[preamble.ReplaceAllString(strings.TrimSpace(before), "")], true, after
	} else {
		// "in the kitchen there are …", "… in the kitchen"
		for _, name := range slices.SortedFunc(maps.Keys(rooms), func(a, b string) int { return len(b) - len(a) }) {
			at := regexp.MustCompile(`(?:^|\s)(?:in|im)\s+(?:(?:the|der|dem)\s+)?` + regexp.QuoteMeta(name) + `(?:\s+(?:there (?:are|is)|are|is|gibt es|sind|ist|haben wir|we have))?(?:\s|$)`)
			if found := at.FindStringIndex(rest); found != nil {
				room, named, rest = rooms[name], true, rest[:found[0]]+" "+rest[found[1]:]
				break
			}
		}
	}
	p := &Proposal{Entries: []building.Fitting{}, NoRoom: room == ""}
	counted := false
	for _, part := range separator.Split(strings.TrimSpace(rest), -1) {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		n, explicit := numbers[fields[0]]
		if !explicit {
			if v, err := strconv.Atoi(strings.TrimSuffix(fields[0], "x")); err == nil {
				n, explicit = v, true
			}
		}
		if explicit {
			fields = fields[1:]
		}
		name := strings.Join(fields, " ")
		i := slices.IndexFunc(vocabulary, func(v word) bool { return v.pattern.MatchString(name) })
		if i < 0 || !explicit || n < 1 || n > building.MaxCount {
			p.Unknown = append(p.Unknown, strings.TrimSpace(part))
			continue
		}
		counted = true
		v := vocabulary[i]
		f := building.Fitting{Type: v.kind, Room: room, Count: n}
		if v.gangs > 1 {
			f.Gangs = v.gangs
		}
		if v.key != "" {
			f.Props = map[string]any{v.key: v.value}
		}
		p.Entries = append(p.Entries, f)
	}
	if !counted && (!named || room == "") {
		return nil
	}
	if !counted && len(p.Unknown) > 0 {
		return nil
	}
	if len(p.Unknown) > 0 {
		p.Entries = []building.Fitting{}
	}
	return p
}

// roomNames maps every name of a room, in every language, to its id; a name that two rooms have maps to nothing.
func roomNames(b *building.Building) map[string]string {
	result := map[string]string{}
	add := func(name, id string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return
		}
		if other, ok := result[name]; ok && other != id {
			id = ""
		}
		result[name] = id
	}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			if r.Name != nil {
				add(*r.Name, r.ID)
			}
			for _, name := range r.Names {
				add(name, r.ID)
			}
			add(r.ID, r.ID)
		}
	}
	return result
}
