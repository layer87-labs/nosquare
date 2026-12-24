# Contributing

Thank you for helping. Small fixes can come as a pull request right away. For anything larger, open an issue first, so that nobody works on something that does not fit.

## Houses are private

Never put data of a real building into this repository, an issue or a pull request: no measurements, plans, photos, addresses or names. To show a problem, change one of the invented buildings in [examples](examples) until it has the same problem, or write the smallest building that has it (`geometry/testdata` is full of them).

## Set up

You need Go (the version in `go.mod` is fetched by itself) and Node.js 24 for the viewer.

```sh
npm --prefix viewer ci && npm --prefix viewer run build
go build -tags viewer ./cmd/nosquare     # without the tag everything but the 3D view works
go test ./...
npm --prefix viewer test
```

[docs/architecture.md](docs/architecture.md) says what lives where. The website has its own [instructions](site/README.md).

## Rules that keep the program trustworthy

- **Never invent a value.** What was not measured is unknown, and shown as unknown.
- **The same input gives the same bytes**, on every system. No clock, no random order, no language model in the program.
- **Domain packages** (`building`, `geometry`, `solve`, `draw`, ...) know no HTTP, no database and no file system.
- **Texts are translated.** The English text is the key, German is in `internal/i18n/de.yaml`; a test fails when one is missing. You do not speak German? Say so in the pull request.
- **Dependencies** are few, pure Go, permissively licensed and at least two weeks old. After a change run `go run ./internal/cmd/licenses`.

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
- Add a line to [CHANGELOG.md](CHANGELOG.md) when users notice the change.
- CI has to pass. It also looks for private data; `go run ./internal/cmd/privacy` does the same on your machine.

Your contribution is licensed under the [Apache License 2.0](LICENSE), as section 5 of the licence says. There is nothing to sign.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).
