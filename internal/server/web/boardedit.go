package web

// The form that records a distribution board in front of the open box. The page keeps the draft in the browser and
// sends it once, so that a dead spot in the cellar loses nothing and the box becomes one version.

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

type boardEditData struct {
	Building store.Building
	Data     string // for the script: what there is, and the words
	Empty    bool   // no box and no room to put one into
}

// the words of the script
var boardEditTexts = []string{"box", "new_box", "name", "name_default", "room", "wall", "rows", "modules", "start", "row",
	"add", "breaker", "breaker3", "rcd", "main_switch", "free", "other", "label", "characteristic", "rating",
	"residual", "what", "what_hint", "rooms", "circuits", "sure", "width", "remove", "done", "save", "saving", "discard",
	"discard_confirm", "draft_old", "draft_use", "draft_kept", "twice", "no_purpose"}

// the kinds behind "other"
var boardEditKinds = []string{"meter", "surge_protection", "rcbo", "contactor", "relay", "transformer", "power_supply",
	"actuator", "rail_device", "patch_panel", "terminals", "blank"}

func (s *Server) boardEditPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	result, err := s.Pool.DeriveFrom(r.Context(), c.person.ID, s.work(r.Context(), c, b.ID, b.HeadID, survey.Tool{Name: survey.ToolBoardEdit, Args: []byte("{}")}, false))
	if err != nil {
		return err
	}
	var answer survey.EditorAnswer
	if err := json.Unmarshal(result.Answer, &answer); err != nil {
		return err
	}
	words := map[string]string{}
	for _, key := range boardEditTexts {
		words[key] = i18n.T(c.language, "boardedit."+key)
	}
	kinds := [][2]string{}
	for _, kind := range boardEditKinds {
		kinds = append(kinds, [2]string{kind, i18n.T(c.language, "boardedit.kind_"+kind)})
	}
	data, err := json.Marshal(map[string]any{"building": b.ID, "account": c.person.ID, "head": b.HeadID, "there": answer, "text": words,
		"kinds": kinds, "wanted": line(r.URL.Query().Get("board"), 200)})
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "boardedit", "boardedit.title",
		boardEditData{Building: b, Data: string(data), Empty: len(answer.Boxes) == 0 && len(answer.Rooms) == 0})
	return nil
}

func (s *Server) writeBoardForm(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 {
		return &Problem{Status: http.StatusLengthRequired, Code: "E_LENGTH"}
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return err
	}
	defer leave()
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	var args survey.BoardFormArgs
	if err := json.Unmarshal([]byte(r.PostForm.Get("board")), &args); err != nil {
		return broken(err)
	}
	if r.PostForm.Get("head") != b.HeadID {
		return store.ErrConflict
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	name := line(r.PostForm.Get("name"), 100)
	message := i18n.T(c.language, "boardedit.message", "name", strings.TrimSpace(name))
	if err := s.storeWritten(r, c, b, message, survey.Tool{Name: survey.ToolBoardForm, Args: data, Confirmed: true, Via: "browser"}, false); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+b.ID+"/boards?saved=1#which")
}
