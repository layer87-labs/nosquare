package check_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func TestTypicalValuesThatAreNoneAreFound(t *testing.T) {
	b, r := houses.Example(t, "terraced-house").Derive()
	b.Heat = &building.Heat{Values: []building.UValue{
		{Objects: []string{"right"}, U: 1.4, Typical: "banz-2026/2/7/1958"},
		{Objects: []string{"wrong"}, U: 0.05, Typical: "banz-2026/2/9/1949"},
		{Objects: []string{"own"}, U: 0.05},
	}}
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range found {
		if f.Rule == "typical_value_mismatch" {
			got = append(got, f.Objects...)
		}
	}
	if !slices.Equal(got, []string{"wrong"}) {
		t.Errorf("found: %v", got)
	}
}
