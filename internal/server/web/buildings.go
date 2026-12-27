package web

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What pages and API share ------------------------------------------------------------------------------------------------

func (s *Server) versionLimits() store.VersionLimits {
	perDay := s.Config.Limits.VersionsPerDay // a quarter is left for people
	var newBytes int64
	if s.Config.Registration == config.Open { // otherwise somebody has let every account in
		newBytes = s.Config.Limits.NewAccountBytes
	}
	return store.VersionLimits{Clients: perDay - perDay/4, StoredBytes: s.Config.Limits.StoredBytes, Versions: s.Config.Limits.Versions, PerDay: s.Config.Limits.VersionsPerDay, Automatic: s.Config.Limits.AutomaticPerDay, Buildings: s.Config.Limits.Buildings,
		NewAccountBytes: newBytes, AllBytes: s.Config.Limits.AllBytes}
}

// buildingID takes an id from the path. Whatever cannot be an id does not exist.
func buildingID(r *http.Request) (string, error) {
	id := r.PathValue("building")
	if !store.IsID(id) {
		return "", store.ErrNotFound
	}
	note(r, func(i *info) { i.building = id })
	return id, nil
}

func buildingAndVersion(r *http.Request) (building, version string, err error) {
	if building, err = buildingID(r); err != nil {
		return "", "", err
	}
	if version = r.PathValue("version"); !store.IsID(version) {
		return "", "", store.ErrNotFound
	}
	return building, version, nil
}

// small refuses an archive that is too large; it is unpacked in the process that computes.
func (s *Server) small(archive []byte) error {
	if int64(len(archive)) > s.Config.Limits.UploadBytes {
		return &http.MaxBytesError{Limit: s.Config.Limits.UploadBytes}
	}
	return nil
}

// ownLimit is the number of buildings a person may own.
func (s *Server) ownLimit(p *store.Person) int {
	if p.BuildingLimit != nil {
		return *p.BuildingLimit
	}
	return s.Config.Limits.Buildings
}

func (s *Server) mayOwnMore(ctx context.Context, c *call) error {
	limit := s.ownLimit(c.person)
	if limit == 0 {
		return &Problem{Status: http.StatusForbidden, Code: "E_NO_OWN_BUILDINGS"}
	}
	return s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if may, err := tx.MayOwnMore(ctx, limit); err != nil || may {
			return err
		}
		return &store.QuotaError{Quota: "buildings", Limit: int64(limit)}
	})
}

// createBuilding computes first and stores then, so that nothing is left behind when the files are refused.
func (s *Server) createBuilding(ctx context.Context, c *call, name string, input survey.Input, n store.NewVersion) (store.Version, error) {
	if err := s.mayOwnMore(ctx, c); err != nil { // before any work is done for it
		return store.Version{}, err
	}
	result, err := s.Pool.Derive(ctx, c.person.ID, input)
	if err != nil {
		return store.Version{}, err
	}
	c.leftOut = result.LeftOut
	if name == "" {
		name = line(result.Summary.Name, 200)
		if own := line(result.Summary.Names[c.language], 200); own != "" {
			name = own
		}
	}
	if name == "" {
		name = "…"
	}
	var v store.Version
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		id, err := tx.CreateBuilding(ctx, name, s.ownLimit(c.person))
		if err != nil {
			return err
		}
		n.Building, n.Files = id, result.Files
		if err := tx.Audit(ctx, c.origin, id, "building.create", "", nil); err != nil {
			return err
		}
		v, _, err = s.store(ctx, tx, c, n, result)
		return err
	})
	return v, err
}

func (s *Server) mayAdd(ctx context.Context, c *call, building, head string) error {
	return s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		b, err := tx.Building(ctx, building)
		switch {
		case err != nil:
			return err
		case !b.CanWrite():
			return store.ErrForbidden
		case b.HeadID != head:
			return store.ErrConflict
		}
		return nil
	})
}

// mayCreate and mayChange are what can be refused before the body of a request is read.
func (s *Server) mayCreate(_ http.ResponseWriter, r *http.Request, c *call) error {
	return s.mayOwnMore(r.Context(), c)
}

func (s *Server) mayChange(_ http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	head, err := expected(r)
	if err != nil {
		return err
	}
	return s.mayAdd(r.Context(), c, id, head)
}

func uploaded(archive []byte) func() (survey.Input, error) {
	return func() (survey.Input, error) { return survey.Input{Archive: archive}, nil }
}

// uploadLimit is the size of a request with an archive: the form around the file needs some room.
func (s *Server) uploadLimit() int64 { return s.Config.Limits.UploadBytes + 64<<10 }

// addVersion computes a new state of a building and stores it, based on the head the caller has seen.
func (s *Server) addVersion(ctx context.Context, c *call, n store.NewVersion, load func() (survey.Input, error)) (v store.Version, created bool, err error) {
	if err := s.mayAdd(ctx, c, n.Building, n.Expected); err != nil { // before any work is done for a stranger
		return store.Version{}, false, err
	}
	result, err := s.Pool.DeriveFrom(ctx, c.person.ID, load)
	if err != nil {
		return store.Version{}, false, err
	}
	n.Files, c.leftOut, c.answer = result.Files, result.LeftOut, result.Answer
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		v, created, err = s.store(ctx, tx, c, n, result)
		return err
	})
	return v, created, err
}

func (s *Server) store(ctx context.Context, tx *store.Tx, c *call, n store.NewVersion, result *survey.Result) (store.Version, bool, error) {
	n.InputHash, n.CoreVersion, n.Summary = result.InputHash, survey.CoreVersion, result.Summary
	v, created, err := tx.AddVersion(ctx, n, s.versionLimits())
	if err != nil || !created {
		return v, created, err
	}
	if err := tx.PutGeometry(ctx, v.BuildingID, v.InputHash, v.CoreVersion, result.Geometry, result.Report, result.Preview); err != nil {
		return v, created, err
	}
	details := map[string]string{"via": n.Via}
	if n.Client != "" {
		details["client"] = n.Client
	}
	return v, created, tx.Audit(ctx, c.origin, v.BuildingID, "version.create", v.ID, details)
}

// geometry returns the result for a version and computes it when it is not stored any more or comes from an older core.
func (s *Server) geometry(ctx context.Context, c *call, building, version string) (v store.Version, g store.Geometry, err error) {
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if v, err = tx.Version(ctx, building, version); err != nil {
			return err
		}
		g, err = tx.Geometry(ctx, building, v.InputHash, survey.CoreVersion)
		return err
	})
	if v.ID == "" || !errors.Is(err, store.ErrNotFound) {
		return v, g, err
	}
	result, err := s.Pool.DeriveFrom(ctx, c.person.ID, func() (in survey.Input, err error) {
		err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
			in.Files, err = tx.Files(ctx, v)
			return err
		})
		return in, err
	})
	if err != nil {
		return v, g, err
	}
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if err := tx.PutGeometry(ctx, building, v.InputHash, survey.CoreVersion, result.Geometry, result.Report, result.Preview); err != nil {
			return err
		}
		g, err = tx.Geometry(ctx, building, v.InputHash, survey.CoreVersion)
		return err
	})
	return v, g, err
}

func (s *Server) restoreVersion(ctx context.Context, c *call, building, version, expected, via string) (v store.Version, err error) {
	old, _, err := s.geometry(ctx, c, building, version) // also computes the result if it is missing
	if err != nil {
		return v, err
	}
	message := i18n.T(c.language, "versions.back", "seq", strconv.Itoa(old.Seq))
	err = s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		created := false
		v, created, err = tx.AddVersion(ctx, store.NewVersion{Building: building, Expected: expected, Manifest: old.Manifest,
			InputHash: old.InputHash, CoreVersion: survey.CoreVersion, Summary: old.Summary, Message: message, Via: via}, s.versionLimits())
		if err != nil || !created {
			return err
		}
		return tx.Audit(ctx, c.origin, building, "version.restore", version, nil)
	})
	return v, err
}

// change runs one step on a building and records it.
func (s *Server) change(ctx context.Context, c *call, building, action, target string, step func(*store.Tx) error) error {
	return s.Store.As(ctx, c.actor, func(tx *store.Tx) error {
		if err := step(tx); err != nil {
			return err
		}
		return tx.Audit(ctx, c.origin, building, action, target, nil)
	})
}

// Pages -------------------------------------------------------------------------------------------------------------------

type cardView struct {
	store.Card
	Info survey.Summary
}

// Drawing is safe to put into a page: the server has drawn it from numbers.
func (c cardView) Drawing() template.HTML { return template.HTML(c.Preview) }

func summaryOf(raw json.RawMessage) (summary survey.Summary) {
	_ = json.Unmarshal(raw, &summary) // written by the server itself; an old form shows zeros
	return summary
}

type buildingsData struct {
	OfferNews bool // asked once
	Offers    []store.Offer
	Cards     []cardView
	Deleted   []store.Building
	Guest     bool // may not own buildings
	Ask       bool // but may ask for it
	Asked     bool // and has done so
}

func (s *Server) buildingsPage(w http.ResponseWriter, r *http.Request, c *call) error {
	var data buildingsData
	data.Guest = s.ownLimit(c.person) == 0
	data.Ask = data.Guest && s.mayAsk() == nil
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		cards, err := tx.Buildings(r.Context())
		if err != nil {
			return err
		}
		for _, card := range cards {
			data.Cards = append(data.Cards, cardView{card, summaryOf(card.Summary)})
		}
		if data.Offers, err = tx.Offers(r.Context()); err != nil {
			return err
		}
		if data.Asked, err = tx.Asked(r.Context(), c.person.Email); err != nil {
			return err
		}
		if s.askingForNews() {
			offered, err := tx.NewsOffered(r.Context())
			if err != nil {
				return err
			}
			data.OfferNews = !offered
		}
		data.Deleted, err = tx.DeletedBuildings(r.Context())
		return err
	}); err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "buildings", "buildings.title", data)
	return nil
}

// askForBuildings sends a request for buildings of one's own to the administrators, like the public form.
func (s *Server) askForBuildings(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := s.mayAsk(); err != nil {
		return err
	}
	if s.ownLimit(c.person) != 0 {
		return redirect(w, r, "/buildings")
	}
	if err := s.Auth.AskForAccess(r.Context(), c.origin, store.AccessRequest{Email: c.person.Email, Name: c.person.Label(),
		Company: c.person.Company, Locale: c.language}); errors.Is(err, auth.ErrTooMany) {
		return &Problem{Status: http.StatusTooManyRequests, Code: "E_TOO_MANY_REQUESTS"}
	} else if err != nil {
		return err
	}
	return redirect(w, r, "/buildings")
}

type uploadData struct {
	Building *store.Building // nil for a new one
	Name     string
	Start    string // name for an empty building
	Message  string
	Limit    string
	Problem  *Problem
}

func (s *Server) newBuildingPage(w http.ResponseWriter, _ *http.Request, c *call) error {
	if s.ownLimit(c.person) == 0 {
		return &Problem{Status: http.StatusForbidden, Code: "E_NO_OWN_BUILDINGS"}
	}
	s.render(w, c, http.StatusOK, "upload", "upload.new", uploadData{Limit: size(s.Config.Limits.UploadBytes)})
	return nil
}

func (s *Server) newVersionPage(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "upload", "upload.version", uploadData{Building: &b, Limit: size(s.Config.Limits.UploadBytes)})
	return nil
}

func (s *Server) writable(r *http.Request, c *call) (b store.Building, err error) {
	id, err := buildingID(r)
	if err != nil {
		return b, err
	}
	err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		b, err = tx.Building(r.Context(), id)
		if err == nil && !b.CanWrite() {
			err = store.ErrForbidden
		}
		return err
	})
	return b, err
}

// form reads a multipart form with one file into memory. Nothing is written to a disk.
func form(r *http.Request) (fields map[string]string, file []byte, err error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, nil, &Problem{Status: http.StatusUnsupportedMediaType, Code: "E_MEDIA_TYPE"}
	}
	fields = map[string]string{}
	for range 10 {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			_, _ = io.Copy(io.Discard, r.Body) // to the very end, see pacedBody
			return fields, file, nil
		} else if err != nil {
			return nil, nil, broken(err)
		}
		data, err := io.ReadAll(part) // the body as a whole is limited
		if err != nil {
			return nil, nil, broken(err)
		}
		if part.FormName() == "archive" {
			file = data
		} else {
			fields[part.FormName()] = string(data)
		}
	}
	return nil, nil, &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}

// broken keeps the error for a body that is too large and calls the rest a bad request.
func broken(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || errors.Is(err, os.ErrDeadlineExceeded) {
		return err
	}
	return &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
}

// startBuilding creates a building with empty storeys.
func (s *Server) startBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	if err := r.ParseForm(); err != nil {
		return broken(err)
	}
	args := survey.CreateArgs{Name: line(r.PostForm.Get("name"), 200), Language: i18n.Known(r.PostForm.Get("language")), Basement: r.PostForm.Get("basement") == "on"}
	args.Storeys, _ = strconv.Atoi(r.PostForm.Get("storeys"))
	v, err := s.newBuilding(r.Context(), c, args, store.NewVersion{Via: "web"})
	if err != nil {
		return s.uploadFailed(w, r, c, "upload.new", uploadData{Limit: size(s.Config.Limits.UploadBytes), Start: args.Name}, err)
	}
	return redirect(w, r, "/buildings/"+v.BuildingID)
}

func (s *Server) newBuilding(ctx context.Context, c *call, args survey.CreateArgs, n store.NewVersion) (store.Version, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return store.Version{}, err
	}
	return s.createBuilding(ctx, c, args.Name, survey.Input{Tool: &survey.Tool{Name: survey.ToolCreate, Args: data, Language: c.language}}, n)
}

func (s *Server) uploadBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	data := uploadData{Limit: size(s.Config.Limits.UploadBytes)}
	err := s.fits(r, s.uploadLimit())
	if err == nil {
		err = s.mayOwnMore(r.Context(), c)
	}
	if err != nil {
		return s.uploadFailed(w, r, c, "upload.new", data, err)
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return s.uploadFailed(w, r, c, "upload.new", data, err)
	}
	defer leave()
	fields, archive, err := form(r)
	if err == nil {
		data.Name, data.Message = line(fields["name"], 200), line(fields["message"], 200)
		if err = s.small(archive); err == nil {
			var v store.Version
			if v, err = s.createBuilding(r.Context(), c, data.Name, survey.Input{Archive: archive}, store.NewVersion{Message: data.Message, Via: "web"}); err == nil {
				return s.uploadDone(w, r, c, "upload.new", v.BuildingID)
			}
		}
	}
	return s.uploadFailed(w, r, c, "upload.new", data, err)
}

// uploadDone leads to the building, and first to the names of the files that were not kept.
func (s *Server) uploadDone(w http.ResponseWriter, r *http.Request, c *call, title, id string) error {
	if c.leftOut == nil {
		return redirect(w, r, "/buildings/"+id)
	}
	s.render(w, c, http.StatusOK, "uploaded", title, uploadedData{Building: id, LeftOut: c.leftOut, More: c.leftOut.Count - len(c.leftOut.Files)})
	return nil
}

type uploadedData struct {
	Building string
	LeftOut  *survey.LeftOut
	More     int // files that are not named
}

// uploadFailed shows the form again with everything that is wrong with the files.
func (s *Server) uploadFailed(w http.ResponseWriter, r *http.Request, c *call, title string, data uploadData, err error) error {
	p := problemOf(err)
	if p.Status >= 500 && p.Code != "E_BUSY" || p.Status == http.StatusNotFound {
		return err
	}
	stopReading(w, r)
	note(r, func(i *info) { i.code = p.Code })
	if p.Code == "E_BUSY" {
		w.Header().Set("Retry-After", "10")
	}
	data.Problem = p
	s.render(w, c, p.Status, "upload", title, data)
	return nil
}

func (s *Server) uploadVersion(w http.ResponseWriter, r *http.Request, c *call) error {
	b, err := s.writable(r, c)
	if err != nil {
		return err
	}
	data := uploadData{Building: &b, Limit: size(s.Config.Limits.UploadBytes)}
	if err := s.fits(r, s.uploadLimit()); err != nil {
		return s.uploadFailed(w, r, c, "upload.version", data, err)
	}
	leave, err := s.receive(w, r, c)
	if err != nil {
		return s.uploadFailed(w, r, c, "upload.version", data, err)
	}
	defer leave()
	fields, archive, err := form(r)
	if err == nil {
		data.Message = line(fields["message"], 200)
		if err = s.small(archive); err == nil {
			if _, _, err = s.addVersion(r.Context(), c, store.NewVersion{Building: b.ID, Expected: fields["head"],
				Message: data.Message, Via: "web"}, uploaded(archive)); err == nil {
				return s.uploadDone(w, r, c, "upload.version", b.ID)
			}
		}
	}
	return s.uploadFailed(w, r, c, "upload.version", data, err)
}

type versionView struct {
	store.Version
	Info   survey.Summary
	before *survey.Summary // nil when that version is gone
}

// kindsShown are the kinds of objects a person knows, the most telling first. Measurements are named besides.
var kindsShown = []string{"room", "opening", "element", "board", "device", "segment", "node", "found line", "wall", "storey", "system", "control", "template", "plot", "entry", "finding", "radio loss"}

// kindsBehind belong to other objects, which tell more; they are named when a version has changed nothing else.
var kindsBehind = []string{"building", "axis", "build_up", "point", "other"}

// Changes says what a version without a message has changed, e.g. "New: 2 rooms, 3 openings".
func (v View) Changes(version versionView) string {
	changes, words := version.Info.Changes, [3]string{"versions.new", "versions.changed", "versions.removed"}
	if changes == nil && version.before != nil { // stored by an older server, or as files: only the totals are known
		now, was := version.Info, version.before
		changes = map[string]survey.Tally{"room": grown(now.Rooms - was.Rooms), "storey": grown(now.Storeys - was.Storeys), "observation": grown(now.Observations - was.Observations)}
		words[0], words[2] = "versions.more_than_before", "versions.fewer_than_before"
	}
	if text := v.changes(changes, words, kindsShown); text != "" {
		return text
	}
	return v.changes(changes, words, kindsBehind)
}

func (v View) changes(changes map[string]survey.Tally, words [3]string, kinds []string) string {
	var parts []string
	for _, step := range []struct {
		key   string
		count func(survey.Tally) int
	}{
		{words[0], func(t survey.Tally) int { return t.Added }},
		{words[1], func(t survey.Tally) int { return t.Changed }},
		{words[2], func(t survey.Tally) int { return t.Removed }},
	} {
		var list []string
		rest := 0
		for _, kind := range kinds {
			switch n := step.count(changes[kind]); {
			case n == 0:
			case len(list) == 3:
				rest += n
			default:
				list = append(list, counted(v.Language, kind, n))
			}
		}
		if rest > 0 {
			list = append(list, counted(v.Language, "other", rest))
		}
		if n := step.count(changes["observation"]); n > 0 { // measurements are no objects
			list = append(list, counted(v.Language, "observation", n))
		}
		if len(list) > 0 {
			parts = append(parts, v.T(step.key, "list", strings.Join(list, ", ")))
		}
	}
	return strings.Join(parts, " · ")
}

func grown(n int) survey.Tally { return survey.Tally{Added: max(n, 0), Removed: max(-n, 0)} }

func counted(language, kind string, n int) string {
	key := "versions.count_" + strings.ReplaceAll(kind, " ", "_")
	if n == 1 {
		key += "_one"
	}
	return i18n.T(language, key, "count", strconv.Itoa(n))
}

type buildingData struct {
	Building store.Building
	Shown    versionView
	Versions []versionView
	Head     bool   // whether the shown version is the head
	Source   string // of the viewer
	Sun      string // where the viewer finds the shade on planned solar panels
	preview  string // floor plan, SVG

	Members []store.Member
	Traces  []store.Trace
	Invited bool   // whether an invitation has just been sent
	MCP     string // address for AI clients that work on this building only
}

// Invitations that somebody still has to answer, and Answered the others of the last 30 days.
func (d buildingData) Invitations() []store.Trace { return traces(d.Traces, true) }
func (d buildingData) Answered() []store.Trace    { return traces(d.Traces, false) }

func traces(all []store.Trace, waiting bool) (some []store.Trace) {
	for _, one := range all {
		if one.Again() == waiting {
			some = append(some, one)
		}
	}
	return some
}

func (s *Server) buildingPage(w http.ResponseWriter, r *http.Request, c *call) error {
	data, err := s.buildingData(r, c)
	if err != nil {
		return err
	}
	if s.Config.MCP {
		data.MCP = s.resource(data.Building.ID)
	}
	s.render(w, c, http.StatusOK, "building", "buildings.title", data)
	return nil
}

// Plan is safe to put into a page, see cardView.Drawing.
func (d buildingData) Plan() template.HTML { return template.HTML(d.preview) }

// Page is the address of the page with the version that is shown.
func (d buildingData) Page() string {
	if d.Head {
		return "/buildings/" + d.Building.ID
	}
	return "/buildings/" + d.Building.ID + "?version=" + d.Shown.ID
}

// Full is the address of the 3D view over the whole window.
func (d buildingData) Full() string {
	address := "/buildings/" + d.Building.ID + "/view"
	if !d.Head {
		address += "?version=" + d.Shown.ID
	}
	return address
}

// Walls is the address of the drawing with the walls of a room, but for its id. Drawings are of the present state only.
func (d buildingData) Walls() string {
	if !d.Head {
		return ""
	}
	return "/buildings/" + d.Building.ID + "/drawings/pdf?type=" + survey.WallsOfRoom + "&room="
}

// Roof is the address of the page with the layers of a roof, but for its id. It is about the present state only.
func (d buildingData) Roof() string {
	if !d.Head {
		return ""
	}
	return "/buildings/" + d.Building.ID + "/roof/layers?roof="
}

// Panels is the address of the drawing of a field of solar panels, but for its id. Drawings are of the present state only.
func (d buildingData) Panels() string {
	if !d.Head {
		return ""
	}
	return "/buildings/" + d.Building.ID + "/drawings/pdf?type=" + survey.PanelsOnRoof + "&field="
}

// viewPage is the viewer alone, over the whole window.
func (s *Server) viewPage(w http.ResponseWriter, r *http.Request, c *call) error {
	data, err := s.buildingData(r, c)
	if err != nil {
		return err
	}
	s.render(w, c, http.StatusOK, "view", "buildings.title", data)
	return nil
}

func (s *Server) buildingData(r *http.Request, c *call) (data buildingData, err error) {
	id, err := buildingID(r)
	if err != nil {
		return data, err
	}
	shown := r.URL.Query().Get("version")
	if shown != "" && !store.IsID(shown) {
		return data, store.ErrNotFound
	}
	err = s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if data.Building, err = tx.Building(r.Context(), id); err != nil {
			return err
		}
		if shown == "" {
			shown = data.Building.HeadID
		}
		versions, err := tx.Versions(r.Context(), id)
		if err != nil {
			return err
		}
		found := false
		for _, v := range versions {
			view := versionView{Version: v, Info: summaryOf(v.Summary)}
			data.Versions = append(data.Versions, view)
			if v.ID == shown {
				data.Shown, found = view, true
			}
		}
		if !found {
			return store.ErrNotFound
		}
		infos := map[string]*survey.Summary{}
		for i := range data.Versions {
			infos[data.Versions[i].ID] = &data.Versions[i].Info
		}
		for i := range data.Versions {
			data.Versions[i].before = infos[data.Versions[i].ParentID]
		}
		if data.preview, err = tx.Preview(r.Context(), id, data.Shown.InputHash); err != nil {
			return err
		}
		if data.Members, err = tx.Members(r.Context(), id); err != nil || !data.Building.CanWrite() {
			return err
		}
		data.Traces, err = tx.Traces(r.Context(), id)
		return err
	})
	data.Invited = r.URL.Query().Has("invited")
	data.Head = shown == data.Building.HeadID
	data.Source = "/api/v1/buildings/" + id + "/versions/" + shown + "/geometry"
	data.Sun = "/api/v1/buildings/" + id + "/versions/" + shown + "/sun"
	return data, err
}

// versionsShown is how many versions the page lists at once; the rest is one tap away.
const versionsShown = 3

// Older are the versions behind the latest ones.
func (d buildingData) Older() int { return max(0, len(d.Versions)-versionsShown) }

// Folds reports whether the older versions begin before the one at an index.
func (d buildingData) Folds(i int) bool { return i == versionsShown }

// Unfolded reports whether the version that is shown is one of the older ones.
func (d buildingData) Unfolded() bool {
	return slices.ContainsFunc(d.Versions[min(versionsShown, len(d.Versions)):], func(v versionView) bool { return v.ID == d.Shown.ID }) && !d.Head
}

func (s *Server) renameBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	name := line(r.PostFormValue("name"), 200)
	if name == "" {
		return &Problem{Status: http.StatusBadRequest, Code: "E_NAME"}
	}
	if err := s.change(r.Context(), c, id, "building.rename", "", func(tx *store.Tx) error { return tx.RenameBuilding(r.Context(), id, name) }); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+id)
}

func (s *Server) deleteBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	if err := s.change(r.Context(), c, id, "building.delete", "", func(tx *store.Tx) error { return tx.DeleteBuilding(r.Context(), id) }); err != nil {
		return err
	}
	return redirect(w, r, "/buildings")
}

func (s *Server) undeleteBuilding(w http.ResponseWriter, r *http.Request, c *call) error {
	id, err := buildingID(r)
	if err != nil {
		return err
	}
	if err := s.change(r.Context(), c, id, "building.restore", "", func(tx *store.Tx) error { return tx.RestoreBuilding(r.Context(), id, s.ownLimit(c.person)) }); err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+id)
}

// versionAction handles the buttons in the list of versions.
func (s *Server) versionAction(w http.ResponseWriter, r *http.Request, c *call) error {
	building, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	switch action := r.PostFormValue("action"); action {
	case "restore":
		_, err = s.restoreVersion(r.Context(), c, building, version, r.PostFormValue("head"), "web")
	case "pin", "unpin":
		err = s.change(r.Context(), c, building, "version."+action, version, func(tx *store.Tx) error {
			return tx.Pin(r.Context(), building, version, action == "pin")
		})
	case "delete":
		err = s.deleteVersion(r.Context(), c, building, version)
	default:
		err = &Problem{Status: http.StatusBadRequest, Code: "E_REQUEST"}
	}
	if err != nil {
		return err
	}
	return redirect(w, r, "/buildings/"+building+"#versions")
}

func (s *Server) deleteVersion(ctx context.Context, c *call, building, version string) error {
	err := s.change(ctx, c, building, "version.delete", version, func(tx *store.Tx) error { return tx.DeleteVersion(ctx, building, version) })
	if errors.Is(err, store.ErrConflict) {
		return &Problem{Status: http.StatusConflict, Code: "E_VERSION_KEPT"}
	}
	return err
}

// Downloads ---------------------------------------------------------------------------------------------------------------

func (s *Server) sendGeometry(w http.ResponseWriter, r *http.Request, c *call) error {
	building, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	_, g, err := s.geometry(r.Context(), c, building, version)
	if err != nil {
		return err
	}
	// asked again every time, because a newer core may give another result; an unchanged one costs a few bytes
	etag := `"` + g.Hash + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", "application/json")
	return s.sendStored(w, r, c, g.Data)
}

func (s *Server) sendReport(w http.ResponseWriter, r *http.Request, c *call) error {
	building, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	_, g, err := s.geometry(r.Context(), c, building, version)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return s.sendStored(w, r, c, g.Report)
}

// sendStored sends content the way it is stored; clients that do not know gzip get it unpacked on the way.
func (s *Server) sendStored(w http.ResponseWriter, r *http.Request, c *call, content store.Content) error {
	w.Header().Add("Vary", "Accept-Encoding")
	plain := !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	if !plain {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.FormatInt(content.Size, 10))
	}
	return s.send(w, r, s.transfers, s.traveller(c), func(out io.Writer) error {
		in := s.Store.Read(r.Context(), c.actor, content, 0, content.Size)
		if plain {
			unpacked, err := gzip.NewReader(in)
			if err != nil {
				return err
			}
			in = unpacked
		}
		_, err := io.Copy(out, in)
		return err
	})
}

func (s *Server) sendArchive(w http.ResponseWriter, r *http.Request, c *call) error {
	building, version, err := buildingAndVersion(r)
	if err != nil {
		return err
	}
	var files map[string]store.Packed
	var v store.Version
	var b store.Building
	if err := s.Store.As(r.Context(), c.actor, func(tx *store.Tx) error {
		if b, err = tx.Building(r.Context(), building); err != nil {
			return err
		}
		if v, err = tx.Version(r.Context(), building, version); err != nil {
			return err
		}
		files, err = tx.Packed(r.Context(), v)
		return err
	}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(fileName(b.Name)+"-"+strconv.Itoa(v.Seq)+".zip"))
	return s.send(w, r, s.transfers, s.traveller(c), func(out io.Writer) error {
		archive := zip.NewWriter(out)
		for _, name := range slices.Sorted(maps.Keys(v.Manifest)) {
			if err := s.addPacked(r, c, archive, "building/"+name, files[v.Manifest[name].Hash]); err != nil {
				return err
			}
		}
		return archive.Close()
	})
}
