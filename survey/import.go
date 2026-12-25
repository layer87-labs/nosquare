package survey

// Values that came back, from the filled PDF or as a list, become observations. One path for every source: parse,
// choose the unit, test plausibility, never write a doubtful value without being told to, and never write the same
// value twice.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	boundTolerance = 30.0
	// MaxEntries is the most values one import takes.
	MaxEntries = 20_000
	// maxValue is the most characters one field of a returned sheet may hold: what the largest field of a sheet takes.
	maxValue = 400
	// maxValues is the size of all values of a returned sheet with the names of their fields. A PDF can name the same
	// text in thousands of fields, so its own size says nothing.
	maxValues = 256 << 10
)

var images = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".heic": true, ".webp": true}

// Returned is what a returned file contains.
type Returned struct {
	Values      map[string]string
	Sheet       string
	Building    string
	Handwriting bool // no usable field values: a person or a model has to read the file
	Ink         bool
}

// ReadReturned reads a filled PDF, or recognises a photo.
func ReadReturned(name string, data []byte) (*Returned, error) {
	if images[strings.ToLower(filepath.Ext(name))] {
		return &Returned{Handwriting: true}, nil
	}
	contents, err := pdf.Read(data)
	if err != nil {
		return nil, fault.New(fault.Parse, name, "not a readable PDF: %v", err)
	}
	r := &Returned{Values: map[string]string{}, Ink: contents.Ink}
	size := 0
	for field, value := range contents.Fields {
		if value == "" || value == "Off" {
			continue
		}
		if utf8.RuneCountInString(value) > maxValue {
			return nil, fault.New(fault.Limit, name, "a field holds more than %d characters", maxValue)
		}
		if size += len(field) + len(value); size > maxValues {
			return nil, fault.New(fault.Limit, name, "the fields hold more than %d kB", maxValues>>10)
		}
		r.Values[field] = value
	}
	for _, prefix := range nosquare.SheetPrefixes() {
		rest, ok := strings.CutPrefix(contents.Keywords, prefix)
		if !ok {
			continue
		}
		r.Sheet, r.Building, _ = strings.Cut(rest, ":")
		if !sheetID.MatchString(r.Sheet) {
			r.Sheet = ""
		}
		break
	}
	r.Handwriting = len(r.Values) == 0 && (contents.Ink || len(contents.Fields) == 0)
	return r, nil
}

// Evidence names a file by its content.
func Evidence(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// Held is a value that was not written.
type Held struct {
	Key      string   `json:"key"`
	Text     string   `json:"text"`
	Reason   string   `json:"reason"` // unknown_field, unreadable, was_replaced_before, unit, swapped_digits, implausible
	Read     *float64 `json:"read_mm,omitempty"`
	Expected *float64 `json:"expected_mm,omitempty"`
}

// Reading is a value as it was understood, for reading back.
type Reading struct {
	Key   string   `json:"key"`
	Text  string   `json:"text"`
	Value *float64 `json:"value_mm"`
	Note  string   `json:"note,omitempty"`
}

// ImportResult is what an import did.
type ImportResult struct {
	Added     []*canon.Node `json:"-"`
	Unchanged []string      `json:"unchanged"`
	Held      []Held        `json:"held"`
	Readings  []Reading     `json:"readings"`
	Remarks   []string      `json:"remarks"`
	Points    []string      `json:"points,omitempty"` // new ones of the plot
	Found     []string      `json:"found,omitempty"`  // lines written down as found; "new" in a dry run
}

// ImportOptions say where values come from and what has been confirmed.
type ImportOptions struct {
	Evidence  string
	Date      string // YYYY-MM-DD
	By        string
	Confirmed bool            // accept every doubtful value
	Confirm   map[string]bool // or these, by key or field name
	DryRun    bool
	Record    *Sheet
}

// Named is one value to import: a field name, key or sheet number, and what was written there.
type Named struct {
	Name string
	Entry
}

// CheckDate refuses what is not a day, and days to come; it becomes part of file names. Tomorrow is allowed, because it
// may have begun where the person is.
func CheckDate(date string) error {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return fault.New(fault.Usage, "--date", "%q is not a date like 2026-12-23", date)
	}
	if day.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return fault.New(fault.Usage, "--date", "%s is in the future", date)
	}
	return nil
}

type pending struct {
	name string
	item *Item
	Entry
	cell Cell
}

type importer struct {
	c *Catalogue
	o ImportOptions
}

func (m *importer) sigma(item *Item) float64 {
	if sigma, ok := outdoorSigma[item.Group]; ok {
		return sigma
	}
	instrument := item.Instrument
	if i, ok := m.c.Building.Config.Instruments[instrument]; ok && i.Sigma > 0 {
		return i.Sigma
	}
	return 3
}

// point resolves a point id, or a mark of the room of the item (`2`, `3a`, `H1`).
func (m *importer) point(item *Item, ref string) (string, error) {
	if m.c.Building.Point(ref) != nil {
		return ref, nil
	}
	found := map[string]bool{}
	for _, r := range m.c.Rooms() {
		if item.Room != "" && r.ID != item.Room {
			continue
		}
		for p, mark := range r.Marks {
			if strings.EqualFold(mark, ref) {
				found[p] = true
			}
		}
	}
	if len(found) != 1 {
		return "", fault.New(fault.Ref, item.Key, "%q is not one point of this room", ref)
	}
	for p := range found {
		return p, nil
	}
	return "", nil
}

// left is the signed distance of p from the line a -> b, positive to the left.
func (m *importer) left(p, a, b string) *float64 {
	x, q, r := m.c.Facts.Points[p], m.c.Facts.Points[a], m.c.Facts.Points[b]
	if x.X == nil || q.X == nil || r.X == nil {
		return nil
	}
	ux, uy := *r.X-*q.X, *r.Y-*q.Y
	length := math.Hypot(ux, uy)
	if length == 0 {
		length = 1
	}
	v := (ux*(*x.Y-*q.Y) - uy*(*x.X-*q.X)) / length
	return &v
}

// retarget: the value was taken between other things than the sheet asked for.
func (m *importer) retarget(item *Item, start, end string) (*Item, error) {
	if item.Template.Kind != observation.Distance {
		return nil, fault.New(fault.Ref, item.Key, "only a distance can be measured between other points")
	}
	a, b := item.Template.From, item.Template.To
	var err error
	if start != "" {
		if a, err = m.point(item, start); err != nil {
			return nil, err
		}
	}
	other := *item
	other.Group, other.ExpectedSigma, other.Expected = "section", 60, nil
	other.Measured, other.Blocked, other.Known = nil, nil, false
	if wall, ok := strings.CutPrefix(end, "wall:"); ok {
		first, second, _ := strings.Cut(wall, "-")
		p, err := m.point(item, first)
		if err != nil {
			return nil, err
		}
		q, err := m.point(item, second)
		if err != nil {
			return nil, err
		}
		expected := m.left(a, p, q)
		if expected != nil && *expected < 0 { // chord in ring order, so that inside is positive
			p, q, *expected = q, p, -*expected
		}
		other.Template = observation.Observation{Kind: observation.Offset, At: a, Chord: []string{p, q}}
		other.Key, other.Expected = "offset|"+a+"|"+p+"|"+q, expected
		return &other, nil
	}
	if end != "" {
		if b, err = m.point(item, end); err != nil {
			return nil, err
		}
	}
	other.Template = observation.Observation{Kind: observation.Distance, From: a, To: b}
	other.Key = "distance|" + pair(a, b)
	if known := m.c.Items[other.Key]; known != nil {
		return known, nil
	}
	p, q := m.c.Facts.Points[a], m.c.Facts.Points[b]
	if p.X != nil && q.X != nil {
		expected := math.Hypot(*p.X-*q.X, *p.Y-*q.Y)
		other.Expected = &expected
	}
	return &other, nil
}

// history is every observation ever made for an item, superseded ones included.
func (m *importer) history(item *Item) []*observation.Observation {
	var out []*observation.Observation
	keys := map[string]bool{item.Key: true}
	if item.Group == "level" {
		if p := strings.Split(item.Key, "|"); len(p) == 5 {
			keys[strings.Join([]string{p[0], p[1], p[2], p[4], p[3]}, "|")] = true
		}
	}
	for _, s := range m.c.Building.Sessions {
		for _, o := range s.Rows {
			if item.Group == groupLevel {
				if o.Kind == observation.LevelTransfer && pair(o.From, o.To) == pair(item.Template.From, item.Template.To) {
					out = append(out, o)
				}
			} else if item.Template.Kind == observation.Offset {
				if o.Kind == observation.Offset && o.At == item.Template.At && samePair(o.Chord, item.Template.Chord) {
					out = append(out, o)
				}
			} else if keys[KeyOf(m.c.Building, o)] && o.Provenance() == observation.Survey {
				out = append(out, o)
			}
		}
	}
	return out
}

func samePair(a, b []string) bool {
	return len(a) == 2 && len(b) == 2 && pair(a[0], a[1]) == pair(b[0], b[1])
}

// row is the node of a new observation, keys in the order in which people read them.
type row struct{ *canon.Node }

func newRow() row { return row{&canon.Node{Kind: canon.Map}} }

func (r row) text(key, value string) {
	if value != "" {
		r.Set(key, canon.NewString(value))
	}
}

func (r row) number(key string, value float64) { r.Set(key, canon.NewNumber(value)) }

// context writes what an observation is about, as the template of its item says.
func (r row) context(t observation.Observation, all bool) {
	r.text("from", t.From)
	r.text("to", t.To)
	r.text("at", t.At)
	switch {
	case t.Target.Surface != "" || t.Target.Wall != "":
		target := newRow()
		target.text("room", t.Target.Room)
		target.text("wall", t.Target.Wall)
		target.text("surface", t.Target.Surface)
		r.Set("target", target.Node)
	case t.Target.ID != "":
		r.text("target", t.Target.ID)
	}
	r.text("wall", t.Wall)
	if !all {
		return
	}
	r.text("param", t.Param)
	r.text("reference", t.Reference)
	if len(t.Chord) > 0 {
		list := &canon.Node{Kind: canon.List}
		for _, p := range t.Chord {
			list.Items = append(list.Items, canon.NewString(p))
		}
		r.Set("chord", list)
	}
	if t.Length != 0 {
		r.number("length", t.Length)
	}
}

func (m *importer) stamp(r row) {
	r.text("evidence", m.o.Evidence)
	r.text("time", m.o.Date)
	r.text("by", m.o.By)
}

// Import turns values into observations of the session <date>-sheet.
func (c *Catalogue) Import(ctx context.Context, store building.Store, values []Named, o ImportOptions) (*ImportResult, error) {
	if err := CheckDate(o.Date); err != nil {
		return nil, err
	}
	if len(values) > MaxEntries {
		return nil, fault.New(fault.Limit, "import", "more than %d values", MaxEntries)
	}
	m := &importer{c, o}
	res := &ImportResult{Unchanged: []string{}, Held: []Held{}, Readings: []Reading{}, Remarks: []string{}}
	numbers := o.Record.names()
	values, outdoors, target, err := c.outdoors(ctx, store, values, o, res)
	if err != nil {
		return nil, err
	}
	if values, err = c.founds(ctx, store, values, o, res); err != nil {
		return nil, err
	}
	var waiting []pending
	for _, v := range values {
		text := strings.TrimSpace(v.Value)
		if text == "" && v.Qualifier == "" {
			continue
		}
		name := cmp.Or(numbers[v.Name], v.Name)
		v.Value = text
		if strings.HasPrefix(name, "notes|") {
			res.Remarks = append(res.Remarks, text)
			waiting = append(waiting, pending{name: name, Entry: v.Entry})
			continue
		}
		key, replaces, _ := strings.Cut(name, "#")
		item := cmp.Or(outdoors[key], c.Items[key])
		if item == nil {
			res.Held = append(res.Held, Held{Key: name, Text: text, Reason: "unknown_field"})
			continue
		}
		if v.From != "" || v.To != "" {
			var err error
			if item, err = m.retarget(item, v.From, v.To); err != nil {
				return nil, err
			}
		}
		written := text
		if written == "" {
			written = "x"
			if v.Qualifier == "blocked" {
				written = "b"
			}
		}
		cell, ok := ParseCell(written)
		if !ok {
			res.Held = append(res.Held, Held{Key: name, Text: text, Reason: "unreadable"})
			continue
		}
		if v.Qualifier == "approx" || v.Qualifier == "bound" {
			cell.Qualifier = v.Qualifier
		}
		v.Replaces = cmp.Or(v.Replaces, replaces)
		waiting = append(waiting, pending{name, item, v.Entry, cell})
	}

	// somebody who writes metres does so in a whole room
	group := func(i *Item) string { return cmp.Or(i.Opening, i.Room, i.Storey) }
	metres, all := map[string]int{}, map[string]int{}
	for _, p := range waiting {
		if p.item != nil && p.cell.Number != nil && p.item.Expected != nil {
			all[group(p.item)]++
			if _, unit := readCell(p.item, p.cell, m.sigma(p.item), "cm"); unit == "m" {
				metres[group(p.item)]++
			}
		}
	}
	active := map[string]bool{}
	for _, ob := range c.Building.Rows() {
		active[ob.ID] = true
	}
	var rows []*canon.Node
	for _, p := range waiting {
		if p.item == nil {
			m.note(p, &rows)
			continue
		}
		rowUnit := "cm"
		if metres[group(p.item)]*2 > all[group(p.item)] {
			rowUnit = "m"
		}
		m.value(p, rowUnit, active, res, &rows)
	}
	res.Added = rows
	if o.DryRun || len(rows) == 0 {
		return res, nil
	}
	added, err := target.Add(ctx, store, o.Date+"-sheet", rows, building.AddOptions{Confirmed: true})
	if err != nil {
		return nil, err
	}
	res.Added = added
	return res, nil
}

func (m *importer) note(p pending, rows *[]*canon.Node) {
	old := ""
	for _, o := range m.c.Building.Rows() {
		if o.Label != p.name {
			continue
		}
		if o.Note == p.Value {
			return
		}
		old = cmp.Or(old, o.ID)
	}
	r := newRow()
	r.text("kind", "note")
	r.text("label", p.name)
	r.text("note", p.Value)
	r.text("source", "statement")
	r.text("evidence", m.o.Evidence)
	r.text("supersedes", old)
	*rows = append(*rows, r.Node)
}

func (m *importer) value(p pending, rowUnit string, active map[string]bool, res *ImportResult, rows *[]*canon.Node) {
	item, cell := p.item, p.cell
	history := m.history(item)
	var open []*observation.Observation // skip and lower-bound notes
	for _, o := range m.c.Building.Rows() {
		if (o.Kind == observation.Skip || o.Kind == observation.Note) && o.Label == item.Key {
			open = append(open, o)
		}
	}
	if cell.Number == nil {
		note := "not applicable"
		if cell.Qualifier == "blocked" {
			note = "blocked"
		}
		if slices.ContainsFunc(open, func(o *observation.Observation) bool { return o.Note == note }) {
			res.Unchanged = append(res.Unchanged, item.Key)
			return
		}
		r := newRow()
		r.text("kind", "skip")
		r.text("label", item.Key)
		r.text("note", note)
		r.text("source", "survey")
		r.context(item.Template, false)
		m.stamp(r)
		*rows = append(*rows, r.Node)
		res.Readings = append(res.Readings, Reading{Key: item.Key, Text: p.Value, Note: note})
		return
	}
	sigma := m.sigma(item)
	mm, unit := readCell(item, cell, sigma, rowUnit)
	mm = round1(mm)
	reading := Reading{Key: item.Key, Text: p.Value, Value: &mm}
	switch {
	case unit == "m" && cell.Unit == "":
		reading.Note = "read as metres"
	case cell.Qualifier == "approx":
		reading.Note = "approximate"
	}
	same := func(o *observation.Observation) bool {
		if len(o.Value) != 1 {
			return false
		}
		if o.Kind == observation.LevelTransfer && o.From != item.Template.From { // measured the other way round
			return o.Value[0] == -mm
		}
		return o.Value[0] == mm
	}
	if cell.Qualifier == "bound" {
		if slices.ContainsFunc(open, same) {
			res.Unchanged = append(res.Unchanged, item.Key)
			return
		}
		r := newRow()
		r.text("kind", "note")
		r.text("label", item.Key)
		r.number("value", mm)
		r.text("note", "lower bound: measured to furniture, the true length is at least this")
		r.text("source", "survey")
		r.context(item.Template, false)
		m.stamp(r)
		*rows = append(*rows, r.Node)
		reading.Note = "at least; not used as a measurement"
		res.Readings = append(res.Readings, reading)
		return
	}
	var live []*observation.Observation
	replacedBefore := false
	for _, o := range history {
		if o.Kind == observation.Skip || o.Kind == observation.Note {
			continue
		}
		if same(o) && (o.Evidence == m.o.Evidence || active[o.ID] && p.Replaces != o.ID && (!item.ForShutter() || slices.Contains(item.Measured, o))) {
			res.Unchanged = append(res.Unchanged, item.Key)
			return
		}
		if active[o.ID] {
			live = append(live, o)
		} else if same(o) {
			replacedBefore = true
		}
	}
	if slices.ContainsFunc(live, same) { // it is what counts now as well
		replacedBefore = false
	}
	problem := ""
	check := sigma
	if cell.Qualifier == "approx" {
		check = max(sigma, ApproxSigma)
	}
	switch {
	case metresForCentimetres(item, cell, p.Value, mm):
		problem = "unit"
	case replacedBefore:
		problem = "was_replaced_before"
	case !fits(item, mm, check, false):
		problem = map[string]string{"unit": "unit", "digits": "swapped_digits", "": "implausible"}[hint(item, mm, sigma)]
	}
	if problem != "" && !m.o.Confirmed && !m.o.Confirm[p.name] && !m.o.Confirm[item.Key] {
		held := Held{Key: item.Key, Text: p.Value, Reason: problem, Read: &mm}
		if item.Expected != nil {
			expected := math.Round(*item.Expected)
			held.Expected = &expected
		}
		res.Held = append(res.Held, held)
		return
	}
	r := newRow()
	r.text("kind", string(item.Template.Kind))
	r.context(item.Template, true)
	r.number("value", mm)
	note, source := "", "survey"
	if p.Assumed {
		source = "assumption"
	}
	if cell.Qualifier == "approx" || p.Assumed {
		sigma, note = max(sigma, ApproxSigma), "approximate"
	}
	r.number("sigma", sigma)
	r.text("instrument", item.Instrument)
	r.text("source", source)
	r.text("note", note)
	replaces := p.Replaces
	if replaces == "" && len(live) > 0 {
		replaces = live[len(live)-1].ID
	}
	if replaces == "" && len(open) > 0 {
		replaces = open[0].ID
	}
	if active[replaces] {
		r.text("supersedes", replaces)
	}
	m.stamp(r)
	if item.ForShutter() { // one number for the width, not the mean of all that were ever taken
		*rows = append(*rows, building.Replace(r.Node, m.c.Building.Values(item.Template.Target.ID, item.Template.Param), "replaced by a new value")...)
	} else {
		*rows = append(*rows, r.Node)
	}
	res.Readings = append(res.Readings, reading)
}

// metresForCentimetres tells that a height or depth outdoors, asked for in cm, was probably written in metres like the
// distances beside it. Somebody digs by this number.
func metresForCentimetres(item *Item, cell Cell, text string, mm float64) bool {
	if cell.Unit != "" || item.Group != groupDepth && item.Group != groupLevel {
		return false
	}
	return item.Group == groupDepth && mm < shallow || strings.ContainsAny(text, ".,") && math.Abs(*cell.Number) < 3
}

// Finding is something a person has to look at after an import, in the language of the sheet.
type Finding struct {
	Severity string `json:"severity"` // error or warning
	Where    string `json:"where"`
	Message  string `json:"message"`
	ID       string `json:"observation,omitempty"`
	Outside  bool   `json:"outside,omitempty"` // it is about the plot
}

// length is a value as people read it off.
func (t Texts) length(item *Item, mm float64) string {
	if item.Group == groupTape {
		return metre(mm) + " m"
	}
	return cm(mm) + " cm"
}

// WallNumbers are the room of a wall between two corners and their numbers on the sheet, empty when they have none.
func (c *Catalogue) WallNumbers(wall []string) (room, from, to string) {
	for _, r := range c.Rooms() {
		a, b := slices.Index(r.Corners, wall[0]), slices.Index(r.Corners, wall[1])
		if a >= 0 && b >= 0 {
			if (b+1)%len(r.Corners) == a { // the sheet counts clockwise
				a, b = b, a
			}
			return r.Name, r.Marks[r.Corners[a]], r.Marks[r.Corners[b]]
		}
	}
	return "", "", ""
}

// hint says which of several suspects to measure again first, and the slip that would explain it.
func (c *Catalogue) hint(t Texts, item *Item, s Suspect) string {
	text := ""
	switch {
	case len(s.Wall) == 2 && s.First:
		text = " " + t.Get("repeat_wall", "n", strconv.Itoa(s.WallParts))
		if _, from, to := c.WallNumbers(s.Wall); from != "" {
			text += " " + t.Get("repeat_wall_corners", "from", from, "to", to)
		}
	case len(s.Wall) == 2:
		text = " " + t["repeat_part"]
	case s.Group > 1 && s.First && !s.Likely:
		text = " " + t.Get("repeat_start", "n", strconv.Itoa(s.Group))
	case s.Group > 1 && s.First:
		text = " " + t.Get("repeat_first", "n", strconv.Itoa(s.Group))
	case s.AfterWall:
		text = " " + t["repeat_after_wall"]
	case s.Group > 1:
		text = " " + t["repeat_later"]
	}
	if s.WouldFit != 0 {
		text += " " + t.Get("would_fit", "value", t.length(item, s.WouldFit))
	}
	if s.Point {
		text += " " + t["would_fit_point"]
	}
	return text
}

// Findings are the observations that do not fit, and lower bounds that the geometry violates.
func (c *Catalogue) Findings(locale string) []Finding {
	t := TextsFor(locale)
	rows := map[string]*observation.Observation{}
	for _, o := range c.Building.Rows() {
		rows[o.ID] = o
	}
	d := &drawer{c: c, t: t}
	out := []Finding{}
	for _, s := range c.Facts.Suspects {
		o := rows[s.ID]
		if o == nil || o.Provenance() != observation.Survey {
			continue
		}
		item := c.Items[KeyOf(c.Building, o)]
		outside := c.Building.Plot != nil && slices.Contains(c.Building.Plot.Observations, o)
		if outside {
			item = c.outdoorItem(o.Kind, cmp.Or(o.From, o.At), o.To)
			item.Label = c.outdoorLabel(o)
		}
		if item == nil {
			continue
		}
		severity, key := "error", "finding_contradiction"
		if !s.Certain {
			severity, key = "warning", "finding_recheck"
		}
		value := "?"
		if len(o.Value) == 1 {
			value = t.length(item, o.Value[0])
		}
		where := d.where(item)
		out = append(out, Finding{Severity: severity, ID: s.ID, Outside: outside, Where: strings.TrimSpace(where + " " + named(t, item)),
			Message: t.Get(key, "label", named(t, item), "room", where, "value", value) + c.hint(t, item, s)})
	}
	for _, o := range c.Building.Observations {
		if o.Kind != observation.Note || o.From == "" || len(o.Value) != 1 {
			continue
		}
		a, b := c.Facts.Points[o.From], c.Facts.Points[o.To]
		if a.X == nil || b.X == nil {
			continue
		}
		if length := math.Hypot(*a.X-*b.X, *a.Y-*b.Y); length < o.Value[0]-boundTolerance {
			out = append(out, Finding{Severity: "warning", ID: o.ID, Where: o.From + " – " + o.To,
				Message: t.Get("finding_bound", "value", cm(o.Value[0]), "length", cm(math.Round(length)))})
		}
	}
	return out
}

// Fields orders the values of a returned file as the sheet numbers them.
func Fields(values map[string]string, record *Sheet) []Named {
	rank := map[string]int{}
	if record != nil {
		for _, f := range record.Fields {
			rank[f.Name] = f.Number
		}
	}
	out := make([]Named, 0, len(values))
	for name, value := range values {
		if n, err := strconv.Atoi(name); err == nil {
			rank[name] = n
		}
		out = append(out, Named{name, Entry{Value: value}})
	}
	slices.SortFunc(out, func(a, b Named) int {
		return cmp.Or(cmp.Compare(rank[a.Name], rank[b.Name]), strings.Compare(a.Name, b.Name))
	})
	return out
}
