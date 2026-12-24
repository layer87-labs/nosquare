package survey

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
	"github.com/layer87-labs/nosquare/survey"
)

const (
	missing = "distance|p-child-1-4|p-child-1-5" // of the detached house
	living  = "distance|p-living-1|p-living-2"   // 6400 mm
)

func packed(record []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(record)
	_ = w.Close()
	return out.Bytes()
}

func paper(t *testing.T, p *Pool, files map[string][]byte, args string) (SheetAnswer, []byte) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolSheet, Language: "de", Args: []byte(args)})
	var a SheetAnswer
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(r.Document, []byte("%PDF-")) || r.Files != nil {
		t.Fatalf("%d bytes, files %v", len(r.Document), r.Files != nil)
	}
	return a, r.Document
}

func TestSheetGoesOutAndComesBack(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	all, sheet := paper(t, p, files, `{"everything":true}`)
	one, _ := paper(t, p, files, `{"everything":true,"rooms":["r-living"]}`)
	ground, _ := paper(t, p, files, `{"everything":true,"storey":"s-ground"}`)
	if !(one.Fields < ground.Fields && ground.Fields < all.Fields) {
		t.Errorf("fields: %d all, %d ground floor, %d living room", all.Fields, ground.Fields, one.Fields)
	}
	terraced := example(t, "terraced-house") // where rooms have been measured
	if some, _ := paper(t, p, terraced, `{}`); some.Fields != 16 {
		t.Errorf("%d fields are missing", some.Fields)
	}

	filled := program.Fill(t, sheet, map[string]string{missing: "38", living: "641"})
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22", By: "Bob"})
	back := Tool{Name: ToolReturned, Language: "de", Args: args, PDF: filled, Sheets: map[string][]byte{all.ID: packed(all.Record), one.ID: packed(one.Record)}}
	answer, r := asked(t, p, files, back)
	expect(t, answer, "sheet", all.ID, "handwriting", false, "accepted.0.key", living, "accepted.0.value", 6410, "accepted.0.text", "641", "accepted.0.room", "Wohnzimmer", "accepted.0.label", "Wand 3–4", "held.0.room", "Kind 1",
		"accepted.1", nil, "held.0.key", missing, "held.0.reason", "implausible", "held.1", nil)
	if n, _ := pick(answer, "accepted.0.number").(float64); n < 1 || r.Files != nil {
		t.Errorf("number %v; a preview must not change anything", n)
	}
	var preview ReturnedAnswer
	if err := json.Unmarshal(r.Answer, &preview); err != nil {
		t.Fatal(err)
	}

	take := func(keys ...string) (map[string]any, *Result) {
		entries, _ := json.Marshal(ImportArgs{Date: "2026-12-22", By: "Bob", Sheet: preview.Sheet, Entries: preview.Entries})
		return asked(t, p, files, Tool{Name: ToolImport, Args: entries, Sheets: back.Sheets, Evidence: preview.Evidence, Take: keys, Chosen: true})
	}
	answer, r = take()
	expect(t, answer, "needs_confirmation", false, "difference.observations.added", 1)
	if r.Files["sheets/"+all.ID+".json"] == nil || r.Files["sheets/"+one.ID+".json"] != nil || string(r.Files["sheets/latest"]) != all.ID+"\n" {
		t.Error("the new state needs the sheet that was used, and no other")
	}
	if rows := string(r.Files["observations/2026-12-22-sheet.jsonl"]); !strings.Contains(rows, preview.Evidence) || !strings.Contains(rows, "Bob") {
		t.Errorf("rows: %s", rows)
	}
	answer, _ = take(missing)
	expect(t, answer, "difference.observations.added", 2)
}

// Numbers mean something else on every sheet.
func TestNumbersNeedTheirSheet(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	one, _ := paper(t, p, files, `{"everything":true,"rooms":["r-living"]}`)
	two, _ := paper(t, p, files, `{"everything":true,"rooms":["r-child-1"]}`)
	call := func(sheet string, known ...SheetAnswer) error {
		records := map[string][]byte{}
		for _, k := range known {
			records[k.ID] = packed(k.Record)
		}
		args, _ := json.Marshal(ImportArgs{Date: "2026-12-22", Sheet: sheet, Entries: []ImportEntry{{Field: "1", Value: "300"}}})
		_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolImport, Args: args, Sheets: records}})
		return err
	}
	if err := call("", one, two); fault.CodeOf(err) != fault.Sheet || !strings.Contains(err.Error(), one.ID) {
		t.Errorf("two sheets, none named: %v", err)
	}
	if err := call("00000000", one, two); fault.CodeOf(err) != fault.Sheet {
		t.Errorf("unknown sheet: %v", err)
	}
	if err := call(one.ID, one, two); err != nil {
		t.Errorf("named: %v", err)
	}
	if err := call("", two); err != nil {
		t.Errorf("only one: %v", err)
	}
}

// Threat: a file that is no PDF, or one that is built to break the reader.
func TestHostilePDF(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	_, sheet := paper(t, p, files, `{"rooms":["r-living"],"everything":true}`)
	loop := "%PDF-1.4\n1 0 obj\n<</Type /Catalog /Pages 1 0 R /AcroForm <</Fields [2 0 R]>>>>\nendobj\n2 0 obj\n<</Kids [2 0 R] /T (a) /Parent 2 0 R>>\nendobj\ntrailer <</Root 1 0 R>>\n"
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22"})
	for name, data := range map[string][]byte{
		"empty": {}, "no PDF": []byte("PK\x03\x04 hello"), "cut off": sheet[:len(sheet)/3], "a loop": []byte(loop),
		"deep": []byte("%PDF-1.4\n1 0 obj\n" + strings.Repeat("[", 1_000_000)), "noise": bytes.Repeat([]byte("1 0 obj <</A 1 0 R>> "), 100_000),
	} {
		r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolReturned, Args: args, PDF: data}})
		if err != nil && fault.CodeOf(err) == "" {
			t.Errorf("%s: %v", name, err)
		}
		if r != nil && !strings.Contains(string(r.Answer), `"entries":[]`) {
			t.Errorf("%s: %.300s", name, r.Answer)
		}
	}
	_, err := p.Derive(t.Context(), "ada", Input{Files: example(t, "terraced-house"), Tool: &Tool{Name: ToolReturned, Args: args, PDF: sheet}})
	if fault.CodeOf(err) != fault.Sheet {
		t.Errorf("a sheet of another building: %v", err)
	}
}

func TestFoundLineOnASheet(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	made, sheet := paper(t, p, files, `{"everything":true,"rooms":["r-kitchen"]}`)
	filled := program.Fill(t, sheet, map[string]string{"found|r-kitchen|kind": "cable", "found|r-kitchen|wall": "2-3", "found|r-kitchen|distance": "120", "found|r-kitchen|height": "110"})
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22", By: "Bob"})
	_, r := asked(t, p, files, Tool{Name: ToolReturned, Language: "en", Args: args, PDF: filled, Sheets: map[string][]byte{made.ID: packed(made.Record)}})
	var preview ReturnedAnswer
	if err := json.Unmarshal(r.Answer, &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Held) != 0 || !slices.Equal(preview.FoundLines, []string{"cable: Kitchen, wall 2-3, 120 cm from corner 2, 110 cm above the floor"}) {
		t.Errorf("%+v", preview)
	}
	// what cannot be read is asked about with the room and a name
	filled = program.Fill(t, sheet, map[string]string{"found|r-kitchen|kind": "cable", "found|r-kitchen|wall": "1-3", "found|r-kitchen|distance": "3,20"})
	_, r = asked(t, p, files, Tool{Name: ToolReturned, Language: "en", Args: args, PDF: filled, Sheets: map[string][]byte{made.ID: packed(made.Record)}})
	if err := json.Unmarshal(r.Answer, &preview); err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, h := range preview.Held {
		held = append(held, h.Room+", "+h.Label+": "+h.Reason)
	}
	if !slices.Equal(held, []string{"Kitchen, From corner cm: unit", "Kitchen, Wall: unreadable_wall"}) {
		t.Errorf("%q", held)
	}
}

func TestSheetForThePlotComesBack(t *testing.T) {
	p, files := pool(usual()), example(t, "terraced-house") // without a plot so far
	made, sheet := paper(t, p, files, `{"outside":true}`)
	filled := program.Fill(t, sheet, map[string]string{"plot|new-1|name": "S1", "plot|new-1|1|from": "D", "plot|new-1|1": "9,06", "plot|new-1|2|from": "C", "plot|new-1|2": "9,93",
		"plot|new-2|name": "W1", "plot|new-2|1|from": "Q", "plot|new-2|1": "5", "plot|new-2|depth": "60"})
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22", By: "Bob"})
	sheets := map[string][]byte{made.ID: packed(made.Record)}
	_, r := asked(t, p, files, Tool{Name: ToolReturned, Language: "en", Args: args, PDF: filled, Sheets: sheets})
	var preview ReturnedAnswer
	if err := json.Unmarshal(r.Answer, &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Accepted) != 3 || len(preview.Held) != 1 || preview.Held[0].Reason != "unknown_point" || preview.Held[0].Doubtful() {
		t.Errorf("%+v", preview)
	}
	entries, _ := json.Marshal(ImportArgs{Date: "2026-12-22", By: "Bob", Sheet: preview.Sheet, Entries: preview.Entries})
	answer, r := asked(t, p, files, Tool{Name: ToolImport, Args: entries, Sheets: sheets, Evidence: preview.Evidence, Chosen: true})
	expect(t, answer, "difference.observations.added", 3)
	if text := string(r.Files["model/plot.yaml"]); !strings.Contains(text, "p-s1") || !strings.Contains(text, "p-w1") {
		t.Errorf("the points: %.300s", text)
	}
	var labels []string
	for _, v := range slices.Concat(preview.Accepted, preview.Held) {
		labels = append(labels, v.Label+" "+v.Text)
	}
	if got := strings.Join(labels, "; "); got != "D–S1 9,06; C–S1 9,93; W1, depth 60; W1 5" {
		t.Error(got)
	}
}

func TestDrawings(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	pages := map[string]int{}
	for _, args := range []string{`{}`, `{"storey":"s-ground"}`, `{"storey":"s-ground","furniture":true}`, `{"type":"section"}`, `{"type":"elevation"}`, `{"type":"site"}`, `{"type":"outdoor"}`, `{"type":"elevation","plot":true}`} {
		_, r := asked(t, p, files, Tool{Name: ToolDraw, Language: "de", Args: []byte(args)})
		if !bytes.HasPrefix(r.Document, []byte("%PDF-")) {
			t.Errorf("%s: %d bytes", args, len(r.Document))
		}
		pages[args] = bytes.Count(r.Document, []byte("/Type /Page "))
	}
	if pages[`{"storey":"s-ground"}`] != 1 || pages[`{}`] <= 1 || pages[`{"type":"elevation"}`] != 4 || pages[`{"type":"site"}`] != 1 || pages[`{"type":"outdoor"}`] < 3 {
		t.Errorf("pages: %v", pages)
	}
	for args, code := range map[string]fault.Code{`{"storey":"s-none"}`: fault.Ref, `{"type":"map"}`: fault.Usage} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolDraw, Args: []byte(args)}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: example(t, "terraced-house"), Tool: &Tool{Name: ToolDraw, Args: []byte(`{"type":"outdoor"}`)}}); fault.CodeOf(err) != fault.Empty {
		t.Errorf("lines outside of a house without a plot: %v", err)
	}
}

// The pictures are for a page: small, one place for every type, and nothing in them that somebody has written.
func TestPictures(t *testing.T) {
	p := pool(usual())
	for name, empty := range map[string]int{"detached-house": 0, "terraced-house": 1} { // the second has no plot
		_, r := asked(t, p, example(t, name), Tool{Name: ToolPictures, Language: "de"})
		picture := string(r.Document)
		if !strings.HasPrefix(picture, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 1500"`) || len(picture) > 400_000 {
			t.Errorf("%s: %d bytes, %.100s", name, len(picture), picture)
		}
		if rest := regexp.MustCompile(`<path d="[MLZ0-9. -]+"( (fill|stroke|stroke-width|stroke-dasharray)="[#0-9a-fA-F. ]+")*/>`).ReplaceAllString(picture, ""); strings.Count(rest, "<") != 2 {
			t.Errorf("%s: more than lines and areas: %.300s", name, rest)
		}
		var drawn [5]int
		for _, m := range regexp.MustCompile(`M[0-9.]+ ([0-9.]+)`).FindAllStringSubmatch(picture, -1) {
			y, _ := strconv.ParseFloat(m[1], 64)
			drawn[int(y/300)]++
		}
		missing := 0
		for _, n := range drawn {
			if n == 0 {
				missing++
			}
		}
		if missing != empty {
			t.Errorf("%s: lines per picture %v", name, drawn)
		}
	}
}

// sharedValue is a small PDF in which many fields have the same value.
func sharedValue(fields int, value string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n1 0 obj\n<</Type /Catalog /AcroForm <</Fields [")
	for n := range fields {
		fmt.Fprintf(&out, "<</FT /Tx /T (f%d) /V 2 0 R>>", n)
	}
	fmt.Fprintf(&out, "]>>>>\nendobj\n2 0 obj\n(%s)\nendobj\ntrailer <</Root 1 0 R>>\n", value)
	return out.Bytes()
}

// What comes out of a file must not depend on how often it repeats itself.
func TestValuesOfAPDFAreLimited(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22"})
	for name, c := range map[string]struct {
		data    []byte
		refused bool
	}{
		"one long value":  {sharedValue(1, strings.Repeat("a", 401)), true},
		"many values":     {sharedValue(1000, strings.Repeat("a", 400)), true},
		"many quotes":     {sharedValue(1000, strings.Repeat(`"`, 200)), true},
		"many fields":     {sharedValue(19_000, "1"), true},
		"as long as text": {sharedValue(3, strings.Repeat("a", 400)), false},
	} {
		r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolReturned, Args: args, PDF: c.data}})
		if c.refused && fault.CodeOf(err) != fault.Limit || !c.refused && err != nil {
			size := 0
			if r != nil {
				size = len(r.Answer)
			}
			t.Errorf("%s: %v, answer of %d bytes", name, err, size)
		}
	}
}

func TestAnswersHaveALimit(t *testing.T) {
	for name, c := range map[string]struct {
		result Result
		fits   bool
	}{
		"usual":    {Result{Answer: bytes.Repeat([]byte("a"), 1<<20), Document: make([]byte, 4<<20)}, true},
		"answer":   {Result{Answer: bytes.Repeat([]byte("a"), 1<<20+1)}, false},
		"quotes":   {Result{Answer: bytes.Repeat([]byte(`"`), 1<<19)}, false},
		"document": {Result{Document: make([]byte, 4<<20+1)}, false},
	} {
		if err := c.result.fits(); (err == nil) != c.fits {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The names of rooms are shown on a page, once for every room.
func TestLongNamesInTheOutline(t *testing.T) {
	files := example(t, "detached-house")
	name := "model/storeys/ground.yaml"
	files[name] = bytes.Replace(files[name], []byte(`name: "Living room"`), []byte(`name: "`+strings.Repeat("x", 5000)+`"`), 1)
	r, err := pool(usual()).Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolOutline, Language: "xx"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(r.Answer), "x"); n < 200 || n > 210 {
		t.Errorf("%d characters of the name are left", n)
	}
}

// What the preview shows can also be stored, however many values it holds; fields of something else end in the preview.
func TestManyValuesCanBeStored(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22"})
	_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolReturned, Args: args, PDF: sharedValue(101, "1")}})
	if fault.CodeOf(err) != fault.Limit {
		t.Errorf("fields of something else: %v", err)
	}
	entries := []ImportEntry{{Field: living, Value: "641"}}
	for n := range 1500 {
		entries = append(entries, ImportEntry{Field: fmt.Sprintf("distance|p-%d|p-%s", n, strings.Repeat("x", 60)), Value: "1"})
	}
	data, _ := json.Marshal(ImportArgs{Date: "2026-12-22", Entries: entries})
	_, r := asked(t, p, files, Tool{Name: ToolImport, Args: data, Chosen: true})
	if rows := string(r.Files["observations/2026-12-22-sheet.jsonl"]); strings.Count(rows, "\n") != 1 {
		t.Errorf("rows: %.300s", rows)
	}
}

// Copies of a building have the same id and the same names of fields, but not the same sheets.
func TestUnknownSheetIsRefused(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	made, sheet := paper(t, p, files, `{"everything":true}`)
	filled := program.Fill(t, sheet, map[string]string{living: "641"})
	args, _ := json.Marshal(ReturnedArgs{Date: "2026-12-22"})
	read := func(sheets map[string][]byte) error {
		_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolReturned, Args: args, PDF: filled, Sheets: sheets}})
		return err
	}
	if err := read(nil); fault.CodeOf(err) != fault.Sheet {
		t.Errorf("without a record: %v", err)
	}
	if err := read(map[string][]byte{"0000000a": packed([]byte("{}"))}); fault.CodeOf(err) != fault.Sheet {
		t.Errorf("with that of another sheet: %v", err)
	}
	if err := read(map[string][]byte{made.ID: packed(made.Record)}); err != nil {
		t.Errorf("with its record: %v", err)
	}
	entries, _ := json.Marshal(ImportArgs{Date: "2026-12-22", Sheet: "0000000b", Entries: []ImportEntry{{Field: living, Value: "641"}}})
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolImport, Args: entries}}); fault.CodeOf(err) != fault.Sheet {
		t.Errorf("import: %v", err)
	}
}

// Expected values and examples are printed beside the fields, never into them: an empty sheet brings no measurement.
func TestEmptySheetHoldsNoValues(t *testing.T) {
	p := pool(usual())
	for _, name := range []string{"detached-house", "terraced-house"} {
		files := example(t, name)
		made, sheet := paper(t, p, files, `{"everything":true}`)
		read, err := survey.ReadReturned("sheet.pdf", sheet)
		if err != nil || len(read.Values) != 0 {
			t.Errorf("%s: %v, values %v", name, err, read)
		}
		if bytes.Contains(sheet, []byte("/DV")) || !bytes.Contains(sheet, []byte("/FT /Tx")) || made.Fields == 0 {
			t.Errorf("%s: a field has a default value, or there are no fields", name)
		}
	}
}

func TestOutline(t *testing.T) {
	r, err := pool(usual()).Derive(t.Context(), "ada", Input{Files: example(t, "detached-house"), Tool: &Tool{Name: ToolOutline, Language: "de"}})
	if err != nil {
		t.Fatal(err)
	}
	var list []OutlineStorey
	if err := json.Unmarshal(r.Answer, &list); err != nil || len(list) != 2 || list[0].ID != "s-ground" || list[0].Name != "Erdgeschoss" || len(list[0].Rooms) == 0 {
		t.Errorf("%v %s", err, r.Answer)
	}
}
