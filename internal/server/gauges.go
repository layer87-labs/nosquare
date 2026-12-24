package server

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/product"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// gauges are read from the database, at most once a minute however often they are sent. They are counts: no attribute ever
// says whom or which building. Every replica reports the same, see "Figures" in docs/operations.md.
func gauges(m obs.Meter, db *store.Store, limit int64) {
	var mu sync.Mutex
	var counts store.Counts
	var at time.Time
	known := false
	read := func(ctx context.Context) (store.Counts, bool) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(at) >= 59*time.Second { // the usual interval is 60, and must not find the values of the last one
			at = time.Now()
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			known = db.As(ctx, store.System, func(tx *store.Tx) (err error) {
				counts, err = tx.InstanceCounts(ctx)
				return err
			}) == nil
		}
		return counts, known
	}
	type part struct {
		value string // of the attribute, if there is one
		of    func(store.Counts) int64
	}
	gauge := func(name, unit, about, key string, parts ...part) {
		m.Gauge(product.MetricPrefix+name, unit, about, func(ctx context.Context) (values []obs.Value) {
			now, ok := read(ctx)
			if !ok {
				return nil // and not 0, which would look as if everybody had left
			}
			for _, p := range parts {
				v := obs.Value{Now: p.of(now)}
				if key != "" {
					v.Attributes = []attribute.KeyValue{attribute.String(key, p.value)}
				}
				values = append(values, v)
			}
			return values
		})
	}
	one := func(name, unit, about string, of func(store.Counts) int64) {
		gauge(name, unit, about, "", part{of: of})
	}

	gauge("accounts", "{account}", "Accounts by status; closed ones are erased after 30 days.", "status",
		part{"active", func(c store.Counts) int64 { return c.Active }},
		part{"disabled", func(c store.Counts) int64 { return c.Disabled }},
		part{"closed", func(c store.Counts) int64 { return c.Closed }})
	gauge("accounts.used", "{account}", "Active accounts used within so many days, in a browser or through an AI client. A lower bound: a day after signing out only the moment of signing in is still known.", "days",
		part{"1", func(c store.Counts) int64 { return c.Used1 }},
		part{"7", func(c store.Counts) int64 { return c.Used7 }},
		part{"30", func(c store.Counts) int64 { return c.Used30 }})
	one("accounts.with_ai", "{account}", "Active accounts with a connected AI client.", func(c store.Counts) int64 { return c.WithAI })
	one("buildings", "{building}", "Buildings that are not deleted.", func(c store.Counts) int64 { return c.Buildings })
	gauge("buildings.changed", "{building}", "Buildings created or changed within so many days.", "days",
		part{"7", func(c store.Counts) int64 { return c.Changed7 }},
		part{"30", func(c store.Counts) int64 { return c.Changed30 }})
	one("buildings.shared", "{building}", "Buildings with more than one member.", func(c store.Counts) int64 { return c.Shared })
	one("invitations.open", "{invitation}", "Invitations that can still be accepted.", func(c store.Counts) int64 { return c.Invitations })
	one("storage.used", "By", "Files of all buildings and the results kept for them.", func(c store.Counts) int64 { return c.AllBytes })
	m.Level("storage.limit", "By", "NOSQUARE_LIMIT_TOTAL_BYTES.", func() int64 { return limit })
	m.Gauge("db.client.connection.count", "{connection}", "Connections to the database.", func(context.Context) []obs.Value {
		used, idle := db.Connections()
		state := func(now int32, name string) obs.Value {
			return obs.Value{Now: int64(now), Attributes: []attribute.KeyValue{
				attribute.String("db.client.connection.pool.name", product.Name), attribute.String("db.client.connection.state", name)}}
		}
		return []obs.Value{state(used, "used"), state(idle, "idle")}
	})
}
