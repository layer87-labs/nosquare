package web

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// Leaving: people take their data along and delete a building or their account without asking anybody. What happens is
// said before the click.

const comeBack = 30 * 24 * time.Hour // the database erases after the same time

// farewell is what somebody has to know about one building before it goes.
type farewell struct {
	store.Building
	Others []store.Member // who lose it too, or keep it when Stays
	Stays  bool           // somebody else owns it as well
}

type deleteData struct {
	farewell
	Until      time.Time // until then it can be brought back
	BackupDays int
	Email      string
	Buildings  []farewell // of an account
	Problem    *Problem
}

func (s *Server) farewell(r *http.Request, c *call, tx *store.Tx, b store.Building) (f farewell, err error) {
	f.Building = b
	members, err := tx.Members(r.Context(), b.ID)
	for _, m := range members {
		if m.AccountID != c.person.ID {
			f.Others = append(f.Others, m)
			f.Stays = f.Stays || m.Role == store.Owner
		}
	}
	return f, err
}

func (s *Server) deleteBuildingPage(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	data := deleteData{Until: time.Now().Add(comeBack), BackupDays: s.Config.BackupDays}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		b, err := tx.Building(r.Context(), id)
		if err != nil {
			return err
		}
		if b.Role != store.Owner {
			return store.ErrForbidden
		}
		data.farewell, err = s.farewell(r, c, tx, b)
		return err
	}); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "delete", "building.delete", data)
	return nil
}

func (s *Server) closeAccountPage(w http.ResponseWriter, r *http.Request, c *call) error {
	return s.closing(w, r, c, nil)
}

func (s *Server) closing(w http.ResponseWriter, r *http.Request, c *call, problem *Problem) error {
	data := deleteData{Until: time.Now().Add(comeBack), BackupDays: s.Config.BackupDays, Email: c.person.Email, Problem: problem}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		cards, err := tx.Buildings(r.Context())
		if err != nil {
			return err
		}
		for _, card := range cards {
			f, err := s.farewell(r, c, tx, card.Building)
			if err != nil {
				return err
			}
			f.Stays = f.Stays || f.Role != store.Owner
			data.Buildings = append(data.Buildings, f)
		}
		return nil
	}); err != nil {
		return err
	}
	status := http.StatusOK
	if problem != nil {
		status = problem.Status
	}
	s.render(w, c, status, "close", "close.title", data)
	return nil
}

func (s *Server) closeAccount(w http.ResponseWriter, r *http.Request, c *call) error {
	if !strings.EqualFold(strings.TrimSpace(r.PostFormValue("email")), c.person.Email) {
		return s.closing(w, r, c, &Problem{Status: http.StatusBadRequest, Code: "E_CONFIRM_ADDRESS"})
	}
	until := time.Now().Add(comeBack)
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if err := tx.Audit(r.Context(), c.origin, "", "account.close", "", nil); err != nil {
			return err
		}
		if err := tx.CloseAccount(r.Context()); err != nil {
			return err
		}
		// somebody else may have been at an open browser
		letter := mail.Write(&s.Config, c.language, mail.Closed,
			"day", mail.Day(c.language, until), "days", fmt.Sprint(s.Config.BackupDays), "link", s.Config.BaseURL.String()+"/sign-in")
		return tx.Queue(r.Context(), store.Mail{Kind: store.MailClosed, Recipient: c.person.Email, TraceID: c.origin.TraceID,
			Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
		}, 24*time.Hour)
	}); err != nil {
		return err
	}
	s.Auth.Kick()
	s.setCookie(w, sessionCookie, "", 0)
	c.person, c.session = nil, store.Session{}
	s.render(w, c, http.StatusOK, "closed", "close.done", deleteData{Until: until, BackupDays: s.Config.BackupDays})
	return nil
}

// Export -------------------------------------------------------------------------------------------------------------------------

type exportedVersion struct {
	ID      string            `json:"id"`
	Number  int               `json:"number"`
	At      time.Time         `json:"at"`
	By      string            `json:"by,omitempty"`
	Via     string            `json:"via"`
	Client  string            `json:"client,omitempty"`
	Message string            `json:"message,omitempty"`
	Pinned  bool              `json:"pinned,omitempty"`
	Files   map[string]string `json:"files"` // path to the name of the content in files/
}

// exportAccount sends everything that is stored about a person: the account itself, and every building they are a member
// of with all of its versions. It is read piece by piece while it is sent.
func (s *Server) exportAccount(w http.ResponseWriter, r *http.Request, c *call) error {
	ctx := r.Context()
	type object = map[string]any
	account := object{"email": c.person.Email, "name": c.person.Name, "company": c.person.Company, "language": c.person.Locale,
		"created_at": c.person.CreatedAt, "exported_at": time.Now().UTC().Truncate(time.Second)}
	var cards []store.Card
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) (err error) {
		if cards, err = tx.Buildings(ctx); err != nil {
			return err
		}
		sessions, err := tx.Sessions(ctx, c.person.ID, 365*24*time.Hour)
		if err != nil {
			return err
		}
		grants, err := tx.Grants(ctx)
		if err != nil {
			return err
		}
		log, err := tx.OwnLog(ctx)
		if err != nil {
			return err
		}
		consents, err := tx.Consents(ctx)
		if err != nil {
			return err
		}
		messages, err := tx.OwnMessages(ctx)
		if err != nil {
			return err
		}
		news, received := []object{}, []object{}
		for _, x := range consents {
			news = append(news, object{"wording": x.Wording, "agreed_at": x.AgreedAt, "withdrawn_at": x.WithdrawnAt, "withdrawn_by": x.WithdrawnBy})
		}
		for _, x := range messages {
			received = append(received, object{"kind": x.Kind, "subject": x.Subject, "at": x.StartedAt, "state": x.State})
		}
		account["news_consents"], account["messages"] = news, received
		signedIn, connections, steps := []object{}, []object{}, []object{}
		for _, x := range sessions {
			signedIn = append(signedIn, object{"program": x.ClientHint, "since": x.CreatedAt, "last_used_at": x.LastUsedAt, "until": x.ExpiresAt})
		}
		for _, g := range grants {
			connections = append(connections, object{"client": g.ClientName, "client_id": g.ClientID, "may_change": g.MayWrite, "may_create": g.MayCreate, "since": g.CreatedAt,
				"last_used_at": g.LastUsedAt, "buildings": g.Buildings})
		}
		for _, l := range log {
			steps = append(steps, object{"at": l.At, "action": l.Action, "target": l.Target, "details": l.Details})
		}
		account["sessions"], account["ai_connections"], account["log"] = signedIn, connections, steps
		return nil
	}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="my-data-`+time.Now().UTC().Format(time.DateOnly)+`.zip"`)
	return s.send(w, r, s.transfers, s.traveller(c), func(out io.Writer) error {
		archive := zip.NewWriter(out)
		readme, err := archive.Create("README.txt")
		if err != nil {
			return err
		}
		if _, err := io.WriteString(readme, i18n.T(c.language, "export.readme", "instance", s.Config.InstanceName)); err != nil {
			return err
		}
		if err := addJSON(archive, "account.json", account); err != nil {
			return err
		}
		for i, card := range cards {
			if err := s.exportBuilding(r, c, archive, fmt.Sprintf("buildings/%02d-%s/", i+1, fileName(card.Name)), card.Building); err != nil {
				return err
			}
		}
		return archive.Close()
	})
}

func (s *Server) exportBuilding(r *http.Request, c *call, archive *zip.Writer, dir string, b store.Building) error {
	ctx := r.Context()
	var versions []store.Version
	if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		members, err := tx.Members(ctx, b.ID)
		if err != nil {
			return err
		}
		if versions, err = tx.Versions(ctx, b.ID); err != nil {
			return err
		}
		people := make([]map[string]string, len(members))
		for i, m := range members {
			people[i] = map[string]string{"name": m.Name, "email": m.Email, "role": m.Role}
		}
		return addJSON(archive, dir+"building.json", map[string]any{"id": b.ID, "name": b.Name, "role": b.Role, "created_at": b.CreatedAt, "members": people})
	}); err != nil {
		return err
	}
	sent := map[string]bool{}
	for _, v := range versions { // the latest first
		var files map[string]store.Packed
		if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) (err error) {
			if v, err = tx.Version(ctx, b.ID, v.ID); err != nil {
				return err
			}
			files, err = tx.Packed(ctx, v)
			return err
		}); err != nil {
			return err
		}
		listed := exportedVersion{ID: v.ID, Number: v.Seq, At: v.CreatedAt, By: v.Author, Via: v.Via, Client: v.Client, Message: v.Message, Pinned: v.Pinned,
			Files: map[string]string{}}
		for path, entry := range v.Manifest {
			listed.Files[path] = entry.Hash
			if sent[entry.Hash] {
				continue
			}
			sent[entry.Hash] = true
			if err := s.addPacked(r, c, archive, dir+"history/files/"+entry.Hash, files[entry.Hash]); err != nil {
				return err
			}
		}
		if v.ID == b.HeadID {
			for path, entry := range v.Manifest {
				if err := s.addPacked(r, c, archive, dir+"building/"+path, files[entry.Hash]); err != nil {
					return err
				}
			}
		}
		if err := addJSON(archive, fmt.Sprintf("%shistory/%04d.json", dir, v.Seq), listed); err != nil {
			return err
		}
	}
	return nil
}

// addPacked copies a stored file into an archive without unpacking it.
func (s *Server) addPacked(r *http.Request, c *call, archive *zip.Writer, name string, file store.Packed) error {
	if file.Size == 0 {
		return fmt.Errorf("%s: the content is missing", name)
	}
	content, size := s.Store.Deflated(r.Context(), c.actor, file)
	entry, err := archive.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Deflate, CRC32: file.CRC,
		CompressedSize64: uint64(size), UncompressedSize64: uint64(file.Raw)})
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, content)
	return err
}

func addJSON(archive *zip.Writer, name string, value any) error {
	entry, err := archive.Create(name)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(entry)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

// fileName keeps letters and digits of a name, so that it means the same on every system.
func fileName(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	letters := []rune(strings.Join(words, "-"))
	return string(slices.Clip(letters[:min(len(letters), 60)]))
}
