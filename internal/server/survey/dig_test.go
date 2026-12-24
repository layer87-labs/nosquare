package survey

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func ground(t *testing.T, p *Pool, files map[string][]byte, tool, args string) (a DigAnswer) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: tool, Language: "en", Args: []byte(args)})
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if r.Files != nil {
		t.Error("a question changes the building")
	}
	return a
}

func TestWhatLiesHere(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	a := ground(t, p, files, ToolGround, `{}`)
	if a.Here != nil || !a.Site || len(a.Points) < 10 || !a.Points[0].Corner {
		t.Fatalf("%+v", a)
	}
	// at a joint of the rain water pipe
	known := ground(t, p, files, ToolDig, `{"point":"D1"}`).Here
	if known == nil || len(known.Found) == 0 || !strings.Contains(known.Notice, "not proof that the ground is free") {
		t.Fatalf("%+v", known)
	}
	for _, f := range known.Found {
		if f.Name == "" || strings.HasPrefix(f.Name, "g-") || f.KindName == "" || f.Measured && f.Depth == nil {
			t.Errorf("%+v", f)
		}
	}
	// the same place by tape from three corners
	var corners []DigPoint
	for _, x := range a.Points {
		if x.Corner {
			corners = append(corners, x)
		}
	}
	position := map[string][2]float64{}
	for _, x := range corners {
		at := ground(t, p, files, ToolDig, `{"point":"`+x.ID+`"}`).Here.At
		position[x.ID] = [2]float64{at[0], at[1]}
	}
	var from []DigFrom
	for _, x := range corners[:3] {
		q := position[x.ID]
		from = append(from, DigFrom{Point: x.Label, Distance: math.Round(math.Hypot(known.At[0]-q[0], known.At[1]-q[1]))})
	}
	args, _ := json.Marshal(DigArgs{From: from})
	measured := ground(t, p, files, ToolDig, string(args)).Here
	if d := math.Hypot(measured.At[0]-known.At[0], measured.At[1]-known.At[1]); d > 5 || !measured.Certain || len(measured.Found) != len(known.Found) {
		t.Errorf("%.0f mm off, %+v", d, measured)
	}
	// two distances fit two places
	args, _ = json.Marshal(DigArgs{From: from[:2]})
	if two := ground(t, p, files, ToolDig, string(args)); two.Here.Certain {
		t.Error("two distances are enough")
	}
	for args, code := range map[string]fault.Code{
		`{}`: fault.Usage, `{"from":[{"point":"A","distance_mm":4000}]}`: fault.Usage, `{"point":"Q9"}`: fault.Ref,
		`{"point":"D1","from":[{"point":"A","distance_mm":4000}]}`:                  fault.Usage,
		`{"point":"D1","within_mm":-1}`:                                             fault.Usage,
		`{"from":[{"point":"A","distance_mm":4000},{"point":"B","distance_mm":0}]}`: fault.Usage,
	} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolDig, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	if none := ground(t, p, example(t, "terraced-house"), ToolGround, `{}`); none.Site {
		t.Error("a house without a plot has one")
	}
}
