package web

import (
	"io"
	"net/http"

	"github.com/layer87-labs/nosquare/examples"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The examples are part of the program. Showing them costs a visitor's request no computation and no database, and their
// paths have nothing in common with those of buildings.

type example struct {
	Name, Preview string
	Info          survey.Summary
	Source        string // of the viewer; changes with the content

	packed []byte
}

func loadExamples() (all []*example) {
	for _, name := range examples.Names {
		raw, err := examples.Geometry(name)
		if err != nil {
			panic(err) // embedded, so it is there
		}
		e := &example{Name: name, packed: store.Pack(raw)}
		if e.Info, e.Preview, err = survey.Overview(raw); err != nil {
			panic(err)
		}
		e.Source = "/examples/" + name + "/geometry?v=" + fingerprint(raw)
		all = append(all, e)
	}
	return all
}

func (e *example) in(language string) cardView {
	name := e.Info.Name
	if own := e.Info.Names[language]; own != "" {
		name = own
	}
	return cardView{store.Card{Building: store.Building{ID: e.Name, Name: name}, Preview: e.Preview}, e.Info}
}

// open serves a page without looking who asks: no cookie is read and the database is not touched.
func (s *Server) open(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := s.newCall(r)
		if err := fn(w, r, c); err != nil {
			s.fail(w, r, c, err)
		}
	}
}

func (s *Server) example(r *http.Request) (*example, error) {
	for _, e := range s.examples {
		if e.Name == r.PathValue("example") {
			return e, nil
		}
	}
	return nil, store.ErrNotFound
}

func (s *Server) examplesPage(w http.ResponseWriter, _ *http.Request, c *call) error {
	if len(s.examples) == 0 {
		return store.ErrNotFound
	}
	var cards []cardView
	for _, e := range s.examples {
		cards = append(cards, e.in(c.language))
	}
	s.render(w, c, http.StatusOK, "examples", "examples.title", cards)
	return nil
}

func (s *Server) examplePage(w http.ResponseWriter, r *http.Request, c *call) error {
	e, err := s.example(r)
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "example", "examples.title", e)
	return nil
}

func (s *Server) exampleGeometry(w http.ResponseWriter, r *http.Request, c *call) error {
	e, err := s.example(r)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if "/examples/"+e.Name+"/geometry?"+r.URL.RawQuery == e.Source { // the address names this very content
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("Content-Type", "application/json")
	return s.send(w, r, s.visits, traveller{account: c.origin.Network}, func(out io.Writer) error { return copyPacked(w, r, out, e.packed) })
}
