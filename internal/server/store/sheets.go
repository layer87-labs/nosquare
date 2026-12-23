package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
)

const (
	maxSheets = 20 // of one person in one building; the oldest go first
	readable  = 50 // of all persons, the latest
)

// SaveSheet remembers what the numbers on a sheet stand for. Making the same sheet again is no second one.
func (t *Tx) SaveSheet(ctx context.Context, building, id string, record []byte) error {
	if err := t.exec(ctx, `insert into sheets (building_id, id, account_id, record, raw_size) values ($1, $2, $3, $4, $5)
		on conflict (building_id, id, account_id) do update set created_at = now()`, building, id, t.actor.account, Pack(record), len(record)); err != nil {
		return translate(err)
	}
	return t.exec(ctx, `delete from sheets where building_id = $1 and account_id = $2 and id not in
		(select id from sheets where building_id = $1 and account_id = $2 order by created_at desc, id limit $3)`, building, t.actor.account, maxSheets)
}

// Sheets returns the records of a building by id.
func (t *Tx) Sheets(ctx context.Context, building string) (map[string][]byte, error) {
	type row struct {
		ID     string
		Record []byte
		Size   int64
	}
	rows, err := collect[row](ctx, t, `select id, record, raw_size from sheets where building_id = $1 order by created_at desc, id limit $2`, building, readable)
	if err != nil {
		return nil, err
	}
	all := map[string][]byte{}
	for _, r := range rows {
		if all[r.ID] != nil {
			continue
		}
		reader, err := gzip.NewReader(bytes.NewReader(r.Record))
		if err != nil {
			return nil, err
		}
		if all[r.ID], err = io.ReadAll(io.LimitReader(reader, r.Size)); err != nil {
			return nil, err
		}
	}
	return all, nil
}
