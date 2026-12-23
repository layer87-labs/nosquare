package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest" // its recorder keeps an answer until it is stored
	"regexp"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The JSON forms are the contract in api/openapi.yaml; a test compares both.

type buildingJSON struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Role        string           `json:"role"`
	Head        string           `json:"head"`
	StoredBytes int64            `json:"stored_bytes"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Members     int              `json:"members,omitempty"`
	Summary     *json.RawMessage `json:"summary,omitempty"`
}

func buildingOut(b store.Building) buildingJSON {
	return buildingJSON{ID: b.ID, Name: b.Name, Role: b.Role, Head: b.HeadID, StoredBytes: b.StoredBytes, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
}

type versionJSON struct {
	ID          string          `json:"id"`
	Building    string          `json:"building"`
	Seq         int             `json:"seq"`
	Parent      string          `json:"parent,omitempty"`
	Message     string          `json:"message"`
	Author      string          `json:"author"`
	Via         string          `json:"via"`
	Pinned      bool            `json:"pinned"`
	CreatedAt   time.Time       `json:"created_at"`
	InputHash   string          `json:"input_hash"`
	CoreVersion string          `json:"core_version"`
	Summary     json.RawMessage `json:"summary"`
	Files       store.Manifest  `json:"files,omitempty"`
	LeftOut     *survey.LeftOut `json:"left_out,omitempty"` // only in the answer to an upload
}

func versionOut(v store.Version, files bool) versionJSON {
	out := versionJSON{ID: v.ID, Building: v.BuildingID, Seq: v.Seq, Parent: v.ParentID, Message: v.Message, Author: v.Author, Via: v.Via,
		Pinned: v.Pinned, CreatedAt: v.CreatedAt, InputHash: v.InputHash, CoreVersion: v.CoreVersion, Summary: v.Summary}
	if files {
		out.Files = v.Manifest
	}
	return out
}

func ok(w http.ResponseWriter, body any) error {
	writeJSON(w, http.StatusOK, "application/json", body)
	return nil
}

func setHead(w http.ResponseWriter, head string) { w.Header().Set("ETag", `"`+head+`"`) }

// expected returns the head a change is based on. Without it two people could overwrite each other unnoticed.
func expected(r *http.Request) (string, error) {
	text := strings.Trim(r.Header.Get("If-Match"), `"`)
	if text == "" {
		return "", &Problem{Status: http.StatusPreconditionRequired, Code: "E_IF_MATCH"}
	}
	if !store.IsID(text) {
		return "", store.ErrConflict
	}
	return text, nil
}

// readJSON decodes a small request body and refuses fields it does not know.
func readJSON(r *http.Request, target any) error {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		return &Problem{Status: http.StatusUnsupportedMediaType, Code: "E_MEDIA_TYPE"}
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return broken(err)
	}
	_, _ = io.Copy(io.Discard, r.Body) // to the very end, see pacedBody
	return nil
}

// archive reads an upload: the archive itself as body, or a form with the field "archive".
func (s *Server) archive(r *http.Request) (fields map[string]string, data []byte, err error) {
	switch kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind {
	case "multipart/form-data":
		fields, data, err = form(r)
	case "application/zip", "application/gzip":
		if data, err = io.ReadAll(r.Body); err != nil {
			err = broken(err)
		}
	default:
		err = &Problem{Status: http.StatusUnsupportedMediaType, Code: "E_MEDIA_TYPE"}
	}
	if err != nil {
		return nil, nil, err
	}
	return fields, data, s.small(data)
}

var keyPattern = regexp.MustCompile(`^[\x21-\x7e]{8,128}$`)

// idempotent makes a repeated request with the same Idempotency-Key return the first answer.
func (s *Server) idempotent(fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, c *call) error {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			return fn(w, r, c)
		}
		if !keyPattern.MatchString(key) {
			return &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return broken(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		hash := store.Hash(strings.Join([]string{r.Method, r.URL.RequestURI(), r.Header.Get("If-Match"), r.Header.Get("Content-Type"), string(body)}, "\n"))
		var saved store.SavedResponse
		first := false
		if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
			saved, first, err = tx.BeginKey(r.Context(), key, hash)
			return err
		}); err != nil {
			return err
		}
		if !first {
			switch {
			case !bytes.Equal(saved.RequestHash, hash):
				return &Problem{Status: http.StatusUnprocessableEntity, Code: "E_IDEMPOTENCY_KEY"}
			case saved.Status == 0:
				return &Problem{Status: http.StatusConflict, Code: "E_IN_PROGRESS"}
			}
			for name, value := range saved.Headers {
				w.Header().Set(name, value)
			}
			w.WriteHeader(saved.Status)
			_, _ = w.Write(saved.Body) // the client may have gone
			return nil
		}
		ctx := context.WithoutCancel(r.Context()) // the key must not stay "in progress" when the client goes away
		answer := httptest.NewRecorder()
		finished := false
		defer func() { // also after a panic
			if !finished {
				_ = s.Store.As(ctx, c.actor, func(tx *store.Tx) error { return tx.DropKey(ctx, key) })
			}
		}()
		if err := fn(answer, r, c); err != nil {
			return err // nothing has changed, so the same key may try again
		}
		saved = store.SavedResponse{Status: answer.Code, Headers: map[string]string{}, Body: answer.Body.Bytes()}
		for _, name := range []string{"Content-Type", "ETag", "Location"} {
			if value := answer.Header().Get(name); value != "" {
				saved.Headers[name] = value
				w.Header().Set(name, value)
			}
		}
		if err := s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
			return tx.FinishKey(ctx, key, saved, s.Config.Limits.Answers, s.Config.Limits.AnswerBytes)
		}); err != nil {
			return err
		}
		finished = true
		w.WriteHeader(saved.Status)
		_, _ = w.Write(saved.Body) // the client may have gone
		return nil
	}
}

func (s *Server) apiBuildings(w http.ResponseWriter, r *http.Request, c *call) error {
	list := []buildingJSON{}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		cards, err := tx.Buildings(r.Context())
		for _, card := range cards {
			b := buildingOut(card.Building)
			b.Members, b.Summary = card.Members, &card.Summary
			list = append(list, b)
		}
		return err
	}); err != nil {
		return err
	}
	return ok(w, map[string]any{"buildings": list})
}

func (s *Server) apiCreateBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	fields, data, err := s.archive(r)
	if err != nil {
		return err
	}
	name := line(fields["name"], 200)
	if name == "" {
		name = line(r.URL.Query().Get("name"), 200)
	}
	v, err := s.createBuilding(r.Context(), c, name, survey.Input{Archive: data}, store.NewVersion{Message: line(fields["message"], 200), Via: "api"})
	if err != nil {
		return err
	}
	setHead(w, v.ID)
	w.Header().Set("Location", "/api/v1/buildings/"+v.BuildingID)
	out := versionOut(v, true)
	out.LeftOut = c.leftOut
	writeJSON(w, http.StatusCreated, "application/json", out)
	return nil
}

func (s *Server) apiBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	return s.answerBuilding(w, r, c, id)
}

func (s *Server) answerBuilding(w http.ResponseWriter, r *http.Request, c *call, id string) error {
	var b store.Building
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) (err error) {
		b, err = tx.Building(r.Context(), id)
		return err
	}); err != nil {
		return err
	}
	setHead(w, b.HeadID)
	return ok(w, buildingOut(b))
}

func (s *Server) apiRenameBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	name := line(body.Name, 200)
	if name == "" {
		return &Problem{Status: http.StatusBadRequest, Code: "E_NAME"}
	}
	if err := s.change(r.Context(), c, id, "building.rename", "", func(tx *store.Tx) error { return tx.RenameBuilding(r.Context(), id, name) }); err != nil {
		return err
	}
	return s.answerBuilding(w, r, c, id)
}

func (s *Server) apiDeleteBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	if err := s.change(r.Context(), c, id, "building.delete", "", func(tx *store.Tx) error { return tx.DeleteBuilding(r.Context(), id) }); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) apiRestoreBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	if err := s.change(r.Context(), c, id, "building.restore", "", func(tx *store.Tx) error { return tx.RestoreBuilding(r.Context(), id, s.ownLimit(c.person)) }); err != nil {
		return err
	}
	return s.answerBuilding(w, r, c, id)
}

func (s *Server) apiVersions(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	list := []versionJSON{}
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		versions, err := tx.Versions(r.Context(), id)
		for _, v := range versions {
			list = append(list, versionOut(v, false))
		}
		return err
	}); err != nil {
		return err
	}
	return ok(w, map[string]any{"versions": list})
}

func (s *Server) apiVersion(w http.ResponseWriter, r *http.Request, c *call) error {
	id, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	var v store.Version
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		v, err = tx.Version(r.Context(), id, version)
		return err
	}); err != nil {
		return err
	}
	return ok(w, versionOut(v, true))
}

// answerVersion tells with the status whether something new was stored.
func answerVersion(w http.ResponseWriter, c *call, v store.Version, created bool) error {
	setHead(w, v.ID)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		w.Header().Set("Location", "/api/v1/buildings/"+v.BuildingID+"/versions/"+v.ID)
	}
	out := versionOut(v, true)
	out.LeftOut = c.leftOut
	writeJSON(w, status, "application/json", out)
	return nil
}

func (s *Server) apiAddVersion(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	head, err := expected(r)
	if err != nil {
		return err
	}
	fields, data, err := s.archive(r)
	if err != nil {
		return err
	}
	v, created, err := s.addVersion(r.Context(), c, store.NewVersion{Building: id, Expected: head,
		Message: line(fields["message"], 200), Via: "api"}, uploaded(data))
	if err != nil {
		return err
	}
	return answerVersion(w, c, v, created)
}

func (s *Server) apiAddObservations(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	head, err := expected(r)
	if err != nil {
		return err
	}
	var body struct {
		Session      string          `json:"session"`
		Message      string          `json:"message"`
		Confirmed    bool            `json:"confirmed"`
		Observations json.RawMessage `json:"observations"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	if len(body.Observations) == 0 || body.Observations[0] != '[' { // read in the process that computes, not here
		return &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	}
	base, g, err := s.geometry(r.Context(), c, id, head)
	if err != nil {
		return err
	}
	load := func() (in survey.Input, err error) {
		in.Add = &survey.Addition{Session: body.Session, Rows: body.Observations, By: c.person.Label(),
			Time: time.Now().UTC().Format("2006-01-02T15:04:05-07:00"), Confirmed: body.Confirmed}
		if in.Add.Geometry, err = io.ReadAll(s.Store.Read(r.Context(), c.actor, g.Data, 0, g.Data.Size)); err != nil {
			return in, err
		}
		err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
			in.Files, err = tx.Files(r.Context(), base)
			return err
		})
		return in, err
	}
	v, created, err := s.addVersion(r.Context(), c, store.NewVersion{Building: id, Expected: head, Message: line(body.Message, 200), Via: "api"}, load)
	if err != nil {
		return err
	}
	return answerVersion(w, c, v, created)
}

func (s *Server) apiRestoreVersion(w http.ResponseWriter, r *http.Request, c *call) error {
	id, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	head, err := expected(r)
	if err != nil {
		return err
	}
	v, err := s.restoreVersion(r.Context(), c, id, version, head, "api")
	if err != nil {
		return err
	}
	return answerVersion(w, c, v, v.ID != head)
}

func (s *Server) apiPin(pinned bool) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, c *call) error {
		id, version, err := buildingAndVersion(r)
		if err != nil {
			return err
		}
		action := map[bool]string{true: "version.pin", false: "version.unpin"}[pinned]
		if err := s.change(r.Context(), c, id, action, version, func(tx *store.Tx) error { return tx.Pin(r.Context(), id, version, pinned) }); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Server) apiDeleteVersion(w http.ResponseWriter, r *http.Request, c *call) error {
	id, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	if err := s.deleteVersion(r.Context(), c, id, version); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
