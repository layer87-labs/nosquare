package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// Problem is an error as a client sees it. Its texts are in the message catalogue under "error.<code>" and
// "next.<code>".
type Problem struct {
	Status int
	Code   string            // stable
	Args   []string          // placeholders of the texts
	Errors fault.List        // problems of the uploaded files
	Closed bool              // whether they keep the building itself from opening
	Extra  map[string]string // further members of the JSON body
}

func (p *Problem) Error() string { return p.Code }

// problemOf translates an error of the inner packages. Whatever is not known is a 500 without details.
func problemOf(err error) *Problem {
	var problem *Problem
	var quota *store.QuotaError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &problem):
		return problem
	case errors.Is(err, store.ErrNotFound):
		return &Problem{Status: http.StatusNotFound, Code: "E_NOT_FOUND"}
	case errors.Is(err, store.ErrForbidden):
		return &Problem{Status: http.StatusForbidden, Code: "E_FORBIDDEN"}
	case errors.Is(err, store.ErrConflict):
		return &Problem{Status: http.StatusPreconditionFailed, Code: "E_VERSION_CONFLICT"}
	case errors.Is(err, store.ErrLastOwner):
		return &Problem{Status: http.StatusConflict, Code: "E_LAST_OWNER"}
	case errors.Is(err, store.ErrMember):
		return &Problem{Status: http.StatusConflict, Code: "E_MEMBER"}
	case errors.Is(err, store.ErrInvited):
		return &Problem{Status: http.StatusConflict, Code: "E_INVITED"}
	case errors.As(err, &quota) && quota.Quota == "buildings" && quota.Limit == 0:
		return &Problem{Status: http.StatusForbidden, Code: "E_NO_OWN_BUILDINGS"}
	case errors.As(err, &quota):
		limit := strconv.FormatInt(quota.Limit, 10)
		args := []string{"limit", limit}
		if !quota.Again.IsZero() {
			args = append(args, "again", quota.Again.UTC().Format("2006-01-02 15:04 UTC"))
		}
		if quota.Quota == "new_account_bytes" {
			args[1] = size(quota.Limit)
		}
		return &Problem{Status: http.StatusForbidden, Code: "E_QUOTA_" + strings.ToUpper(quota.Quota), Args: args,
			Extra: map[string]string{"quota": quota.Quota, "limit": limit}}
	case errors.Is(err, os.ErrDeadlineExceeded): // of the connection
		return &Problem{Status: http.StatusRequestTimeout, Code: "E_TOO_SLOW"}
	case errors.Is(err, context.Canceled): // whoever asked has gone; nobody reads this, and it is no fault of the server
		return &Problem{Status: http.StatusRequestTimeout, Code: "E_CANCELED"}
	case errors.Is(err, survey.ErrBusy):
		return &Problem{Status: http.StatusServiceUnavailable, Code: "E_BUSY"}
	case errors.Is(err, survey.ErrTimeout):
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_DERIVE_TIMEOUT"}
	case errors.Is(err, survey.ErrMemory):
		return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_DERIVE_MEMORY"}
	case errors.Is(err, auth.ErrTooManyInvitations):
		return &Problem{Status: http.StatusTooManyRequests, Code: "E_TOO_MANY_INVITATIONS"}
	case errors.Is(err, auth.ErrTooMany):
		return &Problem{Status: http.StatusTooManyRequests, Code: "E_TOO_MANY_MAILS"}
	case errors.Is(err, auth.ErrAddress):
		return &Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"}
	case errors.Is(err, auth.ErrLocked):
		return &Problem{Status: http.StatusConflict, Code: "E_LOCKED"}
	case errors.Is(err, auth.ErrFull):
		return &Problem{Status: http.StatusTooManyRequests, Code: "E_TOO_MANY_ACCOUNTS"}
	case errors.Is(err, auth.ErrInvalid):
		return &Problem{Status: http.StatusForbidden, Code: "E_SIGN_IN_INVALID"}
	case errors.As(err, &tooLarge):
		return &Problem{Status: http.StatusRequestEntityTooLarge, Code: "E_TOO_LARGE", Args: []string{"limit", size(tooLarge.Limit)}}
	}
	// problems of the building itself keep the codes of the core
	if code := fault.CodeOf(err); code != "" && code != fault.IO {
		problems := fault.All(err)
		return &Problem{Status: http.StatusUnprocessableEntity, Code: string(code), Errors: problems[:min(len(problems), maxProblems)],
			Closed: errors.As(err, new(*survey.Unopened))}
	}
	return &Problem{Status: http.StatusInternalServerError, Code: "E_INTERNAL"}
}

const maxProblems = 100 // of one upload; whoever has more starts with these

func size(bytes int64) string {
	if bytes >= 1<<20 {
		return strconv.FormatInt(bytes>>20, 10) + " MB"
	}
	return strconv.FormatInt(bytes>>10, 10) + " kB"
}

func (p *Problem) text(language string) string {
	if _, ok := i18n.Lookup(language, "error."+p.Code); !ok { // a code of the core; its own messages are in Errors
		return i18n.T(language, "error.E_BUILDING")
	}
	return i18n.T(language, "error."+p.Code, p.Args...)
}

func (p *Problem) next(language string) string {
	if _, ok := i18n.Lookup(language, "error."+p.Code); !ok {
		return i18n.T(language, "next.E_BUILDING")
	}
	text, _ := i18n.Lookup(language, "next."+p.Code)
	return text
}

// fail answers with an error, as a page or as RFC 9457 JSON.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, c *call, err error) {
	p := problemOf(err)
	if len(p.Errors) > 0 {
		told := *p
		told.Errors = nil
		for _, x := range p.Errors {
			told.Errors = append(told.Errors, x.In(c.language))
		}
		p = &told
	}
	stopReading(w, r)
	note(r, func(i *info) { i.code, i.err = p.Code, err })
	if p.Code == "E_BUSY" {
		w.Header().Set("Retry-After", "10")
	}
	if !c.api {
		s.render(w, c, p.Status, "error", "error.page", s.wayBack(r, c, p))
		return
	}
	body := map[string]any{
		"type": "about:blank", "title": http.StatusText(p.Status), "status": p.Status, "detail": p.text(c.language),
		"code": p.Code, "trace_id": c.origin.TraceID,
	}
	if next := p.next(c.language); next != "" {
		body["next"] = next
	}
	if len(p.Errors) > 0 {
		body["errors"] = p.Errors
	}
	for key, value := range p.Extra {
		body[key] = value
	}
	writeJSON(w, p.Status, "application/problem+json", body)
}

type errorData struct {
	Problem  *Problem
	Building store.Building // set when an earlier version of it may help
}

// wayBack looks whether a building that cannot be opened has earlier versions. Where a limit was met, the page may have
// asked for too much itself, so the words for it are careful. Any other wrong question is no reason to go back.
func (s *Server) wayBack(r *http.Request, c *call, p *Problem) errorData {
	data := errorData{Problem: p}
	id := r.PathValue("building")
	looks := r.Method == http.MethodGet || r.Pattern == "POST /buildings/{building}/ground" // its previews store nothing
	if !looks || !store.IsID(id) || !p.Closed && !slices.Contains([]string{string(fault.Limit), "E_DERIVE_MEMORY", "E_DERIVE_TIMEOUT"}, p.Code) {
		return data
	}
	_ = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error { // without an answer the page only says less
		b, err := tx.Building(r.Context(), id)
		if err != nil {
			return err
		}
		versions, err := tx.Versions(r.Context(), id)
		if err == nil && len(versions) > 1 {
			data.Building = b
		}
		return err
	})
	return data
}

// note adds something to the log line of a request.
func note(r *http.Request, change func(*info)) {
	if found, ok := r.Context().Value(infoKey{}).(*info); ok {
		change(found)
	}
}

func writeJSON(w http.ResponseWriter, status int, contentType string, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err) // only our own types get here
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n')) // the client may have gone
}
