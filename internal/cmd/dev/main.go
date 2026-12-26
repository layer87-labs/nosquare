// Command dev does what everybody needs who changes Nosquare, the same way on Linux, macOS and Windows:
//
//	go run ./internal/cmd/dev setup            once, and after a change in viewer/: 3D view, program, browser for tests
//	go run ./internal/cmd/dev quick            before a commit: format, vet, private data, tests of the changed packages
//	go run ./internal/cmd/dev full             before a pull request: what CI looks at, as far as one machine can
//	go run ./internal/cmd/dev test ./draw …    go test with a test database, which starts and ends by itself
//	go run ./internal/cmd/dev e2e …            the tests in the browser
//	go run ./internal/cmd/dev houses …         invented houses; -at names another version of the program to try them on
//	go run ./internal/cmd/dev lint             the part of CI without tests
//	go run ./internal/cmd/dev example          does what docs/first-feature.md says, to see that it is true; CI uses it
//
// The database is a container (Docker or Podman) or an installed PostgreSQL 18 with a data directory of its own. It is
// new every time, and gone afterwards. Another one is used only when NOSQUARE_TEST_DATABASE_URL names it.
package main

import (
	"context"
	"errors"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Versions of the programs that lint runs; the only place that names them.
const (
	staticcheck = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
	govulncheck = "golang.org/x/vuln/cmd/govulncheck@v1.10.0"
	nodeVersion = 24
)

var commands = map[string]func(context.Context, []string) error{
	"setup": setup, "quick": quick, "full": full, "test": test, "e2e": e2e, "houses": houses, "lint": lint, "example": example,
}

func main() {
	if len(os.Args) < 2 || commands[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: go run ./internal/cmd/dev setup | quick | full | test [arguments of go test] | e2e [arguments of Playwright] | houses [-at commit] [-houses 300 …] | lint")
		fmt.Fprintln(os.Stderr, "docs/testing.md says what each of them does")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // both leave no database behind
	err := commands[os.Args[1]](ctx, os.Args[2:])
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n%s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

// step says what runs and runs it, with the output where everybody sees it.
func step(ctx context.Context, name string, args ...string) error {
	return stepWith(ctx, nil, name, args...)
}

func stepWith(ctx context.Context, env []string, name string, args ...string) error {
	fmt.Printf("\n> %s\n", strings.Join(append([]string{name}, args...), " "))
	cmd := command(ctx, name, args...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // the commands stand in this program
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	if runtime.GOOS == "windows" { // knows no interrupt from another program
		cmd.Cancel = cmd.Process.Kill
	}
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

func output(ctx context.Context, name string, args ...string) (string, error) {
	data, err := command(ctx, name, args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return strings.TrimSpace(string(data)), err
}

// program is the name of the program with the 3D view, in the root of the repository.
func program() string {
	if runtime.GOOS == "windows" {
		return "nosquare.exe"
	}
	return "nosquare"
}

func node(ctx context.Context) error {
	version, err := output(ctx, "node", "--version")
	if err != nil {
		return fmt.Errorf("the 3D view needs Node.js %d: https://nodejs.org/en/download", nodeVersion)
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	if n, _ := strconv.Atoi(major); n < nodeVersion {
		return fmt.Errorf("the 3D view needs Node.js %d, here is %s: https://nodejs.org/en/download", nodeVersion, version)
	}
	return nil
}

// browserCommand loads the browser and the packages of the system that it needs; it asks for a password.
const browserCommand = "npm --prefix viewer exec -- playwright install --with-deps --only-shell chromium"

// browser loads the browser for the tests of the 3D view and starts it once: on a small Linux the packages of the system
// that it needs are missing. Only root gets them without asking, as in a container.
func browser(ctx context.Context) error {
	playwright := func(args ...string) error {
		_, err := output(ctx, "npm", append([]string{"--prefix", "viewer", "exec", "--", "playwright"}, args...)...)
		return err
	}
	start := func() error {
		cmd := command(ctx, "node", "-e", `require("@playwright/test").chromium.launch().then(b => b.close()).catch(e => { console.error(e.message); process.exit(1) })`)
		cmd.Dir = "viewer"
		_, err := cmd.Output()
		return err
	}
	if err := playwright("install", "--only-shell", "chromium"); err != nil {
		return errors.New("the browser for the tests of the 3D view could not be loaded; everything else works without it. To see why: npm --prefix viewer exec -- playwright install --only-shell chromium")
	}
	err := start()
	if err != nil && runtime.GOOS == "linux" && os.Geteuid() == 0 {
		fmt.Println("It needs packages of the system, which are installed now.")
		if err = playwright("install-deps", "chromium"); err == nil {
			err = start()
		}
	}
	if err != nil {
		return fmt.Errorf("the browser for the tests of the 3D view does not start%s; everything else works without it. On Ubuntu and Debian this installs what it needs: %s", lacking(err), browserCommand)
	}
	return nil
}

var library = regexp.MustCompile(`error while loading shared libraries: ([^:\s]+)`)

// lacking names the library without which the browser did not start, if it says so.
func lacking(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if m := library.FindSubmatch(exit.Stderr); m != nil {
			return ", " + string(m[1]) + " is missing"
		}
	}
	return ""
}

func setup(ctx context.Context, _ []string) error {
	if err := node(ctx); err != nil {
		return err
	}
	if err := step(ctx, "npm", "--prefix", "viewer", "ci", "--ignore-scripts"); err != nil {
		return err
	}
	if err := buildAll(ctx); err != nil {
		return err
	}
	var missing []string
	fmt.Println("\n> a browser for the tests of the 3D view")
	if err := browser(ctx); err != nil {
		missing = append(missing, err.Error())
	}
	if runtime.GOOS == "linux" && os.Getenv(databaseVariable) == "" {
		if _, err := source(ctx); err != nil {
			missing = append(missing, err.Error())
		}
	}
	fmt.Printf("\nReady. Look at a house: %s view examples/detached-house\n", "."+string(filepath.Separator)+program())
	for _, each := range missing {
		fmt.Println("Missing:", each)
	}
	return nil
}

// buildAll makes the 3D view and the program with it.
func buildAll(ctx context.Context) error {
	if err := step(ctx, "npm", "--prefix", "viewer", "run", "build"); err != nil {
		return err
	}
	return buildProgram(ctx)
}

func buildProgram(ctx context.Context) error {
	return stepWith(ctx, []string{"CGO_ENABLED=0"}, "go", "build", "-tags", "viewer", "-o", program(), "./cmd/nosquare")
}

func format(ctx context.Context) error {
	files, err := output(ctx, "git", "ls-files", "--cached", "--others", "--exclude-standard", "*.go")
	if err != nil {
		return err
	}
	version, err := output(ctx, "go", "list", "-m", "-f", "{{.GoVersion}}")
	if err != nil {
		return err
	}
	which := command(ctx, "go", "env", "GOROOT")
	which.Env = append(os.Environ(), "GOTOOLCHAIN=go"+version) // gofmt of a newer Go wants some files differently
	where, err := which.Output()
	if err != nil {
		return fmt.Errorf("go %s cannot be loaded: %w", version, err)
	}
	root := strings.TrimSpace(string(where))
	fmt.Println("\n> gofmt -l")
	there := slices.DeleteFunc(strings.Fields(files), func(f string) bool { _, err := os.Stat(f); return err != nil })
	for some := range slices.Chunk(there, 100) { // a line of commands has an end on Windows
		wrong, err := output(ctx, filepath.Join(root, "bin", "gofmt"), append([]string{"-l"}, some...)...)
		if err != nil {
			return err
		}
		if wrong != "" {
			return fmt.Errorf("not formatted, run gofmt -w on\n%s", wrong)
		}
	}
	return nil
}

func lint(ctx context.Context, _ []string) error {
	if err := format(ctx); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"mod", "tidy", "-diff"}, {"vet", "./..."}, {"run", staticcheck, "./..."}, {"run", govulncheck, "./..."},
		{"run", "./internal/cmd/licenses", "-check"}, {"run", "./internal/cmd/privacy"},
	} {
		if err := step(ctx, "go", args...); err != nil {
			return err
		}
	}
	return nil
}

func quick(ctx context.Context, _ []string) error {
	files, err := changed(ctx)
	if err != nil {
		return err
	}
	if err := format(ctx); err != nil {
		return err
	}
	if err := step(ctx, "go", "vet", "./..."); err != nil {
		return err
	}
	if err := step(ctx, "go", "run", "./internal/cmd/privacy"); err != nil {
		return err
	}
	packages, viewer := affected(files, hasTests)
	without := "" // what is missing for tests of the server
	if needsDatabase(packages) {
		if _, err := source(ctx); err != nil {
			without = err.Error()
			packages = slices.DeleteFunc(packages, usesDatabase)
		}
	} else if runtime.GOOS != "linux" && slices.ContainsFunc(packages, isServer) {
		without = "the server runs on Linux only, and so do its tests; the dev container has everything for them"
		packages = slices.DeleteFunc(packages, isServer)
	}
	if len(packages) > 0 {
		if err := test(ctx, packages); err != nil {
			return err
		}
	}
	if viewer {
		if err := node(ctx); err != nil {
			return err
		}
		for _, script := range []string{"typecheck", "test"} {
			if err := step(ctx, "npm", "--prefix", "viewer", "run", script); err != nil {
				return err
			}
		}
	}
	fmt.Printf("\nFine. %d files differ from main; tests ran for %s.\n", len(files), tested(packages, viewer))
	if without != "" {
		fmt.Printf("\nNOT tested here, only in CI: a part of the server that you have changed too. Why: %s\n", without)
	}
	return nil
}

func tested(packages []string, viewer bool) string {
	if viewer {
		packages = append(slices.Clone(packages), "the 3D view")
	}
	if len(packages) == 0 {
		return "nothing, as no code with tests has changed"
	}
	return strings.Join(packages, ", ")
}

// changed lists what is new or different since the branch has left main, committed or not.
func changed(ctx context.Context) ([]string, error) {
	base := "HEAD"
	for _, main := range []string{"upstream/main", "origin/main", "main"} {
		if found, err := output(ctx, "git", "merge-base", "HEAD", main); err == nil {
			base = found
			break
		}
	}
	different, err := output(ctx, "git", "diff", "--name-only", "--no-renames", base)
	if err != nil {
		return nil, err
	}
	added, err := output(ctx, "git", "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(different+"\n"+added, func(r rune) bool { return r == '\n' || r == '\r' }), nil
}

// hasTests leaves out tests that need a tag, such as those of the chart, which need helm.
func hasTests(dir string) bool {
	found, err := build.ImportDir(filepath.FromSlash(dir), 0)
	var none *build.NoGoError
	return (err == nil || errors.As(err, &none)) && len(found.TestGoFiles)+len(found.XTestGoFiles) > 0
}

// affected are the packages whose own files, or files below them, have changed.
func affected(files []string, hasTests func(string) bool) (packages []string, viewer bool) {
	for _, file := range files {
		if strings.HasPrefix(file, "viewer/") && !strings.HasSuffix(file, ".go") {
			viewer = true
			continue
		}
		if strings.HasPrefix(file, "examples/") { // compared by the tests of geometry
			file = "geometry/x"
		}
		for dir := path.Dir(file); ; dir = path.Dir(dir) {
			if hasTests(dir) {
				if name := "./" + dir; dir != "." || path.Dir(file) == "." || strings.HasPrefix(file, ".github/") {
					packages = append(packages, strings.TrimSuffix(name, "/."))
				}
				break
			}
			if dir == "." {
				break
			}
		}
	}
	if slices.Contains(packages, "./geometry") && hasTests("internal/houses") { // its rules look at what geometry makes
		packages = append(packages, "./internal/houses")
	}
	slices.Sort(packages)
	return slices.Compact(packages), viewer
}

func test(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("which package? For example: go run ./internal/cmd/dev test ./draw")
	}
	var env []string
	if needsDatabase(args) {
		url, end, err := database(ctx)
		if err != nil {
			return err
		}
		defer end()
		env = []string{databaseVariable + "=" + url}
	}
	// go test gives a package ten minutes, too few on a busy machine
	return stepWith(ctx, env, "go", append([]string{"test", "-timeout", "60m"}, args...)...)
}

func needsDatabase(args []string) bool {
	return runtime.GOOS == "linux" && os.Getenv(databaseVariable) == "" && slices.ContainsFunc(args, usesDatabase)
}

// withDatabase are the packages whose tests ask PostgreSQL. A test looks that none is missing.
var withDatabase = []string{"internal/server", "internal/server/jobs", "internal/server/store", "internal/server/web"}

// usesDatabase reports whether a package is one of them, or a pattern such as ./internal/... covers one.
func usesDatabase(name string) bool {
	name = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(name), "github.com/layer87-labs/nosquare"), "."), "/")
	name = strings.TrimPrefix(name, "/")
	above, all := strings.CutSuffix(name, "...")
	return slices.ContainsFunc(withDatabase, func(dir string) bool { return dir == name || all && strings.HasPrefix(dir+"/", above) })
}

func isServer(dir string) bool { return strings.HasPrefix(dir, "./internal/server") }

func full(ctx context.Context, _ []string) error {
	if err := lint(ctx, nil); err != nil {
		return err
	}
	if err := setup(ctx, nil); err != nil {
		return err
	}
	for _, args := range [][]string{{"run", "size"}, {"test"}} {
		if err := step(ctx, "npm", append([]string{"--prefix", "viewer"}, args...)...); err != nil {
			return err
		}
	}
	if err := step(ctx, "go", "vet", "-tags", "viewer", "./viewer", "./cmd/nosquare"); err != nil {
		return err
	}
	packages := []string{"./..."}
	if runtime.GOOS != "linux" {
		all, err := output(ctx, "go", "list", "./...")
		if err != nil {
			return err
		}
		packages = slices.DeleteFunc(strings.Fields(all), func(p string) bool { return strings.Contains(p, "/internal/server") })
	}
	if err := test(ctx, packages); err != nil {
		return err
	}
	if err := e2e(ctx, nil); err != nil {
		return err
	}
	fmt.Println("\nFine. Only CI runs the race detector, the search with random input, other processors, the image, the chart and the check of IFC files.")
	if runtime.GOOS != "linux" {
		fmt.Println("The server runs on Linux only, so its tests did not run here. The dev container has everything for them.")
	}
	return nil
}

// e2e runs the tests in the browser with the program as it is now.
func e2e(ctx context.Context, args []string) error {
	if err := node(ctx); err != nil {
		return err
	}
	if err := buildAll(ctx); err != nil {
		return err
	}
	here, err := filepath.Abs(program())
	if err != nil {
		return err
	}
	if err := stepWith(ctx, []string{"NOSQUARE=" + here}, "npm", append([]string{"--prefix", "viewer", "run", "e2e", "--"}, args...)...); err != nil {
		return fmt.Errorf("%w\nIf the browser did not start: %s", err, browserCommand)
	}
	return nil
}
