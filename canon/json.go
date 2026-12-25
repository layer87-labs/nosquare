package canon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/fault"
)

// jsonWidth keeps one point or device on one line; a third of a large building would be indentation otherwise.
const jsonWidth = 400

// ParseJSON reads one JSON value and remembers the order of keys.
func ParseJSON(data []byte, place string) (*Node, error) {
	if !utf8.Valid(data) {
		return nil, fault.New(fault.Parse, place, "is not UTF-8")
	}
	if !json.Valid(data) {
		return nil, fault.New(fault.Parse, place, "%s", syntaxError(data))
	}
	p := jsonParser{data: data}
	node, err := p.value(0)
	if err != nil {
		var problem *fault.Error
		if errors.As(err, &problem) {
			problem.Place = place
		}
		return nil, err
	}
	return node, nil
}

func syntaxError(data []byte) string {
	var ignored any
	if err := json.Unmarshal(data, &ignored); err != nil {
		return err.Error()
	}
	return "invalid JSON"
}

// jsonParser walks over text that json.Valid has accepted, so it does not check the syntax again.
type jsonParser struct {
	data []byte
	at   int
}

func (p *jsonParser) next() byte {
	for {
		switch c := p.data[p.at]; c {
		case ' ', '\t', '\n', '\r', ',', ':':
			p.at++
		default:
			return c
		}
	}
}

func (p *jsonParser) value(depth int) (*Node, error) {
	if depth > maxDepth {
		return nil, fault.New(fault.Limit, "", "nested deeper than %d levels", maxDepth)
	}
	switch p.next() {
	case '{':
		p.at++
		node := &Node{Kind: Map}
		var seen map[string]bool
		for p.next() != '}' {
			key := p.text()
			if len(node.Keys) == 16 {
				seen = make(map[string]bool)
				for _, k := range node.Keys {
					seen[k] = true
				}
			}
			if seen[key] || seen == nil && slices.Contains(node.Keys, key) {
				return nil, fault.New(fault.Parse, "", "duplicate key %q", key)
			}
			if seen != nil {
				seen[key] = true
			}
			item, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			node.Keys, node.Items = append(node.Keys, key), append(node.Items, item)
		}
		p.at++
		return node, nil
	case '[':
		p.at++
		node := &Node{Kind: List}
		for p.next() != ']' {
			item, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			node.Items = append(node.Items, item)
		}
		p.at++
		return node, nil
	case '"':
		return NewString(p.text()), nil
	case 't':
		p.at += 4
		return &Node{Kind: Bool, Text: "true"}, nil
	case 'f':
		p.at += 5
		return &Node{Kind: Bool, Text: "false"}, nil
	case 'n':
		p.at += 4
		return &Node{}, nil
	default:
		start := p.at
		for p.at < len(p.data) && strings.IndexByte("+-.eE0123456789", p.data[p.at]) >= 0 {
			p.at++
		}
		number, err := canonicalNumber(string(p.data[start:p.at]))
		if err != nil {
			return nil, fault.New(fault.Parse, "", "%s", err.Error())
		}
		return &Node{Kind: Number, Text: number}, nil
	}
}

func (p *jsonParser) text() string {
	p.next()
	start := p.at
	p.at++
	escaped := false
	for p.data[p.at] != '"' {
		if p.data[p.at] == '\\' {
			escaped = true
			p.at++
		}
		p.at++
	}
	p.at++
	if !escaped {
		return string(p.data[start+1 : p.at-1])
	}
	var s string
	_ = json.Unmarshal(p.data[start:p.at], &s) // valid by the check in ParseJSON
	return s
}

// ParseJSONL reads one JSON value per line; empty lines are skipped. Line i of the file belongs to lines[i].
func ParseJSONL(data []byte, place string) (nodes []*Node, lines []int, err error) {
	number := 0
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		number++
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		node, err := ParseJSON(line, fmt.Sprintf("%s:%d", place, number))
		if err != nil {
			return nil, nil, err
		}
		nodes, lines = append(nodes, node), append(lines, number)
	}
	return nodes, lines, nil
}

// JSONL writes one value per line.
func JSONL(nodes []*Node) []byte {
	var out []byte
	for _, n := range nodes {
		out = append(n.appendFlow(out, jsonStyle), '\n')
	}
	return out
}

// JSON writes derived files: sorted keys, numbers in canonical form, and a value of up to 400 characters stays on
// one line, so that a diff shows single objects. It takes structs with json tags, maps with text keys, slices and
// Nodes, and fails on numbers that are not finite. A nil slice is written as [], unless the field is
// tagged `canon:"nullable"`: then it is null.
func JSON(value any) ([]byte, error) {
	w := jsonWriter{}
	if err := w.emit(reflect.ValueOf(value), 0); err != nil {
		return nil, err
	}
	return append(w.out, '\n'), nil
}

type jsonWriter struct{ out []byte }

var errTooLong = errors.New("too long for one line")

func (w *jsonWriter) emit(v reflect.Value, indent int) error {
	start := len(w.out)
	// characters, not bytes, count; a limit in bytes only serves to give up early
	err := w.compact(v, start+4*jsonWidth)
	if err == nil && utf8.RuneCount(w.out[start:])+indent <= jsonWidth {
		return nil
	}
	if err != nil && !errors.Is(err, errTooLong) {
		return err
	}
	w.out = w.out[:start]
	v = settle(v)
	keys, items, open := children(v)
	if open == 0 {
		return w.compact(v, math.MaxInt)
	}
	w.out = append(w.out, open, '\n')
	pad := strings.Repeat(" ", indent+1)
	for i, item := range items {
		if i > 0 {
			w.out = append(w.out, ",\n"...)
		}
		w.out = append(w.out, pad...)
		if open == '{' {
			w.out = append(appendString(w.out, keys[i], jsonStyle), ": "...)
		}
		if err := w.emit(item, indent+1); err != nil {
			return err
		}
	}
	w.out = append(w.out, '\n')
	w.out = append(w.out, pad[1:]...)
	w.out = append(w.out, open+2) // both closing brackets follow their opening one in ASCII at a distance of two
	return nil
}

func (w *jsonWriter) compact(v reflect.Value, limit int) error {
	if len(w.out) > limit {
		return errTooLong
	}
	v = settle(v)
	if !v.IsValid() {
		w.out = append(w.out, "null"...)
		return nil
	}
	switch v.Kind() {
	case reflect.Bool:
		w.out = fmt.Appendf(w.out, "%t", v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		w.out = fmt.Appendf(w.out, "%d", v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		w.out = fmt.Appendf(w.out, "%d", v.Uint())
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fault.New(fault.Geometry, "", "result contains a number that is not finite")
		}
		w.out = appendNumber(w.out, f)
	case reflect.String:
		if n, ok := v.Interface().(json.Number); ok {
			w.out = append(w.out, n...)
			return nil
		}
		w.out = appendString(w.out, v.String(), jsonStyle)
	default:
		keys, items, open := children(v)
		if open == 0 {
			return fmt.Errorf("canon: cannot write a %s as JSON", v.Type())
		}
		w.out = append(w.out, open)
		for i, item := range items {
			if i > 0 {
				w.out = append(w.out, ", "...)
			}
			if open == '{' {
				w.out = append(appendString(w.out, keys[i], jsonStyle), ": "...)
			}
			if err := w.compact(item, limit); err != nil {
				return err
			}
		}
		w.out = append(w.out, open+2)
	}
	return nil
}

// settle follows pointers and interfaces and turns a Node into plain values; nil becomes the invalid Value.
func settle(v reflect.Value) reflect.Value {
	for v.IsValid() {
		if v.Type() == reflect.TypeFor[*Node]() && !v.IsNil() {
			v = reflect.ValueOf(v.Interface().(*Node).Any())
			continue
		}
		if k := v.Kind(); k != reflect.Pointer && k != reflect.Interface {
			return v
		}
		v = v.Elem()
	}
	return v
}

// children lists what is inside a container in writing order; open is 0 for anything that is not a container.
func children(v reflect.Value) (keys []string, items []reflect.Value, open byte) {
	if !v.IsValid() {
		return nil, nil, 0
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		items = make([]reflect.Value, v.Len())
		for i := range items {
			items[i] = v.Index(i)
		}
		return nil, items, '['
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return nil, nil, 0
		}
		found := v.MapKeys()
		slices.SortFunc(found, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for _, k := range found {
			keys, items = append(keys, k.String()), append(items, v.MapIndex(k))
		}
		return keys, items, '{'
	case reflect.Struct:
		for _, f := range fieldsOf(v.Type()) {
			field, err := v.FieldByIndexErr(f.index)
			if err != nil { // in a struct that is embedded by a pointer to nothing: left out, as encoding/json does
				continue
			}
			if f.omitEmpty && isEmpty(field) {
				continue
			}
			if f.nullable && field.IsNil() {
				field = reflect.Value{}
			}
			keys, items = append(keys, f.name), append(items, field)
		}
		return keys, items, '{'
	default:
		return nil, nil, 0
	}
}

func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Slice, reflect.Map, reflect.String, reflect.Array:
		return v.Len() == 0
	default:
		return v.IsZero()
	}
}

type field struct {
	name      string
	index     []int
	omitEmpty bool
	nullable  bool
}

var fieldCache sync.Map // reflect.Type -> []field, sorted by name

func fieldsOf(t reflect.Type) []field {
	if cached, ok := fieldCache.Load(t); ok {
		return cached.([]field)
	}
	var fields []field
	for _, f := range reflect.VisibleFields(t) {
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || f.Anonymous && name == "" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, field{name, f.Index, strings.Contains(options, "omitempty"), f.Tag.Get("canon") == "nullable"})
	}
	slices.SortFunc(fields, func(a, b field) int { return strings.Compare(a.name, b.name) })
	fieldCache.Store(t, fields)
	return fields
}
