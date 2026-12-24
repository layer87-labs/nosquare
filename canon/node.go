// Package canon reads and writes the text files of a building. Every value has exactly one written form: reading a
// canonical file and writing it again gives the same bytes, comments included.
package canon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// Kind of a Node.
type Kind uint8

const (
	Null Kind = iota
	Bool
	Number
	String
	List
	Map
)

// Node is a value of a YAML or JSON file that remembers the order of its keys and its comments.
type Node struct {
	Kind    Kind
	Text    string   // String: the text; Number: canonical literal; Bool: true or false
	Keys    []string // Map: one key per item
	Items   []*Node  // List and Map
	Comment *Comment
}

// Comment holds the comment lines around a value, including the leading "#".
type Comment struct {
	Head, Line, Foot string
}

// NewString returns a text value.
func NewString(s string) *Node { return &Node{Kind: String, Text: s} }

// NewNumber returns a number in its canonical form.
func NewNumber(f float64) *Node { return &Node{Kind: Number, Text: FormatNumber(f)} }

// Get returns the value of a key, or nil.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != Map {
		return nil
	}
	if i := slices.Index(n.Keys, key); i >= 0 {
		return n.Items[i]
	}
	return nil
}

// Set replaces the value of a key, or appends the key.
func (n *Node) Set(key string, value *Node) {
	if i := slices.Index(n.Keys, key); i >= 0 {
		n.Items[i] = value
		return
	}
	n.Keys = append(n.Keys, key)
	n.Items = append(n.Items, value)
}

// Prepend puts a key in front of all others; an existing one is moved.
func (n *Node) Prepend(key string, value *Node) {
	n.Delete(key)
	n.Keys = slices.Insert(n.Keys, 0, key)
	n.Items = slices.Insert(n.Items, 0, value)
}

// Delete removes a key.
func (n *Node) Delete(key string) {
	if i := slices.Index(n.Keys, key); i >= 0 {
		n.Keys = slices.Delete(n.Keys, i, i+1)
		n.Items = slices.Delete(n.Items, i, i+1)
	}
}

// Any converts to the types of encoding/json, with json.Number for numbers.
func (n *Node) Any() any {
	switch n.Kind {
	case Bool:
		return n.Text == "true"
	case Number:
		return json.Number(n.Text)
	case String:
		return n.Text
	case List:
		result := make([]any, len(n.Items))
		for i, item := range n.Items {
			result[i] = item.Any()
		}
		return result
	case Map:
		result := make(map[string]any, len(n.Items))
		for i, item := range n.Items {
			result[n.Keys[i]] = item.Any()
		}
		return result
	default:
		return nil
	}
}

// MarshalJSON writes the value on one line and keeps the order of the keys.
func (n *Node) MarshalJSON() ([]byte, error) { return n.appendFlow(nil, jsonStyle), nil }

// UnmarshalJSON reads any JSON value.
func (n *Node) UnmarshalJSON(data []byte) error {
	parsed, err := ParseJSON(data, "")
	if err != nil {
		return err
	}
	*n = *parsed
	return nil
}

// Decode fills a struct with json tags.
func (n *Node) Decode(target any) error {
	return json.Unmarshal(n.appendFlow(nil, jsonStyle), target)
}

// DecodeKnown is Decode for input that somebody writes by hand: a field the struct does not have is an error.
func (n *Node) DecodeKnown(target any) error {
	decoder := json.NewDecoder(bytes.NewReader(n.appendFlow(nil, jsonStyle)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// FromValue converts a struct with json tags, a map or a slice; struct fields keep their order.
func FromValue(value any) (*Node, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return ParseJSON(buffer.Bytes(), "")
}

// FormatNumber writes the shortest text that reads back as the same number; 2500.0 is written as 2500 and minus
// zero does not exist.
func FormatNumber(f float64) string { return string(appendNumber(nil, f)) }

func appendNumber(dst []byte, f float64) []byte {
	if f == 0 {
		return append(dst, '0')
	}
	if f == float64(int64(f)) || f > 1e18 || f < -1e18 {
		return strconv.AppendFloat(dst, f, 'f', -1, 64)
	}
	if abs := max(f, -f); abs < 1e-4 {
		return strconv.AppendFloat(dst, f, 'e', -1, 64)
	}
	return strconv.AppendFloat(dst, f, 'f', -1, 64)
}

func canonicalNumber(literal string) (string, error) {
	digits := literal
	if digits != "" && digits[0] == '-' {
		digits = digits[1:]
	}
	if integer := digits != "" && !bytes.ContainsAny([]byte(digits), ".eE"); integer {
		if digits == "0" {
			return "0", nil
		}
		if len(digits) <= 15 {
			return literal, nil
		}
	}
	f, err := strconv.ParseFloat(literal, 64)
	if err != nil {
		return "", fmt.Errorf("number %.40s cannot be represented", literal)
	}
	return FormatNumber(f), nil
}
