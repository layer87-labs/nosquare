package survey

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
)

// cases are questions with every shared tool, for buildings like the examples.
var cases = map[string][]string{
	ToolStatus: {`{}`},
	ToolCheck:  {`{}`, `{"all":true}`},
	ToolNext:   {`{"count":20}`},
	ToolRead: {`{"part":"overview"}`, `{"part":"storey","id":"s-ground"}`, `{"part":"observations"}`, `{"part":"shutters"}`, `{"part":"roof_layers"}`, `{"part":"floor_layers"}`, `{"part":"floor_layers","id":"r-living/floor"}`, `{"part":"floor_layers","id":"r-kitchen/ceiling"}`, `{"part":"objects"}`, `{"part":"object","id":"r-kitchen"}`, `{"part":"object","id":"nothing"}`, `{"part":"roof"}`,
		`{"part":"overview","id":"plot"}`, `{"part":"object","id":"e-lawn"}`, `{"part":"object","id":"e-hill-bank"}`, `{"part":"object","id":"e-hill-hold"}`, `{"part":"object","id":"p-hill-rough"}`, `{"part":"observations","id":"p-hill-rough"}`},
	ToolQuantities: {`{}`, `{"kinds":["surfaces"]}`, `{"storey":"s-ground"}`},
	ToolTodo:       {`{"state":"all"}`},
	ToolBoards:     {`{}`, `{"object":"r-kitchen"}`, `{"board":"n-board"}`},
	ToolDig:        {`{"point":"A"}`, `{"point":"nowhere"}`},
	ToolLines:      {`{}`, `{"room":"r-kitchen"}`},
	ToolPlanned:    {`{}`},
	ToolHeat: {`{}`, `{"typical":"wall"}`, `{"try":[{"kind":"windows","objects":["window/A"],"u":0.9},{"kind":"outside_wall","objects":["wall/A/outside"],"thickness":140,"conductivity":0.035}]}`,
		`{"try":[{"kind":"floor_on_top","objects":["r-living/floor"],"thickness":40,"conductivity":0.04},{"kind":"ceiling_below","objects":["r-kitchen/ceiling"],"thickness":60,"conductivity":0.04}]}`,
		`{"try":[{"kind":"top_ceiling","objects":["r-kitchen/ceiling"],"thickness":160,"conductivity":0.04,"rafter_share":0.1,"rafter_conductivity":0.13},{"kind":"cellar_ceiling","objects":["r-living/floor"],"thickness":60,"conductivity":0.04}]}`},
	ToolShow:  {`{}`, `{"storey":"s-ground","planned":"without"}`, `{"room":"r-living","from":"above"}`, `{"room":"nothing"}`},
	ToolRadio: {`{}`, `{"storey":"s-ground","band":"wlan_24","at":[2000,2000],"try":[{"storey":"s-ground","x":2000,"y":2000,"height":1000,"bands":[{"band":"wlan_24","power_dbm":20,"gain_dbi":2}],"power_is":"radiated","radio_source":"data sheet"}]}`},
}

// large is the largest example, as the server stores it.
func large(t testing.TB) map[string][]byte {
	t.Helper()
	files := example(t, "office")
	maps.DeleteFunc(files, func(name string, _ []byte) bool { return strings.HasPrefix(name, "derived/") })
	return files
}

// furnished is a house with something to say for every tool.
func furnished(t testing.TB) map[string][]byte {
	t.Helper()
	files := example(t, "detached-house")
	p := pool(usual())
	for _, step := range [][2]string{
		{ToolFloorLayersForm, `{"room":"r-living","part":"floor","layers":[{"function":"finish","material":"oak","thickness":{"value":15,"source":"survey"}},{"function":"structure","material":"concrete","thickness":{"value":250,"source":"plan"}}]}`},
		{ToolFloorLayersForm, `{"room":"r-kitchen","part":"ceiling","layers":[{"function":"boards","material":"spruce","thickness":{"value":20,"source":"survey"}},{"function":"joists","material":"spruce","thickness":{"value":200,"source":"survey"},"width":{"value":80,"source":"survey"},"spacing":{"value":700,"source":"survey"}}]}`},
		{ToolWriteHeat, `{"rooms":[{"rooms":["r-living","r-kitchen"],"heated":true}],"temperatures":{"inside":20,"outside":-10,"ground":10,"unheated":5},
			"materials":[{"material":"oak","conductivity":0.18},{"material":"concrete","conductivity":2},{"material":"spruce","conductivity":0.13}]}`},
	} {
		r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: step[0], Language: "en", By: "Ada", Time: "2026-12-23T10:00:00+00:00", Args: []byte(step[1]), Confirmed: true, Via: "browser"}})
		if err != nil {
			t.Fatal(step[0], err)
		}
		files = r.Files
	}
	return files
}

// replanned is a house with a roof from the form and a plan for its layers, which takes a second computation to show.
func replanned(t *testing.T) map[string][]byte {
	t.Helper()
	p := pool(usual())
	files := lowHut(t, p)
	layers := insulated(layersNow(t, p, files, `{}`))
	layers[0].Material = "wood fibre"
	return mustLayers(t, p, files, LayersArgs{Layers: layers, Stays: RoofOutside, Plan: PlanKeep}).Files
}

// contradicting is a house in which one part of a wall was measured wrong, so that check asks for the whole wall.
func contradicting(t testing.TB) map[string][]byte {
	t.Helper()
	files := example(t, "terraced-house")
	files["observations/wrong.jsonl"] = []byte(`{"id":"o-wrong-1","kind":"distance","from":"p-parlour-1-j1","to":"p-parlour-1-j2","value":1007,"sigma":3,"instrument":"laser","source":"survey","supersedes":"o-2026-01-10-a-0432"}` + "\n")
	return files
}

func question(about string, files map[string][]byte, name, args, language string) Question {
	return Question{About: about, Tool: Tool{Name: name, Args: []byte(args), Language: language, By: "Ada", Time: "2026-12-23T10:00:00+00:00"},
		Files: func() (map[string][]byte, error) { return files, nil }, Allowed: func() error { return nil }}
}

// ends waits until nothing of the pool is in use, and says what is left behind.
func ends(t *testing.T, p *Pool) {
	t.Helper()
	left := ""
	for range 5000 {
		p.mu.Lock()
		left = fmt.Sprint(len(p.account), p.waiting, p.queued, p.fresh, len(p.young), len(p.pictures), len(p.slots))
		p.mu.Unlock()
		if left == "0 0 0 0 0 0 0" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("left behind: %s", left)
}

// inQueue waits until so many calls are in the queue.
func inQueue(t *testing.T, p *Pool, n int) {
	t.Helper()
	got := 0
	for range 5000 {
		p.mu.Lock()
		got = p.waiting
		p.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%d calls wait, want %d", got, n)
}

type outcome struct {
	result *Result
	err    error
}

// together puts questions of an account into the queue while its turn is taken, in order, and then lets them go.
func together(t *testing.T, p *Pool, account string, list ...Question) []outcome {
	t.Helper()
	release, err := p.enter(t.Context(), account)
	if err != nil {
		t.Fatal(err)
	}
	outcomes := make([]outcome, len(list))
	var calls sync.WaitGroup
	for i, q := range list {
		calls.Go(func() { outcomes[i].result, outcomes[i].err = p.Ask(t.Context(), account, q) })
		inLine(t, i+1)
	}
	release()
	calls.Wait()
	return outcomes
}

// inLine waits until so many calls wait for the turn of their account. A call counts as waiting a moment before that, and
// the next one could overtake it. Only the runtime knows who stands in line at a channel; there the first is served first.
func inLine(t *testing.T, n int) {
	t.Helper()
	got, buffer := 0, make([]byte, 4<<20)
	for range 5000 {
		got = 0
		for one := range strings.SplitSeq(string(buffer[:runtime.Stack(buffer, true)]), "\n\n") {
			lines := strings.SplitN(one, "\n", 3)
			if len(lines) == 3 && strings.Contains(lines[0], " [select") && strings.Contains(lines[1], "survey.(*Pool).wait(") {
				got++
			}
		}
		if got == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%d calls stand in line, want %d", got, n)
}

// started counts the processes of a pool: a script notes each one and hands over to a program.
func started(t *testing.T, l *Limits, script string) (count func() int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "program")
	text := "#!/bin/sh\necho x >> " + dir + "/runs\n" + strings.ReplaceAll(script, "PROGRAM", l.Program) + "\n"
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	l.Program = path
	return func() int {
		data, _ := os.ReadFile(filepath.Join(dir, "runs"))
		return bytes.Count(data, []byte("x"))
	}
}

const whole = `exec PROGRAM "$@"`

// A tool that changed the state would change the answers of all calls after it.
func TestSharedToolsLeaveTheState(t *testing.T) {
	for _, name := range shared {
		if len(cases[name]) == 0 {
			t.Errorf("no case for %s", name)
		}
	}
	houses := map[string]map[string][]byte{"detached-house": furnished(t), "terraced-house": contradicting(t), "hut": replanned(t), "hillside": hillside(t)}
	for house, files := range houses {
		j := &job{Limits: usual(), Input: Input{Tool: &Tool{}}}
		used, err := j.open(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := j.open(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(used, fresh) {
			t.Fatal("two states of the same files differ before anything was asked")
		}
		for _, name := range shared {
			for _, args := range cases[name] {
				q := question("", files, name, args, "de")
				one := &job{Limits: usual(), Input: Input{Files: files, Tool: &q.Tool}}
				if _, err := one.use(t.Context(), used.in("de")); house == "detached-house" && (err != nil) != (strings.Contains(args, `"no`) || strings.Contains(args, `"part":"object","id":"e-hill`) || strings.Contains(args, `"part":"object","id":"p-hill`)) {
					t.Errorf("%s: %s %s: %v", house, name, args, err)
				}
				if !reflect.DeepEqual(used, fresh) {
					t.Fatalf("%s: %s %s changes what others are answered from", house, name, args)
				}
			}
		}
	}
}

// Every answer is the one the call would have had by itself, in one process for all of them.
func TestAnswersTogetherAreTheSame(t *testing.T) {
	for house, files := range map[string]map[string][]byte{"detached-house": furnished(t), "terraced-house": contradicting(t), "hut": replanned(t), "hillside": hillside(t)} {
		t.Run(house, func(t *testing.T) { sameTogether(t, files) })
	}
}

func sameTogether(t *testing.T, files map[string][]byte) {
	l := usual()
	l.Timeout = 2 * time.Minute // also on a machine that is busy
	alone := pool(l)
	count := started(t, &l, whole)
	p := pool(l)
	var list []Question
	var pictures []Question // they share a process only with each other
	for i, name := range shared {
		for k, args := range cases[name] {
			q := question("v1", files, name, args, []string{"en", "de"}[(i+k)%2])
			if name == ToolShow {
				pictures = append(pictures, q)
			} else {
				list = append(list, q)
			}
		}
	}
	runs := 0
	for _, part := range slices.Concat(slices.Collect(slices.Chunk(list, 8)), slices.Collect(slices.Chunk(pictures, picturesTogether))) {
		for i, got := range together(t, p, "ada", part...) {
			tool := part[i].Tool
			want, err := alone.Derive(t.Context(), "ada", Input{Files: files, Tool: &tool})
			if !reflect.DeepEqual(got.result, want) || !reflect.DeepEqual(got.err, err) {
				t.Errorf("%s %s: together %v, alone %v, or other bytes", tool.Name, tool.Args, got.err, err)
			}
		}
		if runs++; count() != runs {
			t.Fatalf("%d processes, want %d", count(), runs)
		}
	}
	ends(t, p)
}

// The two houses above are only worth asking when they have what the newer answers speak about.
func TestTheHousesHaveSomethingToSay(t *testing.T) {
	p := pool(usual())
	for _, c := range []struct {
		files      map[string][]byte
		tool, args string
		want       []string
	}{
		{contradicting(t), ToolCheck, `{}`, []string{"diese Wand neu messen, alle Teilstücke: Parlour, von Ecke 3 bis Ecke 4"}},
		{furnished(t), ToolRead, cases[ToolRead][7], []string{`"joists"`, "Fichte"}},
		{hillside(t), ToolRead, `{"part":"object","id":"e-hill-bank"}`, []string{`"percent":50`}},
		{replanned(t), ToolRead, `{"part":"roof_layers"}`, []string{`"plan":{"effect":{`, `"work":"inside"`, `"material":"Holzfaser"`, `"recorded_material":"wood fibre"`}},
		{replanned(t), ToolRead, `{"part":"roof"}`, []string{`"planned":true`, `"simple":true`}},
		{furnished(t), ToolHeat, cases[ToolHeat][3], []string{"r-living/floor", "Alle Schichten zusammen wachsen"}},
	} {
		_, r := asked(t, p, c.files, Tool{Name: c.tool, Language: "de", Args: []byte(c.args)})
		for _, want := range c.want {
			if !strings.Contains(string(r.Answer), want) {
				t.Errorf("%s %s: no %q in %.3000s", c.tool, c.args, want, r.Answer)
			}
		}
	}
}

// Threat: an account gets an answer that was computed from the files of another one, of another connection of the same
// person, or of another version.
func TestNothingIsSharedAcross(t *testing.T) {
	house := func(name string) map[string][]byte {
		files := maps.Clone(example(t, "detached-house"))
		files["model/storeys/ground.yaml"] = bytes.ReplaceAll(files["model/storeys/ground.yaml"], []byte("Living room"), []byte(name))
		return files
	}
	l := usual()
	count := started(t, &l, whole)
	p := pool(l)
	var calls sync.WaitGroup
	asks := func(account, about, name string) {
		files := house(name)
		for range 3 {
			calls.Go(func() {
				r, err := p.Ask(t.Context(), account, question(about, files, ToolRead, `{"part":"object","id":"r-living"}`, "en"))
				if err != nil || !bytes.Contains(r.Answer, []byte(name)) || bytes.Count(r.Answer, []byte("Room of")) != bytes.Count(r.Answer, []byte(name)) {
					t.Errorf("%s asks about %s: %v, or the wrong building", account, about, err)
				}
			})
		}
	}
	// the name alone does not decide: even two accounts that name their files alike share nothing
	asks("ada", "one/v1", "Room of Ada")
	asks("ada", "one/v2", "Room of Ada, later")
	asks("ada", "other/v1", "Room of Ada, other connection")
	asks("bob", "one/v1", "Room of Bob")
	calls.Wait()
	if n := count(); n < 4 {
		t.Errorf("%d processes for 4 kinds of files", n)
	}
	ends(t, p)
}

// Threat: somebody loses access while a call waits. Rights count when the answer is there, for each call by itself.
func TestRightsAreAskedForEveryAnswer(t *testing.T) {
	files := example(t, "detached-house")
	l := usual()
	count := started(t, &l, whole)
	p := pool(l)
	gone := errors.New("no such building")
	var asked atomic.Int64
	q := func(args string, allowed error) Question {
		q := question("v1", files, ToolCheck, args, "en")
		q.Allowed = func() error { asked.Add(1); return allowed }
		return q
	}
	got := together(t, p, "ada", q(`{}`, gone), q(`{}`, nil), q(`{}`, gone), q(`[`, gone), q(`[`, nil))
	for i, want := range []error{gone, nil, gone, gone} {
		if !errors.Is(got[i].err, want) || (got[i].result != nil) != (want == nil) {
			t.Errorf("call %d: %v, %v", i, got[i].result != nil, got[i].err)
		}
	}
	if fault.CodeOf(got[4].err) != fault.Usage {
		t.Errorf("a wrong argument: %v", got[4].err)
	}
	if asked.Load() != 5 || count() != 1 {
		t.Errorf("rights were asked %d times, %d processes", asked.Load(), count())
	}
	// also for a tool that shares nothing
	alone := question("v1", files, ToolCompare, `{}`, "en")
	alone.Allowed = func() error { return gone }
	if r, err := p.Ask(t.Context(), "ada", alone); r != nil || !errors.Is(err, gone) {
		t.Errorf("a tool of its own: %v", err)
	}
	ends(t, p)
}

// The first call loads the files with its own rights and patience. When that fails, the others load them themselves.
func TestFilesThatDoNotLoad(t *testing.T) {
	files := example(t, "detached-house")
	p := pool(usual())
	broken, panics := question("v1", files, ToolStatus, `{}`, "en"), question("v1", files, ToolStatus, `{}`, "en")
	broken.Files = func() (map[string][]byte, error) { return nil, errors.New("no connection") }
	panics.Files = func() (map[string][]byte, error) { panic("the content of a building") }
	good := question("v1", files, ToolStatus, `{}`, "en")
	got := together(t, p, "ada", broken, panics, good, good)
	if fmt.Sprint(got[0].err) != "no connection" || got[1].err == nil || got[2].err != nil || got[3].err != nil {
		t.Errorf("%v, %v, %v, %v", got[0].err, got[1].err, got[2].err, got[3].err)
	}
	ends(t, p)
}

// A building that nobody can open is the same mistake for every call, in its own language.
func TestBrokenBuildingTogether(t *testing.T) {
	files := maps.Clone(example(t, "detached-house"))
	files["model/building.yaml"] = []byte("storeys: 5\n")
	l := usual()
	alone := pool(l)
	count := started(t, &l, whole)
	p := pool(l)
	list := []Question{question("v1", files, ToolStatus, `{}`, "en"), question("v1", files, ToolTodo, `{}`, "de")}
	for i, got := range together(t, p, "ada", list...) {
		if _, err := alone.Derive(t.Context(), "ada", Input{Files: files, Tool: &list[i].Tool}); err == nil || !reflect.DeepEqual(got.err, err) {
			t.Errorf("together %v, alone %v", got.err, err)
		}
	}
	if count() != 1 {
		t.Errorf("%d processes", count())
	}
	ends(t, p)
}

// Whoever goes away gets nothing and takes nothing from the others; when all are gone, so is the process.
func TestCancelledCallsAmongOthers(t *testing.T) {
	files := large(t) // takes long enough to give up in between
	l := usual()
	l.Timeout = 2 * time.Minute // also on a machine that is busy
	count := started(t, &l, `if [ "$(wc -l < "$(dirname "$0")/runs")" -eq 2 ]; then exec sleep 60; fi`+"\n"+whole)
	p := pool(l)
	release, err := p.enter(t.Context(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	impatient, giveUp := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	for i := range 6 {
		ctx := t.Context()
		if i%2 == 0 { // also the first one, which starts the process
			ctx = impatient
		}
		calls.Go(func() {
			r, err := p.Ask(ctx, "ada", question("v1", files, ToolStatus, `{}`, "en"))
			if i%2 == 0 && !errors.Is(err, context.Canceled) || i%2 == 1 && (err != nil || r == nil) {
				t.Errorf("call %d: %v", i, err)
			}
		})
		inLine(t, i+1)
	}
	release()
	runs := func(n int) {
		t.Helper()
		for range 5000 {
			if count() == n {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%d processes, want %d", count(), n)
	}
	runs(1)
	giveUp()
	calls.Wait()
	if count() != 1 {
		t.Errorf("%d processes", count())
	}
	ends(t, p)

	impatient, giveUp = context.WithCancel(t.Context())
	for range 3 {
		calls.Go(func() { _, _ = p.Ask(impatient, "ada", question("v1", files, ToolStatus, `{}`, "en")) })
	}
	runs(2)
	begin := time.Now()
	giveUp()
	calls.Wait()
	ends(t, p)
	if d := time.Since(begin); d > 30*time.Second { // the process sleeps for 60
		t.Errorf("the worker was free after %v", d)
	}
}

// A process that ends in the middle: whoever has an answer keeps it, the call it worked on runs by itself, and the rest
// go on together.
func TestProcessEndsAmongOthers(t *testing.T) {
	files := example(t, "detached-house")
	l := usual()
	l.Timeout = 2 * time.Minute // also on a machine that is busy
	// The first process is killed after two answers and the beginning of the third; the others are left alone.
	alone := pool(l)
	size := 0
	var list []Question
	for _, args := range []string{`{"part":"overview"}`, `{"part":"storey","id":"s-ground"}`, `{"part":"observations"}`, `{"part":"shutters"}`, `{"part":"objects"}`} {
		list = append(list, question("v1", files, ToolRead, args, "en"))
		if len(list) <= 2 {
			r, err := alone.Derive(t.Context(), "a", Input{Files: files, Tool: &list[len(list)-1].Tool})
			if err != nil {
				t.Fatal(err)
			}
			size += len(r.Answer)
		}
	}
	count := started(t, &l, `if [ "$(wc -l < "$(dirname "$0")/runs")" -eq 1 ]; then PROGRAM "$@" | { dd bs=1 count=`+fmt.Sprint(size+4000)+` 2>/dev/null; exec >&-; kill -9 $$; }; fi`+"\n"+whole)
	p := pool(l)
	for i, got := range together(t, p, "ada", list...) {
		want, err := alone.Derive(t.Context(), "a", Input{Files: files, Tool: &list[i].Tool})
		if got.err != nil || err != nil || !reflect.DeepEqual(got.result, want) {
			t.Errorf("call %d: %v, %v", i, got.err, err)
		}
	}
	if n := count(); n != 3 { // broken off; the rest; the one that was cut
		t.Errorf("%d processes, want 3", n)
	}
	ends(t, p)
}

// The mistake of the first call is its own.
func TestFirstCallFails(t *testing.T) {
	files := example(t, "detached-house")
	l := usual()
	count := started(t, &l, `if [ "$(wc -l < "$(dirname "$0")/runs")" -eq 1 ]; then exit 1; fi`+"\n"+whole)
	p := pool(l)
	q := question("v1", files, ToolStatus, `{}`, "en")
	got := together(t, p, "ada", q, q, q)
	if got[0].err == nil || got[1].err != nil || got[2].err != nil || count() != 2 {
		t.Errorf("%v, %v, %v, %d processes", got[0].err, got[1].err, got[2].err, count())
	}
	ends(t, p)
}

// Threat: calls that wait together get more time or memory than a run has.
func TestLimitsHoldForAllTogether(t *testing.T) {
	files := example(t, "detached-house")
	l := usual()
	l.Timeout = 300 * time.Millisecond
	count := started(t, &l, "exec sleep 300")
	p := pool(l)
	q := question("v1", files, ToolStatus, `{}`, "en")
	begin := time.Now()
	for i, got := range together(t, p, "ada", q, q) {
		if !errors.Is(got.err, ErrTimeout) {
			t.Errorf("call %d: %v", i, got.err)
		}
	}
	if d := time.Since(begin); d > time.Minute || count() != 2 {
		t.Errorf("%v, %d processes", d, count())
	}
	ends(t, p)

	l = usual()
	l.Memory = 90 << 20
	p = pool(l)
	q = question("v1", large(t), ToolStatus, `{}`, "en")
	for i, got := range together(t, p, "ada", q, q) {
		if !errors.Is(got.err, ErrMemory) {
			t.Errorf("call %d: %v", i, got.err)
		}
	}
	ends(t, p)
}

// Threat: an account that asks on and on keeps a worker. A process answers no more calls than an account may have and
// takes none in the last quarter of its time, and then others have their turn.
func TestAskingOnAndOn(t *testing.T) {
	files := example(t, "detached-house")
	l := usual()
	l.Workers = 1
	count := started(t, &l, whole)
	p := pool(l)
	ctx, stop := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	for range 8 {
		calls.Go(func() {
			for ctx.Err() == nil {
				_, _ = p.Ask(ctx, "ada", question("v1", files, ToolTodo, `{}`, "en"))
			}
		})
	}
	inQueue(t, p, 7)
	for range 2 {
		before := count()
		if _, err := p.Ask(t.Context(), "bob", question("v1", files, ToolTodo, `{}`, "en")); err != nil {
			t.Error(err)
		}
		if n := count() - before; n > 3 {
			t.Errorf("another account had to wait for %d processes", n)
		}
	}
	stop()
	calls.Wait()
	ends(t, p)
}

// BenchmarkEightQuestions is what an AI does that asks everything about a large building at once.
func BenchmarkEightQuestions(b *testing.B) {
	files := large(b)
	tools := []string{ToolStatus, ToolCheck, ToolNext, ToolRead, ToolQuantities, ToolTodo, ToolBoards, ToolLines}
	for _, way := range []string{"alone", "together"} {
		b.Run(way, func(b *testing.B) {
			p := pool(usual())
			for b.Loop() {
				var calls sync.WaitGroup
				for _, name := range tools {
					q := question("v1", files, name, `{"part":"overview"}`, "en")
					calls.Go(func() {
						var err error
						if way == "alone" {
							_, err = p.Derive(b.Context(), "ada", Input{Files: files, Tool: &q.Tool})
						} else {
							_, err = p.Ask(b.Context(), "ada", q)
						}
						if err != nil {
							b.Error(err)
						}
					})
				}
				calls.Wait()
			}
		})
	}
}
