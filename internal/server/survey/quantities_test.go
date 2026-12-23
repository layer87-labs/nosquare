package survey

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/quantity"
)

func counted(t *testing.T, p *Pool, files map[string][]byte, args string) (list quantity.List, total float64) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolQuantities, Language: "en", Args: []byte(args)})
	if err := json.Unmarshal(r.Answer, &list); err != nil {
		t.Fatal(err)
	}
	for _, l := range list.Lines {
		total += l.Count
	}
	return list, total
}

// "How many windows are on the ground floor?" The model of the example has nine there.
func TestQuantities(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	for args, want := range map[string]float64{
		`{"storey":"s-ground","kinds":["windows"]}`:    9,
		`{"storey":"Ground floor","kinds":["window"]}`: 9,
		`{"room":"r-kitchen","kinds":["windows"]}`:     2,
		`{"room":"kitchen","kinds":["windows"]}`:       2,
	} {
		list, total := counted(t, p, files, args)
		if total != want {
			t.Errorf("%s: %v, want %v: %+v", args, total, want, list.Lines)
		}
	}
	list, _ := counted(t, p, files, `{"room":"r-kitchen","kinds":["windows"]}`)
	var ids []string
	for _, l := range list.Lines {
		ids = append(ids, l.Objects...)
	}
	if len(ids) != 2 || !(ids[0] == "op-kitchen-south" || ids[1] == "op-kitchen-south") {
		t.Errorf("objects: %v", ids)
	}
	// a spelling mistake must not read as "there are none"
	for args, code := range map[string]fault.Code{`{"kinds":["windoes"]}`: fault.Usage, `{"room":"Ballroom"}`: fault.Ref, `{"storey":"s-none"}`: fault.Ref,
		`{"storey":"s-upper","room":"r-kitchen"}`: fault.Ref} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolQuantities, Args: []byte(args)}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestQuantityFiles(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	for format, start := range map[string]string{"pdf": "%PDF-", "xlsx": "PK\x03\x04", "csv": "No.,Group,Item,"} {
		_, r := asked(t, p, files, Tool{Name: ToolCounted, Language: "en", Args: []byte(`{"place":"s-ground","kind":"windows","format":"` + format + `"}`)})
		if !bytes.HasPrefix(r.Document, []byte(start)) || r.Files != nil {
			t.Errorf("%s: %.40q", format, r.Document)
		}
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolCounted, Args: []byte(`{"format":"exe"}`)}}); fault.CodeOf(err) != fault.Usage {
		t.Errorf("a format that does not exist: %v", err)
	}
}
