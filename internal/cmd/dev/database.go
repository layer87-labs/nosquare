package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	databaseVariable = "NOSQUARE_TEST_DATABASE_URL"
	postgresVersion  = 18
)

// source says where a database can come from: the name of a program for containers, or the directory with the programs of
// an installed PostgreSQL.
type origin struct{ containers, programs string }

func source(ctx context.Context) (origin, error) {
	for _, name := range []string{"docker", "podman"} {
		if _, err := output(ctx, name, "version", "--format", "{{.Server.Version}}"); err == nil {
			return origin{containers: name}, nil
		}
	}
	places := []string{"/usr/lib/postgresql/*/bin", "/usr/pgsql-*/bin", "/opt/homebrew/opt/postgresql@*/bin", "/usr/local/opt/postgresql@*/bin"}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		places = append(places, dir)
	}
	for _, place := range places {
		found, _ := filepath.Glob(place)
		for _, dir := range found {
			if _, err := os.Stat(filepath.Join(dir, "initdb")); err != nil {
				continue
			}
			if said, err := output(ctx, filepath.Join(dir, "postgres"), "--version"); err == nil && major(said) >= postgresVersion {
				return origin{programs: dir}, nil
			}
		}
	}
	return origin{}, fmt.Errorf("the tests of the server need Docker (running, and allowed for you) or an installed PostgreSQL %d. "+
		"On Ubuntu and Debian: sudo sh .devcontainer/install.sh. Or set %s to a server that is only for tests", postgresVersion, databaseVariable)
}

// major reads the version in "postgres (PostgreSQL) 18.1".
func major(said string) int {
	for _, word := range strings.Fields(said) {
		number, _, _ := strings.Cut(word, ".")
		if n, err := strconv.Atoi(number); err == nil {
			return n
		}
	}
	return 0
}

// database starts a server with nothing in it. end stops it and removes it.
func database(ctx context.Context) (url string, end func(), err error) {
	from, err := source(ctx)
	if err != nil {
		return "", nil, err
	}
	password := rand.Text()
	var port string
	if from.containers != "" {
		fmt.Printf("\n> a test database with %s\n", from.containers)
		port, end, err = container(ctx, from.containers, password)
	} else {
		fmt.Printf("\n> a test database with %s\n", from.programs)
		port, end, err = installed(ctx, from.programs, password)
	}
	if err != nil {
		return "", nil, fmt.Errorf("the test database does not start: %w", err)
	}
	return "postgres://postgres:" + password + "@127.0.0.1:" + port + "/postgres?sslmode=disable", end, nil
}

// after ends what was started, also when the person has pressed Ctrl+C.
func after(do func(context.Context)) func() {
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		do(ctx)
	}
}

func container(ctx context.Context, docker, password string) (port string, end func(), err error) {
	run := command(ctx, docker, "run", "--detach", "--rm", "--label", "nosquare.test", "--env", "POSTGRES_PASSWORD", "--publish", "127.0.0.1::5432",
		"--tmpfs", "/var/lib/postgresql", fmt.Sprintf("postgres:%d-alpine", postgresVersion), "-c", "fsync=off", "-c", "max_connections=200")
	run.Env, run.Stderr = append(os.Environ(), "POSTGRES_PASSWORD="+password), os.Stderr // the first time it loads the image
	id, err := run.Output()
	if err != nil {
		return "", nil, err
	}
	name := strings.TrimSpace(string(id))
	end = after(func(ctx context.Context) { _, _ = output(ctx, docker, "rm", "--force", "--volumes", name) })
	for range 300 {
		// not over the socket: the image first starts a server that listens only there, and ends it again
		if _, err = output(ctx, docker, "exec", name, "pg_isready", "--host", "127.0.0.1"); err == nil {
			break
		}
		if ctx.Err() != nil {
			end()
			return "", nil, ctx.Err()
		}
		time.Sleep(200 * time.Millisecond)
	}
	where := ""
	if err == nil {
		where, err = output(ctx, docker, "port", name, "5432/tcp")
	}
	if err == nil {
		where, _, _ = strings.Cut(where, "\n")
		_, port, err = net.SplitHostPort(strings.TrimSpace(where))
	}
	if err != nil {
		end()
		return "", nil, err
	}
	return port, end, nil
}

// installed makes a data directory of its own, so whatever else this PostgreSQL holds is not touched.
func installed(ctx context.Context, programs, password string) (port string, end func(), err error) {
	dir, err := os.MkdirTemp("", "nosquare-test-database-")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	var as []string
	if runtime.GOOS != "windows" && os.Getuid() == 0 { // PostgreSQL refuses to run as root
		who, err := user.Lookup("postgres")
		if err != nil {
			remove()
			return "", nil, errors.New("PostgreSQL does not run as root, and there is no user postgres")
		}
		uid, _ := strconv.Atoi(who.Uid)
		gid, _ := strconv.Atoi(who.Gid)
		if err := os.Chown(dir, uid, gid); err != nil {
			remove()
			return "", nil, err
		}
		as = []string{"runuser", "-u", "postgres", "--"}
	}
	run := func(ctx context.Context, name string, args ...string) error {
		line := append(append([]string{}, as...), append([]string{filepath.Join(programs, name)}, args...)...)
		cmd := command(ctx, line[0], line[1:]...)
		cmd.Dir = dir
		log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666) //nolint:gosec // in a directory for one user
		if err != nil {
			return err
		}
		defer func() { _ = log.Close() }()
		cmd.Stdout, cmd.Stderr = log, log // a file and no pipe: the server keeps it open
		if err := cmd.Run(); err != nil {
			said, _ := os.ReadFile(filepath.Join(dir, "log"))
			return fmt.Errorf("%s: %w\n%s", name, err, said)
		}
		return nil
	}
	data := filepath.Join(dir, "data")
	secret := filepath.Join(dir, "password")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		remove()
		return "", nil, err
	}
	_, port, _ = net.SplitHostPort(free.Addr().String())
	_ = free.Close()
	err = os.WriteFile(secret, []byte(password), 0o644) //nolint:gosec // the directory is for one user, who has to read it
	if err == nil {
		err = run(ctx, "initdb", "--pgdata", data, "--username", "postgres", "--auth", "scram-sha-256", "--pwfile", secret, "--encoding", "UTF8", "--no-sync")
	}
	if err == nil {
		err = appendTo(filepath.Join(data, "postgresql.conf"), "\nport = "+port+"\nlisten_addresses = '127.0.0.1'\nunix_socket_directories = ''\nfsync = off\nmax_connections = 200\n")
	}
	if err == nil {
		err = run(ctx, "pg_ctl", "start", "--pgdata", data, "--wait", "--log", filepath.Join(dir, "server.log"))
		if err != nil {
			said, _ := os.ReadFile(filepath.Join(dir, "server.log"))
			err = fmt.Errorf("%w\n%s", err, said)
		}
	}
	if err != nil {
		remove()
		return "", nil, err
	}
	return port, after(func(ctx context.Context) {
		if err := run(ctx, "pg_ctl", "stop", "--pgdata", data, "--mode", "immediate", "--wait"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return // the files of a server that still runs stay
		}
		remove()
	}), nil
}

func appendTo(file, text string) error {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // just made by initdb
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
