package survey

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

// A step at a door that comes back on a sheet: an assumption holds the floor at its storey. The preview says how little the
// model takes, and the person can let the whole floor follow.
func TestAStepOnASheetThatAnAssumptionHolds(t *testing.T) {
	p, files := patient(), example(t, "terraced-house")
	const key = "transfer|p-bath-door-j1|p-bath-door-j3"
	made, sheet := paper(t, p, files, `{"everything":true}`)
	sheets := map[string][]byte{made.ID: packed(made.Record)}
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22", By: "Bob"})
	back := func(value string) (preview ReturnedAnswer) {
		t.Helper()
		_, r := asked(t, p, files, Tool{Name: ToolReturned, Language: "en", Args: args, PDF: program.Fill(t, sheet, map[string]string{key: value}), Sheets: sheets})
		if err := json.Unmarshal(r.Answer, &preview); err != nil {
			t.Fatal(err)
		}
		return preview
	}
	if none := back("0"); len(none.Heights) != 0 {
		t.Errorf("no step: %+v", none.Heights)
	}
	preview := back("-42")
	if len(preview.Heights) != 1 {
		t.Fatalf("%+v", preview)
	}
	h := preview.Heights[0]
	if h.Key != key || *h.Value != -420 || *h.Comes < -350 || !h.Follow || h.Floor == "" || h.Label == "" {
		t.Errorf("%+v", h)
	}

	values, _ := json.Marshal(ImportArgs{Date: "2026-12-22", By: "Bob", Sheet: preview.Sheet, Entries: preview.Entries})
	step := func(follow ...string) float64 {
		t.Helper()
		_, r := asked(t, p, files, Tool{Name: ToolImport, Language: "en", Args: values, Evidence: preview.Evidence, Chosen: true, Follow: follow, Sheets: sheets})
		j := &job{Limits: usual(), Input: Input{Files: files, Tool: &Tool{Language: "en"}}}
		after, err := j.open(t.Context(), r.Files)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range after.b.Rows() {
			if o.From == "p-bath-door-j1" && o.To == "p-bath-door-j3" {
				d, _ := after.higher(o)
				return d
			}
		}
		t.Fatal("the height is not stored")
		return 0
	}
	if d := step(); d < -350 {
		t.Errorf("not ticked: %v", d)
	}
	if d := step(key); math.Abs(d+420) > 15 {
		t.Errorf("ticked: %v", d)
	}
	if d := step("transfer|p-child-door-j1|p-child-door-j3"); d < -350 {
		t.Errorf("another one ticked: %v", d)
	}
}
