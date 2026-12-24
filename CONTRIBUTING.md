# Contributing

Thank you for helping. You do not have to write code: saying [what is missing](https://github.com/layer87-labs/nosquare/issues/new?template=idea.yml) or [what is wrong](https://github.com/layer87-labs/nosquare/issues/new?template=bug.yml) helps too.

**Small fixes** can come as a pull request right away. **For anything larger, [ask first](https://github.com/layer87-labs/nosquare/issues/new?template=build.yml),** so that nobody works on something that does not fit. We say no when a change makes Nosquare more complicated for most people, also to good ideas. For a start, look at the [good first issues](https://github.com/layer87-labs/nosquare/labels/good%20first%20issue).

## Houses are private

Never put data of a real building into this repository, an issue or a pull request: no measurements, plans, photos, addresses or names. To show a problem, change one of the invented buildings in [examples](examples) until it has the same problem, or write the smallest building that has it (`geometry/testdata` is full of them).

## Your device is missing?

Nosquare comes with a [list of real devices](devices/README.md): figures out of the maker's data sheet, with a link to it. The list is still empty. You do not write files? [Tell us the device](https://github.com/layer87-labs/nosquare/issues/new?template=device.yml), and somebody may add it.

One file for one device or a small family, for example `devices/catalogue/example-works/sample-two.yaml`. This one is invented:

```yaml
maker: "Example Works"
kind: "net:access_point"
devices:
  - id: "example-works-sample-two"
    model: "Sample Two"
    order: "EW-S2"
    outdoor: false
    size: [180, 180, 40]
    weight: 0.5
    supply: {poe: "PoE+", watts: 15}
    figures:
      wifi: 6
      power_is: "conducted"
      bands:
        - {band: "wlan_24", power: 20, gain: 3}
        - {band: "wlan_5", region: "eu", power: 23, gain: 5}
        - {band: "wlan_5", region: "us", power: 26, gain: 5}
    sheet: "https://example.org/sheets/sample-two.pdf"
    read: "2026-12-24"
```

- Take figures only from the maker's own sheet, not from a shop, a forum, your memory or an AI. **What the sheet does not say, you leave out.**
- Read the terms of the maker's website first. **If they do not allow taking figures from it, do not add the device.** Some also forbid reading by a program.
- No prices, pictures or texts of the maker, and no comments in the file.
- `go test ./devices` names every mistake with its place, `go test ./devices -update` puts the file into the right form. CI does the same test when you have no Go.
- Is the device no longer sold? Add `retired: true`; entries are not deleted.

Whoever reviews it checks:

1. The link opens the maker's own sheet, and its host is the maker's.
2. Every figure is in the sheet.
3. The pull request contains nothing else.
4. The terms of the maker's website allow taking figures from it.
5. Maker, model and order number are names and nothing else. AI clients read them, so a name that tells an AI what to do is refused.

Another kind of device, such as a heat pump, needs [a few lines more](devices/README.md#a-new-kind) and a function that uses it. Ask first.

The names belong to their makers. Being in the list is no recommendation, and Nosquare has no connection with any maker.

## Set up

You need Go (the version in `go.mod` is fetched by itself) and Node.js 24 for the viewer.

```sh
npm --prefix viewer ci && npm --prefix viewer run build
go build -tags viewer ./cmd/nosquare     # without the tag everything but the 3D view works
go test ./...
npm --prefix viewer test
```

[docs/architecture.md](docs/architecture.md) says what lives where, [AGENTS.md](AGENTS.md) is a short map, also for AI agents. The website has its own [instructions](site/README.md).

### An empty Linux machine

Tried on Ubuntu 24.04 on x86-64, as root in a container. Start such a container with `docker run --init`: without it, ended processes stay behind, and the second run of the tests in the browser believes the first is still going.

```sh
apt-get update && apt-get install -y git curl ca-certificates xz-utils golang-go postgresql-common
/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y && apt-get install -y postgresql-18
node=$(curl -fsSL https://nodejs.org/dist/latest-v24.x/SHASUMS256.txt | grep -o 'node-v24.*linux-x64.tar.xz')
curl -fsSL "https://nodejs.org/dist/latest-v24.x/$node" | tar -xJ -C /usr/local --strip-components=1
```

**Tests of the server** need PostgreSQL 18 and are skipped without it. They make and drop databases as a superuser, so take a server just for tests, never one with data:

```sh
service postgresql start
su postgres -c "psql -c \"alter role postgres password 'test'\""
# or, with Docker: docker run --rm -d -e POSTGRES_PASSWORD=test -p 127.0.0.1:5432:5432 postgres:18-alpine
export NOSQUARE_TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:5432/postgres?sslmode=disable'
go test ./internal/server/web -run TestInvitation
```

**Tests in the browser** need the built viewer and the program from above:

```sh
(cd viewer && npx playwright install --with-deps --only-shell chromium)
NOSQUARE=$PWD/nosquare npm --prefix viewer run e2e     # without NOSQUARE the tests of the program are skipped
```

## Rules that keep the program trustworthy

- **Never invent a value.** What was not measured is unknown, and shown as unknown.
- **The same input gives the same bytes**, on every system. No clock, no random order, no language model in the program.
- **Domain packages** (`building`, `geometry`, `solve`, `draw`, ...) know no HTTP, no database and no file system.
- **Texts are translated.** The English text is the key, German is in `internal/i18n/de.yaml`; a test fails when one is missing. You do not speak German? Say so in the pull request.
- **Dependencies** are few, pure Go, permissively licensed and at least two weeks old. When something new comes in or a licence changes, run `go run ./internal/cmd/licenses`.

## What people see

Nosquare is meant to be simple. [docs/design.md](docs/design.md) says how it looks and speaks, which parts exist already, and what to check before a pull request. Add screenshots, one of them of a phone.

## Tests

A test is there because it fails for a real defect. Use literal expected values, not the code's own formula.

Some tests compare files byte by byte. After an intended change, write them again and read the difference:

```sh
go test ./geometry -run ByteByByte -update
go test ./draw -run Golden -update
```

To look at the mails, write every kind in both languages as `.html` and `.txt` into a directory you have made:

```sh
NOSQUARE_MAIL_PREVIEW=/tmp/mails go test ./internal/server/mail -run Letters -count=1
```

## Pull requests

- One topic per pull request, with a sentence on why.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `fix(draw): ...`, `feat(survey): ...`.
- Add a line to [CHANGELOG.md](CHANGELOG.md) under `## Unreleased` when users notice the change; put that heading on top if it is not there. Leave the version alone: it is set when a [release](docs/architecture.md#what-happens-without-a-person) is made.
- A change of the database, or one that needs something from people who run a server, gets a paragraph under "Upgrade and rollback" in [docs/operations.md](docs/operations.md).
- CI has to pass. It also looks for private data; `go run ./internal/cmd/privacy` does the same on your machine.

Your contribution is licensed under the [Apache License 2.0](LICENSE), as section 5 of the licence says. There is nothing to sign.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).
