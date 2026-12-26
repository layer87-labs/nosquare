package object

import (
	"math"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// words are the measures for people, as the page of the server calls them; "template/measure" is for one of the library
// that means something else there. Others keep the name they have in the template.
var words = map[string]i18n.Text{
	"width": i18n.M("width"), "depth": i18n.M("depth"), "height": i18n.M("height"),
	"steps/depth": i18n.M("depth with the landing"), "steps/risers": i18n.M("number of steps"), "steps/landing": i18n.M("depth of the landing"),
	"partition/width": i18n.M("thickness"), "partition/depth": i18n.M("length"),
	"shower-screen/width": i18n.M("thickness"), "shower-screen/depth": i18n.M("length"),
	"terrace-roof/height": i18n.M("height at the house"), "terrace-roof/drop": i18n.M("how much lower it is above the posts"),
	"terrace-roof/posts": i18n.M("number of posts"), "terrace-roof/rafters": i18n.M("number of rafters"),
	"terrace-roof/timber": i18n.M("thickness of the timber"), "terrace-roof/gutter": i18n.M("gutter, 1 or 0"),
}

// Word names a parameter for people.
func (t *Template) Word(param string) any {
	if text, ok := words[t.Name+"/"+param]; ok && t.library {
		return text
	}
	if text, ok := words[param]; ok {
		return text
	}
	return param
}

// Check says about sizes that somebody wants to enter whether an object can have them, and else what is possible.
func (t *Template) Check(given map[string]float64) error {
	_, err := t.sizes(given)
	return err
}

// sizes are the parameters of one object: what was given, and for the rest the usual value.
func (t *Template) sizes(given map[string]float64) (values, error) {
	v := values{}
	for _, p := range t.Params {
		v[p.Name] = p.Default
		value, ok := given[p.Name]
		if !ok {
			continue
		}
		switch {
		case p.Whole && value != math.Trunc(value):
			return nil, fault.New(fault.Usage, p.Name, "%s: %s is no whole number", t.Word(p.Name), canon.FormatNumber(value))
		case p.Min != nil && p.Max != nil && (value < *p.Min || value > *p.Max):
			low, high := canon.FormatNumber(*p.Min), canon.FormatNumber(*p.Max)
			if t.library && !p.Whole {
				return nil, fault.New(fault.Usage, p.Name, "%s: %s mm is not possible, only %s to %s mm", t.Word(p.Name), canon.FormatNumber(value), low, high)
			}
			return nil, fault.New(fault.Usage, p.Name, "%s: %s is not possible, only %s to %s", t.Word(p.Name), canon.FormatNumber(value), low, high)
		case p.Min != nil && value < *p.Min || p.Max != nil && value > *p.Max || math.IsNaN(value) || math.Abs(value) > MaxExtent:
			return nil, fault.New(fault.Usage, p.Name, "%s cannot be %s", t.Word(p.Name), canon.FormatNumber(value))
		}
		v[p.Name] = value
	}
	if t.library && t.Name == "steps" {
		return v, v.steps(given)
	}
	return v, nil
}

const (
	usualRise    = 180
	usualGoing   = 300
	usualLanding = 900
	leastLanding = 100
	leastGoing   = 50 // less than this in front of the landing is no step
)

// steps makes the usual values of what nobody entered fit to what somebody did, so that every single measure can be
// entered without the others.
func (v values) steps(given map[string]float64) error {
	has := func(name string) bool { _, ok := given[name]; return ok }
	if !has("risers") {
		v["risers"] = min(max(math.Round(v["height"]/usualRise), 2), 20)
		if has("depth") {
			landing := leastLanding * 1.0
			if has("landing") {
				landing = v["landing"]
			}
			v["risers"] = max(min(v["risers"], math.Floor((v["depth"]-landing)/leastGoing)+1), 2)
		}
	}
	treads := v["risers"] - 1
	switch {
	case !has("depth"):
		v["depth"] = min(v["landing"]+usualGoing*treads, 8000)
	case !has("landing"):
		v["landing"] = min(usualLanding, math.Floor(v["depth"]*usualLanding/1500), v["depth"]-leastGoing*treads)
	}
	if v["landing"] < leastLanding {
		return fault.New(fault.Usage, "risers", "%s steps do not fit into a depth of %s mm", canon.FormatNumber(v["risers"]), canon.FormatNumber(v["depth"]))
	}
	if v["depth"]-v["landing"] < leastGoing*treads {
		if !has("risers") {
			return fault.New(fault.Usage, "landing", "a landing of %s mm does not fit into a depth of %s mm; the depth is that of the steps and the landing together",
				canon.FormatNumber(v["landing"]), canon.FormatNumber(v["depth"]))
		}
		return fault.New(fault.Usage, "landing", "%s steps with a landing of %s mm do not fit into a depth of %s mm; the depth is that of the steps and the landing together",
			canon.FormatNumber(v["risers"]), canon.FormatNumber(v["landing"]), canon.FormatNumber(v["depth"]))
	}
	return nil
}
