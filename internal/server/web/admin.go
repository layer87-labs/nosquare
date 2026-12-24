package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// The administration knows accounts and numbers. It has no way to a building of somebody else, not even to its name.

const (
	accountsPerPage = 25
	stepsPerPage    = 50
)

// gauge is something that has a limit.
type gauge struct {
	Name, Now, Limit string
	Percent, Warn    int
}

// High warns while there is still time to do something.
func (g gauge) High() bool { return g.Percent >= g.Warn }

type adminData struct {
	Proxied  bool // see noticeProxy
	Erased   bool // an account, just before
	Gauges   []gauge
	Counts   store.Counts
	Requests []store.AccessRequest
	Accounts []store.AccountSummary
	Text     string // that is looked for
	Status   string
	Typed    string // address to let in
	Problem  *Problem
	pager
}

// pager leads through a long list.
type pager struct {
	Before, After string // links, empty at the ends
	From, To, All int
}

var accountStates = []string{"active", "disabled", "closed"}

// States are the ones a list can be cut down to.
func (adminData) States() []string { return accountStates }

func pageNumber(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(n, 1), 100_000)
}

func (s *Server) adminPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.administration(w, r, c, "", nil)
}

func (s *Server) administration(w http.ResponseWriter, r *http.Request, c *call, typed string, problem *Problem) error {
	ctx, page := r.Context(), pageNumber(r)
	data := adminData{Proxied: s.proxied.Load(), Erased: r.URL.Query().Get("done") == "erase", Text: line(r.URL.Query().Get("q"), 100), Status: r.URL.Query().Get("status"), Typed: typed, Problem: problem}
	if !slices.Contains(accountStates, data.Status) {
		data.Status = ""
	}
	mails, joined := 0, 0
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) (err error) {
		if s.Config.Registration != config.Open {
			if data.Requests, err = tx.AccessRequests(ctx); err != nil {
				return err
			}
		}
		if data.Counts, err = tx.InstanceCounts(ctx); err != nil {
			return err
		}
		if mails, err = tx.Counted(ctx, jobs.MailsOfTheDay, 24*time.Hour); err != nil {
			return err
		}
		if joined, err = tx.Counted(ctx, auth.NewAccounts, 24*time.Hour); err != nil {
			return err
		}
		data.Accounts, err = tx.Accounts(ctx, store.AccountSearch{Text: data.Text, Status: data.Status, Limit: accountsPerPage, Skip: (page - 1) * accountsPerPage})
		return err
	}); err != nil {
		return err
	}
	l, v := s.Config.Limits, View{Language: c.language}
	add := func(name, now, limit string, part, whole int64) {
		data.Gauges = append(data.Gauges, gauge{i18n.T(c.language, name), now, limit, int(100 * part / max(whole, 1)), 80})
	}
	add("admin.storage", v.Size(data.Counts.AllBytes), v.Size(l.AllBytes), data.Counts.AllBytes, l.AllBytes)
	add("admin.mails", strconv.Itoa(mails), strconv.Itoa(l.MailsPerDay), int64(mails), int64(l.MailsPerDay))
	if s.Config.Registration == config.Open {
		data.Gauges[1].Warn = 40 // at half of them nobody new gets one, see jobs.Standing
		add("admin.joined", strconv.Itoa(joined), strconv.Itoa(l.NewAccounts), int64(joined), int64(l.NewAccounts))
	}
	if n := len(data.Accounts); n > 0 {
		data.From, data.All = (page-1)*accountsPerPage+1, int(data.Accounts[0].Found)
		data.To = data.From + n - 1
	}
	query := url.Values{}
	if data.Text != "" {
		query.Set("q", data.Text)
	}
	if data.Status != "" {
		query.Set("status", data.Status)
	}
	data.between("/admin", query, page, data.To < data.All)
	status := http.StatusOK
	if problem != nil {
		status = problem.Status
		note(r, func(i *info) { i.code = problem.Code })
	}
	s.render(w, c, status, "admin", "admin.title", data)
	return nil
}

func (p *pager) between(path string, query url.Values, page int, more bool) {
	link := func(n int) string {
		if n > 1 {
			query.Set("page", strconv.Itoa(n))
		} else {
			query.Del("page")
		}
		if len(query) == 0 {
			return path
		}
		return path + "?" + query.Encode()
	}
	if page > 1 {
		p.Before = link(page - 1)
	}
	if more {
		p.After = link(page + 1)
	}
}

func (s *Server) decideRequest(w http.ResponseWriter, r *http.Request, c *call) error {
	id, decision := r.PathValue("id"), r.PostFormValue("decision")
	if !store.IsID(id) || decision != "approve" && decision != "reject" {
		return store.ErrNotFound
	}
	if err := s.Auth.Decide(r.Context(), c.actor, c.origin, id, decision == "approve"); err != nil {
		return err
	}
	return redirect(w, r, "/admin")
}

// letIn gives somebody an account who has not asked for one here.
func (s *Server) letIn(w http.ResponseWriter, r *http.Request, c *call) error {
	typed := strings.TrimSpace(r.PostFormValue("email"))
	email, err := config.NormalizeEmail(typed)
	if err != nil {
		return s.administration(w, r, c, typed, &Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"})
	}
	id, err := s.Auth.LetIn(r.Context(), c.actor, c.origin, email, c.language)
	if errors.Is(err, auth.ErrLocked) || errors.Is(err, auth.ErrTooMany) {
		return s.administration(w, r, c, typed, problemOf(err))
	} else if err != nil {
		return err
	}
	return redirect(w, r, "/admin/accounts/"+id+"?done=let_in")
}

type adminAccountData struct {
	store.AccountSummary
	Done         string // what has just happened
	DefaultLimit int
	New          bool // and therefore with less room, see newcomer
	NewBytes     int64
	NewsSince    *time.Time // agreed to news
	Erased       time.Time  // when a closed account is gone for good
	Farewell     store.Farewell
	Until        time.Time
	BackupDays   int
	Problem      *Problem
	Now          bool // the page is about erasing at once
}

// removedMail tells somebody that their account was deleted, and until when they can have it back.
func (s *Server) removedMail(language, email, trace string, until time.Time) store.Mail {
	letter := mail.Write(&s.Config, language, mail.Removed, "day", mail.Day(language, until), "days", fmt.Sprint(s.Config.BackupDays),
		"link", s.Config.BaseURL.String()+"/sign-in")
	return store.Mail{Kind: store.MailRemoved, Recipient: email, TraceID: trace,
		Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language}
}

// steps of an administrator, and whether they may meet another administrator.
var steps = map[string]bool{"limit": true, "lock": false, "unlock": true, "sessions": true, "news": true, "delete": false, "let_in": true}

func (s *Server) administered(r *http.Request, c *call, tx *store.Tx) (data adminAccountData, err error) {
	id := r.PathValue("id")
	if !store.IsID(id) {
		return data, store.ErrNotFound
	}
	if data.AccountSummary, err = tx.AccountOf(r.Context(), id); err != nil {
		return data, err
	}
	if data.NewsSince, err = tx.NewsSince(r.Context(), id); err != nil {
		return data, err
	}
	data.DefaultLimit, data.BackupDays, data.Until = s.Config.Limits.Buildings, s.Config.BackupDays, time.Now().Add(comeBack)
	data.New = data.BuildingLimit == nil && s.newcomer(&store.Person{IsAdmin: data.IsAdmin, CreatedAt: data.CreatedAt})
	data.NewBytes = s.Config.Limits.NewAccountBytes
	if data.ClosedAt != nil {
		data.Erased = data.ClosedAt.Add(comeBack)
	}
	return data, nil
}

func (s *Server) adminAccountPage(w http.ResponseWriter, r *http.Request, c *call) error {
	var data adminAccountData
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		data, err = s.administered(r, c, tx)
		return err
	}); err != nil {
		return err
	}
	if done := r.URL.Query().Get("done"); done != "delete" {
		if _, ok := steps[done]; ok {
			data.Done = done
		}
	}
	s.render(w, c, http.StatusOK, "adminaccount", "admin.account", data)
	return nil
}

func (s *Server) administerAccount(w http.ResponseWriter, r *http.Request, c *call) error {
	ctx, step := r.Context(), r.PostFormValue("step")
	id := r.PathValue("id")
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		account, err := s.administered(r, c, tx)
		if err != nil {
			return err
		}
		if account.IsAdmin && !steps[step] {
			return &Problem{Status: http.StatusConflict, Code: "E_ADMINISTRATOR"}
		}
		details := map[string]string{}
		switch step {
		case "lock":
			err = tx.Lock(ctx, id, true)
		case "unlock":
			err = tx.Lock(ctx, id, false)
		case "sessions":
			err = tx.SignOutEverywhere(ctx, id)
		case "news":
			err = tx.EndNews(ctx, id)
		case "limit":
			var limit *int
			if text := strings.TrimSpace(r.PostFormValue("limit")); text != "" {
				n, err := strconv.Atoi(text)
				if err != nil || n < 0 || n > 10_000 {
					return &Problem{Status: http.StatusBadRequest, Code: "E_NUMBER"}
				}
				limit = &n
			}
			details["limit"] = cmp.Or(strings.TrimSpace(r.PostFormValue("limit")), fmt.Sprint(s.Config.Limits.Buildings))
			err = tx.SetLimit(ctx, id, limit)
		default:
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		return tx.Audit(ctx, c.origin, "", "administer."+step, id, details)
	}); err != nil {
		return err
	}
	if step == "sessions" && id == c.person.ID {
		return redirect(w, r, "/sign-in")
	}
	return redirect(w, r, "/admin/accounts/"+id+"?done="+step)
}

func (s *Server) adminDeletePage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.deleting(w, r, c, nil)
}

// atOnce tells whether a request is about erasing, which leaves no 30 days to come back.
func atOnce(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/erase") }

func (s *Server) deleting(w http.ResponseWriter, r *http.Request, c *call, problem *Problem) error {
	var data adminAccountData
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		if data, err = s.administered(r, c, tx); err != nil {
			return err
		}
		if data.IsAdmin {
			return &Problem{Status: http.StatusConflict, Code: "E_ADMINISTRATOR"}
		}
		if data.Now = atOnce(r); data.ClosedAt != nil && !data.Now {
			return store.ErrNotFound
		}
		data.Farewell, err = tx.FarewellOf(r.Context(), data.ID)
		return err
	}); err != nil {
		return err
	}
	status := http.StatusOK
	if data.Problem = problem; problem != nil {
		status = problem.Status
	}
	title := "admin.delete"
	if data.Now {
		title = "admin.erase"
	}
	s.render(w, c, status, "admindelete", title, data)
	return nil
}

func (s *Server) adminDelete(w http.ResponseWriter, r *http.Request, c *call) error {
	ctx, wrong := r.Context(), false
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		account, err := s.administered(r, c, tx)
		if err != nil {
			return err
		}
		if account.IsAdmin {
			return &Problem{Status: http.StatusConflict, Code: "E_ADMINISTRATOR"}
		}
		if wrong = !strings.EqualFold(strings.TrimSpace(r.PostFormValue("email")), account.Email); wrong {
			return nil
		}
		if atOnce(r) {
			if err := tx.Audit(ctx, c.origin, "", "administer.erase", account.ID, nil); err != nil {
				return err
			}
			return tx.Erase(ctx, account.ID)
		}
		if err := tx.CloseAccountOf(ctx, account.ID); err != nil {
			return err
		}
		if err := tx.Audit(ctx, c.origin, "", "administer.delete", account.ID, nil); err != nil || account.Status == "disabled" {
			return err // somebody who is locked out could do nothing about it
		}
		locale, err := tx.LocaleOf(ctx, account.Email)
		if err != nil {
			return err
		}
		return tx.Queue(ctx, s.removedMail(i18n.Known(locale), account.Email, c.origin.TraceID, account.Until), 24*time.Hour)
	}); err != nil {
		return err
	}
	if wrong {
		return s.deleting(w, r, c, &Problem{Status: http.StatusBadRequest, Code: "E_CONFIRM_ADDRESS"})
	}
	if atOnce(r) {
		return redirect(w, r, "/admin?done=erase")
	}
	s.Auth.Kick()
	return redirect(w, r, "/admin/accounts/"+r.PathValue("id"))
}

type adminLogData struct {
	Entries []store.AdminEntry
	pager
}

type adminMailsData struct {
	Mails []store.MailRecord
	pager
}

func (s *Server) adminMailsPage(w http.ResponseWriter, r *http.Request, c *call) error {
	var data adminMailsData
	page := pageNumber(r)
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		data.Mails, err = tx.MailRecords(r.Context(), stepsPerPage, (page-1)*stepsPerPage)
		return err
	}); err != nil {
		return err
	}
	if n := len(data.Mails); n > 0 {
		data.From, data.All = (page-1)*stepsPerPage+1, int(data.Mails[0].Found)
		data.To = data.From + n - 1
	}
	data.between("/admin/mails", url.Values{}, page, data.To < data.All)
	s.render(w, c, http.StatusOK, "adminmails", "admin.mail_list", data)
	return nil
}

func (s *Server) adminLogPage(w http.ResponseWriter, r *http.Request, c *call) error {
	var data adminLogData
	page, more := pageNumber(r), false
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		data.Entries, err = tx.AdminLog(r.Context(), stepsPerPage+1, (page-1)*stepsPerPage)
		return err
	}); err != nil {
		return err
	}
	if more = len(data.Entries) > stepsPerPage; more {
		data.Entries = data.Entries[:stepsPerPage]
	}
	data.between("/admin/log", url.Values{}, page, more)
	s.render(w, c, http.StatusOK, "adminlog", "admin.log", data)
	return nil
}
