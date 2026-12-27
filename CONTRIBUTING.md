# Contributing

Thank you for helping. You do not have to write code: saying [what is missing](https://github.com/layer87-labs/nosquare/issues/new?template=idea.yml) or [what is wrong](https://github.com/layer87-labs/nosquare/issues/new?template=bug.yml) helps too.

**Small fixes** can come as a pull request right away. **For anything larger, [ask first](https://github.com/layer87-labs/nosquare/issues/new?template=build.yml),** so that nobody works on something that does not fit. We say no when a change makes Nosquare more complicated for most people, also to good ideas. For a start, look at the [good first issues](https://github.com/layer87-labs/nosquare/labels/good%20first%20issue).

## Houses are private

Never put data of a real building into this repository, an issue or a pull request: no measurements, plans, photos, addresses or names. To show a problem, change one of the invented buildings in [examples](examples) until it has the same problem, or write the smallest building that has it (`geometry/testdata` is full of them).

## Set up

You need Go (the version in `go.mod` is fetched by itself) and Node.js 24 for the 3D view. Then, on Linux, macOS and Windows:

```sh
go run ./internal/cmd/dev setup     # once: 3D view, program, browser for the tests
./nosquare view examples/detached-house
go run ./internal/cmd/dev quick     # before a commit: checks, and the tests of what you changed
```

Nothing installed? The folder `.devcontainer` makes a machine with everything, in VS Code, GitHub Codespaces and other editors. On an empty Ubuntu 24.04 or Debian 13, or a newer one, `sh .devcontainer/install.sh` does the same as root; its first lines say what it adds.

- **[Your first feature](docs/first-feature.md)** builds a small one from beginning to end, through every place it touches.
- **[How to test](docs/testing.md)**: which test for which change, invented houses as test data, tests of the server and in the browser, and what to do when something does not work.
- [docs/architecture.md](docs/architecture.md) says what lives where, [AGENTS.md](AGENTS.md) is a short map, also for AI agents. The website has its own [instructions](site/README.md).

## Rules that keep the program trustworthy

- **Never invent a value.** What was not measured is unknown, and shown as unknown.
- **The same input gives the same bytes**, on every system. No clock, no random order, no language model in the program.
- **Domain packages** (`building`, `geometry`, `solve`, `draw`, ...) know no HTTP, no database and no file system.
- **Texts are translated.** The English text is the key, German is in `internal/i18n/de.yaml`; a test fails when one is missing. You do not speak German? Say so in the pull request.
- **Dependencies** are few, pure Go, permissively licensed and at least two weeks old. When something new comes in or a licence changes, run `go run ./internal/cmd/licenses`.

## What people see

Nosquare is meant to be simple. [docs/design.md](docs/design.md) says how it looks and speaks, which parts exist already, and what to check before a pull request. Add screenshots, one of them of a phone.

## Tests

A test is there because it fails for a real defect. Use literal expected values, not the code's own formula. [How to test](docs/testing.md) has the rest, also what to do when a stored file "has changed".

The tests of the chart check it against schemas of the Kubernetes APIs in `deploy/helm/testdata/schemas`, so that they need no network. When the chart gets a new kind of object, or `chart_test.go` names another commit or version of Kubernetes, download them again (needs `helm`):

```sh
go test -tags chart ./deploy/helm -run SchemasAreComplete -update
```

## Pull requests

- One topic per pull request, with a sentence on why.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `fix(draw): ...`, `feat(survey): ...`.
- Add a line to [CHANGELOG.md](CHANGELOG.md) under `## Unreleased` when users notice the change; put that heading on top if it is not there. Leave the version alone: it is set when a [release](docs/architecture.md#what-happens-without-a-person) is made.
- A change of the database, or one that needs something from people who run a server, gets a paragraph under "Upgrade and rollback" in [docs/operations.md](docs/operations.md).
- CI has to pass. It also looks for private data; `go run ./internal/cmd/privacy` does the same on your machine.

Your contribution is licensed under the [Apache License 2.0](LICENSE), as section 5 of the licence says. There is nothing to sign.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).
