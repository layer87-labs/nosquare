package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server"
	"github.com/layer87-labs/nosquare/internal/server/auth"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/product"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

func configured(err error) error {
	if err == nil {
		return nil
	}
	var problems fault.List
	var several interface{ Unwrap() []error }
	if errors.As(err, &several) {
		for _, e := range several.Unwrap() {
			problems = append(problems, fault.Wrap(fault.Usage, "", e))
		}
		return problems
	}
	return fault.Wrap(fault.Usage, "", err)
}

func serveCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) > 0 {
			return result{}, fault.New(fault.Usage, "", "the server takes its settings from NOSQUARE_* variables, no arguments")
		}
		c, err := config.Load(os.Getenv)
		if err != nil {
			return result{}, configured(err)
		}
		if err := server.Run(ctx, c, a.Err); err != nil {
			return result{}, err
		}
		return result{data: struct{}{}, next: "nosquare serve"}, nil
	}
}

func databaseURLs() (owner, server string, err error) {
	owner, server = os.Getenv(product.EnvPrefix+"DATABASE_OWNER_URL"), os.Getenv(product.EnvPrefix+"DATABASE_URL")
	if owner == "" || server == "" {
		err = fault.New(fault.Usage, "", "NOSQUARE_DATABASE_OWNER_URL and NOSQUARE_DATABASE_URL are required")
	}
	return owner, server, err
}

func migrateCommand(*app, *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, _ []string) (result, error) {
		owner, serving, err := databaseURLs()
		if err != nil {
			return result{}, err
		}
		applied, err := store.Migrate(ctx, owner, serving)
		if err != nil {
			return result{}, err
		}
		if applied == nil {
			applied = []string{}
		}
		return result{data: struct {
			Applied []string `json:"applied"`
		}{applied}, lines: []string{fmt.Sprintf("applied %d migrations", len(applied))}, next: "nosquare serve"}, nil
	}
}

func verifyCommand(*app, *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, _ []string) (result, error) {
		owner, _, err := databaseURLs()
		if err != nil {
			return result{}, err
		}
		v, err := store.Verify(ctx, owner)
		if err != nil {
			return result{}, err
		}
		r := result{data: v, lines: append(v.Problems, fmt.Sprintf("checked %d files, %d versions and %d results, %d problems",
			v.Blobs, v.Versions, v.Geometries, len(v.Problems))), next: "nothing to do"}
		if len(v.Problems) > 0 {
			r.code, r.next = 1, "restore the named buildings from a backup"
		}
		return r, nil
	}
}

func loginLinkCommand(*app, *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) != 1 {
			return result{}, fault.New(fault.Usage, "", "one e-mail address is required")
		}
		email, err := config.SignInEmail(args[0])
		if err != nil {
			return result{}, fault.Wrap(fault.Usage, "", err)
		}
		c, err := config.Load(os.Getenv)
		if err != nil {
			return result{}, configured(err)
		}
		db, err := store.Open(ctx, c.DatabaseURL)
		if err != nil {
			return result{}, err
		}
		defer db.Close()
		link, err := (&auth.Service{Store: db, Config: c}).ConsoleLink(ctx, email)
		if errors.Is(err, auth.ErrAddress) {
			return result{}, fault.Wrap(fault.Usage, "", err)
		}
		if err != nil {
			return result{}, err
		}
		return result{data: struct {
			Link string `json:"link"`
		}{link}, lines: []string{link}, next: "open the link within 10 minutes; it works once"}, nil
	}
}
