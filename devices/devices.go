// Package devices is the list of real devices that comes with the program: figures out of the makers' data sheets,
// each with a link and the day somebody read it. Nothing is fetched while the program runs. A building keeps a copy of
// what it uses, so a changed entry changes no building.
package devices

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/registry"
)

//go:embed catalogue
var embedded embed.FS

const (
	kindsFile = "kinds.yaml"
	maxSearch = 200 // characters of a search
	maxWords  = 10
)

// Device is an entry. What the sheet does not say is nil or empty, and stays unknown.
type Device struct {
	ID      string      `json:"id"`
	Maker   string      `json:"maker"`
	Model   string      `json:"model"`
	Kind    string      `json:"kind"` // a registered type
	Order   string      `json:"order,omitempty"`
	Retired bool        `json:"retired,omitempty"`
	Outdoor *bool       `json:"outdoor,omitempty"`
	Size    []float64   `json:"size,omitempty"`   // width, depth, height in mm
	Weight  *float64    `json:"weight,omitempty"` // kg
	Supply  *Supply     `json:"supply,omitempty"`
	Figures *canon.Node `json:"figures,omitempty"` // by kind, see schema/device.schema.json
	Sheet   string      `json:"sheet"`
	Read    string      `json:"read"`
}

// Supply is how a device gets its electricity.
type Supply struct {
	PoE   string   `json:"poe,omitempty"`
	Class *int     `json:"poe_class,omitempty"`
	Watts *float64 `json:"watts,omitempty"`
}

// Radio is what a device sends.
type Radio struct {
	// PowerIs says whether the gain still has to be added to the power (conducted) or is in it already (eirp). Empty:
	// the sheet does not say, so nobody may add them up.
	PowerIs string `json:"power_is"`
	Bands   []Band `json:"bands"`
}

// Band is what a device sends in one band: wlan_24, wlan_5, wlan_6 or thread.
type Band struct {
	Band        string   `json:"band"`
	Region      string   `json:"region"` // eu or us; empty: the sheet does not say where the figures hold
	Power       *float64 `json:"power"`  // dBm
	Gain        *float64 `json:"gain"`   // dBi
	Directional *bool    `json:"directional"`
}

// Radio returns the figures of a device that sends, for a region (eu or us). Figures for another region are left out.
// A band whose Region is empty comes too: the sheet does not say where it holds, so the caller has to say that it may
// not hold in this region.
func (d Device) Radio(region string) Radio {
	r := d.AllRadio()
	r.Bands = slices.DeleteFunc(r.Bands, func(b Band) bool { return b.Region != "" && b.Region != region })
	return r
}

// AllRadio returns the figures of all regions.
func (d Device) AllRadio() (r Radio) {
	if d.Figures == nil || d.Figures.Decode(&r) != nil {
		return Radio{}
	}
	return r
}

type file struct {
	Maker   string   `json:"maker"`
	Kind    string   `json:"kind"`
	Devices []Device `json:"devices"`
}

// List is read-only and safe for concurrent use. Do not change what its devices point to.
type List struct {
	devices []Device // by id
	words   [][]string
}

// All returns the list inside the program. It is read once, when somebody asks for it.
var All = sync.OnceValues(func() (*List, error) {
	files, err := fs.Sub(embedded, "catalogue")
	if err != nil {
		return nil, err
	}
	return Read(files)
})

// Read reads a list whose files are in order; the tests of this package see to that.
func Read(files fs.FS) (*List, error) {
	kinds, err := readKinds(files)
	if err != nil {
		return nil, err
	}
	paths, err := fs.Glob(files, "*/*.yaml")
	if err != nil {
		return nil, err
	}
	l := &List{}
	for _, name := range paths {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		root, err := canon.ParseYAML(data, name)
		if err != nil {
			return nil, err
		}
		var f file
		if err := root.Decode(&f); err != nil {
			return nil, fault.Wrap(fault.Schema, name, err)
		}
		for _, d := range f.Devices {
			d.Maker, d.Kind = f.Maker, f.Kind
			l.devices = append(l.devices, d)
		}
	}
	slices.SortFunc(l.devices, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	for _, d := range l.devices {
		text := []string{d.ID, d.Maker, d.Model, d.Order}
		if d.Outdoor != nil && *d.Outdoor {
			text = append(text, "outdoor außen draußen")
		} else if d.Outdoor != nil {
			text = append(text, "indoor innen drinnen")
		}
		l.words = append(l.words, append(split(strings.Join(text, " ")), kinds[d.Kind]...))
	}
	return l, nil
}

// readKinds returns the words by which each kind is found.
func readKinds(files fs.FS) (map[string][]string, error) {
	data, err := fs.ReadFile(files, kindsFile)
	if err != nil {
		return nil, fault.Wrap(fault.IO, kindsFile, err)
	}
	root, err := canon.ParseYAML(data, kindsFile)
	if err != nil {
		return nil, err
	}
	var list struct {
		Kinds []struct {
			Kind  string   `json:"kind"`
			Words []string `json:"words"`
		} `json:"kinds"`
	}
	if err := root.DecodeKnown(&list); err != nil {
		return nil, fault.Wrap(fault.Schema, kindsFile, err)
	}
	known, err := registry.New()
	if err != nil {
		return nil, err
	}
	result := map[string][]string{}
	for _, k := range list.Kinds {
		t, _ := known.Type(k.Kind)
		result[k.Kind] = split(strings.Join(append(k.Words, k.Kind, t.Names["en"], t.Names["de"]), " "))
	}
	return result, nil
}

// split takes a text apart into words in lower case. A plus belongs to the word: X6+ is not X6.
func split(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r != '+' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Find returns the devices that fit all words, by id. Words are those of the maker, the model, the order number and the
// kind in English and German; the beginning of a word is enough, and plurals fit. A whole id finds that device alone.
// An empty kind or text leaves nothing out.
func (l *List) Find(kind, text string) ([]Device, error) {
	if utf8.RuneCountInString(text) > maxSearch {
		return nil, fault.New(fault.Limit, "", "a search takes at most %d characters", maxSearch)
	}
	wanted := split(text)
	if len(wanted) > maxWords {
		return nil, fault.New(fault.Limit, "", "a search takes at most %d words", maxWords)
	}
	result := []Device{}
	for i, d := range l.devices {
		if kind != "" && d.Kind != kind {
			continue
		}
		if d.ID == strings.TrimSpace(text) {
			return []Device{d}, nil
		}
		missing := func(w string) bool {
			return !slices.ContainsFunc(l.words[i], func(has string) bool { return fits(w, has) })
		}
		if !slices.ContainsFunc(wanted, missing) {
			result = append(result, d)
		}
	}
	return result, nil
}

func fits(wanted, has string) bool {
	if strings.HasPrefix(has, wanted) {
		return true
	}
	rest, longer := strings.CutPrefix(wanted, has)
	return longer && len(has) > 4 && (rest == "s" || rest == "e" || rest == "en")
}
