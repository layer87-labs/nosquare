package survey

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

const (
	missing = "distance|p-child-1-4|p-child-1-5" // of the detached house
	living  = "distance|p-living-1|p-living-2"   // 6400 mm
)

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
	back := Tool{Name: ToolReturned, Language: "de", Args: args, PDF: filled, Sheets: map[string][]byte{all.ID: all.Record, one.ID: one.Record}}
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
	expect(t, answer, "needs_confirmation", false, "difference.observations.added", 1, "import.held.0.key", missing)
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
			records[k.ID] = k.Record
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

func TestDrawings(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	pages := map[string]int{}
	for _, args := range []string{`{}`, `{"storey":"s-ground"}`, `{"storey":"s-ground","furniture":true}`, `{"type":"section"}`, `{"type":"elevation"}`} {
		_, r := asked(t, p, files, Tool{Name: ToolDraw, Language: "de", Args: []byte(args)})
		if !bytes.HasPrefix(r.Document, []byte("%PDF-")) {
			t.Errorf("%s: %d bytes", args, len(r.Document))
		}
		pages[args] = bytes.Count(r.Document, []byte("/Type /Page "))
	}
	if pages[`{"storey":"s-ground"}`] != 1 || pages[`{}`] <= 1 || pages[`{"type":"elevation"}`] != 4 {
		t.Errorf("pages: %v", pages)
	}
	for args, code := range map[string]fault.Code{`{"storey":"s-none"}`: fault.Ref, `{"type":"map"}`: fault.Usage} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolDraw, Args: []byte(args)}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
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
