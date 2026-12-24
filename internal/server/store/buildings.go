package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"
)

// Roles in a building.
const (
	Owner  = "owner"
	Editor = "editor"
	Viewer = "viewer"
	// HandOver is only the role of an invitation: whoever accepts it becomes an owner, whoever sent it an editor.
	HandOver = "hand_over"
)

// Building without its files.
type Building struct {
	ID, Name             string
	Role                 string // of the current account
	HeadID               string // empty while there is no version
	StoredBytes          int64
	CreatedAt, UpdatedAt time.Time
	DeletedAt            *time.Time
}

// CanWrite tells whether the current account may add versions.
func (b Building) CanWrite() bool { return b.Role == Owner || b.Role == Editor }

const buildingColumns = `b.id, b.name, coalesce(app_role(b.id), ''), coalesce(b.head_version_id::text, ''), b.stored_bytes,
	b.created_at, b.updated_at, b.deleted_at`

// Card is a building in a list.
type Card struct {
	Building
	Members int
	Summary json.RawMessage // of the head version
	Preview string          // of the head version, may be empty
}

// Entry of a manifest.
type Entry struct {
	Hash string `json:"hash"` // SHA-256 of the file, hex
	Size int64  `json:"size"`
}

// Manifest maps the paths of a version to their content.
type Manifest map[string]Entry

// Version is one immutable state of a building.
type Version struct {
	ID, BuildingID         string
	Seq                    int
	ParentID               string
	Manifest               Manifest
	InputHash, CoreVersion string
	Summary                json.RawMessage
	Message, Author, Via   string
	Client                 string // the AI client that has made it for the author
	Pinned                 bool
	CreatedAt              time.Time
}

const versionColumns = `v.id, v.building_id, v.seq, coalesce(v.parent_id::text, ''), v.manifest, ` + versionRest

const versionRest = `v.input_hash, v.core_version, v.summary,
	v.message, coalesce((select coalesce(nullif(a.name, ''), a.email) from accounts a where a.id = v.created_by), ''), v.via, v.client,
	v.pinned, v.created_at`

const maxPreviews = 2 << 20 // of all floor plans in one list

// Buildings of the current account, the latest change first.
func (t *Tx) Buildings(ctx context.Context) ([]Card, error) {
	return collect[Card](ctx, t, `select `+buildingColumns+`,
			(select count(*) from building_members m where m.building_id = b.id), coalesce(v.summary, '{}'),
			case when sum(length(drawn.preview)) over (order by b.updated_at desc, b.id desc) < $2 then drawn.preview else '' end
		from building_members mine join buildings b on b.id = mine.building_id left join versions v on v.id = b.head_version_id
		cross join lateral (select coalesce((select g.preview from geometries g where g.building_id = b.id and g.input_hash = v.input_hash
			order by g.created_at desc limit 1), '') as preview) drawn
		where mine.account_id = $1 and b.deleted_at is null order by b.updated_at desc, b.id desc`, t.actor.account, maxPreviews)
}

// DeletedBuildings can still be restored by their owner.
func (t *Tx) DeletedBuildings(ctx context.Context) ([]Building, error) {
	return collect[Building](ctx, t, `select `+buildingColumns+` from building_members mine join buildings b on b.id = mine.building_id
		where mine.account_id = $1 and mine.role = 'owner' and b.deleted_at > now() - interval '30 days'
		order by b.deleted_at desc`, t.actor.account)
}

// Building returns one building the current account is a member of.
func (t *Tx) Building(ctx context.Context, id string) (Building, error) {
	return single[Building](ctx, t, `select `+buildingColumns+` from buildings b where b.id = $1 and b.deleted_at is null`, id)
}

// CreateBuilding makes the current account the owner of a new building.
func (t *Tx) CreateBuilding(ctx context.Context, name string, limit int) (string, error) {
	id := NewID()
	var created bool
	if err := t.tx.QueryRow(ctx, `select create_building($1, $2, $3)`, id, name, limit).Scan(&created); err != nil {
		return "", err
	}
	if !created {
		return "", &QuotaError{Quota: "buildings", Limit: int64(limit)}
	}
	return id, nil
}

// MayOwnMore tells whether the current account may own one more building.
func (t *Tx) MayOwnMore(ctx context.Context, limit int) (may bool, err error) {
	err = t.tx.QueryRow(ctx, `select may_own_more($1)`, limit).Scan(&may)
	return may, err
}

// need returns the building if the current account has one of the roles in it.
func (t *Tx) need(ctx context.Context, id string, roles ...string) (Building, error) {
	b, err := t.Building(ctx, id)
	if err != nil {
		return b, err
	}
	if !slices.Contains(roles, b.Role) {
		return b, ErrForbidden
	}
	return b, nil
}

// RenameBuilding changes the display name.
func (t *Tx) RenameBuilding(ctx context.Context, id, name string) error {
	if _, err := t.need(ctx, id, Owner, Editor); err != nil {
		return err
	}
	return t.one(ctx, `update buildings set name = $2, updated_at = now() where id = $1`, id, name)
}

// DeleteBuilding hides a building from everybody but its owners, who can restore it for 30 days.
func (t *Tx) DeleteBuilding(ctx context.Context, id string) error {
	if _, err := t.need(ctx, id, Owner); err != nil {
		return err
	}
	return t.one(ctx, `update buildings set deleted_at = now() where id = $1`, id)
}

// RestoreBuilding takes a deletion back.
func (t *Tx) RestoreBuilding(ctx context.Context, id string, limit int) error {
	var restored *bool
	if err := t.tx.QueryRow(ctx, `select restore_building($1, $2)`, id, limit).Scan(&restored); err != nil {
		return err
	}
	switch {
	case restored == nil:
		return ErrNotFound
	case !*restored:
		return &QuotaError{Quota: "buildings", Limit: int64(limit)}
	}
	return nil
}

// NewVersion is what a new version consists of.
type NewVersion struct {
	Building string
	Expected string // head the change is based on; empty for the first version
	Files    map[string][]byte
	// Manifest takes the files of an earlier version instead.
	Manifest               Manifest
	InputHash, CoreVersion string
	Summary                any
	Message, Via, Client   string
	Automatic              bool // stored by an AI client without asking the person
}

// VersionLimits bound what a building may take up.
type VersionLimits struct {
	StoredBytes int64
	PerDay      int
	Clients     int // a day, of all that come from AI clients, whether somebody was asked or not
	Automatic   int // a day, of those that nobody was asked about, so that people always have some left
	Versions    int // of a building; beyond it one that is not pinned goes, see thinOut
	Buildings   int // of an owner; all their buildings together, deleted ones too, may take up this many times StoredBytes

	NewAccountBytes int64 // of an owner in the first 30 days, results of the core included; 0: like everybody else
	AllBytes        int64 // of the instance, the same; 0: no limit
}

// AddVersion stores the files that are new and moves the head. When nothing differs from the head, the head is
// returned and nothing is written.
func (t *Tx) AddVersion(ctx context.Context, n NewVersion, limits VersionLimits) (v Version, created bool, err error) {
	b, err := t.need(ctx, n.Building, Owner, Editor)
	if err != nil {
		return Version{}, false, err
	}
	var head string
	if err := t.tx.QueryRow(ctx, `select coalesce(head_version_id::text, '') from buildings where id = $1 for update`,
		b.ID).Scan(&head); err != nil {
		return Version{}, false, err
	}
	if head != n.Expected {
		return Version{}, false, ErrConflict
	}
	manifest := n.Manifest
	if manifest == nil {
		manifest = Manifest{}
		for path, data := range n.Files {
			sum := sha256.Sum256(data)
			manifest[path] = Entry{hex.EncodeToString(sum[:]), int64(len(data))}
		}
	}
	seq := 1
	if head != "" {
		current, err := t.Version(ctx, b.ID, head)
		if err != nil || maps.Equal(current.Manifest, manifest) {
			return current, false, err
		}
		if err := t.tx.QueryRow(ctx, `select max(seq) + 1 from versions where building_id = $1`, b.ID).Scan(&seq); err != nil {
			return Version{}, false, err
		}
	}
	var today, byClients int
	var again *time.Time
	if err := t.tx.QueryRow(ctx, `select count(*), count(*) filter (where via = 'mcp'), min(created_at) filter (where via = 'mcp') + interval '1 day'
		from versions where building_id = $1 and created_at > now() - interval '1 day'`, b.ID).Scan(&today, &byClients, &again); err != nil {
		return Version{}, false, err
	}
	if n.Via == "mcp" && byClients >= limits.Clients { // a confirmation proves nothing, so it does not matter here
		q := &QuotaError{Quota: "clients_per_day", Limit: int64(limits.Clients)}
		if again != nil {
			q.Again = *again
		}
		return Version{}, false, q
	}
	if today >= limits.PerDay {
		return Version{}, false, &QuotaError{Quota: "versions_per_day", Limit: int64(limits.PerDay)}
	}
	if n.Automatic {
		var count int
		if err := t.tx.QueryRow(ctx, `update buildings set automatic_day = (now() at time zone 'utc')::date,
			automatic_count = case when automatic_day = (now() at time zone 'utc')::date then automatic_count else 0 end + 1
			where id = $1 returning automatic_count`, b.ID).Scan(&count); err != nil {
			return Version{}, false, err
		}
		if count > limits.Automatic {
			return Version{}, false, &QuotaError{Quota: "automatic_per_day", Limit: int64(limits.Automatic), Again: time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)}
		}
	}
	if err := t.addBlobs(ctx, b.ID, n.Files); err != nil {
		return Version{}, false, err
	}
	id := NewID()
	if err := t.exec(ctx, `insert into versions (id, building_id, seq, parent_id, manifest, input_hash, core_version, summary, message,
		created_by, via, client, automatic) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		id, b.ID, seq, null(head), manifest, n.InputHash, n.CoreVersion, n.Summary, n.Message, t.actor.account, n.Via, n.Client, n.Automatic); err != nil {
		return Version{}, false, err
	}
	if err := t.one(ctx, `update buildings set head_version_id = $2, updated_at = now() where id = $1`, b.ID, id); err != nil {
		return Version{}, false, err
	}
	if err := t.thinOut(ctx, b.ID, limits.Versions, n.Automatic); err != nil {
		return Version{}, false, err
	}
	stored, err := t.measure(ctx, b.ID)
	if err != nil {
		return Version{}, false, err
	}
	if stored > limits.StoredBytes {
		return Version{}, false, &QuotaError{Quota: "stored_bytes", Limit: limits.StoredBytes}
	}
	if err := t.ownerHasRoom(ctx, b.ID, limits); err != nil {
		return Version{}, false, err
	}
	v, err = t.Version(ctx, b.ID, id)
	return v, err == nil, err
}

func (t *Tx) ownerHasRoom(ctx context.Context, building string, limits VersionLimits) error {
	var full bool
	if err := t.tx.QueryRow(ctx, `select owner_is_full($1, $2, $3)`, building, limits.Buildings, limits.StoredBytes).Scan(&full); err != nil {
		return err
	}
	if full {
		return &QuotaError{Quota: "account_bytes", Limit: int64(limits.Buildings) * limits.StoredBytes}
	}
	if limits.AllBytes == 0 {
		return nil
	}
	var lacking *string
	if err := t.tx.QueryRow(ctx, `select lacks_room($1, $2, $3)`, building, limits.NewAccountBytes, limits.AllBytes).Scan(&lacking); err != nil {
		return err
	}
	if lacking != nil {
		return &QuotaError{Quota: *lacking, Limit: map[string]int64{"instance_bytes": limits.AllBytes, "new_account_bytes": limits.NewAccountBytes}[*lacking]}
	}
	return nil
}

// measure writes down what a building takes up: its files, the records of printed sheets, and for every version the list
// of files and what it says about itself. Results of the core do not count, see prune.
func (t *Tx) measure(ctx context.Context, building string) (stored int64, err error) {
	err = t.tx.QueryRow(ctx, `update buildings set stored_bytes =
		(select coalesce(sum(length(data)), 0) from blobs where building_id = $1)
		+ (select coalesce(sum(pg_column_size(manifest) + pg_column_size(summary) + length(message)), 0) from versions where building_id = $1)
		+ (select coalesce(sum(length(record)), 0) from sheets where building_id = $1)
		where id = $1 returning stored_bytes`, building).Scan(&stored)
	return stored, err
}

// addBlobs stores the files a building does not have yet
func (t *Tx) addBlobs(ctx context.Context, building string, files map[string][]byte) error {
	rows, err := t.tx.Query(ctx, `select encode(hash, 'hex') from blobs where building_id = $1`, building)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return err
		}
		known[hash] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		sum := sha256.Sum256(files[path])
		if hash := hex.EncodeToString(sum[:]); known[hash] {
			continue
		} else {
			known[hash] = true
		}
		packed := Pack(files[path])
		if err := t.exec(ctx, `insert into blobs (building_id, hash, raw_size, data) values ($1, $2, $3, $4)`,
			building, sum[:], len(files[path]), packed); err != nil {
			return err
		}
	}
	return nil
}

// Versions of a building, the latest first, without their manifests: hundreds of them would be megabytes.
func (t *Tx) Versions(ctx context.Context, building string) ([]Version, error) {
	if _, err := t.Building(ctx, building); err != nil {
		return nil, err
	}
	return collect[Version](ctx, t, `select v.id, v.building_id, v.seq, coalesce(v.parent_id::text, ''), '{}'::jsonb, `+versionRest+`
		from versions v where v.building_id = $1 order by v.seq desc`, building)
}

// Version returns one version of a building.
func (t *Tx) Version(ctx context.Context, building, id string) (Version, error) {
	return single[Version](ctx, t, `select `+versionColumns+` from versions v join buildings b on b.id = v.building_id
		where v.building_id = $1 and v.id = $2 and b.deleted_at is null`, building, id)
}

func (v Version) hashes() []string {
	hashes := make([]string, 0, len(v.Manifest))
	for _, entry := range v.Manifest {
		hashes = append(hashes, entry.Hash)
	}
	return hashes
}

// Files returns the content of a version, checked against its hashes.
func (t *Tx) Files(ctx context.Context, v Version) (map[string][]byte, error) {
	type blob struct {
		Hash string
		Size int64
		Data []byte
	}
	blobs, err := collect[blob](ctx, t, `select encode(hash, 'hex'), raw_size, data from blobs
		where building_id = $1 and encode(hash, 'hex') = any ($2)`, v.BuildingID, v.hashes())
	if err != nil {
		return nil, err
	}
	content := map[string][]byte{}
	for _, b := range blobs {
		if content[b.Hash], err = Unpack(b.Data, b.Size, b.Hash); err != nil {
			return nil, err
		}
	}
	files := make(map[string][]byte, len(v.Manifest))
	for path, entry := range v.Manifest {
		data, ok := content[entry.Hash]
		if !ok {
			return nil, fmt.Errorf("version %s: content of a file is missing", v.ID)
		}
		files[path] = data
	}
	return files, nil
}

// Pin protects a version from being deleted.
func (t *Tx) Pin(ctx context.Context, building, id string, pinned bool) error {
	if _, err := t.need(ctx, building, Owner, Editor); err != nil {
		return err
	}
	return t.one(ctx, `update versions set pinned = $3 where building_id = $1 and id = $2`, building, id, pinned)
}

// DeleteVersion removes an old version and the files only it had. The head and pinned versions stay.
func (t *Tx) DeleteVersion(ctx context.Context, building, id string) error {
	b, err := t.need(ctx, building, Owner, Editor)
	if err != nil {
		return err
	}
	if err := t.exec(ctx, `select from buildings where id = $1 for update`, building); err != nil {
		return err
	}
	v, err := t.Version(ctx, building, id)
	if err != nil {
		return err
	}
	if v.Pinned || id == b.HeadID {
		return ErrConflict
	}
	if err := t.one(ctx, `delete from versions where building_id = $1 and id = $2
		and id <> (select head_version_id from buildings where id = $1)`, building, id); err != nil {
		return err
	}
	if err := t.collectGarbage(ctx, building); err != nil {
		return err
	}
	_, err = t.measure(ctx, building)
	return err
}

// collectGarbage deletes what only deleted versions had.
func (t *Tx) collectGarbage(ctx context.Context, building string) error {
	if err := t.exec(ctx, `delete from blobs where building_id = $1 and encode(hash, 'hex') not in (
		select e.value->>'hash' from versions v, jsonb_each(v.manifest) e where v.building_id = $1)`, building); err != nil {
		return err
	}
	return t.prune(ctx, building)
}

// thinOut keeps the number of versions in bounds. Pinned versions and the head stay; when nothing else is left to go, the
// new version is refused. Automatic versions go first, then the oldest, and an
// automatic one pushes out no others. What a person has made in the browser is never pushed out by an AI client.
func (t *Tx) thinOut(ctx context.Context, building string, limit int, automatic bool) error {
	var count int
	if err := t.tx.QueryRow(ctx, `select count(*) from versions where building_id = $1`, building).Scan(&count); err != nil || count <= limit {
		return err
	}
	tag, err := t.tx.Exec(ctx, `delete from versions where building_id = $1 and id in (select id from versions
		where building_id = $1 and not pinned and id <> (select head_version_id from buildings where id = $1)
			and (automatic or not $3 and (via = 'mcp' or app_kind() = 'account')) order by automatic desc, seq limit $2)`,
		building, count-limit, automatic)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) < count-limit {
		return &QuotaError{Quota: "versions", Limit: int64(limit)}
	}
	return t.collectGarbage(ctx, building)
}

// Geometry describes the stored result of the core for one input.
type Geometry struct {
	Hash         string // of the unpacked bytes, hex
	Data, Report Content
}

// Geometry returns a stored result without its content.
func (t *Tx) Geometry(ctx context.Context, building, inputHash, coreVersion string) (g Geometry, err error) {
	err = translate(t.tx.QueryRow(ctx, `select encode(hash, 'hex'), length(data), length(report) from geometries
		where building_id = $1 and input_hash = $2 and core_version = $3`, building, inputHash, coreVersion).Scan(&g.Hash, &g.Data.Size, &g.Report.Size))
	part := func(column string) string {
		return `select substring(` + column + ` from $1::int for $2::int) from geometries
			where building_id = $3 and input_hash = $4 and core_version = $5 and hash = decode($6, 'hex')`
	}
	key := []any{building, inputHash, coreVersion, g.Hash}
	g.Data.query, g.Data.key, g.Report.query, g.Report.key = part("data"), key, part("report"), key
	return g, err
}

// Preview is the small floor plan of a version, or empty when it is not stored any more.
func (t *Tx) Preview(ctx context.Context, building, inputHash string) (plan string, err error) {
	err = translate(t.tx.QueryRow(ctx, `select coalesce((select preview from geometries where building_id = $1 and input_hash = $2
		order by created_at desc limit 1), '')`, building, inputHash).Scan(&plan))
	return plan, err
}

// PutGeometry keeps a result. Only the head, pinned versions and the five latest others stay stored; the rest can be
// computed again.
func (t *Tx) PutGeometry(ctx context.Context, building, inputHash, coreVersion string, raw, report []byte, preview string) error {
	sum := sha256.Sum256(raw)
	if err := t.exec(ctx, `insert into geometries (building_id, input_hash, core_version, hash, raw_size, data, report, preview)
		values ($1, $2, $3, $4, $5, $6, $7, $8) on conflict do nothing`,
		building, inputHash, coreVersion, sum[:], len(raw), Pack(raw), Pack(report), preview); err != nil {
		return err
	}
	return t.prune(ctx, building)
}

// prune keeps the results of the head and the five latest others. They are a cache: any other one is computed again when
// somebody asks for it. So a building holds six at most, and they need no quota of their own.
func (t *Tx) prune(ctx context.Context, building string) error {
	return t.exec(ctx, `delete from geometries where building_id = $1
		and input_hash not in (select input_hash from versions v where v.building_id = $1
			and v.id = (select head_version_id from buildings where id = $1))
		and (input_hash, core_version) not in (select input_hash, core_version from geometries where building_id = $1
			order by created_at desc limit 5)`, building)
}

// Pack compresses content the way it is stored and sent.
func Pack(data []byte) []byte {
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // the level is valid
	_, _ = w.Write(data)                                    // a buffer takes everything
	_ = w.Close()
	return out.Bytes()
}

// Unpack restores content and checks it against size and hash.
func Unpack(packed []byte, size int64, hash string) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("stored content is damaged: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return nil, fmt.Errorf("stored content is damaged: %w", err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hash {
		return nil, fmt.Errorf("stored content does not match its hash %s", hash)
	}
	return data, nil
}
