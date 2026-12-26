package survey

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
)

// The office is the largest example. Its pictures need no more than three quarters of what a process may have, so a larger
// building has room too.
func TestPicturesLeaveMemoryFree(t *testing.T) {
	l := usual()
	l.Memory = l.Memory / 4 * 3
	l.Timeout = time.Minute // a busy machine is no reason to fail
	p := pool(l)
	files := large(t)
	for _, args := range []string{`{}`, `{"storey":"s-level-1"}`} {
		r, err := p.Ask(t.Context(), "ada", question("v1", files, ToolShow, args, "en"))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if len(r.Pictures) != 1 || len(r.Pictures[0]) > maxPicture {
			t.Errorf("%s: %d pictures", args, len(r.Pictures))
		}
	}
}

func TestShowTheBuilding(t *testing.T) {
	l := usual()
	l.Timeout = time.Minute
	p := pool(l)
	files := example(t, "detached-house")
	ask := func(args, language string) (*Result, error) {
		return p.Ask(t.Context(), "ada", question("v1", files, ToolShow, args, language))
	}
	r, err := ask(`{"planned":"with"}`, "de")
	if err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Of      string
		Planned []struct{ ID string }
		Remarks []string
	}
	if err := json.Unmarshal(r.Answer, &seen); err != nil || seen.Of != "house" || len(seen.Planned) != 1 || !strings.Contains(strings.Join(seen.Remarks, " "), "Geplantes ist durchsichtig") {
		t.Errorf("%v %s", err, r.Answer)
	}
	without, err := ask(`{"planned":"without"}`, "de")
	if err != nil || bytes.Equal(without.Pictures[0], r.Pictures[0]) || strings.Contains(string(without.Answer), "e-solar-1") {
		t.Errorf("without the plan: %v", err)
	}
	if again, err := ask(`{}`, "de"); err != nil || !bytes.Equal(again.Pictures[0], r.Pictures[0]) {
		t.Errorf("another picture of the same: %v", err)
	}
	for args, code := range map[string]fault.Code{`{"planned":"maybe"}`: fault.Usage, `{"of":"attic"}`: fault.Usage, `{"room":"r-none"}`: fault.Ref, `[]`: fault.Usage} {
		if r, err := ask(args, "en"); r != nil || !strings.Contains(err.Error(), string(code)) {
			t.Errorf("%s: %v", args, err)
		}
	}
	// lines of which nobody knows the course are not drawn, and the picture says so
	if r, err = ask(`{"room":"r-living"}`, "en"); err != nil || !strings.Contains(string(r.Answer), "somebody came across are not in the picture") {
		t.Errorf("found lines are not named: %v", err)
	}
}
