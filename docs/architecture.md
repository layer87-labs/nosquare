# Architecture

Nosquare is one Go module and one binary: command line and optional server with MCP tools (`nosquare serve`, see [server.md](server.md)). The viewer is TypeScript and part of the binary.

**Why Go.** A server that runs on somebody's infrastructure should not bring an interpreter with a package tree. The result is one static file without cgo, for Linux, macOS and Windows, with the same bytes on every processor.

## Packages

```mermaid
flowchart LR
    F[(files:<br/>directory, memory,<br/>later PostgreSQL)] -->|building.Reader| B[building]
    C[canon] --> B
    S[schema] --> B
    R[registry] --> B
    O[observation] --> B
    B --> G[geometry]
    V[solve] --> G
    G -->|geometry.json| K[check] & N[network] & W[viewer] & D[draw, sheet]
    K & N & W --> CLI[internal/cli]
```

| Package | Task |
|---|---|
| `canon` | YAML, JSON and JSONL that keep comments and order and are written in exactly one way |
| `schema`, `registry` | JSON Schemas; types and materials |
| `observation` | what was measured: sources, revisions, what replaces what |
| `building` | loads, checks and extends a building through a small storage interface |
| `solve` | interface for the adjustment, the robust solver, advice on the next measurement |
| `geometry` | derives `geometry.json` and `report.json` from a building |
| `solar` | position of the sun and the shade on panels over a year; knows no building |
| `radio` | how far devices reach through walls and floors, and what measured signals say about it, see [radio.md](radio.md) |
| `planning` | what is planned: lines, devices, solar panels, their shade and the rafters and battens below them |
| `heat` | rough heat loss of the heated rooms and what insulation would change |
| `ifc` | the building as IFC4 for BIM programs, see [ifc.md](ifc.md) |
| `advice` | which measurements help most next, from the catalogue of the measuring sheet |
| `object` | templates of free objects: library, arithmetic, solids |
| `furniture`, `property` | put objects into rooms; record, dictate and list properties, CSV |
| `arrange` | the furniture of one room: places in a frame of the room, what is in the way of what, pictures of it |
| `internal/picture` | a small renderer without a browser: solids in 3D, lines, areas and text as PNG; large pictures are drawn in strips |
| `internal/show` | a picture of a building, a storey or a room, with words about what is in it and what is not; colours as in the viewer |
| `network`, `check` | valves and ways; findings, progress, next step |
| `viewer` | the built 3D viewer: `http.Handler` and single HTML file |
| `survey` | what can be measured, sheets, import, dictation, fixtures |
| `storage` | directory and memory |
| `internal/plane` | polygons, offsets, triangles; the only place that knows the geometry library |
| `internal/homeassistant` | reads states of a home for `nosquare view --live`; the server must not import it, a test holds that |
| `internal/pdf` | writes and reads PDF forms |
| `internal/houses` | the examples and invented houses for tests, and rules that hold for each of them |
| `internal/synth`, `internal/cmd/benchmark` | random houses with known coordinates and the benchmark of the solver; for development, not part of a release |
| `internal/cmd/dev` | the commands for people who change Nosquare: setup, checks, tests with a database |

Rules for domain packages: no HTTP, no database, no file paths, no global state, no logging. They take a `context.Context` and return errors with stable codes (`fault`). A loaded `Building` never changes and may be used by several goroutines. `Derive` has no side effects; `Result.Write` stores.

## Untrusted input

The server derives buildings of strangers. Every limit is an option with a default.

| Limit | Default | Where |
|---|---|---|
| size of a file, of all files, number of files | 32 MB, 64 MB, 10 000 | `building.Limits` |
| objects, observations | 200 000 each | `building.Limits` |
| points in one connected group | 1500 | `solve.Robust.MaxPoints` |
| unknown heights, solids | 6000, 200 000 | `geometry.Options` |
| a template: size, solids, distance from its origin, length and nesting of a formula | 64 KiB, 1000, 50 m, 200 characters, 20 | `object` |
| distance from the datum | 10 km | `internal/plane` |
| time | the deadline of the context | everywhere |

Memory of the solver grows with the square of a connected group. The equations are solved with a sparse decomposition: the office (1294 points in several groups) takes about 0.1 s. The slowest part is the uncertainty of plan values: a single group of 1444 points that all come from a drawing takes 10 s, nearly all of it for this. The solver stops within milliseconds of the end of its context. Lower `MaxPoints` before raising the memory of a server. Loaders, polygon code, templates of objects and `Derive` are fuzzed in CI.

The polygon library expects outlines that do not cross or touch themselves and otherwise returns wrong areas without an error. `internal/plane` therefore checks every outline from the input and untangles it: what is enclosed an odd number of times counts. Corners that differ in the last bits only have the same effect, so all lie on a grid of 1e-6 mm. A corner that lies on a side of another shape, but for rounding, becomes a corner of that side. More than 2000 crossings are refused.

A single polygon operation is not interrupted by the context, only the steps between them are. The server should therefore also limit how many derivations run at once.

## Equal results

`geometry/golden_test.go` compares the three examples and the small buildings in `geometry/testdata` byte by byte, on Linux (x86, ARM), macOS and Windows. After an intended change: `go test ./geometry -run ByteByByte -update`, then read the diff. `draw/golden_test.go` does the same with checksums of the drawings (`go test ./draw -run Golden -update`).

Processors differ in the last bits of a computed number: ARM multiplies and adds in one step, x86 does not. So nothing may be decided by them. What is compared, rounded or put in order is first put on a grid of a millionth of a millimetre (`plane.Round`, in `draw` `settled` and `even`). `TestLastBitsDecideNothing` in `draw` finds what forgets it, on any processor: it draws buildings whose coordinates are off by 1e-10 mm and expects the same sheets.

### The solver

`solve/golden_test.go` compares the solver with 20 frozen problems (`solve/testdata`), solved independently with another library: the examples and generated houses with crooked walls, furniture, wrong values and half-measured doors. Coordinates agree within 0.01 mm where they are known to 100 mm, uncertainties within 1 %, suspects and advice in the same order. What the solver does on purpose:

| Rule | Why |
|---|---|
| A half-measured door is placed by the edge that was measured along the wall; a brace from across the room counts only if there is nothing better | A brace that meets the wall almost squarely says little about the place along it and could move the door, and the room behind it, by up to 1 m. The two golden problems with this mistake are compared with the true house |
| Errors of plan values are related: correlation exp(-(d / 1 m)²) for two drawn points at distance d. Only the uncertainty changes, not the position | A wall drawn in the wrong place moves every corner that touches it. Taken as independent, the corners confirm each other and the result looks too certain |
| A point is determined when the measurements hold it within 150 mm | Otherwise one loose door edge makes nearly every point of a house undetermined |
| Where a plan or rough coordinates give the frame, being held within 150 mm against the datum is enough too, for points that measurements join to the origin. What joins points known only in the plan with points known only against the datum is not determined (`Solution.Known`) | How well the place of the whole plan is known says nothing about a room that was measured. But two parts that each have their place may still lie anywhere towards each other |
| Advice keeps the relation between two parts of the house that a value has connected | Otherwise the following measurements are valued wrongly |

## Dependencies

Go itself: the older of the two supported release lines, raised with every security release; CI runs `govulncheck`. All modules are pure Go and permissive.

| Module | For | Remark |
|---|---|---|
| `go.yaml.in/yaml/v3` | reading YAML with comments | writing is our own |
| `santhosh-tekuri/jsonschema/v6` | JSON Schema 2020-12 | |
| `peterstace/simplefeatures` | polygon operations, a port of JTS | the order of its results is not fixed; `internal/plane` sorts them |
| `gonum.org/v1/gonum` | dense algebra; the solver has its own sparse decomposition | |
| `golang.org/x/image` | widths of the letters on measuring sheets | |
| `golang.org/x/text` | messages of the schema library | |
| `jackc/pgx/v5` | PostgreSQL, only in the server | |
| `modelcontextprotocol/go-sdk` | connection of AI clients, only in the server | |
| `go.opentelemetry.io/otel` with its SDK, OTLP exporters and runtime metrics, `go-logr/logr` | metrics and traces, only in the server | brings gRPC and protobuf along; no other instrumentation, see [server.md](server.md#10-observability) |

## Good to know

- PDF programs fill in forms in different ways: test measuring sheets with files from more of them.
- The examples are plain files. Change them like any building, then run `go test ./geometry -run ByteByByte -update`.
- Houses with a roof, dormers and a plot, made from a number, come from `internal/houses`, see [testing.md](testing.md#invented-houses). Synthetic storeys with known errors of measuring, for the solver and the benchmark, come from `internal/synth`.

## New code

New packages read `*geometry.Geometry` and nothing else where they can. New commands are one entry in `internal/cli/cli.go`.

## Building

[How to test](testing.md) has the commands, [Your first feature](first-feature.md) the places a change goes through.

## What runs in GitHub Actions

| Workflow | When | What |
|---|---|---|
| `ci` | pull requests, `main`, every week | formatting, vet, staticcheck, govulncheck, licences, private data; all tests on ARM and Windows, on Linux with the race detector, and every week or by hand on macOS; the server with PostgreSQL; 60 s per fuzz target; the viewer in a browser; the image with Docker Compose. A draft runs lint and the tests on ARM, a pull request with documentation only runs lint. `ci ok` is green when everything that this kind of change needs is green |
| `ci`, started by hand | when somebody wants it | the same with ten minutes per fuzz target |
| `site` | pull requests that touch the website | builds and tests it; it is published only when started by hand |
| `merge` | after `ci` of a pull request by a program, and every hour | merges patch and minor versions, and patch releases, when all checks are green |
| `upkeep` | twice a day, and by hand | scans the released image, brings in new patch versions of Go, proposes releases, says what has failed |
| `release` | a dated version on top of the changelog on `main` | `ci`, then programs, image and chart with signatures, at last the release with its tag |
| `mcp-registry` | after `release`, every day, and by hand | puts the latest release into the [MCP Registry](https://registry.modelcontextprotocol.io) unless it is there already; the first time only when started by hand |
| `first-steps` | every week, and pull requests that change these commands | what [How to test](testing.md) tells somebody new, on an empty Linux machine, in the dev container, on macOS and Windows, and the code of [Your first feature](first-feature.md) |
| `houses` | every week, and by hand | 3000 [invented houses](testing.md#invented-houses), other ones every time |
| `benchmark` | by hand | the numbers of the accuracy study |

The tests with the race detector take longest, so `ci` divides them: `race` by packages, `server` by the first letter of a test, each part with a database of its own. What nobody has assigned belongs to the last part. When one part takes much longer than the others, move packages or letters in `ci.yml`; `workflow_test.go` fails when a package or a test of the server would run in no part or in two. A test that has to be through within some seconds runs alone in `race`, before the others (`alone` in `ci.yml`), or it would measure what runs beside it.

**Caches** hold downloads and compiled packages, never a result: tests run with `-count=1`. `main` saves what is compiled for the race detector once a day, and pull requests read it. GitHub gives a cache that a pull request has saved only to that pull request, so nothing from outside reaches `main`. Programs, image and chart of a release are built without any cache.

### What happens without a person

The decisions are in `internal/cmd/upkeep`, a program without dependencies that always runs from `main`. No workflow with the right to write ever checks out or runs a pull request.

- **Updates.** Dependabot opens a pull request, two weeks after a new version, at once for a security fix. For images it knows no security fixes, so there it looks every night and takes the newest one. `merge` merges it when all checks are green, every commit was made and signed by GitHub for Dependabot, and every changed line only moves a known part within its major version. Everything else gets the label `needs a person` and one sentence why: a major version, another action, a changed permission, a new direct dependency, `three` (it draws the picture), an action that `ci` does not run (a green check says nothing about it), a red check. A new or changed licence makes the check of licences red.
- **Go.** `go.mod` and the `Dockerfile` have to name the same version, so `upkeep` changes both, for patch versions. When the release line in use gets no more fixes, `upkeep` fails and the issue below says so; the next line is a decision of a person.
- **The released image** is scanned with grype, by its digest, together with the libraries in the viewer. The findings in the image are in the security tab. Those in the libraries of the viewer are not uploaded there, but count like the others for what follows. If `main` no longer has one of them, a release follows. If a serious one is still on `main` three days after there is a fix, one issue says so, and closes itself.
- **What fails.** GitHub sends a mail about a failed run only to the person who started it, or who last changed its schedule; nobody hears of a run that a program started. So `upkeep` keeps one more issue, with what failed the last time in `ci` on `main`, `first-steps`, `houses`, `mcp-registry`, `merge`, `release`, `upkeep` and Dependabot, and with every version that is dated in the changelog and has no tag. A row stays until the same thing has worked later or a newer release has taken its place; then the issue closes itself. What will never run again, a person settles by closing the issue. If `upkeep` cannot even start, only the mail for the schedule is left.
- **The app.** `upkeep` opens its pull requests as a GitHub app of the organisation, so their checks run like anybody else's. The app may write contents and pull requests, nothing else, and there is no key: GitHub gives its token to the workflow `upkeep` on `main` ([workload federation](https://docs.github.com/en/enterprise-cloud@latest/actions/how-tos/secure-your-work/security-harden-deployments/workload-federation-in-github-apps)). The variables `UPKEEP_CLIENT_ID` and `UPKEEP_BOT` name it. Without them the pull requests are opened all the same, but GitHub [keeps their checks back](https://docs.github.com/en/actions/concepts/security/github_token#when-github_token-triggers-workflow-runs) until somebody presses "Approve workflows to run". The label `needs a person` and a comment ask for it; then `merge` merges within the hour. If something else comes to `main` before, a proposed release is made anew and has to be allowed again. There is no way around the button from inside: `upkeep` could start `ci` itself, but a run started that way [does not count](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks#checks-from-some-workflow-jobs-are-not-evaluated) for the rule of `main`.
- **Releases.** Pull requests add their line to the changelog under `## Unreleased`. On Monday mornings, or by hand (Actions > upkeep > Run workflow), `upkeep` opens a pull request that dates the changelog and sets the version everywhere. [relctl](https://github.com/layer87-labs/relctl) reads the version from the commits since the last release: `feat` gives a minor version, everything else a patch. Before 1.0 a breaking change gives a minor version too. A patch release, or one that solves a known problem, merges by itself; one with new functions waits until somebody merges it. Before it merges by itself, `merge` makes the same release again and compares every file; when `main` has moved on since, the proposal is made anew. Then `release` does the rest, and relctl publishes with the text of the changelog.
- **The MCP Registry.** `server.json` is what AI clients read there. It has no version in the repository: `mcp-registry` takes that of the latest release. The rest is read from `main`, not from the tag. A published version can never be changed, so a correction is seen with the next version that is published. Whoever starts it the first time looks whether it worked: until something is in the registry, nothing tries again by itself. A failure there does not touch the release.

Why the changelog decides and not each merge: several pull requests make one release here, and its text is written by people. relctl has other flows for a release per merge.

GitHub stops schedules after 60 days without activity in the repository. The updates keep that from happening; if they ever stop, start `upkeep` by hand once.

After a failed `release`, `upkeep` starts it again within a day, or you do; one that somebody has cancelled it leaves alone. When a new line stands under `## Unreleased` before the version is out, the version is not published any more, because `main` has more than it says. The next proposal then leaves out its number and has its lines too, so a stuck release blocks no security release. If a person had cancelled the stuck one, the next proposal waits for a person, also when it solves a known problem, because it has everything of the cancelled one. While a release still runs or waits, nothing is proposed and no proposal is merged. `release` publishes at the very end, so nothing is half released except an image or a chart without a release, which the next attempt replaces.
