package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/quantity"
)

// The bill of quantities of the present state of a building.

var listTypes = map[string]string{
	"pdf": "application/pdf", "csv": "text/csv; charset=utf-8",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

type quantitiesData struct {
	survey.CountedAnswer
	Building     store.Building
	Place, Kind  string
	Source, View string // of the 3D view
	Groups       []lineGroup
	Files        []struct{ Name, Address string }
}

// lineGroup are the lines of one type with their total.
type lineGroup struct {
	quantity.Total
	Lines []countedLine
}

type countedLine struct{ quantity.Line }

// Marks are the ids a line marks in the 3D view: its objects, or the rooms if they were only counted.
func (l countedLine) Marks() string {
	if len(l.Objects) > 0 {
		return strings.Join(l.Objects, " ")
	}
	var rooms []string
	for _, p := range l.Places {
		if p.Room != "" {
			rooms = append(rooms, p.Room)
		}
	}
	return strings.Join(rooms, " ")
}

type lineText struct{ Name, Size, Amount, Details, Where, From string }

// In puts a line into words.
func (l countedLine) In(language string) lineText {
	return lineText{l.Name, l.SizeText(language), l.Amount(language), strings.Join(l.Details, " · "), l.Where(language), l.From(language)}
}

func (s *Server) quantitiesPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	args := survey.CountedArgs{Place: q.Get("place"), Kind: q.Get("kind")}
	result, err := s.count(r.Context(), c, b, args)
	if err != nil {
		return err
	}
	data := quantitiesData{Building: b, Place: args.Place, Kind: args.Kind, Source: "/api/v1/buildings/" + b.ID + "/versions/" + b.HeadID + "/geometry"}
	if err := json.Unmarshal(result.Answer, &data.CountedAnswer); err != nil {
		return err
	}
	for _, storey := range data.Storeys {
		here := storey.ID == args.Place
		for _, room := range storey.Rooms {
			here = here || room.ID == args.Place
		}
		if here {
			data.View = url.Values{"storey": {storey.ID}}.Encode()
		}
	}
	for _, total := range data.List.Totals {
		group := lineGroup{Total: total}
		for _, line := range data.List.Lines {
			if line.Group == total.Group && line.Type == total.Type && line.Unit == total.Unit {
				group.Lines = append(group.Lines, countedLine{line})
			}
		}
		data.Groups = append(data.Groups, group)
	}
	for _, format := range survey.QuantityFormats {
		query := url.Values{"format": {format}}
		if args.Place != "" {
			query.Set("place", args.Place)
		}
		if args.Kind != "" {
			query.Set("kind", args.Kind)
		}
		data.Files = append(data.Files, struct{ Name, Address string }{formatName(format), "/buildings/" + b.ID + "/quantities/file?" + query.Encode()})
	}
	s.render(w, c, http.StatusOK, "quantities", "quantities.title", data)
	return nil
}

func (s *Server) sendQuantities(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	args := survey.CountedArgs{Place: q.Get("place"), Kind: q.Get("kind"), Format: q.Get("format")}
	if listTypes[args.Format] == "" {
		return store.ErrNotFound
	}
	result, err := s.count(r.Context(), c, b, args)
	if err != nil {
		return onPaper(err)
	}
	return s.sendFile(w, r, c, i18n.T(c.language, "quantities.title")+"-"+fileName(b.Name)+"."+args.Format, listTypes[args.Format], result.Document)
}

func (s *Server) count(ctx context.Context, c *call, b store.Building, args survey.CountedArgs) (*survey.Result, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return s.Pool.DeriveFrom(ctx, c.person.ID, s.work(ctx, c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolCounted, Args: data}, false))
}

type quantityArgs struct {
	target
	survey.QuantityArgs
}

func (m *client) quantities(in quantityArgs) (answerOf, error) {
	a, err := question[quantityArgs](m, survey.ToolQuantities, false)(in)
	if err == nil {
		a.Remark = "The person can filter this list, see it in 3D and download it (PDF, XLSX, CSV): " + m.s.page(a.Building.ID, "/quantities", nil)
	}
	return a, err
}

// formatName is what people call a kind of file.
func formatName(format string) string {
	if format == "xlsx" {
		return "Excel"
	}
	return strings.ToUpper(format)
}
