package survey

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/storage"
)

func refusal(t *testing.T, p *Pool, files map[string][]byte, tool Tool) string {
	t.Helper()
	tool.By, tool.Time = "Ada", "2026-12-23T10:00:00+00:00"
	_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &tool})
	if err == nil {
		t.Fatalf("%s %s is not refused", tool.Name, tool.Args)
	}
	if fault.CodeOf(err) == fault.Internal {
		t.Fatalf("%s %s: %v", tool.Name, tool.Args, err)
	}
	return err.Error()
}

// patient is a pool that gives a busy machine time.
func patient() *Pool {
	limits := usual()
	limits.Timeout = 2 * time.Minute
	return pool(limits)
}

func holds(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in %q", want, text)
		}
	}
}

const (
	misplacedTable = `{"id":"e-lost","type":"core:table","object":"table","placement":{"host":{"point":"p-apple"}}}`
	table          = `{"id":"e-table","type":"core:table","object":"table","placement":{"host":{"element":"e-roof","edge":["p-roof-1","p-roof-2"]},"anchor":"p-roof-1"}}`
)

// A building that got an element on a point of the plot before that was refused stays open, other things in it can be
// changed, and the element can be taken out or put right.
func TestElementOnAPointOfThePlot(t *testing.T) {
	p := patient()
	good := example(t, "detached-house")
	position := `{"id":"o-lost-001","kind":"position","target":"e-lost","along":0,"height":0,"depth":0,"sigma":10,"source":"plan","by":"Ada","time":"2026-12-01"}` + "\n"
	stored := with(with(good, "model/elements/lost.yaml", `{"elements":[`+misplacedTable+`]}`), "observations/lost.jsonl", position)

	why := refusal(t, p, good, edits(`{"op":"add","kind":"element","values":`+misplacedTable+`}`))
	holds(t, why, "in: plot", "at: p-apple")
	if _, err := building.Load(t.Context(), storage.NewMemory(stored), building.Limits{}); err == nil {
		t.Error("the files are taken as new")
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Archive: zipped(t, "", stored)}); err == nil || fault.CodeOf(err) != fault.Ref {
		t.Errorf("an upload: %v", err)
	}

	answer, _ := asked(t, p, stored, Tool{Name: ToolCheck, Args: []byte(`{}`)})
	holds(t, fmt.Sprint(answer), "only_devices_on_points")
	_, r := asked(t, p, stored, edits(`{"op":"set","kind":"room","id":"r-living","values":{"name":"Parlour"}}`))
	if r.Files == nil {
		t.Error("nothing else can be changed")
	}
	holds(t, refusal(t, p, stored, edits(`{"op":"add","kind":"element","values":`+strings.Replace(misplacedTable, "e-lost", "e-second", 1)+`}`)), "e-second")
	_, r = asked(t, p, stored, edits(`{"op":"remove","kind":"element","id":"e-lost"}`))
	if _, err := building.Load(t.Context(), storage.NewMemory(r.Files), building.Limits{}); err != nil {
		t.Errorf("after it was removed: %v", err)
	}
	asked(t, p, stored, edits(`{"op":"set","kind":"element","id":"e-lost","values":{"placement":{"host":{"point":null,"room":"r-living","edge":["p-living-1","p-living-2"]},"anchor":"p-living-1"}}}`))
}

// A table at the edge of a roof had an empty room, and solar panels beside it ended the program.
func TestPanelsBesideAnObjectAtTheEaves(t *testing.T) {
	p := patient()
	files := with(example(t, "detached-house"), "model/elements/eaves.yaml", `{"elements":[`+table+`]}`)
	files["observations/eaves.jsonl"] = []byte(`{"id":"o-eaves-001","kind":"position","target":"e-table","along":500,"height":300,"depth":100,"sigma":10,"source":"plan","by":"Ada","time":"2026-12-01"}` + "\n")
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files}); err != nil {
		t.Fatal(err)
	}
	answer, _ := asked(t, p, files, Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: []byte(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`)})
	if n, _ := pick(answer, "panels.fields.0.count").(float64); n == 0 {
		t.Errorf("no panels: %v", pick(answer, "panels"))
	}
}

// The stack of a panic crosses the process as part of its answer and gets into the log, its value does not.
func TestStackOfAPanicIsLogged(t *testing.T) {
	var log bytes.Buffer
	p := NewPool(usual(), slog.New(slog.NewTextHandler(&log, nil)), obs.Meter{})
	var a answer
	func() {
		var err error
		func() {
			defer fault.Recover(&err)
			panic("name of a room")
		}()
		a = (&job{}).answer(nil, err)
	}()
	if len(a.Problems) == 0 || !strings.Contains(a.Stack, "answers_test.go") {
		t.Fatalf("%+v", a)
	}
	p.report(context.Background(), a)
	holds(t, log.String(), "level=ERROR", "answers_test.go")
	if strings.Contains(log.String(), "name of a room") {
		t.Error("what a panic was about can be content of a building")
	}
}
