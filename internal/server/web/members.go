package web

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// What pages and API share ------------------------------------------------------------------------------------------------

func knownRole(role string, allowed ...string) error {
	if !slices.Contains(allowed, role) {
		return &Problem{Status: http.StatusBadRequest, Code: "E_ROLE"}
	}
	return nil
}

func (s *Server) invite(r *http.Request, c *call, building, address, role string) (string, error) {
	// owners are made of members, not of addresses: a typing error must not give a building away
	if err := knownRole(role, store.Viewer, store.Editor, store.HandOver); err != nil {
		return "", err
	}
	email, err := config.NormalizeEmail(address)
	if err != nil {
		return "", &Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"}
	}
	return s.Auth.Invite(r.Context(), c.actor, c.origin, mail.From(c.language, c.person.Name, c.person.Email), c.person.ID, building, email, role, c.language)
}

// setRole changes a role at once, except for that of an owner: this is offered to the member, who gets a mail and has to
// accept it, because the building then counts for their limit.
func (s *Server) setRole(r *http.Request, c *call, building, account, role string) (offered bool, err error) {
	if err := knownRole(role, store.Viewer, store.Editor, store.Owner); err != nil {
		return false, err
	}
	ctx, email := r.Context(), ""
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if role != store.Owner {
			if _, err := tx.Building(ctx, building); err != nil {
				return err
			}
			if err := tx.Audit(ctx, c.origin, building, "member.role", account, map[string]string{"role": role}); err != nil {
				return err
			}
			return tx.SetRole(ctx, building, account, role)
		}
		members, err := tx.Members(ctx, building)
		for _, m := range members {
			if m.AccountID == account {
				email = m.Email
			}
		}
		return err
	})
	switch {
	case err != nil || role != store.Owner:
		return false, err
	case email == "":
		return false, store.ErrNotFound
	}
	_, err = s.Auth.Invite(ctx, c.actor, c.origin, mail.From(c.language, c.person.Name, c.person.Email), c.person.ID, building, email, role, c.language)
	return err == nil, err
}

func (s *Server) removeMember(ctx context.Context, c *call, building, account string) error {
	action := "member.remove"
	if account == c.person.ID {
		action = "member.leave"
	}
	return s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if _, err := tx.Building(ctx, building); err != nil {
			return err
		}
		if err := tx.Audit(ctx, c.origin, building, action, account, nil); err != nil {
			return err
		}
		return tx.RemoveMember(ctx, building, account)
	})
}

func (s *Server) revokeInvitation(ctx context.Context, c *call, building, id string) error {
	return s.change(ctx, c, building, "invitation.revoke", id, func(tx *store.Tx) error { return tx.RevokeInvitation(ctx, building, id) })
}

func (s *Server) answerInvitation(ctx context.Context, c *call, id string, accept bool) (building string, err error) {
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if building, err = tx.AnswerInvitation(ctx, id, accept, s.Config.Limits.Buildings); err != nil {
			var quota *store.QuotaError
			if errors.As(err, &quota) {
				quota.Limit = int64(s.ownLimit(c.person)) // the database has used the one of the account
			}
			return err
		}
		if accept {
			told, err := tx.Accepted(ctx, id)
			if err != nil {
				return err
			}
			for _, a := range told {
				letter := mail.Write(&s.Config, a.InviterLocale, mail.Accepted, "address", a.Guest, "building", mail.Name(a.Building),
					"link", s.Config.BaseURL.String()+"/buildings/"+building)
				if err := tx.Queue(ctx, store.Mail{Kind: store.MailAccepted, Recipient: a.InviterEmail, TraceID: c.origin.TraceID,
					Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language}, 24*time.Hour); err != nil {
					return err
				}
			}
			return tx.Audit(ctx, c.origin, building, "invitation.accept", id, nil)
		}
		return tx.Audit(ctx, c.origin, "", "invitation.decline", id, nil) // whoever declines may not write into the log of the building
	})
	if accept && err == nil {
		s.Auth.Kick()
	}
	return building, err
}

// pathIDs takes the building and one more id from the path.
func pathIDs(r *http.Request, name string) (building, id string, err error) {
	if building, err = buildingID(r); err != nil {
		return "", "", err
	}
	if id = r.PathValue(name); !store.IsID(id) {
		return "", "", store.ErrNotFound
	}
	return building, id, nil
}

// inviteAgain sends the mail once more. That is a new invitation with a new link and counts as one; the old link ends.
func (s *Server) inviteAgain(r *http.Request, c *call, building, id string) error {
	ctx := r.Context()
	var before *store.Trace
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		traces, err := tx.Traces(ctx, building)
		for _, one := range traces {
			if one.ID == id && one.Again() {
				before = &one
			}
		}
		return err
	}); err != nil {
		return err
	}
	if before == nil {
		return store.ErrNotFound
	}
	if config.Unseen(before.Email) { // older than that rule
		return &Problem{Status: http.StatusBadRequest, Code: "E_EMAIL"}
	}
	_, err := s.Auth.Invite(ctx, c.actor, c.origin, mail.From(c.language, c.person.Name, c.person.Email), c.person.ID, building, before.Email, before.Role, c.language)
	return err
}

// Pages -------------------------------------------------------------------------------------------------------------------

func (s *Server) inviteMember(w http.ResponseWriter, r *http.Request, c *call) error {
	building, err := buildingID(r)
	if err != nil {
		return err
	}
	if _, err := s.invite(r, c, building, r.PostFormValue("email"), r.PostFormValue("role")); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+building+"?invited#members")
}

func (s *Server) memberAction(w http.ResponseWriter, r *http.Request, c *call) error {
	building, account, err := pathIDs(r, "account")
	if err != nil {
		return err
	}
	back := "/buildings/" + building + "#members"
	if r.PostFormValue("action") == "remove" {
		err = s.removeMember(r.Context(), c, building, account)
		if account == c.person.ID {
			back = "/buildings"
		}
	} else {
		var offered bool
		if offered, err = s.setRole(r, c, building, account, r.PostFormValue("role")); offered {
			back = "/buildings/" + building + "?invited#members"
		}
	}
	if err != nil {
		return err
	}
	return redirect(w, r, back)
}

func (s *Server) revokeInvitationPage(w http.ResponseWriter, r *http.Request, c *call) error {
	building, id, err := pathIDs(r, "invitation")
	if err != nil {
		return err
	}
	if err := s.revokeInvitation(r.Context(), c, building, id); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+building+"#members")
}

func (s *Server) inviteAgainPage(w http.ResponseWriter, r *http.Request, c *call) error {
	building, id, err := pathIDs(r, "invitation")
	if err != nil {
		return err
	}
	if err := s.inviteAgain(r, c, building, id); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+building+"?invited#members")
}

// opened notes that somebody is really there: a script sends this after the first movement of a hand on the page. What
// scanners of mail providers fetch does not count, as far as they do not move a mouse.
func (s *Server) opened(ctx context.Context, tokenHash []byte) error {
	return s.Store.As(ctx, store.Anonymous, func(tx *store.Tx) error { return tx.InvitationOpened(ctx, tokenHash) })
}

func (s *Server) invitationOpened(w http.ResponseWriter, r *http.Request, c *call) error {
	if token := s.cookie(r, inviteCookie); token != "" {
		if err := s.opened(r.Context(), store.Hash(token)); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) stopInvitations(w http.ResponseWriter, r *http.Request, c *call) error {
	token := s.cookie(r, inviteCookie)
	if token == "" {
		return store.ErrNotFound
	}
	if err := s.Store.As(r.Context(), store.Anonymous, func(tx *store.Tx) error { return tx.StopInvitations(r.Context(), store.Hash(token)) }); err != nil {
		return err
	}
	return redirect(w, r, "/invitation?stopped")
}

type invitationData struct {
	Offer   store.Offer
	Stopped bool
	Over    bool // no longer open
	Mine    bool // whether the person who is signed in is the one who was invited
	Next    string
}

// Signing in through the page of an invitation accepts it. What the sign-in carries along is the hash of the link and
// not the number of the invitation: whoever has invited knows the number, but only the mail holds the link, so nobody
// can send somebody through a sign-in that accepts something unseen.
const acceptPath = "/invitation/accepted?by="

// accept takes the invitation that a sign-in has come from and returns where to go. When it is no longer open, the list
// of buildings shows what there is.
func (s *Server) accept(r *http.Request, c *call, secret, next string) (string, error) {
	proof, ok := strings.CutPrefix(next, acceptPath)
	if !ok {
		return next, nil
	}
	hash, err := hex.DecodeString(proof)
	if err != nil {
		return startPage, nil
	}
	_, person, err := s.Auth.Session(r.Context(), secret)
	if err != nil {
		return "", err
	}
	invited := &call{person: &person, actor: store.Account(person.ID), origin: c.origin}
	var offer store.Offer
	if err := s.Store.As(r.Context(), store.Anonymous, func(tx *store.Tx) (err error) {
		offer, err = tx.OfferByToken(r.Context(), hash)
		return err
	}); err != nil {
		return startPage, nil // withdrawn or answered in the meantime
	}
	building, err := s.answerInvitation(r.Context(), invited, offer.ID, true)
	if err != nil {
		return startPage, nil // it is still offered there, and answering it there says what is in the way
	}
	return "/buildings/" + building, nil
}

// acceptedPage is where a sign-in leads whose invitation was not taken, for example with the back button.
func (s *Server) acceptedPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return redirect(w, r, startPage)
}

// openInvitation takes what stands behind the "#" of the link and keeps it in a cookie, so that it is in no address and
// the page can be loaded again.
func (s *Server) openInvitation(w http.ResponseWriter, r *http.Request, c *call) error {
	if token := r.PostFormValue("token"); len(token) <= 100 {
		s.setCookie(w, inviteCookie, token, time.Hour)
	}
	return redirect(w, r, "/invitation")
}

// invitationPage tells the holder of the link what it is about. The link alone gives no access: the invited address has
// to sign in.
func (s *Server) invitationPage(w http.ResponseWriter, r *http.Request, c *call) error {
	token := r.URL.Query().Get("token") // links from before 0.5.0
	if token != "" && len(token) <= 100 {
		s.setCookie(w, inviteCookie, token, time.Hour)
	}
	token = cmp.Or(token, s.cookie(r, inviteCookie))
	if token == "" {
		s.render(w, c, http.StatusOK, "open", "invitation.title", openData{Action: "/invitation", About: "open.invitation"})
		return nil
	}
	hash := store.Hash(token)
	data := invitationData{Stopped: r.URL.Query().Has("stopped"), Next: acceptPath + hex.EncodeToString(hash)}
	if err := s.Store.As(r.Context(), store.Anonymous, func(tx *store.Tx) (err error) {
		if data.Offer, err = tx.OfferByToken(r.Context(), hash); errors.Is(err, store.ErrNotFound) {
			if data.Over, err = tx.WasInvited(r.Context(), hash); err == nil && !data.Over {
				return store.ErrNotFound
			}
		}
		return err
	}); err != nil {
		s.setCookie(w, inviteCookie, "", 0)
		return err
	}
	if data.Over { // neither the building nor who has invited is shown any more, only the way to stop it
		s.render(w, c, http.StatusGone, "invitation", "invitation.title", data)
		return nil
	}
	if data.Mine = c.person != nil && c.person.Email == data.Offer.Email; data.Mine {
		if err := s.opened(r.Context(), hash); err != nil { // no scanner is signed in
			return err
		}
	}
	s.render(w, c, http.StatusOK, "invitation", "invitation.title", data)
	return nil
}

func (s *Server) answerInvitationPage(w http.ResponseWriter, r *http.Request, c *call) error {
	id := r.PathValue("invitation")
	if !store.IsID(id) {
		return store.ErrNotFound
	}
	accept := r.PostFormValue("action") == "accept"
	building, err := s.answerInvitation(r.Context(), c, id, accept)
	if err != nil {
		return err
	}
	s.setCookie(w, inviteCookie, "", 0)
	if !accept {
		return redirect(w, r, "/buildings")
	}
	return redirect(w, r, "/buildings/"+building)
}

type logData struct {
	Building store.Building
	Entries  []store.AuditEntry
}

func (s *Server) auditLog(r *http.Request, c *call) (data logData, err error) {
	id, err := buildingID(r)
	if err != nil {
		return data, err
	}
	err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if data.Building, err = tx.Building(r.Context(), id); err != nil {
			return err
		}
		if data.Building.Role != store.Owner {
			return store.ErrForbidden
		}
		data.Entries, err = tx.AuditLog(r.Context(), id, 200)
		return err
	})
	return data, err
}

func (s *Server) logPage(w http.ResponseWriter, r *http.Request, c *call) error {
	data, err := s.auditLog(r, c)
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "log", "log.title", data)
	return nil
}

// API ---------------------------------------------------------------------------------------------------------------------

func (s *Server) apiMembers(w http.ResponseWriter, r *http.Request, c *call) error {
	building, err := buildingID(r)
	if err != nil {
		return err
	}
	type member struct {
		Account string    `json:"account"`
		Name    string    `json:"name"`
		Email   string    `json:"email"`
		Role    string    `json:"role"`
		AddedAt time.Time `json:"added_at"`
	}
	list := []member{}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if _, err := tx.Building(r.Context(), building); err != nil {
			return err
		}
		members, err := tx.Members(r.Context(), building)
		for _, m := range members {
			list = append(list, member{m.AccountID, m.Name, m.Email, m.Role, m.AddedAt})
		}
		return err
	}); err != nil {
		return err
	}
	return ok(w, map[string]any{"members": list})
}

func (s *Server) apiSetRole(w http.ResponseWriter, r *http.Request, c *call) error {
	building, account, err := pathIDs(r, "account")
	if err != nil {
		return err
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	offered, err := s.setRole(r, c, building, account, body.Role)
	if offered {
		w.WriteHeader(http.StatusAccepted)
		return nil
	}
	return noContent(w, err)
}

func (s *Server) apiRemoveMember(w http.ResponseWriter, r *http.Request, c *call) error {
	building, account, err := pathIDs(r, "account")
	if err != nil {
		return err
	}
	return noContent(w, s.removeMember(r.Context(), c, building, account))
}

func noContent(w http.ResponseWriter, err error) error {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func (s *Server) apiInvitations(w http.ResponseWriter, r *http.Request, c *call) error {
	building, err := buildingID(r)
	if err != nil {
		return err
	}
	type invitation struct {
		ID        string    `json:"id"`
		Email     string    `json:"email"`
		Role      string    `json:"role"`
		Inviter   string    `json:"inviter"`
		CreatedAt time.Time `json:"created_at"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	list := []invitation{}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		b, err := tx.Building(r.Context(), building)
		if err != nil {
			return err
		}
		if !b.CanWrite() {
			return store.ErrForbidden
		}
		invitations, err := tx.Invitations(r.Context(), building)
		for _, i := range invitations {
			list = append(list, invitation{i.ID, i.Email, i.Role, i.Inviter, i.CreatedAt, i.ExpiresAt})
		}
		return err
	}); err != nil {
		return err
	}
	return ok(w, map[string]any{"invitations": list})
}

func (s *Server) apiInvite(w http.ResponseWriter, r *http.Request, c *call) error {
	building, err := buildingID(r)
	if err != nil {
		return err
	}
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	id, err := s.invite(r, c, building, body.Email, body.Role)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, "application/json", map[string]string{"id": id})
	return nil
}

func (s *Server) apiRevokeInvitation(w http.ResponseWriter, r *http.Request, c *call) error {
	building, id, err := pathIDs(r, "invitation")
	if err != nil {
		return err
	}
	return noContent(w, s.revokeInvitation(r.Context(), c, building, id))
}

func (s *Server) apiOffers(w http.ResponseWriter, r *http.Request, c *call) error {
	type offer struct {
		ID       string `json:"id"`
		Building string `json:"building"`
		Name     string `json:"name"`
		Role     string `json:"role"`
		Inviter  string `json:"inviter"`
	}
	list := []offer{}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		offers, err := tx.Offers(r.Context())
		for _, o := range offers {
			list = append(list, offer{o.ID, o.BuildingID, o.BuildingName, o.Role, o.Inviter})
		}
		return err
	}); err != nil {
		return err
	}
	return ok(w, map[string]any{"invitations": list})
}

func (s *Server) apiAnswer(accept bool) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, c *call) error {
		id := r.PathValue("invitation")
		if !store.IsID(id) {
			return store.ErrNotFound
		}
		building, err := s.answerInvitation(r.Context(), c, id, accept)
		if err != nil {
			return err
		}
		if !accept {
			return noContent(w, nil)
		}
		return s.answerBuilding(w, r, c, building)
	}
}

func (s *Server) apiAudit(w http.ResponseWriter, r *http.Request, c *call) error {
	data, err := s.auditLog(r, c)
	if err != nil {
		return err
	}
	type entry struct {
		At      time.Time         `json:"at"`
		Actor   string            `json:"actor"`
		Action  string            `json:"action"`
		Target  string            `json:"target"`
		TraceID string            `json:"trace_id"`
		Details map[string]string `json:"details"`
	}
	list := []entry{}
	for _, e := range data.Entries {
		list = append(list, entry(e))
	}
	return ok(w, map[string]any{"entries": list})
}
