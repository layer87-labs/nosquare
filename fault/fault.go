// Package fault defines errors with a stable code and the place they refer to.
package fault

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/layer87-labs/nosquare/internal/i18n"
)

// Code identifies a kind of error. Codes are part of the contract of the command line and the server; a code is
// never reused with another meaning.
type Code string

const (
	NoBuilding  Code = "E_NO_BUILDING"  // no nosquare.yaml found
	Exists      Code = "E_EXISTS"       // target already exists
	Version     Code = "E_VERSION"      // schema version of the building does not match the tool
	Parse       Code = "E_PARSE"        // file is not valid YAML, JSON or JSONL
	Schema      Code = "E_SCHEMA"       // content violates the JSON Schema
	Ref         Code = "E_REF"          // reference to an id that does not exist or has the wrong kind
	DuplicateID Code = "E_DUPLICATE_ID" // id used twice in the building
	Expectation Code = "E_EXPECTATION"  // value is outside the expectation window and needs a confirmation
	Sheet       Code = "E_SHEET"        // the returned file belongs to another building or sheet
	Geometry    Code = "E_GEOMETRY"     // geometry cannot be constructed from the input
	Limit       Code = "E_LIMIT"        // input or result is larger than the configured limit
	Usage       Code = "E_USAGE"        // command called with wrong arguments
	IO          Code = "E_IO"           // reading or writing failed
	Scale       Code = "E_SCALE"        // drawing does not fit on a sheet at the requested scale
	Empty       Code = "E_EMPTY"        // nothing to draw
	Internal    Code = "E_INTERNAL"     // a defect of the program, see Panic
	NoViewer    Code = "E_NO_VIEWER"    // the binary was built without the viewer
)

// Error is one problem at one place.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Place   string `json:"place"`

	text  i18n.Text // empty when the message comes from the cause
	cause error
}

// In returns the error with its message in a language. Messages of a wrapped cause stay as they are.
func (e *Error) In(lang string) *Error {
	out := *e
	if e.text.Format != "" {
		out.Message = e.text.In(lang)
	}
	return &out
}

// Text is the message for a sentence around it, which gives it a language. That of a wrapped cause stays as it is.
func (e *Error) Text() i18n.Text {
	if e.text.Format != "" {
		return e.text
	}
	return i18n.M("%s", e.Message)
}

func (e *Error) Error() string {
	if e.Place == "" {
		return fmt.Sprintf("%s %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s %s: %s", e.Code, e.Place, e.Message)
}

func (e *Error) Unwrap() error { return e.cause }

// Is makes errors.Is(err, &Error{Code: c}) match any error with that code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code && t.Message == "" && t.Place == ""
}

// New returns an error with a formatted message.
func New(code Code, place, format string, args ...any) *Error {
	text := i18n.M(format, args...)
	return &Error{Code: code, Place: place, Message: text.In("en"), text: text}
}

// Told returns an error whose message was already written in both languages, as by another process.
func Told(code Code, place, english, german string) *Error {
	return New(code, place, "%s", i18n.Names{"en": english, "de": german})
}

// Wrap keeps the cause for errors.Is and errors.As.
func Wrap(code Code, place string, cause error) *Error {
	return &Error{Code: code, Place: place, Message: cause.Error(), cause: cause}
}

// List holds several problems found in one pass, so that the user sees all of them at once.
type List []*Error

func (l List) Error() string {
	lines := make([]string, len(l))
	for i, e := range l {
		lines[i] = e.Error()
	}
	return strings.Join(lines, "\n")
}

func (l List) Unwrap() []error {
	result := make([]error, len(l))
	for i, e := range l {
		result[i] = e
	}
	return result
}

// Err returns nil for an empty list; a List must not be returned as error directly.
func (l List) Err() error {
	if len(l) == 0 {
		return nil
	}
	return l
}

// All returns the problems behind an error; one without a code is reported as E_IO.
func All(err error) List {
	var list List
	if errors.As(err, &list) {
		return list
	}
	var single *Error
	if errors.As(err, &single) {
		return List{single}
	}
	if err == nil {
		return nil
	}
	return List{Wrap(IO, "", err)}
}

// CodeOf returns the code of the first problem, or "" when the error carries none.
func CodeOf(err error) Code {
	var list List
	if errors.As(err, &list) && len(list) > 0 {
		return list[0].Code
	}
	var single *Error
	if errors.As(err, &single) {
		return single.Code
	}
	return ""
}

// Defect is all that a reader gets to know of a panic. What it was about is in the Panic behind the error, for the log.
const Defect = "this is a defect of the program, please report it"

// Panic is the cause of an error with the code E_INTERNAL.
type Panic struct {
	Value any
	Stack []byte
}

func (p *Panic) Error() string { return fmt.Sprint(p.Value) }

// Recover turns a panic of the function that defers it into an error, so that one input cannot stop a server.
func Recover(err *error) {
	if value := recover(); value != nil {
		failed := New(Internal, "", Defect)
		failed.cause = &Panic{value, debug.Stack()}
		*err = failed
	}
}
