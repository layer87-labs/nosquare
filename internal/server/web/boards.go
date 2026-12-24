package web

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The distribution boards of the present state of a building.

type boardsData struct {
	survey.BoxesAnswer
	Building store.Building
	Source   string // of the 3D view
	View     string // what it begins with
	Object   string // asked for
	Boxes    []boxView
	Fronts   []front
}

// Listed reports whether the object asked for is one to choose from; a cable or circuit gets an option of its own.
func (d boardsData) Listed() bool {
	return d.Object == "" || slices.ContainsFunc(d.Places, func(p survey.BoxPlace) bool {
		return p.ID == d.Object || slices.ContainsFunc(p.Objects, func(o survey.Object) bool { return o.ID == d.Object })
	})
}

// front is an answer to "which breaker".
type front struct {
	Breaker *board.Item // nil when none is recorded
	Objects string
	Through string // devices between the breaker and the objects, such as an actuator
	Before  string // what lies in front of the breaker
}

// boxView is a box with its drawing.
type boxView struct {
	*board.Box
	Width, Height, ShownWidth float64
	Rails                     []float64 // top of each
	Drawn                     []drawnDevice
	Lines                     []*board.Item
	chosen                    string
}

// Chosen reports whether the page shows what goes off with this device.
func (b boxView) Chosen(x *board.Item) bool { return x.Device.ID == b.chosen }

type drawnDevice struct {
	ID, Class, Title    string
	X, Y, Width, Middle float64
	Mark, Rating        string
	// lengths to squeeze them to, 0: as they are
	MarkSqueezed, RatingSqueezed float64
}

const (
	moduleWidth = 26.0
	rowPitch    = 66.0
	deviceTall  = 52.0
)

func drawBox(x *board.Box, chosen string, behind map[string]bool) boxView {
	b := boxView{Box: x, Width: float64(x.Modules) * moduleWidth, Height: float64(x.Rows) * rowPitch, chosen: chosen}
	for row := range x.Rows {
		b.Rails = append(b.Rails, float64(row)*rowPitch+rowPitch/2-3)
	}
	for _, item := range x.Items {
		d := item.Device
		empty := d.Kind == "blank" || d.Kind == "free"
		if !empty {
			b.Lines = append(b.Lines, item)
		}
		classes := "device"
		switch {
		case empty:
			classes += " empty-place"
		case d.Kind == "rcd" || d.Kind == "rcbo":
			classes += " protects"
		}
		switch {
		case d.ID == chosen:
			classes += " chosen"
		case behind[d.ID]:
			classes += " behind"
		}
		s := drawnDevice{Class: classes, X: (d.Slot-1)*moduleWidth + 1, Y: float64(d.Row-1)*rowPitch + (rowPitch-deviceTall)/2, Width: d.Width*moduleWidth - 2,
			Title: strings.Join(slices.DeleteFunc([]string{board.Mark(d), item.What, board.Rating(d)}, func(s string) bool { return s == "" }), " · ")}
		s.Middle = s.X + s.Width/2
		s.Mark, s.MarkSqueezed = fitting(s.Width, 6.2, board.Mark(d))
		s.Rating, s.RatingSqueezed = fitting(s.Width, 5, board.Rating(d))
		if !empty {
			s.ID = d.ID
		}
		// a device may be entered beyond the end of the rail
		b.Width, b.Height = max(b.Width, s.X+s.Width+1), max(b.Height, s.Y+deviceTall+(rowPitch-deviceTall)/2)
		b.Drawn = append(b.Drawn, s)
	}
	b.ShownWidth = b.Width
	return b
}

// fitting is a text for a width, with the length to squeeze it to when it is a little too long. A longer one is left
// out as a whole: "F1.12" cut to "F1.1" would be the name of another breaker.
func fitting(width, letter float64, text string) (shown string, squeezed float64) {
	needed := float64(len([]rune(text))) * letter
	switch {
	case needed <= width:
		return text, 0
	case needed <= 2*width:
		return text, width - 2
	}
	return "…", 0
}

type deviceText struct{ Mark, What, Rating, Details string }

// Device puts a device into words, with the marks of the sheet for the door.
func (v View) Device(x *board.Item) deviceText {
	var parts []string
	if x.What != x.Kind {
		parts = append(parts, x.Kind)
	}
	if len(x.Rooms) > 0 {
		parts = append(parts, strings.Join(x.Rooms, ", "))
	}
	if x.Feeder != "" {
		parts = append(parts, i18n.T(v.Language, "boards.behind", "device", x.Feeder))
	}
	if len(x.AlsoFedBy) > 0 {
		parts = append(parts, i18n.T(v.Language, "boards.also_fed", "devices", strings.Join(x.AlsoFedBy, ", ")))
	}
	if len(x.Phases) > 0 {
		parts = append(parts, strings.Join(x.Phases, " "))
	}
	return deviceText{board.Mark(x.Device), x.What, board.Rating(x.Device), strings.Join(parts, " · ")}
}

// Devices names devices in a sentence.
func (v View) Devices(items []*board.Item) string {
	var names []string
	for _, x := range items {
		text := board.Mark(x.Device)
		if x.What != "" {
			text += " (" + x.What + ")"
		}
		names = append(names, text)
	}
	return strings.Join(names, ", ")
}

// Joined puts names into a sentence.
func (v View) Joined(names []string) string { return strings.Join(names, ", ") }

// Day writes a day the way the language does.
func (v View) Day(day string) string { return dayText(day, v.Language) }

func objectList(objects []survey.Object) string {
	var names []string
	for _, x := range objects {
		names = append(names, x.Name)
	}
	return strings.Join(names, ", ")
}

// ObjectList names objects in a sentence.
func (v View) ObjectList(objects []survey.Object) string { return objectList(objects) }

func (s *Server) boardsPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	args := survey.BoxesArgs{BoardArgs: survey.BoardArgs{Device: line(q.Get("device"), 200), Object: line(q.Get("object"), 200)}}
	result, err := s.boxes(r.Context(), c, b, args)
	if err != nil {
		return err
	}
	data := boardsData{Building: b, Object: args.Object, Source: "/api/v1/buildings/" + b.ID + "/versions/" + b.HeadID + "/geometry"}
	if err := json.Unmarshal(result.Answer, &data.BoxesAnswer); err != nil {
		return err
	}
	chosen, behind := "", map[string]bool{}
	var marks []string
	if data.Off != nil {
		chosen, marks = data.Off.Item.Device.ID, data.Off.Nodes
		for _, x := range data.Off.Devices {
			behind[x.Device.ID] = true
		}
	}
	for _, p := range data.Before {
		f := front{Objects: objectList(p.Objects)}
		var through, before []string
		for _, x := range p.Devices {
			if x.Device.ID == p.Breaker {
				f.Breaker = x
				through, before = before, nil
			} else {
				before = append(before, board.Mark(x.Device))
			}
			behind[x.Device.ID] = true
		}
		f.Through, f.Before = strings.Join(through, ", "), strings.Join(before, ", ")
		data.Fronts = append(data.Fronts, f)
		for _, x := range p.Objects {
			marks = append(marks, x.ID)
		}
	}
	if len(marks) > 0 {
		data.View = "mark=" + strings.Join(marks, ",")
	}
	for _, x := range data.Boards {
		data.Boxes = append(data.Boxes, drawBox(x, chosen, behind))
	}
	s.render(w, c, http.StatusOK, "boards", "boards.title", data)
	return nil
}

func (s *Server) sendBoards(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	args := survey.BoxesArgs{BoardArgs: survey.BoardArgs{Board: line(q.Get("board"), 200)}, Format: cmp.Or(q.Get("format"), "pdf"), Landscape: q.Get("landscape") == "yes"}
	extension := args.Format
	if extension == "strips" {
		extension = "pdf"
	}
	if listTypes[extension] == "" {
		return store.ErrNotFound
	}
	result, err := s.boxes(r.Context(), c, b, args)
	if err != nil {
		return onPaper(err)
	}
	return s.sendFile(w, r, c, i18n.T(c.language, "boards.title")+"-"+fileName(b.Name)+"."+extension, listTypes[extension], result.Document)
}

func (s *Server) boxes(ctx context.Context, c *call, b store.Building, args survey.BoxesArgs) (*survey.Result, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return s.Pool.DeriveFrom(ctx, c.person.ID, s.work(ctx, c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolBoxes, Args: data}, false))
}

type boardArgs struct {
	target
	survey.BoardArgs
}

func (m *client) boards(in boardArgs) (answerOf, error) {
	a, err := question[boardArgs](m, survey.ToolBoards, false)(in)
	if err == nil {
		q := url.Values{}
		if in.Device != "" {
			q.Set("device", in.Device)
		}
		if in.Object != "" {
			q.Set("object", in.Object)
		}
		a.Remark = "The person sees this beside the 3D view, with a sheet for the door of the box to print: " + m.s.page(a.Building.ID, "/boards", q)
	}
	return a, err
}

type boardWriteArgs struct {
	changeArgs
	survey.BoardWriteArgs
}

func (m *client) writeBoard(in boardWriteArgs) (answerOf, error) {
	return m.change(survey.ToolBoard, in.changeArgs, in.BoardWriteArgs)
}
