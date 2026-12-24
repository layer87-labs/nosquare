# AGENTS.md

For AI coding agents working in this repository. [CONTRIBUTING.md](CONTRIBUTING.md) holds for everybody and is not repeated here.

Nosquare computes a 3D model and scaled drawings of a real, crooked house from tape and laser measurements. One Go module gives one program: command line, optional server with web pages and MCP tools, and a viewer in TypeScript that is built into it.

## This repository is public

- No data of a real building, no names, addresses, internal hosts, tokens or secrets: not in code, tests, issues, pull requests or commit messages. Use `example.org` and the invented buildings in `examples/`.
- Everything is written in English, except the German translations.
- Commits and pull requests name no tools, no co-authoring programs and no links to sessions.
- Problems of security are [reported in private](SECURITY.md), never in an issue.
- Never force-push a branch somebody else works on. Never weaken or skip a test to get a change through.

## Where things are

| Folder | |
|---|---|
| `building`, `observation`, `schema`, `registry`, `canon` | the files of a building: read, check, write |
| `solve`, `geometry` | measurements to coordinates, `geometry.json` |
| `draw`, `quantity`, `check`, `network`, `dig`, `ifc`, … | what is made of it |
| `internal/cli`, `cmd/nosquare`, `skill` | command line, and the guide for AI agents that is installed into a building |
| `internal/server` | web pages, API, accounts, PostgreSQL, mails |
| `viewer` | 3D view, TypeScript and three.js |
| `examples`, `geometry/testdata` | invented buildings; their `derived` files are compared byte by byte |
| `site` | the documentation website |

More in [docs/architecture.md](docs/architecture.md), [docs/data-model.md](docs/data-model.md) and [docs/server.md](docs/server.md). Read the part you change.

## Rules that are easy to break

- **Never invent a value.** Unknown stays unknown and is shown as unknown. No silent defaults for a length, a height or a depth.
- **Same input, same bytes.** No clock, no map order, no random number. A number that decides something is rounded first, see "Equal results" in the architecture.
- **Domain packages** know no HTTP, no database and no file system.
- **Input comes from strangers.** Everything that is read has a limit. On the server every query runs as the person who asks.
- **A released migration never changes.** Add a new one that the version before can live with.
- **Both languages.** Program: English is the key, German in `internal/i18n/de.yaml`. Server: `internal/server/i18n/en.json` and `de.json`.
- **Few dependencies.** Ask in an issue before you add one.
- **What people see** follows [docs/design.md](docs/design.md). Look at it in a browser, also at 390 px.

## Commands

```sh
go build ./... && go vet ./...
go test ./draw                          # one package; the whole suite takes minutes and also runs in CI
npm --prefix viewer ci && npm --prefix viewer run build    # the 3D view, once and after a change in viewer/
go build -tags viewer ./cmd/nosquare                       # the program with the 3D view inside
npm --prefix viewer test
go run ./internal/cmd/privacy           # looks for private data
go run ./internal/cmd/licenses -check   # after a change of dependencies
```

Tests of the server need PostgreSQL 18: `NOSQUARE_TEST_DATABASE_URL=postgres://… go test ./internal/server/web -run TestInvitation`. The user in it has to be a superuser, so take a database just for tests, never one with data.

## Before you say it is done

1. A test fails without the change. Run the tests of every package you touched.
2. Files that are compared byte by byte: written again only on purpose, difference read.
3. The documentation that describes the behaviour says what is true now. A line in `CHANGELOG.md` under `## Unreleased` if users notice it; never change the version yourself.
4. The pull request says what you ran, what you looked at, and what you did not check.
