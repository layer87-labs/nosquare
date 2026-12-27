package survey

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

var limits = ArchiveLimits{Bytes: 10 << 20, Files: 500}

func example(t testing.TB, name string) map[string][]byte {
	t.Helper()
	root := filepath.Join("..", "..", "..", "examples", name)
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		relative, _ := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func zipped(t testing.TB, prefix string, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range Names(files) {
		f, err := w.Create(prefix + name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write(files[name])
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func tarred(t testing.TB, headers []tar.Header, content io.Reader) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for _, h := range headers {
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(w, content, h.Size); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestMain(m *testing.M) { program.Main(m) }

func pool(l Limits) *Pool { return NewPool(l, obs.NewLogger(loud{}), obs.Meter{}) }

// loud drops what is logged, but no panic of a computation: its answer looks fine when it cost only a part of a building.
type loud struct{}

func (loud) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte("panic in a computation")) {
		panic(string(line))
	}
	return len(line), nil
}

// usual are the limits of an instance on which nothing was changed.
func usual() Limits {
	l := LimitsOf(config.DefaultLimits)
	l.Program = program.Path
	return l
}

func TestUnpackKeepsOnlyTheBuilding(t *testing.T) {
	files := map[string][]byte{nosquare.ConfigFile: []byte("a"), "model/building.yaml": []byte("b"), "derived/geometry.json": []byte("forged"),
		"evidence/photo.jpg": []byte("x"), "observations/a.jsonl": []byte("{}"), "model/other.yaml": []byte("x"), "README.md": []byte("x"),
		".git/config": []byte("x"), "evidence/.DS_Store": []byte("x")}
	for _, prefix := range []string{"", "my house/"} {
		got, left, err := Unpack(zipped(t, prefix, files), limits)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 || got[nosquare.ConfigFile] == nil || got["model/building.yaml"] == nil || got["observations/a.jsonl"] == nil {
			t.Errorf("files %q", Names(got))
		}
		if want := []string{prefix + "README.md", prefix + "evidence/photo.jpg", prefix + "model/other.yaml"}; left == nil || left.Count != 3 || !slices.Equal(left.Files, want) {
			t.Errorf("left out %+v, want %q", left, want)
		}
	}
}

func TestLeftOutNamesAreHarmless(t *testing.T) {
	deep := strings.Repeat("d/", 20) + "x.txt" // as deep as it may be
	_, left, err := Unpack(zipped(t, "", map[string][]byte{nosquare.ConfigFile: nil, deep: nil, "photo\u202egnp.exe": nil}), limits)
	if err != nil || left == nil || !slices.Equal(left.Files, []string{deep, "photognp.exe"}) {
		t.Errorf("%+v %v", left, err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Threat: an upload built to exhaust the server. Each case is refused quickly and with the right code.
func TestHostileUploads(t *testing.T) {
	bomb := func(name string, size int64) []byte {
		var out bytes.Buffer
		w := zip.NewWriter(&out)
		f, _ := w.Create("nosquare.yaml")
		_, _ = f.Write([]byte("schema: 1"))
		f, _ = w.Create(name)
		_, _ = io.CopyN(f, zeros{}, size)
		_ = w.Close()
		return out.Bytes()
	}
	many := map[string][]byte{"nosquare.yaml": nil}
	for i := range 501 {
		many[fmt.Sprintf("model/storeys/%d.yaml", i)] = nil
	}
	house := func(change map[string]string) []byte {
		files := example(t, "detached-house")
		for name, content := range change {
			files[name] = []byte(content)
		}
		return zipped(t, "", files)
	}
	regular := func(name string, size int64) tar.Header {
		return tar.Header{Name: name, Size: size, Typeflag: tar.TypeReg, Mode: 0o644}
	}
	row := `{"id": "o-%d", "kind": "distance", "from": "a", "to": "b", "value": 1}` + "\n"
	for name, test := range map[string]struct {
		data []byte
		code fault.Code
	}{
		"zip bomb":             {bomb("observations/a.jsonl", 200<<20), fault.Limit},
		"tar bomb, needed":     {tarred(t, []tar.Header{regular("nosquare.yaml", 1), regular("observations/a.jsonl", 60<<20)}, zeros{}), fault.Limit},
		"tar bomb, skipped":    {tarred(t, []tar.Header{regular("nosquare.yaml", 1), regular("derived/a.bin", 100<<20)}, zeros{}), fault.Limit},
		"too many files":       {zipped(t, "", many), fault.Limit},
		"path leads out":       {zipped(t, "", map[string][]byte{"nosquare.yaml": nil, "model/../../etc/x.yaml": nil}), "E_ARCHIVE"},
		"absolute path":        {zipped(t, "", map[string][]byte{"nosquare.yaml": nil, "/etc/passwd": nil}), "E_ARCHIVE"},
		"nested too deeply":    {zipped(t, "", map[string][]byte{"nosquare.yaml": nil, strings.Repeat("d/", 21) + "x.txt": nil}), "E_ARCHIVE"},
		"no archive":           {[]byte("hello"), "E_ARCHIVE"},
		"cut off":              {house(nil)[:5000], "E_ARCHIVE"},
		"no building":          {zipped(t, "", map[string][]byte{"x.txt": nil}), fault.NoBuilding},
		"link instead of file": {tarred(t, []tar.Header{{Name: "nosquare.yaml", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}}, zeros{}), fault.NoBuilding},
		"deep YAML":            {house(map[string]string{"model/storeys/x.yaml": strings.Repeat("[", 100_000)}), fault.Parse},
		"YAML aliases":         {house(map[string]string{"model/storeys/x.yaml": "a: &a [x,x,x]\nb: [*a,*a,*a]\n"}), fault.Parse},
		"many values, YAML":    {house(map[string]string{"model/storeys/x.yaml": "a:\n" + strings.Repeat("- {a: 1}\n", 1_000_000)}), fault.Limit},
		"many values, flow":    {house(map[string]string{"model/storeys/x.yaml": "[" + strings.Repeat("1,", 4_500_000) + "1]"}), fault.Limit},
		"many values, JSON":    {house(map[string]string{"observations/x.jsonl": `{"a":[` + strings.Repeat("1,", 4_500_000) + "1]}\n"}), fault.Limit},
		"deep JSON":            {house(map[string]string{"observations/x.jsonl": strings.Repeat("[", 100_000)}), ""},
		"too many rows":        {house(map[string]string{"observations/x.jsonl": strings.Repeat(fmt.Sprintf(row, 1), 130_000)}), ""},
	} {
		t.Run(name, func(t *testing.T) {
			begin := time.Now()
			_, err := pool(usual()).Derive(t.Context(), "a", Input{Archive: test.data})
			if err == nil {
				t.Fatal("accepted")
			}
			if code := fault.CodeOf(err); !errors.Is(err, ErrTimeout) && (code == "" || test.code != "" && code != test.code) {
				t.Errorf("code %q, want %q (%.200s)", code, test.code, err)
			}
			if d := time.Since(begin); d > 13*time.Second { // the time limit and a margin
				t.Errorf("took %v", d)
			}
		})
	}
}

func TestDeriveExamples(t *testing.T) {
	for name, want := range map[string]struct{ storeys, rooms int }{"detached-house": {2, 11}, "terraced-house": {3, 12}, "office": {3, 118}} {
		begin := time.Now()
		patient := usual()
		patient.Timeout = time.Minute // a busy machine is no reason to fail
		result, err := pool(patient).Derive(t.Context(), "a", Input{Archive: zipped(t, name+"/", example(t, name))})
		if err != nil {
			t.Errorf("%s: %.500s", name, err)
			continue
		}
		t.Logf("%s: %v, %d kB geometry, %d kB preview", name, time.Since(begin).Round(time.Millisecond), len(result.Geometry)/1000, len(result.Preview)/1000)
		if s := result.Summary; s.Storeys != want.storeys || s.Rooms != want.rooms {
			t.Errorf("%s: %+v", name, s)
		}
		if !strings.HasPrefix(result.Preview, `<svg class="plan" viewBox="`) || strings.Count(result.Preview, "<") != 5 {
			t.Errorf("%s: preview %.200s", name, result.Preview)
		}
	}
}

// The largest example keeps clear of the memory a run may take: a little more in one run must not refuse it. What it takes
// differs between runs and versions of Go, so uploading has to do with 190 MB of
// the 288, and entering a plan, which needs most because it computes the building twice, with 256.
func TestOfficeHasMemoryToSpare(t *testing.T) {
	tight := usual()
	tight.Timeout, tight.Memory = time.Minute, 190<<20
	archive := zipped(t, "office/", example(t, "office"))
	for range 3 {
		if _, err := pool(tight).Derive(t.Context(), "a", Input{Archive: archive}); err != nil {
			t.Fatal(err)
		}
	}
	files, _, err := Unpack(archive, limits)
	if err != nil {
		t.Fatal(err)
	}
	tight.Memory = 256 << 20
	if tight.Memory >= usual().Memory {
		t.Errorf("nothing to spare: %d", usual().Memory)
	}
	plan := &Tool{Name: ToolPlan, Args: []byte(newAttic), Language: "en", Confirmed: true, By: "Ada", Time: "2026-12-24T03:00:00Z"}
	for range 2 {
		if _, err := pool(tight).Derive(t.Context(), "a", Input{Files: files, Tool: plan}); err != nil {
			t.Fatal(err)
		}
	}
}

// newAttic is a plan of one more storey, far above every example.
const newAttic = `{"plan":"draft: 1\ndrawing: {number: g, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, E], values: [3000]}\n  - {axis: y, marks: [S, O], values: [3000]}\nwalls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - {id: attic, elevation: 19000, rooms: [{id: box, name: Box, box: [W, S, E, O]}]}\n"}`

// Every tool that changes a building lets the geometry it had go before it computes the new one, and still says what the
// building was like before.
func TestChangesKeepOneGeometry(t *testing.T) {
	files := example(t, "detached-house")
	for _, tool := range []struct {
		name, args string
		run        func(*job, context.Context, *state) (*Result, error)
	}{
		{ToolEntry, `{"new":[{"kind":"question","text":"What now?"}]}`, (*job).entry},
		{ToolPlan, newAttic, (*job).plan},
		{ToolBoard, `{"board":"n-board","devices":[{"kind":"breaker","label":"F99","rating":16}]}`, (*job).board},
		{ToolBoardForm, `{"board":"n-board","devices":[{"kind":"breaker","label":"F99","rating":16}]}`, (*job).boardForm},
		{ToolFound, `{"spots":[{"room":"r-living","wall":"1-2","along_mm":500,"height_mm":1000}]}`, (*job).found},
		{ToolRoom, `{"storey":"s-upper","name":"New","width":3000,"depth":3000,"height":2500,"outer":300}`, (*job).room},
		{ToolEdit, `{"operations":[{"op":"set","kind":"room","id":"r-living","values":{"name":"Renamed"}}]}`, (*job).edit},
		{ToolPlanning, `{"sky":{"latitude":50}}`, (*job).planning},
	} {
		j := &job{Limits: usual(), Input: Input{Tool: &Tool{Name: tool.name, Args: []byte(tool.args), Language: "en", Confirmed: true, By: "Ada", Time: "2026-12-24T03:00:00Z"}}}
		now, err := j.open(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		before := summaryOf(now.b, now.result)
		r, err := tool.run(j, t.Context(), now)
		if err != nil {
			t.Errorf("%s: %v", tool.name, err)
			continue
		}
		if now.result != nil {
			t.Errorf("%s keeps both geometries", tool.name)
		}
		var c Change
		if err := json.Unmarshal(r.Answer, &c); err != nil || !reflect.DeepEqual(c.Before, before) {
			t.Errorf("%s: %v, before it was %+v, want %+v", tool.name, err, c.Before, before)
		}
	}
}

// Drafting loads the building two more times. In the office that is the most memory of all, so the geometry goes before;
// a plan that cannot be read shows it, because nothing is computed after it.
func TestPlanLetsTheGeometryGoBeforeDrafting(t *testing.T) {
	j := &job{Limits: usual(), Input: Input{Tool: &Tool{Name: ToolPlan, Args: []byte(`{"plan":"draft: 1"}`), Language: "en", Confirmed: true, By: "Ada", Time: "2026-12-24T03:00:00Z"}}}
	now, err := j.open(t.Context(), example(t, "detached-house"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.plan(t.Context(), now); err == nil {
		t.Fatal("the plan was read")
	}
	if now.result != nil || now.summary == nil || now.forms == nil {
		t.Error("the geometry is still there while the plan is drafted")
	}
}

func FuzzUpload(f *testing.F) {
	files := example(f, "detached-house")
	f.Add(zipped(f, "", files))
	f.Add(zipped(f, "x/", map[string][]byte{"nosquare.yaml": files["nosquare.yaml"], "model/building.yaml": files["model/building.yaml"]}))
	limits := usual()
	limits.Bytes, limits.Files = 1<<20, 50
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 {
			return
		}
		j := job{Limits: limits, Input: Input{Archive: data}} // in this process, so that the fuzzer sees what it reaches
		if a := j.run(t.Context()); a.Failure != "" {
			t.Error(a.Failure)
		} else if a.Stack != "" {
			t.Error(a.Stack)
		}
	})
}
