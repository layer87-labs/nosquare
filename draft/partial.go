package draft

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/schema"
)

// leaveOut takes out of a sheet what the schema refuses, so that the rest can be looked at in the same pass. It notes what
// cannot be judged without it, and returns false when too little is left. Such a sheet is never written.
func (d *drafter) leaveOut(sheet *canon.Node, problems fault.List) bool {
	if len(problems) >= 100 || sheet.Kind != canon.Map || text(sheet, "draft") != "1" {
		return false
	}
	for _, path := range d.paths(problems) { // unknown keys do no harm
		if n, kind := find(sheet, path); n != nil && n.Kind == canon.Map && kind != nil {
			for _, key := range append([]string{}, n.Keys...) {
				if !kind[key] {
					n.Delete(key)
				}
			}
		}
	}
	gone := map[*canon.Node]bool{}
	for _, path := range d.paths(schema.Check(schema.Draft, "", sheet, d.where)) {
		if len(path) == 0 {
			return false // a whole part is missing
		}
		switch path[0] {
		case "chains", "walls":
			n, _ := find(sheet, path[:min(2, len(path))])
			if n == nil || len(path) < 2 {
				return false
			}
			gone[n] = true
			if axis := text(n, "axis"); path[0] == "walls" {
				d.loose = true
			} else if axis == "x" || axis == "y" {
				d.vague[axis] = true
			} else {
				d.vague["x"], d.vague["y"] = true, true
			}
		case "storeys":
			storey, _ := find(sheet, path[:min(2, len(path))])
			if storey == nil || len(path) < 2 || storey.Kind != canon.Map || text(storey, "id") == "" {
				return false
			}
			d.leaveOutOf(storey, path[2:], gone)
		case "drawing":
			sheet.Set("drawing", object("number", "x", "issued", "2000-01-01"))
		case "sizes", "plaster", "tolerance":
			d.loose = true
			sheet.Delete(path[0])
		default:
			sheet.Delete(path[0])
		}
	}
	drop(sheet.Get("chains"), gone)
	drop(sheet.Get("walls"), gone)
	for _, s := range items(sheet.Get("storeys")) {
		drop(s.Get("rooms"), gone)
		drop(s.Get("openings"), gone)
	}
	for _, path := range d.paths(schema.Check(schema.Draft, "", sheet, d.where)) {
		if len(path) != 1 { // that a list has become too short is no mistake of the sheet
			return false
		}
	}
	return true
}

// leaveOutOf does the same for one storey; path begins below it.
func (d *drafter) leaveOutOf(storey *canon.Node, path []string, gone map[*canon.Node]bool) {
	id := "s-" + text(storey, "id")
	if len(path) == 0 { // only the elevation can be missing
		storey.Set("elevation", canon.NewNumber(0))
		return
	}
	list := storey.Get(path[0])
	if path[0] == "id" || list == nil {
		return
	}
	if part := path[0]; (part == "rooms" || part == "openings") && len(path) > 1 {
		n, err := strconv.Atoi(path[1])
		if err != nil || n >= len(list.Items) {
			return
		}
		gone[list.Items[n]] = true
		if part == "rooms" {
			d.unread[id] = true
			if room := text(list.Items[n], "id"); room != "" && path[len(path)-1] != "id" {
				d.unread["r-"+room] = true
			} else {
				d.nameless = true
			}
		}
		return
	}
	switch path[0] {
	case "rooms":
		d.nameless, d.unread[id] = true, true
	case "outline":
		d.unread[id] = true
	case "elevation":
		storey.Set("elevation", canon.NewNumber(0))
		return
	}
	storey.Delete(path[0])
}

func drop(list *canon.Node, gone map[*canon.Node]bool) {
	if list == nil {
		return
	}
	var kept []*canon.Node
	for _, n := range list.Items {
		if !gone[n] {
			kept = append(kept, n)
		}
	}
	list.Items = kept
}

// paths of problems that schema.Check has found, from the top of the sheet.
func (d *drafter) paths(problems fault.List) [][]string {
	var all [][]string
	for _, p := range problems {
		path, _, _ := strings.Cut(strings.TrimPrefix(p.Place, d.where+": /"), " (")
		if path == "" {
			all = append(all, nil)
		} else {
			all = append(all, strings.Split(path, "/"))
		}
	}
	return all
}

// find follows a path and also returns the keys that the object there may have.
func find(n *canon.Node, path []string) (*canon.Node, map[string]bool) {
	kind := reflect.TypeFor[sheet]()
	for _, step := range path {
		if n.Kind == canon.List {
			i, err := strconv.Atoi(step)
			if err != nil || i >= len(n.Items) || kind.Kind() != reflect.Slice {
				return nil, nil
			}
			n, kind = n.Items[i], kind.Elem()
		} else {
			field, ok := fieldOf(kind, step)
			if n = n.Get(step); n == nil || !ok {
				return nil, nil
			}
			kind = field
		}
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
	}
	if kind.Kind() != reflect.Struct {
		return n, nil
	}
	keys := map[string]bool{"draft": kind == reflect.TypeFor[sheet]()}
	for _, f := range reflect.VisibleFields(kind) {
		if key := f.Tag.Get("json"); key != "" {
			keys[key] = true
		}
	}
	return n, keys
}

func fieldOf(kind reflect.Type, key string) (reflect.Type, bool) {
	if kind.Kind() != reflect.Struct {
		return nil, false
	}
	for _, f := range reflect.VisibleFields(kind) {
		if f.Tag.Get("json") == key {
			return f.Type, true
		}
	}
	return nil, false
}
