package web

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

const maxPictures = 8 << 20 // of all buildings together, packed

// pictures keeps the small drawings of the versions looked at last. They can always be made again, so they stay in
// memory and out of backups.
type pictures struct {
	mu     sync.Mutex
	recent []picture // the oldest first
	size   int
}

type picture struct {
	version string // with the language
	packed  []byte
}

func (p *pictures) get(version string) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.recent, func(x picture) bool { return x.version == version })
	if i < 0 {
		return nil
	}
	x := p.recent[i]
	p.recent = append(slices.Delete(p.recent, i, i+1), x)
	return x.packed
}

func (p *pictures) put(version string, packed []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slices.ContainsFunc(p.recent, func(x picture) bool { return x.version == version }) {
		return // two have asked at once
	}
	p.recent, p.size = append(p.recent, picture{version, packed}), p.size+len(packed)
	for p.size > maxPictures {
		p.size -= len(p.recent[0].packed)
		p.recent = slices.Delete(p.recent, 0, 1)
	}
}

// sendPictures sends the drawings of the head version in small. Whoever has them already costs one look at the rights.
func (s *Server) sendPictures(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.readable(r, c)
	if err != nil {
		return err
	}
	version := b.HeadID + "-" + c.language // there may be a word in them
	etag := `"` + version + "-" + survey.CoreVersion + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	packed := s.pictures.get(version)
	if packed == nil {
		result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolPictures, Language: c.language}, false))
		if err != nil {
			return dropHeaders(w, err)
		}
		packed = store.Pack(result.Document)
		s.pictures.put(version, packed)
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	return s.send(w, r, s.transfers, s.traveller(c), func(out io.Writer) error { return copyPacked(w, r, out, packed) })
}
