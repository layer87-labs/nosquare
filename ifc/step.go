package ifc

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ref is the number of an entity in the file, zero for none.
type ref int

// enum is a word such as ELEMENT, written between dots.
type enum string

// typed is a value with the name of its type, where a place takes several types.
type typed struct {
	name  string
	value any
}

// derived is an attribute that follows from the others.
type derived struct{}

// file collects entities in the text form of ISO 10303-21.
type file struct {
	body bytes.Buffer
	last ref
	same map[string]ref // entities without an identity of their own are written once
}

// add writes an entity and returns its number.
func (f *file) add(name string, attributes ...any) ref {
	f.last++
	fmt.Fprintf(&f.body, "#%d=%s;\n", f.last, record(name, attributes))
	return f.last
}

// shared is add for values such as materials, of which one is enough.
func (f *file) shared(name string, attributes ...any) ref {
	key := record(name, attributes)
	if known, ok := f.same[key]; ok {
		return known
	}
	r := f.add(name, attributes...)
	f.same[key] = r
	return r
}

func record(name string, attributes []any) string {
	parts := make([]string, len(attributes))
	for i, a := range attributes {
		parts[i] = literal(a)
	}
	return name + "(" + strings.Join(parts, ",") + ")"
}

func literal(value any) string {
	switch v := value.(type) {
	case nil:
		return "$"
	case derived:
		return "*"
	case ref:
		if v == 0 {
			return "$"
		}
		return "#" + strconv.Itoa(int(v))
	case enum:
		if v == "" {
			return "$"
		}
		return "." + string(v) + "."
	case typed:
		return record(v.name, []any{v.value})
	case *float64:
		if v == nil {
			return "$"
		}
		return literal(*v)
	case float64:
		return number(v)
	case int:
		return strconv.Itoa(v)
	case bool:
		if v {
			return ".T."
		}
		return ".F."
	case string:
		return quoted(v)
	case []ref:
		return list(v)
	case []int:
		return list(v)
	case []float64:
		return list(v)
	case [][]float64:
		return list(v)
	}
	panic(fmt.Sprintf("ifc: %T has no form in a file", value))
}

func list[T any](values []T) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = literal(v)
	}
	return "(" + strings.Join(parts, ",") + ")"
}

// number has a decimal point always, as the format demands, and a thousandth at most.
func number(v float64) string {
	if math.Abs(v) < 1e12 { // a larger one has no thousandths
		v = math.Round(v*1000)/1000 + 0
	}
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += "."
	}
	return text
}

// quoted is a text in ASCII; other characters are written by their code.
func quoted(text string) string {
	var out strings.Builder
	out.WriteByte('\'')
	for _, r := range text {
		switch {
		case r == '\'' || r == '\\':
			out.WriteRune(r)
			out.WriteRune(r)
		case r < ' ' || r == 0x7f:
			out.WriteByte(' ')
		case r < 0x7f:
			out.WriteRune(r)
		case r <= 0xffff:
			fmt.Fprintf(&out, `\X2\%04X\X0\`, r)
		default:
			fmt.Fprintf(&out, `\X4\%08X\X0\`, r)
		}
	}
	out.WriteByte('\'')
	return out.String()
}

// guid is the identity of an object in 22 characters. The same object keeps it in every export, so that a program can
// see what has changed.
func guid(name string) string {
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_$"
	sum := sha256.Sum256([]byte("nosquare/ifc/" + name))
	id := sum[:16]
	id[6] = id[6]&0x0f | 0x80 // version 8 and the variant of RFC 9562
	id[8] = id[8]&0x3f | 0x80
	var out [22]byte
	at, have, bits := 0, 4, 0 // 128 bits fill 22 digits of 6 bits, the first of which has only 2
	for _, b := range id {
		bits, have = bits<<8|int(b), have+8
		for have >= 6 {
			have -= 6
			out[at] = digits[bits>>have&63]
			at++
		}
	}
	return string(out[:])
}
