package check

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// The reason stands in the middle of a sentence and has the same language.
func TestTheReasonIsInTheLanguageOfTheSentence(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	c := &checker{b: b, r: r, g: r.Geometry}
	c.unfinished("walls", fault.New(fault.Geometry, "w-x", "the boundary crosses itself"))
	var err error
	func() {
		defer fault.Recover(&err)
		panic("name of a room")
	}()
	c.unfinished("rooms", err)
	if len(c.found) != 2 || c.found[0].Defect != nil || c.found[1].Defect == nil || len(c.found[1].Defect.Stack) == 0 {
		t.Fatalf("%+v", c.found)
	}
	for i, want := range []string{"der Umriss kreuzt sich selbst", "Fehler im Programm"} {
		if german := c.found[i].In("de").Message; !strings.Contains(german, want) || strings.Contains(german, "itself") || strings.Contains(german, "defect") || strings.Contains(german, "name of a room") {
			t.Error(german)
		}
	}
	if x := (&geometry.Broken{Reason: "read from a file"}).Said().In("de"); x != "read from a file" {
		t.Error(x)
	}
}
