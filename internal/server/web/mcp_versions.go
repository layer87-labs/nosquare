package web

import (
	"errors"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

type restoreArgs struct {
	changeArgs
	Version string `json:"version" jsonschema:"id of the version to go back to, from read_model part=versions"`
}

// restoreVersion stores what an earlier version holds as a new one. It goes the way of every change: the same rights,
// the preview, the token and the limits.
func (m *client) restoreVersion(in restoreArgs) (answerOf, error) {
	return m.changeWith(survey.ToolRestore, in.changeArgs, map[string]string{"version": in.Version}, func(b store.Building, head store.Version) (*store.Version, error) {
		if in.Version == head.ID {
			return nil, failed("E_USAGE", "this is the present version already")
		}
		var old store.Version
		err := store.ErrNotFound
		if store.IsID(in.Version) {
			err = m.s.Store.As(m.r.Context(), m.c.actor, func(tx *store.Tx) (err error) {
				old, err = tx.Version(m.r.Context(), b.ID, in.Version)
				return err
			})
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, failed("E_NOT_FOUND", "this building has no such version; read_model part=versions lists those that are kept")
		}
		return &old, err
	})
}

// listedVersion leaves out who has made a version: names of members are nothing for a model.
type listedVersion struct {
	ID      string                  `json:"id"`
	Number  int                     `json:"number"`
	At      string                  `json:"at"`
	Via     string                  `json:"via"` // web, api, mcp
	Client  string                  `json:"client,omitempty"`
	Message string                  `json:"message,omitempty"`
	Present bool                    `json:"present,omitempty"`
	Pinned  bool                    `json:"pinned,omitempty"`
	Changed map[string]survey.Tally `json:"changed,omitempty"` // objects by kind, against the version before
}

const versionsListed = 30 // in one answer

// versions lists the versions of a building, latest first.
func (m *client) versions(in readArgs) (a answerOf, err error) {
	b, head, err := m.find(in)
	if err != nil {
		return a, err
	}
	var all []store.Version
	if err := m.s.Store.As(m.r.Context(), m.c.actor, func(tx *store.Tx) (err error) {
		all, err = tx.Versions(m.r.Context(), b.ID)
		return err
	}); errors.Is(err, store.ErrNotFound) {
		return a, errNoBuilding
	} else if err != nil {
		return a, err
	}
	list := struct {
		Total    int             `json:"total"`
		Versions []listedVersion `json:"versions"`
		Next     int             `json:"next_offset,omitempty"`
	}{Total: len(all), Versions: []listedVersion{}}
	from := min(max(in.Offset, 0), len(all))
	to := min(from+versionsListed, len(all))
	for _, v := range all[from:to] {
		list.Versions = append(list.Versions, listedVersion{ID: v.ID, Number: v.Seq, At: v.CreatedAt.UTC().Format(time.RFC3339), Via: v.Via, Client: v.Client,
			Message: v.Message, Present: v.ID == head.ID, Pinned: v.Pinned, Changed: summaryOf(v.Summary).Changes})
	}
	if to < len(all) {
		list.Next = to
	}
	a = answerAbout(b, head)
	if b.CanWrite() {
		a.Remark = "restore_version goes back to one of them."
	}
	a.Result = list
	return a, nil
}
