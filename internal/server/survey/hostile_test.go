package survey

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
)

// The buildings in this file come from a security review: each of them is a small archive that once took all memory
// of the server or kept a computation running for minutes.

type point = [2]float64

// site is a minimal building with one storey; rooms are rings of points with coordinates.
func site(rings [][]point) map[string][]byte {
	var points, rooms, rows strings.Builder
	n := 0
	for i, ring := range rings {
		var ids []string
		for j, p := range ring {
			id := fmt.Sprintf("p-%d-%d", i, j)
			ids = append(ids, `"`+id+`"`)
			fmt.Fprintf(&points, "  - {id: \"%s\", kind: \"corner\"}\n", id)
			fmt.Fprintf(&rows, `{"id":"o-c-%d","kind":"coordinate","at":"%s","value":[%g,%g],"sigma":1,"source":"plan"}`+"\n", n, id, p[0], p[1])
			n++
		}
		fmt.Fprintf(&rooms, "  - {id: \"r-%d\", name: \"R\", type: \"core:room\", lod: 1, boundary: [%s], floor: {surface: \"level\"}, ceiling: {surface: \"level\"}}\n", i, strings.Join(ids, ", "))
	}
	return map[string][]byte{
		"nosquare.yaml":        []byte("schema: 1\nnosquare: \">=0.1,<0.2\"\nlocale: \"en\"\ninstruments: {plan: {sigma: 50}}\n"),
		"model/building.yaml":  []byte("building:\n  id: \"bldg-x\"\n  name: \"X\"\n  datum: {point: \"p-0-0\", x_axis_to: \"p-0-1\", storey: \"s-g\"}\nstoreys:\n  - {id: \"s-g\", name: \"G\"}\nbuild_ups: []\n"),
		"model/storeys/g.yaml": []byte("storey: {id: \"s-g\", outline: []}\npoints:\n" + points.String() + "rooms:\n" + rooms.String() + "walls: []\nopenings: []\n"),
		"observations/a.jsonl": []byte(rows.String()),
	}
}

func squares(n int) (rings [][]point) {
	for i := range n {
		x, y := float64(i%40)*5200, float64(i/40)*4200
		rings = append(rings, []point{{x, y}, {x + 5000, y}, {x + 5000, y + 4000}, {x, y + 4000}})
	}
	return rings
}

func breaklines(n int) map[string][]byte {
	files := site(squares(1))
	ids, lines := make([]string, n), make([]string, n)
	for i := range n {
		ids[i], lines[i] = fmt.Sprintf(`"p-%d"`, i), fmt.Sprintf(`["p-%d","p-%d"]`, n-1, n-2)
	}
	files["model/storeys/g.yaml"] = []byte(strings.Replace(string(files["model/storeys/g.yaml"]), "walls: []",
		`  - {id: "r-w", name: "R", type: "core:room", lod: 1, boundary: [`+strings.Join(ids, ",")+`], floor: {surface: "level", breaklines: [`+
			strings.Join(lines, ",")+`]}, ceiling: {surface: "level"}}`+"\nwalls: []", 1))
	return files
}

// house is the smallest example with files changed.
func house(t testing.TB, name, content string) map[string][]byte {
	files := example(t, "detached-house")
	files[name] = []byte(content)
	return files
}

const (
	storey = "model/storeys/x.yaml"
	rows   = "observations/x.jsonl"
)

func manyKeys(n int) string {
	var b strings.Builder
	b.WriteString(`{"kind":"distance"`)
	for i := range n {
		fmt.Fprintf(&b, `,"%x":0`, i)
	}
	return b.String() + "}\n"
}

// Threat: a building that is small and valid enough to be computed, and then takes minutes or all memory. The limits
// on its form refuse it early.
func TestHostileBuildings(t *testing.T) {
	for name, test := range map[string]struct {
		files map[string][]byte
		text  string
	}{
		"rooms":             {site(squares(2000)), "more than 500 rooms"},
		"breaklines":        {breaklines(100_000), "more than 1000 entries"},
		"keys of a row":     {house(t, rows, manyKeys(460_000)), "more than 1000 keys"},
		"keys, YAML":        {house(t, storey, "a: "+strings.ReplaceAll(manyKeys(5000), `"kind":"distance",`, "")), "more than 1000 keys"},
		"huge numbers":      {house(t, rows, "["+strings.Repeat("1e300,", 100_000)+"0]"), "more than 1000 entries"},
		"huge numbers,YAML": {house(t, storey, "a: ["+strings.Repeat("1e300,", 100_000)+"0]"), "more than 1000 entries"},
		"many numbers":      {house(t, rows, "["+strings.Repeat("0,", 880_000)+"0]"), "more than 1000 entries"},
	} {
		t.Run(name, func(t *testing.T) {
			begin := time.Now()
			_, err := pool(usual()).Derive(t.Context(), "a", Input{Archive: zipped(t, "", test.files)})
			if fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), test.text) {
				t.Errorf("%.300v", err)
			}
			t.Log(time.Since(begin).Round(time.Millisecond))
		})
	}
}

// Threat: a building that gets past every limit on its form. The kernel ends the process, the caller gets a clear
// error, and the next account does not wait.
func TestProcessIsKilledAtItsLimits(t *testing.T) {
	open := usual() // as if nobody had thought of these buildings
	open.Rooms, open.Corners, open.Keys, open.Problems = 0, 0, 0, 0
	open.Weight, open.Number, open.Timeout, open.Workers = 1<<40, 1e308, 3*time.Second, 1
	for name, test := range map[string]struct {
		files map[string][]byte
		want  error
	}{
		"time":   {site(squares(2000)), ErrTimeout},
		"memory": {house(t, rows, "["+strings.Repeat("1e300,", 880_000)+"0]"), ErrMemory},
	} {
		t.Run(name, func(t *testing.T) {
			open := open
			if test.want == ErrMemory {
				open.Timeout = 2 * time.Minute // a slow machine must not reach the end of the time first
			}
			p := pool(open)
			begin := time.Now()
			_, err := p.Derive(t.Context(), "a", Input{Archive: zipped(t, "", test.files)})
			if !errors.Is(err, test.want) {
				t.Errorf("%.300v", err)
			}
			if d := time.Since(begin); d > open.Timeout+20*time.Second {
				t.Errorf("ended after %v", d)
			}
			begin = time.Now()
			if _, err := p.Derive(t.Context(), "b", Input{Archive: zipped(t, "", example(t, "detached-house"))}); err != nil {
				t.Errorf("the next account: %v", err)
			}
			t.Log("the next account waited", time.Since(begin).Round(time.Millisecond))
		})
	}
}

func TestProblemsAreCutAtTheSource(t *testing.T) {
	_, err := pool(usual()).Derive(t.Context(), "a", Input{Archive: zipped(t, "", house(t, rows, strings.Repeat("{}\n", 198_000)))})
	if n := len(fault.All(err)); n != 100 {
		t.Errorf("%d problems, want 100", n)
	}
	_, err = pool(usual()).Derive(t.Context(), "a", Input{Archive: zipped(t, "", house(t, storey, "x: "+strings.Repeat("y", 1<<20)))})
	if n := len(err.Error()); n > 100*2*(maxText+100) {
		t.Errorf("%d bytes of messages", n)
	}
}

// Only values the schema knows as numbers are checked. A telephone number in a note is text.
func TestNumbers(t *testing.T) {
	for name, test := range map[string]struct{ row, want string }{
		"telephone":  {`{"source":"survey","id":"o-x-1","kind":"note","note":"Heating engineer: 4915112345678901234, mornings, 1e300"}`, ""},
		"too large":  {`{"source":"survey","id":"o-x-1","kind":"dimension","target":"b-outer/masonry","param":"thickness","value":1e300,"sigma":3}`, "is too large"},
		"no number":  {`{"source":"survey","id":"o-x-1","kind":"note","note":4915112345678901234}`, "string"},
		"just right": {`{"source":"survey","id":"o-x-1","kind":"note","note":"1e300"}`, ""},
	} {
		_, err := pool(usual()).Derive(t.Context(), "a", Input{Archive: zipped(t, "", house(t, rows, test.row+"\n"))})
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: %.300v", name, err)
		}
	}
}

// Threat: whoever takes over the process that computes finds the password of the database there.
func TestProcessGetsNothingOfTheServer(t *testing.T) {
	t.Setenv("NOSQUARE_DATABASE_URL", "postgres://secret")
	secret, err := os.Open("/etc/hostname") // a file the server has open
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = secret.Close() }()
	dir := t.TempDir()
	spy := filepath.Join(dir, "spy")
	script := "#!/bin/sh\n/usr/bin/env > " + dir + "/env\n/bin/ls -l /proc/self/fd > " + dir + "/fd\necho \"$@\" > " + dir + "/args\n"
	if err := os.WriteFile(spy, []byte(script), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	l := usual()
	l.Program = spy
	if _, err := pool(l).Derive(t.Context(), "a", Input{Archive: []byte("x")}); err == nil {
		t.Error("a program without an answer is no error")
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if env := read("env"); strings.Contains(env, "NOSQUARE") || strings.Contains(env, "HOME=") {
		t.Errorf("environment: %s", env)
	}
	if fd := read("fd"); strings.Contains(fd, "hostname") || strings.Contains(fd, "socket") {
		t.Errorf("open files: %s", fd)
	}
	if args := read("args"); args != "compute 301989888 21\n" {
		t.Errorf("arguments: %q", args)
	}
}

func TestQueue(t *testing.T) {
	l := usual()
	l.Workers, l.Queue, l.Wait = 1, 2, time.Second
	p := pool(l)
	release, err := p.enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 2)
	for _, account := range []string{"b", "c"} {
		go func() { _, err := p.enter(t.Context(), account); waiting <- err }()
	}
	for { // until both stand in the queue
		p.mu.Lock()
		n := p.waiting
		p.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	begin := time.Now()
	if _, err := p.enter(t.Context(), "d"); !errors.Is(err, ErrBusy) || time.Since(begin) >= l.Wait {
		t.Errorf("full queue: %v", err)
	}
	if err := errors.Join(<-waiting, <-waiting); !errors.Is(err, ErrBusy) {
		t.Errorf("waited too long: %v", err)
	}
	release()
	if release, err = p.enter(t.Context(), "e"); err != nil {
		t.Fatal(err)
	}
	release()
	if len(p.account) != 0 || p.waiting != 0 {
		t.Errorf("left behind: %v, %d", p.account, p.waiting)
	}
}

// One account has one computation at a time, however many workers are free.
func TestOneRunPerAccount(t *testing.T) {
	l := usual()
	l.Workers, l.Wait = 2, 50*time.Millisecond
	p := pool(l)
	release, err := p.enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := p.enter(t.Context(), "a"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second run of the same account: %v", err)
	}
	other, err := p.enter(t.Context(), "b")
	if err != nil {
		t.Fatalf("another account: %v", err)
	}
	other()
}

// Threat: accounts that anybody can make keep all workers busy.
func TestNewcomersLeaveAWorker(t *testing.T) {
	l := usual()
	l.Workers, l.Queue, l.Wait = 2, 4, 100*time.Millisecond
	p := pool(l)
	young := AsNewcomer(t.Context())
	first, err := p.enter(young, "a")
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 6)
	for _, account := range []string{"b", "c", "d", "e", "f", "g"} {
		go func() { _, err := p.enter(young, account); waiting <- err }()
	}
	old, err := p.enter(t.Context(), "old")
	if err != nil {
		t.Fatalf("no worker for an old account: %v", err)
	}
	for range 6 {
		if err := <-waiting; !errors.Is(err, ErrBusy) {
			t.Errorf("a second newcomer: %v", err)
		}
	}
	first()
	old()
	if len(p.account) != 0 || p.waiting != 0 || p.queued != 0 || p.fresh != 0 || len(p.young) != 0 || len(p.slots) != 0 {
		t.Error("something is left behind")
	}
}

// Threat: a few new accounts with many calls each use up the places for second calls.
func TestNewcomersLeaveSecondCalls(t *testing.T) {
	l := usual()
	l.Workers, l.Queue, l.Wait = 2, 16, 10*time.Second
	p := pool(l)
	ctx, stop := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	asked := 0
	var refused atomic.Int64
	// Who gets a worker has it before the others come: until then its call waits too and takes a place from them.
	start := func(ctx context.Context, account string) {
		release, err := p.enter(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		calls.Go(func() { <-ctx.Done(); release() })
	}
	enter := func(ctx context.Context, account string) {
		asked++
		calls.Go(func() {
			if release, err := p.enter(ctx, account); err == nil {
				release()
			} else if errors.Is(err, ErrBusy) {
				refused.Add(1)
			}
		})
	}
	// waiting is how many wait once every call is either refused or in the queue
	waiting := func() int {
		for end := time.Now().Add(l.Wait / 2); ; time.Sleep(time.Millisecond) {
			p.mu.Lock()
			n := p.waiting
			p.mu.Unlock()
			out := int(refused.Load())
			if n+out == asked {
				return n
			}
			if time.Now().After(end) {
				t.Fatalf("%d calls wait and %d are refused, of %d", n, out, asked)
			}
		}
	}
	young := []string{"a", "b", "c", "d"}
	start(AsNewcomer(ctx), young[0])
	for _, account := range young[1:] { // the first call of an account always finds a place
		enter(AsNewcomer(ctx), account)
	}
	if n := waiting(); n != 3 {
		t.Errorf("%d accounts wait, want 3", n)
	}
	for _, account := range young {
		for range 8 {
			enter(AsNewcomer(ctx), account)
		}
	}
	before := waiting()
	start(ctx, "old")
	for range 9 { // one more than an account may have
		enter(ctx, "old")
	}
	if after := waiting(); before != l.Queue || after != before+8 {
		t.Errorf("%d calls of newcomers wait, want %d, and %d of an old account, want 8", before, l.Queue, after-before)
	}
	stop()
	calls.Wait()
	if len(p.account) != 0 || p.waiting != 0 || p.queued != 0 || p.fresh != 0 {
		t.Error("something is left behind")
	}
}

// An AI asks several things at once. All of it is answered in turn, and what waits for one account does not hold up others.
func TestManyCallsOfOneAccount(t *testing.T) {
	l := usual()
	l.Workers, l.Queue, l.Wait = 1, 4, 10*time.Second
	p := pool(l)
	release, err := p.enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	waiting := func(n int) {
		t.Helper()
		for range 5000 {
			p.mu.Lock()
			got := p.waiting
			p.mu.Unlock()
			if got == n {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("there are not %d calls waiting", n)
	}
	order := make(chan string, 9)
	call := func(ctx context.Context, account string) {
		release, err := p.enter(ctx, account)
		if err != nil {
			order <- account + ": " + err.Error()
			return
		}
		order <- account
		release()
	}
	impatient, giveUp := context.WithCancel(t.Context())
	go call(impatient, "a")
	waiting(1)
	for range 7 {
		go call(t.Context(), "a")
	}
	waiting(8)
	if _, err := p.enter(t.Context(), "a"); !errors.Is(err, ErrBusy) {
		t.Errorf("a tenth call: %v", err)
	}
	go call(t.Context(), "b")
	waiting(9)
	if _, err := p.enter(t.Context(), "b"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second call of another account, with twice the queue waiting: %v", err)
	}
	giveUp()
	if got := <-order; got != "a: context canceled" {
		t.Errorf("a call that was given up: %q", got)
	}
	waiting(8)
	release()
	var got []string
	for range 8 {
		got = append(got, <-order)
	}
	if want := []string{"b", "a", "a", "a", "a", "a", "a", "a"}; !slices.Equal(got, want) {
		t.Errorf("order %q, want %q", got, want)
	}
	waiting(0)
}

func TestCallerGoesAway(t *testing.T) {
	l := usual()
	l.Rooms, l.Timeout = 0, 5*time.Minute
	p := pool(l)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := p.Derive(ctx, "a", Input{Archive: zipped(t, "", site(squares(2000)))}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if d := time.Since(begin); d > time.Minute || len(p.slots) != 0 {
		t.Errorf("the slot was free after %v", d)
	}
}

func TestAddition(t *testing.T) {
	files := maps.Clone(example(t, "detached-house"))
	delete(files, "derived/geometry.json")
	delete(files, "derived/report.json")
	p := pool(usual())
	before, err := p.Derive(t.Context(), "a", Input{Files: files})
	if err != nil || before.Files != nil || !json.Valid(before.Report) {
		t.Fatalf("%v, %d files", err, len(before.Files))
	}
	_, err = p.Derive(t.Context(), "a", Input{Files: files, Add: &Addition{Session: "2026-02-01-x", Rows: []byte(`[{"kind":"distance"}]`), Geometry: gzipped(before.Geometry)}})
	if fault.CodeOf(err) != fault.Schema {
		t.Errorf("a broken row: %v", err)
	}
	_, err = p.Derive(t.Context(), "a", Input{Files: files, Add: &Addition{Session: "2026-02-01-x", Rows: []byte("[" + strings.Repeat("0,", 1_100_000) + "0]"), Geometry: gzipped(before.Geometry)}})
	if fault.CodeOf(err) != fault.Limit {
		t.Errorf("too many values: %v", err)
	}
}

func gzipped(data []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(data)
	_ = w.Close()
	return out.Bytes()
}

// Nothing large waits in the queue: the input is loaded when it is its turn.
func TestInputIsLoadedLate(t *testing.T) {
	l := usual()
	l.Workers, l.Wait = 1, 50*time.Millisecond
	p := pool(l)
	release, err := p.enter(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	loaded := false
	if _, err := p.DeriveFrom(t.Context(), "b", func() (Input, error) { loaded = true; return Input{}, nil }); !errors.Is(err, ErrBusy) || loaded {
		t.Errorf("%v, loaded %v", err, loaded)
	}
}

// Threat: a few lines that place an object with as many solids as a template may have, hundreds of times.
func TestManyDetailedObjects(t *testing.T) {
	for _, count := range []int{150, 900} {
		files := example(t, "detached-house")
		files["model/objects/comb.yaml"] = []byte(`object: {name: "Comb", type: "a:comb"}
params: [{name: "width", default: 1000}, {name: "depth", default: 100}, {name: "height", default: 100}]
parts: [{name: "tooth", shape: "cylinder", radius: 1, length: "height", repeat: [{count: 990, span: ["width - 4", 0, 0]}]}]
`)
		elements, observed := "elements:\n", ""
		for i := range count {
			elements += fmt.Sprintf(`  - {id: "e-comb-%d", type: "a:comb", object: "comb", placement: {host: {room: "r-living", edge: ["p-living-1", "p-living-2"]}, anchor: "p-living-1", align: "side"}}`+"\n", i)
			observed += fmt.Sprintf(`{"id": "o-comb-%d", "kind": "position", "target": "e-comb-%d", "along": 500, "height": 0, "depth": 0, "sigma": 10, "source": "plan"}`+"\n", i, i)
		}
		files["model/elements/combs.yaml"], files["observations/combs.jsonl"] = []byte(elements), []byte(observed)
		p := pool(usual())
		begin := time.Now()
		_, err := p.Derive(t.Context(), "a", Input{Files: files})
		took := time.Since(begin)
		t.Logf("%d objects: %.200v after %v", count, err, took.Round(time.Millisecond))
		if fault.CodeOf(err) != fault.Limit && !errors.Is(err, ErrTimeout) && !errors.Is(err, ErrMemory) {
			t.Errorf("%d objects: %.300v", count, err)
		}
		if _, err := p.Derive(t.Context(), "b", Input{Files: example(t, "detached-house")}); err != nil {
			t.Errorf("the next account: %v", err)
		}
	}
}

// Threat: rows that are few enough for themselves make a building that nobody can open any more.
func TestAdditionIsWeighedWithTheBuilding(t *testing.T) {
	files := maps.Clone(example(t, "detached-house"))
	before, err := pool(usual()).Derive(t.Context(), "a", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	row := `{"kind":"note","note":"look at the corner"}`
	add := func(limits Limits) (*Result, error) {
		return pool(limits).Derive(t.Context(), "a", Input{Files: files, Add: &Addition{Session: "2026-02-01-x", Rows: []byte("[" + row + "," + row + "]"), By: "Ada", Time: "2026-02-01T10:00:00+00:00", Geometry: gzipped(before.Geometry)}})
	}
	r, err := add(usual())
	if err != nil {
		t.Fatal(err)
	}
	limits := usual()
	limits.Weight = weight(r.Files)
	if _, err := add(limits); err != nil {
		t.Errorf("the building is just small enough: %v", err)
	}
	if limits.Weight--; limits.Weight < weight(files) {
		t.Fatal("the building is too large without the rows")
	}
	if _, err := add(limits); fault.CodeOf(err) != fault.Limit {
		t.Errorf("a building that nobody can open: %v", err)
	}
}
