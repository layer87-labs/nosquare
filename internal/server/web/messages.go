package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// Messages of the administration to the users. Service messages go to every active account, news only to people who
// agreed; the database decides who that is.

const (
	messageLimit    = 128 << 10 // of the form with the texts in both languages
	maxSubject      = 150
	maxText         = 5000
	messagesPerPage = 25
)

// askingForNews tells whether people are asked if they want news.
func (s *Server) askingForNews() bool { return s.Config.News && s.Config.SMTP.Host != "" }

// setNews records what somebody says about news, with the words they have read.
func (s *Server) setNews(w http.ResponseWriter, r *http.Request, c *call) error {
	wanted := r.PostFormValue("wanted") == "yes" && r.PostFormValue("no") == ""
	if wanted && !s.askingForNews() {
		return store.ErrNotFound
	}
	wording := i18n.T(c.language, "news.title") + ": " + i18n.T(c.language, "news.consent", "instance", s.Config.InstanceName)
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error { return tx.SetNews(r.Context(), wanted, wording) }); err != nil {
		return err
	}
	if r.PostFormValue("next") == "buildings" {
		return redirect(w, r, startPage)
	}
	return redirect(w, r, "/account?saved")
}

type unsubscribeData struct {
	Token string
	Done  bool
}

// unsubscribePage changes nothing: the scanners of mail providers open every link.
func (s *Server) unsubscribePage(w http.ResponseWriter, r *http.Request, c *call) error {
	s.render(w, c, http.StatusOK, "unsubscribe", "unsubscribe.title", unsubscribeData{Token: r.PathValue("token")})
	return nil
}

// unsubscribe ends the news, for the button of that page and for mail programs. The answer is the same for a link that
// nobody was sent.
func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.Store.As(r.Context(), store.Anonymous, func(tx *store.Tx) error {
		return tx.Unsubscribe(r.Context(), store.Hash(r.PathValue("token")))
	}); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "unsubscribe", "unsubscribe.title", unsubscribeData{Done: true})
	return nil
}

// Administration ---------------------------------------------------------------------------------------------------------

type messagesData struct {
	Messages []store.Message
	pager
}

func (s *Server) messagesPage(w http.ResponseWriter, r *http.Request, c *call) error {
	var data messagesData
	page := pageNumber(r)
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		data.Messages, err = tx.Messages(r.Context(), messagesPerPage, (page-1)*messagesPerPage)
		return err
	}); err != nil {
		return err
	}
	if n := len(data.Messages); n > 0 {
		data.All, data.To = int(data.Messages[0].Found), (page-1)*messagesPerPage+n
	}
	data.between("/admin/messages", url.Values{}, page, data.To < data.All)
	s.render(w, c, http.StatusOK, "adminmessages", "message.title", data)
	return nil
}

type messageForm struct {
	store.Message
	News    bool // whether there are any here
	Problem *Problem
}

func (s *Server) messageForm(w http.ResponseWriter, c *call, status int, data messageForm) {
	data.News = s.Config.News
	title := "message.new"
	if data.ID != "" {
		title = "message.change"
	}
	s.render(w, c, status, "adminmessageedit", title, data)
}

func (s *Server) newMessagePage(w http.ResponseWriter, _ *http.Request, c *call) error {
	s.messageForm(w, c, http.StatusOK, messageForm{})
	return nil
}

func (s *Server) editMessagePage(w http.ResponseWriter, r *http.Request, c *call) error {
	message, err := s.message(r, c)
	if err != nil {
		return err
	}
	if message.State != "draft" {
		return store.ErrNotFound
	}
	s.messageForm(w, c, http.StatusOK, messageForm{Message: message})
	return nil
}

func (s *Server) message(r *http.Request, c *call) (m store.Message, err error) {
	id := r.PathValue("id")
	if !store.IsID(id) {
		return m, store.ErrNotFound
	}
	err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		m, err = tx.MessageOf(r.Context(), id)
		return err
	})
	return m, err
}

// writeMessage stores a new draft or changes one, and shows it.
func (s *Server) writeMessage(w http.ResponseWriter, r *http.Request, c *call) error {
	id := r.PathValue("id")
	if id != "" && !store.IsID(id) {
		return store.ErrNotFound
	}
	texts := func(language string) store.Texts { // one more than allowed, so that nothing is cut in silence
		return store.Texts{Subject: line(r.PostFormValue("subject_"+language), maxSubject+1), Text: clean(r.PostFormValue("text_"+language), maxText+1)}
	}
	m := store.Message{ID: id, Kind: r.PostFormValue("kind"), English: texts("en"), German: texts("de")}
	if m.Kind != store.MessageService && (m.Kind != store.MessageNews || !s.Config.News) {
		return store.ErrNotFound
	}
	for _, t := range []store.Texts{m.English, m.German} {
		if t.Subject == "" || t.Text == "" || utf8.RuneCountInString(t.Subject) > maxSubject || utf8.RuneCountInString(t.Text) > maxText {
			problem := &Problem{Status: http.StatusBadRequest, Code: "E_MESSAGE"}
			note(r, func(i *info) { i.code = problem.Code })
			s.messageForm(w, c, problem.Status, messageForm{Message: m, Problem: problem})
			return nil
		}
	}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		if id != "" {
			return tx.ChangeMessage(r.Context(), m)
		}
		id, err = tx.DraftMessage(r.Context(), m)
		return err
	}); err != nil {
		return err
	}
	return redirect(w, r, "/admin/messages/"+id)
}

type messageData struct {
	Message      store.Message
	Reach        int64 // people it would go to now
	PerDay, Days int
	Tested       bool
	Code         bool // is on its way to the administrator
	Problem      *Problem
}

func (s *Server) messagePage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.showMessage(w, r, c, nil)
}

func (s *Server) showMessage(w http.ResponseWriter, r *http.Request, c *call, problem *Problem) error {
	message, err := s.message(r, c)
	if err != nil {
		return err
	}
	data := messageData{Message: message, PerDay: s.Config.Limits.MessagesPerDay, Tested: r.URL.Query().Has("tested"),
		Code: r.URL.Query().Has("code") || problem != nil && problem.Code == "E_MESSAGE_CODE", Problem: problem}
	if message.State == "draft" {
		if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
			data.Reach, err = tx.MessageReach(r.Context(), message.Kind)
			return err
		}); err != nil {
			return err
		}
		data.Days = (int(data.Reach) + data.PerDay - 1) / max(data.PerDay, 1)
	}
	status := http.StatusOK
	if problem != nil {
		status = problem.Status
		note(r, func(i *info) { i.code = problem.Code })
	}
	w.Header().Set("Content-Security-Policy", contentPolicy+"; frame-src 'self'")
	s.render(w, c, status, "adminmessage", "message.title", data)
	return nil
}

// messageMail shows a message the way it arrives, for the frame on its page. The policy of the answer lets nothing run
// and nothing load, whatever the text is.
func (s *Server) messageMail(w http.ResponseWriter, r *http.Request, c *call) error {
	message, err := s.message(r, c)
	if err != nil {
		return err
	}
	letter := s.testMail(message, c.person.Email, i18n.Known(r.URL.Query().Get("language")))
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox")
	h.Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(mail.Shown(letter.HTML))) // the client may have gone
	return nil
}

// testMail is a message as it arrives, with a link to end the news that ends nothing.
func (s *Server) testMail(m store.Message, to, language string) store.Mail {
	link := ""
	if m.Kind == store.MessageNews {
		link = s.Config.BaseURL.String() + "/unsubscribe/test"
	}
	return jobs.MessageMail(&s.Config, store.Recipient{Kind: m.Kind, Email: to, Language: language,
		SubjectEN: m.English.Subject, TextEN: m.English.Text, SubjectDE: m.German.Subject, TextDE: m.German.Text}, link)
}

// messageStep takes one of the steps that change nothing in the texts. Sending takes two: "confirm" with the number of
// people brings a code by mail, "send" needs that code.
func (s *Server) messageStep(w http.ResponseWriter, r *http.Request, c *call) error {
	ctx, step := r.Context(), r.PathValue("step")
	message, err := s.message(r, c)
	if err != nil {
		return err
	}
	switch step {
	case "test", "confirm", "send":
		if s.Config.SMTP.Host == "" {
			return &Problem{Status: http.StatusConflict, Code: "E_NO_MAIL"}
		} else if step != "test" && message.Kind == store.MessageNews && !s.Config.News {
			return store.ErrNotFound
		}
	}
	here := "/admin/messages/" + message.ID
	sending := auth.Message{Message: message, Language: c.language, Session: s.cookie(r, sessionCookie)}
	var outcome string
	switch step {
	case "test":
		err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
			for _, language := range i18n.Languages {
				test := s.testMail(message, c.person.Email, language)
				test.Subject, test.TraceID = "[Test] "+test.Subject, c.origin.TraceID
				if err := tx.Queue(ctx, test, time.Hour); err != nil {
					return err
				}
			}
			return nil
		})
		here += "?tested"
	case "confirm":
		people, wrong := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("count")), 10, 64)
		if wrong != nil {
			outcome = store.OtherPeople
			break
		}
		sending.Content = r.PostFormValue("content") // what the page showed, not what is stored by now
		outcome, err = s.Auth.AskMessageCode(ctx, c.actor, c.origin, c.person.Email, sending, people)
		here += "?code"
	case "send":
		outcome, err = s.Auth.StartMessage(ctx, c.actor, c.origin, sending, r.PostFormValue("code"))
	case "stop":
		err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
			if err := tx.StopMessage(ctx, message.ID); err != nil {
				return err
			}
			return tx.Audit(ctx, c.origin, "", "administer.message_stop", message.ID, map[string]string{"subject": message.In(c.language).Subject})
		})
	case "discard":
		err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error { return tx.DiscardMessage(ctx, message.ID) })
		here = "/admin/messages"
	default:
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if code := map[string]string{store.OtherPeople: "E_RECIPIENTS", store.OtherContent: "E_MESSAGE_CHANGED", store.CodeWrong: "E_MESSAGE_CODE"}[outcome]; code != "" {
		return s.showMessage(w, r, c, &Problem{Status: http.StatusConflict, Code: code})
	}
	if step == "test" {
		s.Auth.Kick()
	}
	return redirect(w, r, here)
}
