package homeassistant

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
)

// State is what one object of the building does now, for the viewer. What Home Assistant does not know is Missing.
type State struct {
	ID          string   `json:"id"`
	On          *bool    `json:"on,omitempty"`
	Open        *bool    `json:"open,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"` // °C
	Target      *float64 `json:"target,omitempty"`      // °C
	Text        string   `json:"text,omitempty"`        // anything else, with its unit
	Missing     bool     `json:"missing,omitempty"`
}

// states joins several bindings of one object. A person can bind anything, so what does not fit its role is shown as
// text and never guessed.
func states(bindings []building.Binding, found map[string]entity, unit string) []State {
	index := map[string]int{}
	result := []State{}
	for _, b := range bindings {
		i, known := index[b.Target]
		if !known {
			i = len(result)
			index[b.Target] = i
			result = append(result, State{ID: b.Target})
		}
		s := &result[i]
		if e, ok := found[b.Entity]; !ok || e.State == "unavailable" || e.State == "unknown" || e.State == "" {
			s.Missing = true
		} else {
			s.read(b.Role, e, unit)
		}
	}
	return result
}

// read takes over one entity; several bindings of one object have to give the same in any order.
func (s *State) read(role string, e entity, usual string) {
	domain, _, _ := strings.Cut(e.ID, ".")
	understood := false
	unit, _ := e.Attributes.Unit.(string)
	switch domain {
	case "climate", "water_heater":
		s.Temperature, s.Target = celsius(e.Attributes.Current, usual), celsius(e.Attributes.Target, usual)
		return
	case "cover", "valve":
		switch {
		case domain == "cover" && role != "open": // a shutter in front of a window says nothing about the window
		case e.State == "open" || e.State == "opening" || e.State == "closing":
			s.Open, understood = new(true), true
		case e.State == "closed":
			s.Open, understood = new(false), true
		}
	case "light", "switch", "input_boolean", "fan", "binary_sensor":
		on := e.State == "on"
		understood = on || e.State == "off"
		switch {
		case !understood:
		case role == "open":
			s.Open = &on
		default:
			s.On = &on
		}
	default:
		scale := unit
		if role == "temperature" && unit == "" {
			scale = usual
		}
		if value := celsius(e.State, scale); value != nil && (scale == "°C" || scale == "°F") {
			s.Temperature = value
			return
		}
		s.Text = short(strings.TrimSpace(e.State + " " + unit))
		return
	}
	if !understood {
		s.Text = short(domain + ": " + e.State)
	}
}

// celsius reads a number; Home Assistant sends states as text and attributes as numbers.
func celsius(value any, unit string) *float64 {
	var number float64
	switch v := value.(type) {
	case float64:
		number = v
	case string:
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
		number = parsed
	default:
		return nil
	}
	if unit == "°F" {
		number = (number - 32) / 1.8
	}
	if math.IsNaN(number) || math.Abs(number) > 1000 {
		return nil
	}
	return new(math.Round(number*10) / 10)
}

func short(text string) string {
	const most = 60
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most-1]) + "…"
}
