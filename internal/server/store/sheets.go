package store

import "context"

const (
	maxSheets     = 20        // of one person in one building; the oldest go first
	maxSheetBytes = 512 << 10 // of the same, compressed; the latest one is always kept
)

// SaveSheet remembers what the numbers on a sheet stand for. Making the same sheet again is no second one. The records
// count towards what the building may store.
func (t *Tx) SaveSheet(ctx context.Context, building, id string, record []byte, limits VersionLimits) error {
	if err := t.exec(ctx, `insert into sheets (building_id, id, account_id, record, raw_size) values ($1, $2, $3, $4, $5)
		on conflict (building_id, id, account_id) do update set created_at = now()`, building, id, t.actor.account, Pack(record), len(record)); err != nil {
		return translate(err)
	}
	if err := t.exec(ctx, `delete from sheets where building_id = $1 and account_id = $2 and id in
		(select id from (select id, row_number() over latest as n, sum(length(record)) over latest as bytes from sheets
			where building_id = $1 and account_id = $2 window latest as (order by created_at desc, id)) kept
		where n > $3 or n > 1 and bytes > $4)`, building, t.actor.account, maxSheets, maxSheetBytes); err != nil {
		return err
	}
	b, err := t.Building(ctx, building)
	if err != nil {
		return err
	}
	if b.StoredBytes > limits.StoredBytes {
		return &QuotaError{Quota: "stored_bytes", Limit: limits.StoredBytes}
	}
	return t.ownerHasRoom(ctx, building, limits)
}

// Sheets returns the records of a building by id, compressed. Everybody's are among them, so that nobody can push those
// of others out; what one person can add is limited, see SaveSheet.
func (t *Tx) Sheets(ctx context.Context, building string) (map[string][]byte, error) {
	type row struct {
		ID     string
		Record []byte
	}
	rows, err := collect[row](ctx, t, `select distinct on (id) id, record from sheets where building_id = $1 order by id, created_at desc`, building)
	if err != nil {
		return nil, err
	}
	all := make(map[string][]byte, len(rows))
	for _, r := range rows {
		all[r.ID] = r.Record
	}
	return all, nil
}
