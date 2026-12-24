package web

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// Uploads and downloads take memory for as long as the other side likes to take. So there is room for a few of them,
// one account cannot take all of it, nothing is read before it is clear that it may be, and whoever stalls is cut off.

// transfers counts what is on its way.
type transfers struct {
	mu        sync.Mutex
	limit     int
	own       int  // per account
	open      bool // everybody can have accounts, so it takes more than a number per account
	all       int
	new       int
	byAccount map[string]int
	byNetwork map[string]int
}

// traveller is whose transfer it is.
type traveller struct {
	account string
	network string // empty: not known, or that of an AI provider, which many people share
	new     bool   // the account is, see newcomer
}

func newTransfers(limit, own int, open bool) *transfers {
	return &transfers{limit: limit, own: own, open: open, byAccount: map[string]int{}, byNetwork: map[string]int{}}
}

// full tells whether there is no place for somebody. With open registration one network and all new accounts together
// get half of the places at most, new accounts in one network a quarter, and once half of them are taken, everybody gets
// one at a time.
func (t *transfers) full(who traveller) bool {
	if t.all >= t.limit || t.byAccount[who.account] >= t.own {
		return true
	}
	half, own := (t.limit+1)/2, (t.limit+1)/2
	if who.new {
		own = (t.limit + 3) / 4
	}
	return t.open && (who.network != "" && t.byNetwork[who.network] >= own || who.new && t.new >= half || t.all >= half && t.byAccount[who.account] > 0)
}

func (t *transfers) enter(who traveller) (leave func(), err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.full(who) {
		return nil, survey.ErrBusy
	}
	t.count(who, 1)
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.count(who, -1)
	}, nil
}

func (t *transfers) count(who traveller, by int) {
	t.all += by
	if who.new {
		t.new += by
	}
	if t.byAccount[who.account] += by; t.byAccount[who.account] == 0 {
		delete(t.byAccount, who.account)
	}
	if t.byNetwork[who.network] += by; t.byNetwork[who.network] == 0 {
		delete(t.byNetwork, who.network)
	}
}

// traveller is the person of a request.
func (s *Server) traveller(c *call) traveller {
	who := traveller{c.person.ID, c.origin.Network, s.newcomer(c.person)}
	if c.actor.GrantID() != "" {
		who.network = ""
	}
	return who
}

// newcomer tells whether an account is one of those that anybody can make as many of as they have addresses. The
// database draws the same line for storage, see lacks_room.
func (s *Server) newcomer(p *store.Person) bool {
	return s.Config.Registration == config.Open && !p.IsAdmin && time.Since(p.CreatedAt) < 30*24*time.Hour
}

// marked lets the pool of computations know as well.
func (s *Server) marked(r *http.Request, p *store.Person) *http.Request {
	if s.newcomer(p) {
		return r.WithContext(survey.AsNewcomer(r.Context()))
	}
	return r
}

func (t *transfers) running() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return float64(t.all)
}

// pace moves the deadline of a connection along with what gets through.
type pace struct {
	set   func(time.Time) error
	rate  int64 // bytes per second
	stall time.Duration
	begin time.Time
	done  int64
}

func (p *pace) next() {
	now := time.Now()
	if p.begin.IsZero() {
		p.begin = now
	}
	deadline := now.Add(p.stall)
	if whole := p.begin.Add(p.stall + time.Duration(p.done)*time.Second/time.Duration(p.rate)); whole.Before(deadline) {
		deadline = whole
	}
	_ = p.set(deadline) // only a test without a connection has none
}

func (s *Server) pace(set func(time.Time) error) pace {
	return pace{set: set, rate: s.Config.Limits.BytesPerSecond, stall: s.Config.Limits.Stall}
}

type pacedBody struct {
	io.ReadCloser
	pace
}

func (b *pacedBody) Read(data []byte) (int, error) {
	b.next()
	n, err := b.ReadCloser.Read(data)
	b.done += int64(n)
	if errors.Is(err, io.EOF) {
		_ = b.set(time.Time{}) // the server goes on reading to notice when the client leaves
	}
	return n, err
}

type pacedWriter struct {
	io.Writer
	pace
}

func (w *pacedWriter) Write(data []byte) (int, error) {
	w.next()
	n, err := w.Writer.Write(data)
	w.done += int64(n)
	return n, err
}

// fits refuses a body that says that it is too large, or says nothing.
func (s *Server) fits(r *http.Request, limit int64) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		limit = min(limit, s.Config.Limits.UploadBytes) // no form around the file
	}
	switch {
	case r.ContentLength < 0:
		return &Problem{Status: http.StatusLengthRequired, Code: "E_LENGTH"}
	case r.ContentLength > limit:
		return &http.MaxBytesError{Limit: min(limit, s.Config.Limits.UploadBytes)}
	}
	return nil
}

// stopReading ends a request that is refused. The HTTP server reads the rest of a small body before it answers, and would
// wait for a client that sends nothing.
func stopReading(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength != 0 {
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Second))
	}
}

// receive makes room for a large body. It has to run after everything that can be refused without the body.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, c *call) (leave func(), err error) {
	if leave, err = s.transfers.enter(s.traveller(c)); err != nil {
		return nil, err
	}
	l, control := s.Config.Limits, http.NewResponseController(w)
	longest := l.Stall + time.Duration(r.ContentLength/l.BytesPerSecond+1)*time.Second
	_ = control.SetWriteDeadline(time.Now().Add(longest + 2*(l.DeriveWait+l.DeriveTimeout) + 30*time.Second))
	r.Body = &pacedBody{r.Body, s.pace(control.SetReadDeadline)}
	return leave, nil
}

// receiving is receive for the API. A repeated request with an Idempotency-Key skips the check: what it asks for has been
// done, and the first answer is waiting.
func (s *Server) receiving(limit int64, check, fn handlerFunc) http.HandlerFunc {
	return s.handle(signedIn, limit, func(w http.ResponseWriter, r *http.Request, c *call) error {
		if err := s.fits(r, limit); err != nil {
			return err
		}
		known := false
		if key := r.Header.Get("Idempotency-Key"); keyPattern.MatchString(key) {
			if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
				known, err = tx.KnowsKey(r.Context(), key)
				return err
			}); err != nil {
				return err
			}
		}
		if !known {
			if err := check(w, r, c); err != nil {
				return err
			}
		}
		leave, err := s.receive(w, r, c)
		if err != nil {
			return err
		}
		defer leave() // once the answer is written
		return s.idempotent(fn)(w, r, c)
	})
}

// send streams a large answer. An error after the first byte cuts the connection, so that nobody takes half a file for a
// whole one.
func (s *Server) send(w http.ResponseWriter, r *http.Request, places *transfers, who traveller, stream func(io.Writer) error) error {
	if r.Method == http.MethodHead {
		return nil
	}
	leave, err := places.enter(who)
	if err != nil {
		return dropHeaders(w, err)
	}
	defer leave()
	out := &pacedWriter{w, s.pace(http.NewResponseController(w).SetWriteDeadline)}
	err = stream(out)
	switch {
	case err == nil:
		return nil
	case out.done == 0:
		return dropHeaders(w, err)
	case errors.Is(err, os.ErrDeadlineExceeded):
		note(r, func(i *info) { i.code, i.err = "E_TOO_SLOW", err })
	default:
		note(r, func(i *info) { i.code, i.err = "E_CANCELED", err }) // most likely; the error is in the log
	}
	panic(http.ErrAbortHandler)
}

// dropHeaders takes back what was meant for the content.
func dropHeaders(w http.ResponseWriter, err error) error {
	w.Header().Set("Cache-Control", "private, no-store")
	for _, name := range []string{"Content-Encoding", "Content-Length", "Content-Disposition", "ETag"} {
		w.Header().Del(name)
	}
	return err
}
