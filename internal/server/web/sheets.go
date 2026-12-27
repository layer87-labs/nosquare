package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// Measuring sheets and drawings: PDFs made on demand from the present state of a building, and filled sheets coming back.

const confirmLimit = survey.MaxForm

// sheetLimit is the size of a request with a filled sheet. The largest ones have a hundred pages and more.
func (s *Server) sheetLimit() int64 { return 2*s.Config.Limits.UploadBytes + 64<<10 }

// work says what to do with a state of a building; the files are loaded when it is their turn.
func (s *Server) work(ctx context.Context, c *call, building, version string, tool survey.Tool, sheets bool) func() (survey.Input, error) {
	return func() (in survey.Input, err error) {
		tool.Language, tool.By, tool.Time = c.language, c.person.Label(), time.Now().Format("2006-01-02T15:04:05-07:00")
		err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
			v, err := tx.Version(ctx, building, version)
			if err != nil {
				return err
			}
			if in.Files, err = tx.Files(ctx, v); err == nil && sheets {
				tool.Sheets, err = tx.Sheets(ctx, building)
			}
			return err
		})
		in.Tool = &tool
		return in, err
	}
}

func (s *Server) readable(r *http.Request, c *call) (b store.Building, err error) {
	id, err := buildingID(r)
	if err != nil {
		return b, err
	}
	err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		b, err = tx.Building(r.Context(), id)
		return err
	})
	return b, err
}

// onPaper puts what can go wrong with a document into words of its own.
func onPaper(err error) error {
	switch code := fault.CodeOf(err); {
	case errors.Is(err, survey.ErrTimeout), errors.Is(err, survey.ErrMemory), code == fault.Limit:
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_PDF_TOO_LARGE"}
	case code == fault.Empty:
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_PDF_EMPTY"}
	case code == fault.Sheet:
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_SHEET"}
	}
	return err
}

type sheetsData struct {
	Building store.Building
	Storeys  []survey.OutlineStorey
	Drawings []string
	Today    string
	Limit    string
	Problem  *Problem
	New      *survey.OutlineRoom // the room that has just been typed in
}

// Rooms counts what a sheet can ask about.
func (d sheetsData) Rooms() (n int) {
	for _, s := range d.Storeys {
		n += len(s.Rooms)
	}
	return n
}

func (s *Server) sheetsPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.showSheets(w, r, c, nil)
}

func (s *Server) showSheets(w http.ResponseWriter, r *http.Request, c *call, problem *Problem) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	data := sheetsData{Building: b, Drawings: survey.Drawings, Today: time.Now().Format(time.DateOnly), Limit: size(2 * s.Config.Limits.UploadBytes), Problem: problem}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolOutline}, false))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(result.Answer, &data.Storeys); err != nil {
		return err
	}
	for _, storey := range data.Storeys {
		if k := slices.IndexFunc(storey.Rooms, func(o survey.OutlineRoom) bool { return o.ID == r.URL.Query().Get("new") }); k >= 0 {
			data.New = &storey.Rooms[k]
		}
	}
	status := http.StatusOK
	if problem != nil {
		status = problem.Status
	}
	s.render(w, c, status, "sheets", "sheets.title", data)
	return nil
}

func (s *Server) sendSheet(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	a, document, err := s.makeSheet(r.Context(), c, b.ID, b.HeadID, survey.SheetArgs{Storey: q.Get("storey"), Rooms: slices.Compact(q["room"]), Everything: q.Get("everything") == "on",
		Outside: q.Get("outside") == "on"})
	if err != nil {
		return onPaper(err)
	}
	return s.sendPDF(w, r, c, i18n.T(c.language, "sheets.file")+"-"+fileName(b.Name)+"-"+a.ID, document)
}

// makeSheet makes a sheet and remembers what its numbers stand for before anybody has it.
func (s *Server) makeSheet(ctx context.Context, c *call, building, version string, args survey.SheetArgs) (a survey.SheetAnswer, document []byte, err error) {
	data, err := json.Marshal(args)
	if err != nil {
		return a, nil, err
	}
	result, err := s.Pool.DeriveFrom(ctx, c.person.ID, s.work(ctx, c, building, version, survey.Tool{Name: survey.ToolSheet, Args: data}, false))
	if err != nil {
		return a, nil, err
	}
	if err := json.Unmarshal(result.Answer, &a); err != nil {
		return a, nil, err
	}
	return a, result.Document, s.Store.As(ctx, c.actor, func(tx *store.Tx) error { return tx.SaveSheet(ctx, building, a.ID, a.Record, s.versionLimits()) })
}

func (s *Server) sendDrawing(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	drawing := survey.DrawArgs{Type: q.Get("type"), Room: q.Get("room"), Storey: q.Get("storey"), Furniture: q.Get("furniture") == "on", Plot: q.Get("plot") == "on", Planned: q.Get("planned") == "on", Battens: q.Get("battens") == "on", Field: q.Get("field")}.Known()
	a, document, err := s.draw(r.Context(), c, b.ID, b.HeadID, drawing)
	if drawing.Type == survey.WallsOfRoom {
		switch fault.CodeOf(err) {
		case fault.Empty:
			return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_ROOM_UNMEASURED"}
		case fault.Ref, fault.Usage:
			return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_ROOM_UNKNOWN"}
		}
	}
	if drawing.Field != "" && fault.CodeOf(err) == fault.Ref { // a page that was open before
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_PANELS_UNKNOWN"}
	}
	if err != nil {
		return onPaper(err)
	}
	name := i18n.T(c.language, "drawing."+drawing.Type) + "-"
	if a.Room != "" {
		name += fileName(a.Room) + "-"
	}
	if a.Side != "" {
		name += fileName(a.Side) + "-"
	}
	return s.sendPDF(w, r, c, name+fileName(b.Name), document)
}

func (s *Server) draw(ctx context.Context, c *call, building, version string, args survey.DrawArgs) (a survey.DrawingAnswer, document []byte, err error) {
	data, err := json.Marshal(args)
	if err != nil {
		return a, nil, err
	}
	result, err := s.Pool.DeriveFrom(ctx, c.person.ID, s.work(ctx, c, building, version, survey.Tool{Name: survey.ToolDraw, Args: data}, false))
	if err != nil {
		return a, nil, err
	}
	return a, result.Document, json.Unmarshal(result.Answer, &a)
}

func (s *Server) sendPDF(w http.ResponseWriter, r *http.Request, c *call, name string, document []byte) error {
	return s.sendFile(w, r, c, name+".pdf", "application/pdf", document)
}

func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, c *call, name, contentType string, document []byte) error {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(document)))
	return s.send(w, r, s.transfers, s.traveller(c), func(out io.Writer) error {
		_, err := out.Write(document)
		return err
	})
}

type sheetArgs struct {
	target
	survey.SheetArgs
}

type drawingArgs struct {
	target
	survey.DrawArgs
}

type paperAnswer struct {
	Building buildingRef `json:"building"`
	Sheet    string      `json:"sheet,omitempty" jsonschema:"id, for import_sheet; it is in the footer of every page"`
	Fields   int         `json:"fields,omitempty"`
	Pages    int         `json:"pages,omitempty"`
	Link     string      `json:"link"`
	Remark   string      `json:"remark"`
}

// sheetLink makes a sheet as the link will, so that the client learns at once whether there is anything to ask, and so
// that numbers from a photo of it can be entered.
func (m *client) sheetLink(in sheetArgs) (a paperAnswer, err error) {
	b, head, err := m.find(in)
	if err != nil {
		return a, err
	}
	made, _, err := m.s.makeSheet(m.r.Context(), m.c, b.ID, head.ID, in.SheetArgs)
	if err != nil {
		return a, err
	}
	q := url.Values{"room": in.Rooms}
	if in.Storey != "" {
		q.Set("storey", in.Storey)
	}
	if in.Everything {
		q.Set("everything", "on")
	}
	return paperAnswer{buildingRef{b.ID, b.Name}, made.ID, made.Fields, made.Pages, m.s.page(b.ID, "/sheets/pdf", q),
		"The PDF has fields to fill in; the person uploads it on the page " + m.s.page(b.ID, "/sheets", nil) + ". Values from a photo of the sheet go into import_sheet."}, nil
}

func (m *client) drawingLink(in drawingArgs) (a paperAnswer, err error) {
	b, head, err := m.find(in)
	if err != nil {
		return a, err
	}
	in.DrawArgs = in.Known()
	if _, _, err := m.s.draw(m.r.Context(), m.c, b.ID, head.ID, in.DrawArgs); err != nil {
		return a, err
	}
	q := url.Values{"type": {in.Type}}
	if in.Storey != "" {
		q.Set("storey", in.Storey)
	}
	if in.Furniture {
		q.Set("furniture", "on")
	}
	if in.Plot {
		q.Set("plot", "on")
	}
	if in.Planned {
		q.Set("planned", "on")
	}
	remark := "Drawn from the present state whenever it is opened. Print at 100 %."
	if in.Type == survey.WallsOfRoom {
		q.Set("room", in.Room)
		remark += " It has only the lines that somebody has seen and recorded. Tell the person to check with a detector before drilling, also where nothing is drawn."
	}
	if in.Type == survey.PanelsOnRoof {
		if in.Battens {
			q.Set("battens", "on")
		}
		if in.Field != "" {
			q.Set("field", in.Field)
		}
		remark += " It has only the rafters that somebody has recorded, with the source of every distance. It has no hooks, rails or loads: the maker of the mounting system and a professional work those out."
	}
	return paperAnswer{Building: buildingRef{b.ID, b.Name}, Link: m.s.page(b.ID, "/drawings/pdf", q), Remark: remark}, nil
}

func (s *Server) page(building, path string, q url.Values) string {
	address := s.Config.BaseURL.String() + "/buildings/" + building + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	return address
}

type returnedData struct {
	survey.ReturnedAnswer
	Building store.Building
	Date, By string
	Values   string // JSON; the values as they were on the sheet
}

// Doubtful reports whether a value waits for a tick.
func (d returnedData) Doubtful() bool {
	return slices.ContainsFunc(d.Held, func(v survey.PaperValue) bool { return v.Doubtful() })
}

// readSheet shows what a filled sheet would change.
func (s *Server) readSheet(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	if r.ContentLength > s.sheetLimit() {
		return s.showSheets(w, r, c, &Problem{Status: http.StatusRequestEntityTooLarge, Code: "E_TOO_LARGE", Args: []string{"limit", size(2 * s.Config.Limits.UploadBytes)}})
	}
	if err := s.fits(r, s.sheetLimit()); err != nil {
		return err
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return err
	}
	defer leave()
	fields, document, err := form(r)
	if err != nil {
		return err
	}
	data := returnedData{Building: b, Date: line(fields["date"], 10), By: line(fields["by"], 100)}
	args, err := json.Marshal(survey.ReturnedArgs{Date: data.Date, By: data.By})
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolReturned, Args: args, PDF: document}, true))
	switch code := fault.CodeOf(err); {
	case code == fault.Parse:
		return s.showSheets(w, r, c, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_PDF_UNREADABLE"})
	case code == fault.Limit:
		return s.showSheets(w, r, c, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_SHEET_VALUES"})
	case code == fault.Sheet || errors.Is(err, survey.ErrMemory) || errors.Is(err, survey.ErrTimeout):
		return s.showSheets(w, r, c, problemOf(onPaper(err)))
	case err != nil:
		return err
	}
	if err := json.Unmarshal(result.Answer, &data.ReturnedAnswer); err != nil {
		return err
	}
	if data.Handwriting || len(data.Entries) == 0 {
		return s.showSheets(w, r, c, &Problem{Status: http.StatusUnprocessableEntity, Code: "E_HANDWRITING"})
	}
	values, err := json.Marshal(data.Entries)
	if err != nil {
		return err
	}
	data.Values = string(values)
	s.render(w, c, http.StatusOK, "returned", "returned.title", data)
	return nil
}

var evidencePattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// enterSheet stores the values that the person has seen in the preview. They are read and judged again.
func (s *Server) enterSheet(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 {
		return &Problem{Status: http.StatusLengthRequired, Code: "E_LENGTH"}
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return err
	}
	defer leave()
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	args := survey.ImportArgs{Date: line(r.PostForm.Get("date"), 10), By: line(r.PostForm.Get("by"), 100), Sheet: line(r.PostForm.Get("sheet"), 8)}
	evidence := r.PostForm.Get("evidence")
	if err := json.Unmarshal([]byte(r.PostForm.Get("values")), &args.Entries); err != nil || !evidencePattern.MatchString(evidence) {
		return &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	head := r.PostForm.Get("head")
	if head != b.HeadID { // the preview was made for another state
		return store.ErrConflict
	}
	message := i18n.T(c.language, "returned.message", "sheet", args.Sheet)
	if args.Sheet == "" {
		message = i18n.T(c.language, "sheets.file")
	}
	tool := survey.Tool{Name: survey.ToolImport, Args: data, Evidence: evidence, Take: r.PostForm["take"], Chosen: true, Follow: r.PostForm["follow"]}
	if _, _, err := s.addVersion(r.Context(), c, store.NewVersion{Building: b.ID, Expected: head, Message: message, Via: "web"},
		s.work(r.Context(), c, b.ID, head, tool, true)); err != nil {
		return onPaper(err)
	}
	return redirect(w, r, "/buildings/"+b.ID)
}
