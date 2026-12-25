package survey_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/survey"
)

// crooked is a house in which one of the five parts of a wall in the parlour was measured wrong.
func crooked(t *testing.T) *houses.House {
	h := houses.Example(t, "terraced-house")
	h.Add(houses.Row{"kind": "distance", "from": "p-parlour-1-j1", "to": "p-parlour-1-j2", "value": 1007, "instrument": "laser", "supersedes": "o-2026-01-10-a-0432"})
	return h
}

func catalogued(t *testing.T, h *houses.House) *survey.Catalogue {
	t.Helper()
	b, r := h.Derive()
	c, err := survey.NewCatalogue(t.Context(), b, survey.FactsFrom(b, r))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The sheet asks for at most twelve values again, but a wall it asks for has a field for each of its parts.
func TestAWallThatIsAskedForAgainIsOnTheSheetWithAllParts(t *testing.T) {
	c := catalogued(t, crooked(t))
	wall := slices.DeleteFunc(slices.Clone(c.Facts.Suspects), func(s survey.Suspect) bool { return s.Wall == nil })
	if len(wall) != 5 || wall[0].WallParts != 5 {
		t.Fatalf("%+v", c.Facts.Suspects)
	}
	var others []survey.Suspect
	for _, o := range c.Building.Observations {
		if o.Kind == observation.Distance && o.Provenance() == observation.Survey && !slices.ContainsFunc(wall, func(s survey.Suspect) bool { return s.ID == o.ID }) {
			others = append(others, survey.Suspect{ID: o.ID, Group: 1, First: true})
		}
	}
	for _, x := range []struct{ before, parts, want int }{{0, 5, 12}, {9, 5, 14}, {11, 5, 16}, {12, 0, 12}} {
		var suspects []survey.Suspect
		c.Facts.Suspects = nil
		for _, s := range others { // those that have a field of their own
			c.Facts.Suspects = []survey.Suspect{s}
			if one, err := c.Select(survey.Options{}); err == nil && len(one.Remeasure) == 1 {
				suspects = append(suspects, s)
			}
		}
		c.Facts.Suspects = slices.Concat(suspects[:x.before], wall, suspects[x.before:])
		s, err := c.Select(survey.Options{})
		if err != nil {
			t.Fatal(err)
		}
		parts := 0
		for _, r := range s.Remeasure {
			if r.Suspect.Wall != nil {
				parts++
			}
		}
		if parts != x.parts || len(s.Remeasure) != x.want {
			t.Errorf("after %d others: %d of 5 parts, %d values, want %d and %d", x.before, parts, len(s.Remeasure), x.parts, x.want)
		}
	}
}

// Somebody measures the whole wall again and finds the same. That is written down, so the same wall is not named again.
func TestAWallMeasuredAgainWithTheSameResultIsRecorded(t *testing.T) {
	h := crooked(t)
	c := catalogued(t, h)
	selection, err := c.Select(survey.Options{Rooms: []string{"r-parlour"}})
	if err != nil {
		t.Fatal(err)
	}
	var values []survey.Named
	for _, r := range selection.Remeasure {
		values = append(values, survey.Named{Name: r.Item.Key + "#" + r.Observation.ID, Entry: survey.Entry{Value: strconv.FormatFloat(r.Observation.Value[0]/10, 'f', 1, 64)}})
	}
	o := survey.ImportOptions{Date: "2026-12-20", Evidence: "sha256:first"}
	first, err := c.Import(t.Context(), h, values, o)
	if err != nil || len(first.Added) != 5 || len(first.Unchanged) != 0 {
		t.Fatalf("%+v, %v", first, err)
	}
	for _, evidence := range []string{o.Evidence, "sha256:other"} { // the same sheet once more, or a copy of it
		o.Evidence = evidence
		if second, err := catalogued(t, h).Import(t.Context(), h, values, o); err != nil || len(second.Added) != 0 || len(second.Unchanged) != 5 {
			t.Errorf("%s: %+v, %v", evidence, second, err)
		}
	}
	c = catalogued(t, h)
	for _, s := range c.Facts.Suspects {
		if s.Wall != nil {
			t.Errorf("%s: the wall is asked for once more", s.ID)
		}
	}

	// the next sheet asks for them too, and they are the same a third time
	if selection, err = c.Select(survey.Options{Rooms: []string{"r-parlour"}}); err != nil {
		t.Fatal(err)
	}
	values = nil
	for _, r := range selection.Remeasure {
		values = append(values, survey.Named{Name: r.Item.Key + "#" + r.Observation.ID, Entry: survey.Entry{Value: strconv.FormatFloat(r.Observation.Value[0]/10, 'f', 1, 64)}})
	}
	o.Evidence = "sha256:second sheet"
	if third, err := c.Import(t.Context(), h, values, o); err != nil || len(values) != 5 || len(third.Held) != 0 || len(third.Added) != 5 {
		t.Errorf("%d values: %+v, %v", len(values), third, err)
	}
	// but a value that was replaced by another one is asked about
	again := []survey.Named{{Name: "distance|p-parlour-1-j1|p-parlour-1-j2", Entry: survey.Entry{Value: "96.2"}}}
	if back, err := catalogued(t, h).Import(t.Context(), h, again, o); err != nil || len(back.Held) != 1 || back.Held[0].Reason != "was_replaced_before" {
		t.Errorf("%+v, %v", back, err)
	}
}
