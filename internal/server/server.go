// Package server puts the parts of the server together and runs them.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/oauth"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/store"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/internal/server/web"
	"github.com/layer87-labs/nosquare/viewer"
)

// Run serves until the context ends, then lets running requests finish.
func Run(ctx context.Context, c config.Config, logs io.Writer) error {
	log := obs.NewLogger(logs)
	if err := survey.Hide(); err != nil {
		return fmt.Errorf("hide this process from others: %w", err)
	}
	if c.AutoMigrate {
		applied, err := store.Migrate(ctx, c.OwnerURL, c.DatabaseURL)
		if err != nil {
			return err
		}
		for _, name := range applied {
			log.Info("migrated", "migration", name)
		}
	}
	db, err := store.Open(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if !c.Secure() {
		log.Warn("the instance is reached without TLS: anybody in the network can read along")
	}

	if c.BaseURL.Scheme == "https" && (c.PrivacyURL == "" || c.ImprintURL == "") {
		log.Warn("NOSQUARE_PRIVACY_URL or NOSQUARE_IMPRINT_URL is not set; an instance that others can reach usually needs both", "code", "W_LEGAL_LINKS")
	}
	metrics := &obs.Metrics{}
	service := &auth.Service{Store: db, Config: c, Rates: auth.RatesOf(c.Limits)}
	outbox := jobs.Outbox{Store: db, Standing: service.Standing, PerDay: c.Limits.MailsPerDay, Log: log,
		Parallel: 8, Hold: 2 * time.Second, Jitter: time.Second,
		Mails: metrics.Counter("mails_total", "Mails by kind and result.", "kind", "result")}
	if c.SMTP.Host != "" {
		outbox.Sender = mail.SMTP{Config: c.SMTP}
	} else {
		log.Warn("no mail relay is configured, use nosquare admin login-link")
	}
	sender := jobs.NewOutbox(outbox)
	service.Kick = sender.Kick
	gauges(metrics, db)
	pool := survey.NewPool(survey.LimitsOf(c.Limits), log, metrics)
	component, err := viewer.Library()
	if err != nil {
		log.Warn("this binary was built without the 3D viewer")
	}
	site := web.New(web.Server{Config: c, Store: db, Auth: service, Pool: pool, Clients: oauth.NewFetcher(), Viewer: component, Log: log, Metrics: metrics})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var background sync.WaitGroup
	defer background.Wait()
	defer cancel()
	background.Go(func() { sender.Run(ctx) })
	if outbox.Sender != nil {
		messages := &jobs.Messages{Store: db, Config: &c, Outbox: sender, Log: log}
		background.Go(func() { whenReady(ctx, db, func() { messages.Run(ctx) }) })
	}
	background.Go(func() { whenReady(ctx, db, func() { prepare(ctx, db, c, log) }) })
	background.Go(func() {
		whenReady(ctx, db, func() {
			jobs.Every(ctx, 5*time.Minute, log, "notice of requests", service.TellAdministrators)
		})
	})

	servers := []*http.Server{
		{Addr: c.Listen, Handler: site, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second,
			WriteTimeout: 90 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)},
		{Addr: c.OpsListen, Handler: obs.Ops(metrics, db.Ready), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second,
			ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)},
	}
	failed := make(chan error, len(servers))
	for _, s := range servers {
		listener, err := net.Listen("tcp", s.Addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", s.Addr, err)
		}
		go func() { failed <- s.Serve(listener) }()
	}
	log.Info("serving", "listen", c.Listen, "ops_listen", c.OpsListen, "version", nosquare.Version)
	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Info("stopping")
	}
	stop, done := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer done()
	for _, s := range servers {
		err = errors.Join(err, s.Shutdown(stop))
	}
	return err
}

// whenReady waits for the schema; in Kubernetes the migration may run a moment later than the server.
func whenReady(ctx context.Context, db *store.Store, do func()) {
	for db.Ready(ctx) != nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	do()
}

func prepare(ctx context.Context, db *store.Store, c config.Config, log *slog.Logger) {
	for {
		err := db.As(ctx, store.System, func(tx *store.Tx) error {
			if err := tx.SyncAdmins(ctx, c.AdminEmails); err != nil || c.Registration != config.Open {
				return err
			}
			return tx.LiftInvitedLimits(ctx)
		})
		if err == nil || ctx.Err() != nil {
			break
		}
		log.Error("administrators not updated, trying again", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
	}
	jobs.Sweep(ctx, db, log)
}

func gauges(m *obs.Metrics, db *store.Store) {
	var mu sync.Mutex
	var counts store.Counts
	var at time.Time
	read := func(pick func(store.Counts) int64) func() float64 {
		return func() float64 {
			mu.Lock()
			defer mu.Unlock()
			if time.Since(at) > 30*time.Second {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = db.As(ctx, store.System, func(tx *store.Tx) (err error) { // on failure the last values stay
					counts, err = tx.InstanceCounts(ctx)
					return err
				})
				at = time.Now()
			}
			return float64(pick(counts))
		}
	}
	m.Gauge("accounts", "Accounts.", read(func(c store.Counts) int64 { return c.Accounts }))
	m.Gauge("buildings", "Buildings that are not deleted.", read(func(c store.Counts) int64 { return c.Buildings }))
	m.Gauge("stored_bytes", "Stored files of all buildings, compressed.", read(func(c store.Counts) int64 { return c.StoredBytes }))
	m.Gauge("database_content_bytes", "Files of all buildings and the results kept for them; NOSQUARE_LIMIT_TOTAL_BYTES is about this.", read(func(c store.Counts) int64 { return c.AllBytes }))
	m.Gauge("database_connections", "Connections in use.", func() float64 {
		used, _ := db.Connections()
		return float64(used)
	})
}
