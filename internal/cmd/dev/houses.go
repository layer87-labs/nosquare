package main

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// houses looks at invented houses. With -at it takes the program as it was at that commit, and the houses and rules from
// here, so that old and new can be compared: write both with -findings and look at the difference.
func houses(ctx context.Context, args []string) error {
	look := func(ctx context.Context, args []string) error {
		// inside the folder go test also shows what a test prints when all is well
		return step(ctx, "go", append([]string{"-C", "internal/houses", "test", "-count=1", "-timeout=10h", "-run=InventedHouses"}, args...)...)
	}
	if len(args) < 2 || args[0] != "-at" {
		return look(ctx, args)
	}
	parent, err := os.MkdirTemp("", "nosquare-houses-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(parent) }()
	dir := filepath.Join(parent, "checkout")
	if err := step(ctx, "git", "worktree", "add", "--quiet", "--detach", dir, args[1]); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = step(ctx, "git", "worktree", "remove", "--force", dir)
	}()
	for _, name := range []string{"invent.go", "rules.go", "shared.go", "invented_test.go", "testdata/known.txt"} {
		data, err := os.ReadFile(filepath.Join("internal", "houses", name))
		if err != nil {
			return err
		}
		there := filepath.Join(dir, "internal", "houses", name)
		if err := os.MkdirAll(filepath.Dir(there), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(there, data, 0o600); err != nil {
			return err
		}
	}
	back, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	defer func() { _ = os.Chdir(back) }()
	return look(ctx, args[2:])
}
