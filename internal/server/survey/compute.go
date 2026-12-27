package survey

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"math"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

// Everything in this file runs in a process of its own, started by Pool: files of strangers are unpacked, parsed and
// computed there and nowhere else. The process gets one job on its standard input, writes one answer and ends. It
// has no environment, no other open files and limits set by the kernel, so the worst building costs one failed
// upload.

// Command is the hidden command of the program that runs one job.
const Command = "compute"

// CoreVersion names what computes results. Results of another version are computed again.
const CoreVersion = nosquare.Version + "/" + nosquare.GeometryVersion

const (
	// Memory for heights grows with the square of their number: 2000 take about 32 MB, the office example needs 250.
	maxHeights = 2000
	maxSolids  = 100_000
	maxText    = 500 // of one message, which may quote the building
	maxStack   = 8 << 10
	// The Go runtime maps this much for itself without ever filling it. It counts for the limit of the kernel.
	reserved = 60 << 20
)

// Input is a state of a building: either an archive or files, and what to do with them besides computing the result.
type Input struct {
	Archive []byte
	Files   map[string][]byte
	Add     *Addition
	Tool    *Tool
}

// Addition is a list of measurements for one session.
type Addition struct {
	Session   string
	Rows      []byte // JSON list
	By, Time  string
	Confirmed bool
	Geometry  []byte // gzip; of the present state, to compare new measurements with
}

// Result is everything the server keeps about one state of a building.
type Result struct {
	Files     map[string][]byte // what an archive held or an addition led to; nil for plain files
	LeftOut   *LeftOut          // of the archive
	InputHash string
	Geometry  []byte
	Report    json.RawMessage
	Preview   string // SVG
	Summary   Summary
	Answer    json.RawMessage // of a Tool; the other fields are empty when it only reads
	Pictures  [][]byte        // PNG, of ToolArrange and ToolShow
	Document  []byte          // of ToolSheet, ToolDraw, ToolCounted and ToolList
}

// Summary is shown in lists.
type Summary struct {
	Name         string            `json:"name"`
	Names        map[string]string `json:"names,omitempty"`
	Storeys      int               `json:"storeys"`
	Rooms        int               `json:"rooms"`
	NetArea      float64           `json:"net_area"` // m²
	Observations int               `json:"observations"`
	Undetermined int               `json:"undetermined"` // points
	Suspects     int               `json:"suspects"`     // measurements that contradict others
	// Changes by kind of object against the state before; missing when it is not known.
	Changes map[string]Tally `json:"changes,omitempty"`
}

// Tally counts objects of one kind.
type Tally struct {
	Added   int `json:"added,omitempty"`
	Changed int `json:"changed,omitempty"`
	Removed int `json:"removed,omitempty"`
}

const (
	maxDocument = 4 << 20 // of one file; sheets and drawings of whole buildings take some hundred kB
	maxPicture  = 1 << 20 // of one of the Pictures; there are two at most
	maxAnswer   = 1 << 20 // of one Answer
	maxEscaped  = 2 << 20 // of an Answer whose special characters are written out for a page
)

// fits refuses what would take the server much memory to pass on or to show. How large the building or the uploaded file
// is says little about it: both can name the same text many times.
func (r *Result) fits() error {
	if len(r.Pictures) > 2 || slices.ContainsFunc(r.Pictures, func(p []byte) bool { return len(p) > maxPicture }) {
		return fault.New(fault.Limit, "", "the picture is too large; leave it out with picture: none")
	}
	if len(r.Document) > maxDocument || len(r.Answer) > maxAnswer || len(template.HTMLEscapeString(string(r.Answer))) > maxEscaped {
		return fault.New(fault.Limit, "", "the answer is too large; ask for a smaller part")
	}
	return nil
}

type job struct {
	Limits Limits
	Input  Input
	before *building.Building // while a change is computed: what it changes
	stack  string             // of the first panic that cost only a part of the building
	// Several: the input has files and no tool; the tools follow one by one, and each gets an answer. See ask.go.
	Several bool
}

type answer struct {
	Result   *Result
	Problems []fault.Error // what is wrong with the building
	German   []string      // the messages of Problems for people who read German
	Failure  string        // what is wrong with the program
	Stack    string        // of a panic, also of one that cost only a part of the building; it holds nothing of the building
	Unopened bool          // whether the building itself cannot be opened, whatever was asked about it
}

// Compute runs one job. args are the memory in bytes and the time in seconds the process may take.
func Compute(ctx context.Context, args []string, in io.Reader, out, errs io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errs, "compute:", err)
		return 1
	}
	if len(args) != 2 {
		return fail(errors.New("this command is for the server"))
	}
	memory, err := strconv.ParseInt(args[0], 10, 64)
	seconds, err2 := strconv.Atoi(args[1])
	if err := errors.Join(err, err2); err != nil {
		return fail(err)
	}
	if err := confine(memory, seconds); err != nil {
		return fail(err)
	}
	debug.SetGCPercent(50)                                                      // a large building otherwise comes within a few MB of the limit, for 5 % more time
	debug.SetMemoryLimit(max(memory-reserved, memory/4) / 10 * 9)               // collect harder before the hard limit is reached
	time.AfterFunc(time.Duration(seconds+2)*time.Second, func() { os.Exit(1) }) // should the server have died
	var j job
	reader, writer := gob.NewDecoder(in), gob.NewEncoder(out)
	if err := reader.Decode(&j); err != nil {
		return fail(err)
	}
	if j.Several {
		if err := j.answerAll(ctx, reader, writer); err != nil {
			return fail(err)
		}
		return 0
	}
	if err := writer.Encode(j.run(ctx)); err != nil {
		return fail(err)
	}
	return 0
}

func (j *job) run(ctx context.Context) answer { return j.answer(j.compute(ctx)) }

func (j *job) answer(result *Result, err error) answer {
	if err == nil {
		return answer{Result: result, Stack: j.stack}
	}
	if code := fault.CodeOf(err); code == "" || code == fault.IO {
		return answer{Failure: cut(err.Error())}
	}
	a := answer{Stack: j.stack, Unopened: errors.As(err, new(*Unopened))}
	if defect := new(fault.Panic); errors.As(err, &defect) {
		a.Stack = stackOf(defect)
	}
	for _, p := range fault.All(err) {
		if j.Limits.Problems > 0 && len(a.Problems) == j.Limits.Problems {
			break
		}
		if t := j.Input.Tool; t != nil && t.Via == "browser" { // a person reads it, not a program
			p = p.In(t.Language)
		}
		// names in it must not turn the rest of the sentence around
		a.Problems = append(a.Problems, fault.Error{Code: p.Code, Message: cut(visibleText(p.Message)), Place: cut(visibleText(p.Place))})
		a.German = append(a.German, cut(visibleText(p.In("de").Message)))
	}
	return a
}

// caught keeps where the first panic happened that cost only a part of an answer, for the log.
func (j *job) caught(defects ...*fault.Panic) {
	if len(defects) > 0 && defects[0] != nil && j.stack == "" {
		j.stack = stackOf(defects[0])
	}
}

func stackOf(p *fault.Panic) string { return string(p.Stack[:min(len(p.Stack), maxStack)]) }

func cut(text string) string {
	if len(text) <= maxText {
		return text
	}
	n := maxText
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

func (j *job) compute(ctx context.Context) (*Result, error) {
	if j.Input.Tool != nil && j.Input.Tool.Name == ToolCreate {
		return j.create(ctx)
	}
	if j.Input.Tool != nil && j.Input.Tool.Name == ToolCheckPlan {
		result, err := j.checkPlan(ctx)
		if err == nil {
			err = result.fits()
		}
		return result, err
	}
	limits := j.Limits
	files, left, err := j.files()
	if err != nil {
		return nil, err
	}
	if j.Input.Add != nil {
		var err error
		if files, err = j.add(ctx, files); err != nil {
			return nil, err
		}
		if err := limits.weigh(files); err != nil { // nobody could open such a building again
			return nil, err
		}
	}
	if j.Input.Tool != nil {
		result, err := j.tool(ctx, files)
		if err == nil {
			err = result.fits()
		}
		return result, err
	}
	b, derived, err := j.derive(ctx, files)
	if err != nil {
		return nil, err
	}
	result, err := j.result(b, derived)
	if err == nil && (len(j.Input.Files) == 0 || j.Input.Add != nil) {
		result.Files, result.LeftOut = files, left
	}
	return result, err
}

// files returns those of the input, which are not too much to compute with.
func (j *job) files() (files map[string][]byte, left *LeftOut, err error) {
	if files = j.Input.Files; len(files) == 0 {
		if files, left, err = Unpack(j.Input.Archive, ArchiveLimits{Bytes: j.Limits.Bytes, Files: j.Limits.Files}); err != nil {
			return nil, nil, err
		}
	}
	return files, left, j.Limits.weigh(files)
}

// limits of a building that is read for this job.
func (j *job) limits() building.Limits {
	limits := j.Limits.building()
	limits.Stored = len(j.Input.Files) > 0 // and not an archive that somebody sends
	return limits
}

func (j *job) load(ctx context.Context, files map[string][]byte) (*building.Building, error) {
	return building.Load(ctx, storage.NewMemory(files), j.limits())
}

func (j *job) derive(ctx context.Context, files map[string][]byte) (*building.Building, *geometry.Result, error) {
	b, err := j.load(ctx, files)
	if err != nil {
		return nil, nil, err
	}
	if j.before != nil {
		if err := b.NewlyMisplaced(j.before); err != nil {
			return nil, nil, err
		}
	}
	derived, err := geometry.Derive(ctx, b, geometry.Options{MaxHeights: maxHeights, MaxSolids: maxSolids})
	if err == nil {
		j.caught(derived.Defects...)
	}
	return b, derived, err
}

func summaryOf(b *building.Building, derived *geometry.Result) Summary {
	s := summarize(derived.Geometry)
	s.Observations, s.Undetermined, s.Suspects = len(b.Rows()), len(derived.Report.UndeterminedPoints), len(derived.Report.Suspects)
	return s
}

func (j *job) result(b *building.Building, derived *geometry.Result) (*Result, error) {
	board.Attach(b, derived) // the 3D view shows the found lines
	data, err := canon.JSON(derived.Geometry)
	if err != nil {
		return nil, err
	}
	report, err := json.Marshal(derived.Report)
	if err != nil {
		return nil, err
	}
	plan := preview(derived.Geometry)
	if int64(len(data)+len(report)+len(plan)) > j.Limits.Result {
		return nil, fault.New(fault.Limit, "", "the geometry is larger than %d bytes", j.Limits.Result)
	}
	return &Result{InputHash: b.InputHash(), Geometry: data, Report: report, Preview: plan, Summary: summaryOf(b, derived)}, nil
}

func (l Limits) building() building.Limits {
	return building.Limits{FileBytes: l.Bytes, TotalBytes: l.Bytes, Objects: l.Objects, Observations: l.Observations,
		Number: l.Number, Rooms: l.Rooms, Corners: l.Corners, Keys: l.Keys, Problems: l.Problems, Stored: true}
}

// add appends measurements to a session and returns all files of the new state.
func (j *job) add(ctx context.Context, files map[string][]byte) (map[string][]byte, error) {
	a := j.Input.Add
	if err := j.Limits.weigh(map[string][]byte{"observations": a.Rows}); err != nil {
		return nil, err
	}
	rows, err := canon.ParseJSON(a.Rows, "observations")
	if err != nil {
		return nil, err
	}
	expect, err := distances(a.Geometry, j.Limits.Result)
	if err != nil {
		return nil, err
	}
	memory := storage.NewMemory(files)
	b, err := building.Load(ctx, memory, j.limits())
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(rows.Items, signal) {
		now, derived, err := j.derive(ctx, files)
		if err != nil {
			return nil, err
		}
		if err := planning.Heard(now, derived.Geometry, rows.Items); err != nil {
			return nil, err
		}
	}
	options := building.AddOptions{By: a.By, Time: a.Time, Confirmed: a.Confirmed, Expect: expect}
	if _, err := b.Add(ctx, memory, a.Session, rows.Items, options); err != nil {
		return nil, err
	}
	return j.readBack(ctx, memory)
}

func signal(row *canon.Node) bool {
	kind := row.Get("kind")
	return kind != nil && kind.Text == "signal"
}

// readBack returns all files after the core has changed some.
func (j *job) readBack(ctx context.Context, memory *storage.Memory) (map[string][]byte, error) {
	names, err := memory.List(ctx, ".")
	if err != nil {
		return nil, err
	}
	result := map[string][]byte{}
	for _, name := range names {
		if result[name], err = building.ReadFile(ctx, memory, name, j.Limits.Bytes); err != nil {
			return nil, fmt.Errorf("read back %s: %w", name, err)
		}
	}
	return result, nil
}

// distances lets the core compare new measurements with the present geometry.
func distances(packed []byte, limit int64) (func(from, to string) (float64, bool), error) {
	var stored struct {
		Points []struct {
			ID   string
			X, Y *float64
		}
	}
	raw, err := gzip.NewReader(bytes.NewReader(packed))
	if err == nil {
		err = json.NewDecoder(io.LimitReader(raw, limit)).Decode(&stored)
	}
	if err != nil {
		return nil, errors.New("stored geometry is not readable")
	}
	at := map[string][2]float64{}
	for _, p := range stored.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = [2]float64{*p.X, *p.Y}
		}
	}
	return func(from, to string) (float64, bool) {
		p, okFrom := at[from]
		q, okTo := at[to]
		return math.Hypot(p[0]-q[0], p[1]-q[1]), okFrom && okTo
	}, nil
}

// Names returns the paths of files in order.
func Names(files map[string][]byte) []string { return slices.Sorted(maps.Keys(files)) }
