// Package cli is the command line: it reads arguments, calls the library and prints.
//
// Exit codes: 0 fine; 1 a contradiction, a held value or something to measure again; 2 wrong usage or input that is
// refused; 3 nothing usable found, e.g. a photo without values.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go.yaml.in/yaml/v3"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/storage"
)

// Streams are the standard streams of the process.
type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

const (
	exitFindings = 1
	exitUsage    = 2
	exitNothing  = 3
)

// result is what a command has to say, to a person and to a program.
type result struct {
	code  int
	data  any // a struct with json tags
	lines []string
	next  string // one sensible next step
}

type command struct {
	name  string // may have two words
	args  string
	about string
	// setup declares flags and returns the function that runs with the remaining arguments.
	setup func(*app, *flag.FlagSet) func(context.Context, []string) (result, error)
}

type app struct {
	Streams
	log  *slog.Logger
	lang string // --lang, else the language of the building
	// fixed says that lang was given with --lang
	fixed bool
}

// t is a text in the language of this run.
func (a *app) t(format string, args ...any) string { return i18n.T(a.lang, format, args...) }

// open finds the building around a directory and takes over its language.
func (a *app) open(dir string) (*storage.Dir, string, error) {
	store, root, err := openBuilding(dir)
	if err == nil && a.lang == "" {
		a.lang = locale(root)
	}
	return store, root, err
}

// configFile returns the path of the file that marks dir as a building, or "".
func configFile(dir string) string {
	for _, name := range nosquare.ConfigFiles() {
		file := filepath.Join(dir, name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return file
		}
	}
	return ""
}

func locale(root string) string {
	var config struct {
		Locale string `yaml:"locale"`
	}
	if data, err := os.ReadFile(configFile(root)); err == nil && len(data) < 1<<20 {
		_ = yaml.Unmarshal(data, &config) // a broken file is reported when the building is loaded
	}
	return i18n.Language(config.Locale)
}

func commands() []command {
	return []command{
		{"init", "[directory]", "create an empty building directory", initCommand},
		{"obs add", "[directory]", "append observations to a session", addCommand},
		{"obs import", "[file] [directory]", "read back a filled sheet, a scan or a list of values", importCommand},
		{"obs parse", "<text> [directory]", "turn dictated text into a proposal to read back", parseCommand},
		{"plan", "[directory]", "write the fillable measuring sheet (PDF)", planCommand},
		{"point add", "[directory]", "set a mark on a wall where a corner or diagonal is blocked", pointCommand},
		{"fixture add", "[directory]", "add a thing standing against a wall", fixtureCommand},
		{"object list", "[directory]", "templates for shelves, benches and other free objects, and those that stand in the rooms", objectListCommand},
		{"object show", "<template> [directory]", "print a template, to change it", objectShowCommand},
		{"object save", "<name> <file> [directory]", "check a template and keep it in the building", objectSaveCommand},
		{"object view", "<template or id> [directory]", "small picture of an object, to compare with a photo", objectViewCommand},
		{"object walls", "[directory]", "the walls of a room with their corner numbers, openings and objects", objectWallsCommand},
		{"object add", "<template> [directory]", "put an object into a room", objectAddCommand},
		{"object set", "<id> [directory]", "change sizes, place or colours of an object", objectSetCommand},
		{"object remove", "<id> [directory]", "mark an object as gone", objectRemoveCommand},
		{"plot list", "[directory]", "corners of the house, points and things around it, and how well they are measured", plotListCommand},
		{"plot point", "<name> [directory]", "add or measure a point outside: --from A=7.26m, or --line A,B --along --out", plotPointCommand},
		{"plot add", "<type> [directory]", "add a lawn, fence, gate, tree, trench or another thing standing on points", plotAddCommand},
		{"plot fall", "<area> [directory]", "plan a surface with a fall, e.g. of a driveway", plotFallCommand},
		{"plot built", "<area> [directory]", "say that a planned surface is there now", plotBuiltCommand},
		{"plot boundary", "<points> [directory]", "say which points the plot goes around, e.g. S1,S2,S3,S4", plotBoundaryCommand},
		{"dig", "[directory]", "what is recorded in the ground around a place, and how deep: --at S1, or --from A=4.20m --from B=6.80m", digCommand},
		{"prop set", "<id ...> <key=value ...> [directory]", "record properties such as glazing=triple", propSetCommand},
		{"prop list", "[id ...] [directory]", "properties of objects, or the known ones with --known", propListCommand},
		{"count set", "[key=value ...] [directory]", "record how many of a thing a room has without placing them", countSetCommand},
		{"count list", "[directory]", "the recorded counts", countListCommand},
		{"quantities", "[directory]", "bill of quantities: windows, doors, fittings, frames and surfaces", quantitiesCommand},
		{"planned list", "[directory]", "what is planned but not built: lines, devices, material and hints", plannedListCommand},
		{"planned apply", "<file or -> [directory]", "plan a line, a device or solar panels, drop them, or record that they are built (YAML or JSON)", plannedApplyCommand},
		{"board add", "<node> [directory]", "record a device in a distribution board, or only the box", boardAddCommand},
		{"board set", "<label> [directory]", "change a device", boardSetCommand},
		{"board remove", "<label> [directory]", "take a device out of the record", boardRemoveCommand},
		{"board list", "[directory]", "what is in the boxes: devices, circuits, rooms and phases", boardListCommand},
		{"board print", "[directory]", "the sheet for the door of a box as PDF", boardPrintCommand},
		{"board off", "<label> [directory]", "what a device feeds according to the record", boardOffCommand},
		{"board for", "<node> [directory]", "which devices lie in front of a socket or light", boardForCommand},
		{"board phases", "[directory]", "connected load per phase, as far as powers are recorded", boardPhasesCommand},
		{"found add", "[directory]", "write down a cable or pipe that somebody came across", foundAddCommand},
		{"found set", "<number> [directory]", "add what has become known about a found line", foundSetCommand},
		{"found remove", "<number> [directory]", "take out a found line that was recorded by mistake", foundRemoveCommand},
		{"found list", "[directory]", "the found lines and what is not known about them", foundListCommand},
		{"todo add", "[directory]", "write down a question, contradiction, job or defect", todoAddCommand},
		{"todo take", "<finding-id> [directory]", "put a finding of check on the list; it closes when the measurements agree", todoTakeCommand},
		{"todo set", "<number> [directory]", "change an entry: state, answer, who, due date", todoSetCommand},
		{"todo list", "[directory]", "the open entries, or filtered by state, kind, room and person", todoListCommand},
		{"todo export", "[directory]", "the list as PDF with plans and room to answer, or as CSV", todoExportCommand},
		{"skill install", "<directory>", "copy the skill for an AI agent into a building directory", skillCommand},
		{"draft", "<sheet.yaml> [directory]", "rooms, walls and openings from the chains of a drawing", draftCommand},
		{"derive", "[directory]", "compute derived/geometry.json", deriveCommand},
		{"check", "[directory]", "list findings; exit code 1 when something contradicts", checkCommand},
		{"confirm", "<finding-id> [directory]", "record that something unusual is really so", confirmCommand},
		{"status", "[directory]", "what is determined, what is missing, what to do next", statusCommand},
		{"trace", "<id> [directory]", "way to the source and the valves that shut it off", traceCommand},
		{"draw", "[directory or geometry.json]", "scaled drawings as PDF, SVG or DXF", drawCommand},
		{"view", "[directory]", "show the building in 3D in the browser", viewCommand},
		{"export csv", "[directory]", "write a table of objects and their properties", exportCSVCommand},
		{"export html", "[directory]", "write the 3D view as one file that works offline", exportCommand},
		{"export ifc", "[directory or geometry.json]", "write the building as IFC4 for BIM programs", exportIFCCommand},
		{"serve", "", "run the server for several people, see docs/operations.md", serveCommand},
		{"db migrate", "", "bring the database of the server up to date", migrateCommand},
		{"db verify", "", "check every stored file against its hash", verifyCommand},
		{"admin login-link", "<e-mail>", "print a sign-in link, also for an instance without mail", loginLinkCommand},
		{"licenses", "", "licences of the software and fonts inside this program", licensesCommand},
	}
}

var nextAfterError = map[fault.Code]string{
	fault.NoBuilding:  "nosquare init <directory>",
	fault.Version:     "install the nosquare version named in nosquare.yaml",
	fault.Sheet:       "use the building the sheet was made for",
	fault.Expectation: "measure again, or repeat with --confirmed if the value is right",
	fault.Usage:       "nosquare help",
	fault.Scale:       "nosquare draw --scale 1:100",
	fault.NoViewer:    "npm --prefix viewer run build, then go build -tags viewer ./cmd/nosquare",
}

// Main runs one command and returns the exit code.
func Main(ctx context.Context, args []string, streams Streams) int {
	if len(args) > 0 && (args[0] == "--version" || args[0] == "version") {
		fmt.Fprintln(streams.Out, nosquare.Version)
		return 0
	}
	args = commandFirst(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		usage(streams.Out, helpLang(args))
		return 0
	}
	if args[0] == survey.Command { // not listed: only the server starts it
		return survey.Compute(ctx, args[1:], streams.In, streams.Out, streams.Err)
	}
	for _, c := range commands() {
		words := strings.Fields(c.name)
		if len(args) < len(words) || strings.Join(args[:len(words)], " ") != c.name {
			continue
		}
		return run(ctx, c, args[len(words):], streams)
	}
	fmt.Fprintf(streams.Err, "%s\n", fault.New(fault.Usage, "", "unknown command %q", args[0]))
	usage(streams.Err, helpLang(args))
	return 2
}

// commandFirst moves global flags that stand before the command to the end, where run reads them.
func commandFirst(args []string) []string {
	end := 0
	for end < len(args) {
		name, _, assigned := strings.Cut(args[end], "=")
		switch name {
		case "--json", "-json", "--verbose", "-verbose":
			end++
		case "--lang", "-lang":
			end++
			if !assigned {
				end++
			}
		default:
			return slices.Concat(args[end:], args[:end])
		}
	}
	return args
}

// helpLang is the language of the help: --lang, else that of the building one stands in.
func helpLang(args []string) string {
	for i, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--lang="); ok {
			return i18n.Language(value)
		}
		if arg == "--lang" && i+1 < len(args) {
			return i18n.Language(args[i+1])
		}
	}
	return locale(".")
}

func usage(w io.Writer, lang string) {
	fmt.Fprintln(w, i18n.T(lang, "Survey a building as text data.\n\nusage: nosquare <command> [flags] [arguments]"))
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-34s %s\n", c.name+" "+c.args, i18n.T(lang, c.about))
	}
	fmt.Fprintln(w, "\n"+i18n.T(lang, "Every command knows --lang de|en, --json (machine-readable output), --verbose and --help."))
}

func run(ctx context.Context, c command, args []string, streams Streams) int {
	flags := flag.NewFlagSet("nosquare "+c.name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "machine-readable output")
	verbose := flags.Bool("verbose", false, "log what happens to standard error")
	lang := flags.String("lang", "", "de or en; default: the building's language")
	a := &app{Streams: streams, log: slog.New(slog.DiscardHandler)}
	execute := c.setup(a, flags)
	rest, err := parse(flags, args)
	if *lang != "" {
		a.lang, a.fixed = i18n.Language(*lang), true
	}
	if errors.Is(err, flag.ErrHelp) {
		lang := helpLang(args) // flags after --help were not read
		fmt.Fprintf(streams.Out, "%s\n\n%s: nosquare %s [flags] %s\n", i18n.T(lang, c.about), i18n.T(lang, "usage"), c.name, c.args)
		flags.VisitAll(func(f *flag.Flag) { f.Usage = i18n.T(lang, f.Usage) })
		flags.SetOutput(streams.Out)
		flags.PrintDefaults()
		return 0
	}
	if *verbose {
		a.log = slog.New(slog.NewTextHandler(streams.Err, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	var r result
	if err != nil {
		err = fault.Wrap(fault.Usage, "nosquare "+c.name, err)
	} else {
		r, err = execute(ctx, rest)
	}
	if err != nil {
		return report(err, a.lang, *asJSON, streams)
	}
	if !*asJSON {
		fmt.Fprintln(streams.Out, printable(append(r.lines, a.t("next:")+" "+a.t(r.next))))
		return r.code
	}
	if err := printJSON(streams.Out, r.code == 0, r.data, a.t(r.next)); err != nil {
		return report(err, a.lang, false, streams)
	}
	return r.code
}

// printable is what a person sees in the terminal. Names in a building may hold characters that move the cursor, turn the
// direction of writing or begin a new line; none of them is printed. For programs the JSON keeps them.
func printable(lines []string) string {
	clean := make([]string, len(lines))
	for i, x := range lines {
		clean[i] = strings.Map(func(r rune) rune {
			switch {
			case r == '\n' || r == '\u2028' || r == '\u2029':
				return ' '
			case r != '\t' && unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
				return -1
			}
			return r
		}, x)
	}
	return strings.Join(clean, "\n")
}

// parse lets flags and arguments stand in any order.
func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return rest, nil
		}
		rest = append(rest, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

func report(err error, lang string, asJSON bool, streams Streams) int {
	problems := slices.Clone(fault.All(err))
	for i, p := range problems {
		problems[i] = p.In(lang)
	}
	next, ok := nextAfterError[problems[0].Code]
	if !ok {
		next = "fix the named place and repeat the command"
	}
	next = i18n.T(lang, next)
	if asJSON {
		data := struct {
			Errors fault.List `json:"errors"`
		}{problems}
		if printJSON(streams.Out, false, data, next) == nil {
			return 2
		}
	}
	for _, p := range problems {
		fmt.Fprintln(streams.Err, printable([]string{p.Error()}))
	}
	fmt.Fprintln(streams.Err, i18n.T(lang, "next:"), next)
	return 2
}

func printJSON(w io.Writer, ok bool, data any, next string) error {
	written, err := canon.JSON(data) // the same rules as in the files: a list is never null unless it says so
	if err != nil {
		return err
	}
	node, err := canon.ParseJSON(written, "")
	if err != nil {
		return err
	}
	verdict := "false"
	if ok {
		verdict = "true"
	}
	node.Prepend("ok", &canon.Node{Kind: canon.Bool, Text: verdict})
	node.Set("next", canon.NewString(next))
	compact, err := node.MarshalJSON()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", " "); err != nil {
		return err
	}
	out.WriteByte('\n')
	_, err = w.Write(out.Bytes())
	return err
}

// directory returns the optional last argument.
func directory(args []string, before int) (string, error) {
	switch len(args) - before {
	case 0:
		return ".", nil
	case 1:
		return args[before], nil
	default:
		return "", fault.New(fault.Usage, "", "expected %d argument(s) and a directory, got %d", before, len(args))
	}
}

// openBuilding finds the building that contains a directory.
func openBuilding(start string) (*storage.Dir, string, error) {
	absolute, err := filepath.Abs(start)
	if err != nil {
		return nil, "", fault.Wrap(fault.IO, start, err)
	}
	for dir := absolute; ; dir = filepath.Dir(dir) {
		if configFile(dir) != "" {
			store, err := storage.OpenDir(dir)
			if err != nil {
				return nil, "", fault.Wrap(fault.IO, dir, err)
			}
			return store, dir, nil
		}
		if dir == filepath.Dir(dir) {
			return nil, "", fault.New(fault.NoBuilding, start, "no %s here or in a parent directory", nosquare.ConfigFile)
		}
	}
}
