# How to test

Four commands do nearly everything, the same on Linux, macOS and Windows. Run them in the root of the repository.

| Command | When | What |
|---|---|---|
| `go run ./internal/cmd/dev setup` | once, and after a change in `viewer/` | loads what the 3D view needs, builds it and the program `nosquare`, loads a browser for the tests and starts it once. On Linux, it says which command installs what the browser lacks; as root it installs that itself |
| `go run ./internal/cmd/dev quick` | before a commit | format, vet, private data, and the tests of the packages you changed. Without a database it leaves out those that need one, says so at the end, and CI runs them |
| `go run ./internal/cmd/dev test ./draw` | while you work | `go test` with everything you add behind it, such as `-run Golden`; for the tests of the server it starts a database |
| `go run ./internal/cmd/dev full` | before a pull request, if you like | what CI looks at, as far as one machine can. This takes long: CI does it on several machines at once, so you may leave it to CI |

You need Go (the version in `go.mod` is fetched by itself) and Node.js 24. The tests of the server also need Docker or PostgreSQL 18, and run on Linux only. An empty Ubuntu 24.04 or Debian 13, or a newer one, gets all of it from [one script](../.devcontainer/install.sh), which says at its top what it adds, and an editor that knows dev containers (VS Code, GitHub Codespaces and others) makes such a machine from the folder `.devcontainer`.

## Which test for which change

| You change | Look at | Run |
|---|---|---|
| how a building becomes 3D (`geometry`, `solve`) | `geometry/*_test.go`, and the [invented houses](#invented-houses) | `go test ./geometry ./internal/houses` |
| a drawing (`draw`) | `draw/*_test.go` | `go test ./draw` |
| lists, checks, plans (`quantity`, `check`, `planning`, …) | the tests beside the file | `go test ./quantity` |
| the command line (`internal/cli`) | `internal/cli/*_test.go`, they call it like a person does | `go test ./internal/cli` |
| web pages, accounts (`internal/server/web`) | the test of the page you change; it starts a whole server | `go run ./internal/cmd/dev test ./internal/server/web -run TestInvitation` |
| tools for AI clients (`internal/server/survey`) | `internal/server/survey/*_test.go` | `go test ./internal/server/survey -run TestQuantities` |
| the 3D view (`viewer`) | `viewer/tests` for what it computes, `viewer/e2e` for what one sees and clicks | `npm --prefix viewer test`, `go run ./internal/cmd/dev e2e` |

A test is there because it fails for a real defect. Take the smallest case that shows it, write down the value you expect as a number you have worked out by hand, and see the test fail before you make it pass.

**Without a database many tests of the server are skipped, and that looks like a pass.** `dev test` starts one that is new and empty, and removes it afterwards. If you set `NOSQUARE_TEST_DATABASE_URL` yourself, name a server that is only for tests: the tests make and drop databases as a superuser.

## Test data

Never use the data of a real building, also not changed a little. There is enough of the other kind:

- **The examples**, `examples/detached-house`, `terraced-house` and `office`: complete buildings with lines, furniture and a plot. In a test, `houses.Example(t, "detached-house")` opens one, and `Edit` and `Add` change a file or add measurements before `Derive`.
- **Small buildings** in `geometry/testdata`, each for one thing, such as `dormer` or `chimney`.
- **Invented houses**, as many as you like.

```go
h := houses.Example(t, "detached-house")
h.Add(houses.Row{"kind": "distance", "from": "p-kitchen-1", "to": "p-kitchen-2", "value": 4120})
_, result := h.Derive()
```

`Derive` computes the same files only once for a whole package. A test that changes more than the top fields of the result takes `houses.Fresh` instead; otherwise it fails and says so.

### Invented houses

`internal/houses` makes a house from a number: storeys, walls, windows, a wing, an attic, a roof with a dormer, solar panels, a garden, a lean-to, a roof that is only planned. The same number gives the same house on every machine. For each of them, rules hold that need no picture to compare with: no way from outside into a closed room, nothing inside a room, nothing twice, no hole in a wall and none that ends too low, no wall in front of a window, nothing changed by a roof that is only planned, the measures one put in come out again. [rules.go](../internal/houses/rules.go) has them all.

A pull request looks at 24 houses. More of them:

```sh
go run ./internal/cmd/dev houses -houses 300
go run ./internal/cmd/dev houses -seed 70 -v                  # one house
go run ./internal/cmd/dev houses -seed 70 -write /tmp/house   # its files, to look at with nosquare view
go run ./internal/cmd/dev houses -at v0.14.1 -houses 300      # the same houses with an older version
```

When a rule does not hold, the test prints the house, the simplest house with the same mistake, and the command that shows it again. Copy the simplest one into the list `named` in [invented_test.go](../internal/houses/invented_test.go). There it stays as a test after you have corrected the mistake.

A mistake that is known but not corrected yet stands in the list `known`, with the number of its issue, and says as narrowly as possible which findings belong to it: in which part of a house, and how big at most. Those do not fail; `-v` shows them. So that nothing new hides among them, [testdata/known.txt](../internal/houses/testdata/known.txt) has every one of them for the houses of a pull request. More of them, or bigger ones, fail. When you have corrected such a mistake, the tests ask for two things: take it out of `known`, and write the file again:

```sh
go test ./internal/houses -run Houses -update
```

Look at the difference before you commit it: lines may go, and none may come.

Every week, the workflow `houses` looks at 3000 other ones and also says how many known findings there are. There the list `known` alone decides, not the file. When it finds something new, the issue with the label `needs a person` links to it. It stays there although the next week looks at other houses: after the correction, start `houses` by hand with the first number that the failed run names in its summary. When that is green, the row goes away. There is one row for all weeks, and any green start by hand removes it: when several weeks were red, do this for each red run.

To compare two versions, let each write everything it finds:

```sh
go run ./internal/cmd/dev houses -at main -houses 1000 -findings /tmp/before.txt
go run ./internal/cmd/dev houses -houses 1000 -findings /tmp/after.txt
diff /tmp/before.txt /tmp/after.txt
```

New kinds of houses: add a field to `Design` in [invent.go](../internal/houses/invent.go) and draw its value at the end of `Invent`. Then most numbers keep their house.

### Untidy houses and stored ones

Two more kinds make sure that a building **opens**, whatever is in it:

- **Untidy houses** from [internal/houses/estate](../internal/houses/estate/estate.go), also made from a number: large, old, measured roughly, with overlaps, gaps and missing heights. No rules hold in them. `go test ./geometry -run 'EveryInventedHouseOpens|OpensWhereverSomethingFails'` opens some, and lets every part of one fail in turn.
- **Stored houses** in `internal/houses/testdata/stored`, one archive for each released version, with invented houses as that version accepted them. `go test ./internal/houses -run ReleasedVersions` opens, checks and draws them, and looks that nothing they showed is gone. **Never change these archives.** When the test fails, the new code is wrong, not the archive.

After a release, somebody adds its archive, from the code of exactly that version. The test refuses another one:

```sh
go test ./internal/houses -run StoreAVersion -store 0.15.0
```

## Files that are compared byte by byte

The same input has to give the same bytes, so some results are stored: `geometry.json` of the examples and of `geometry/testdata`, and a checksum of every drawing in `draw/testdata/sheets.txt`. A test says "has changed" when yours differ.

- **You did not want that?** Then the test has found something. Do not write the files again.
- **You wanted it?** Write them again, and read the difference before you commit it:

```sh
go test ./geometry -run ByteByByte -update
go test ./draw -run Golden -update
git diff --stat
```

In `geometry.json`, look at which objects differ, and whether each of them should. The list of drawings only says which ones differ, so look at one of each kind, before and after:

```sh
go run ./cmd/nosquare draw examples/detached-house --all --format svg --out /tmp/after
git stash
go run ./cmd/nosquare draw examples/detached-house --all --format svg --out /tmp/before
git stash pop
```

## Look at it

```sh
npm --prefix viewer run dev                          # the 3D view with the examples, changes at once
go run ./internal/cmd/dev setup                      # after a change, for the next line
./nosquare view examples/detached-house              # your building, as people see it
go run ./internal/cmd/dev e2e -g "north sign"        # one test in the browser
```

The tests in the browser leave pictures in `viewer/test-results/shots`. Nobody compares them by machine: look at those of the part you changed. For web pages, start a server with an administrator as [Running a server](operations.md) describes, or read what the test of the page gets.

What people see follows [design.md](design.md). A pull request that changes it needs pictures, before and after, one of them of a phone (390 px wide). Take an example, never your own house.

Mails, every kind in both languages, as files in a directory that is there:

```sh
NOSQUARE_MAIL_PREVIEW=/tmp/mails go test ./internal/server/mail -run Letters -count=1
```

## A test that is the same every time

- No clock, no network, no random number without a fixed seed. Set the day a test depends on.
- Do not wait a while; wait for what has to happen, with a limit of a minute. A busy machine is ten times slower than yours.
- A limit of time is there to find work that grows without end. Make it so wide that only that can reach it.
- `go test -shuffle=on -count=2` finds tests that depend on each other.

## When something does not work

| You see | Do |
|---|---|
| `this binary was built without the 3D viewer` | `go run ./internal/cmd/dev setup`, then `./nosquare` in this folder instead of `go run ./cmd/nosquare` |
| `the tests of the server need Docker …` | start Docker, or install PostgreSQL 18; it need not run |
| tests of the server are `skipped` | use `go run ./internal/cmd/dev test` instead of `go test` |
| the browser does not start, a library is missing | `npm --prefix viewer exec -- playwright install --with-deps --only-shell chromium` |
| `port 4198 is already in use` | another run of the tests in the browser still goes on. In a container, start it with `--init`, or ended processes stay behind |
| `has changed` in `geometry` or `draw` after you have merged `main` | write the files again on top of the merge, see above |
| a conflict in `CHANGELOG.md` after you have merged `main` | keep both sides, each line below its heading |
| a missing translation | the test names the text; German is in `internal/i18n/de.yaml`, for the server in `internal/server/i18n/de.json` |
| CI finds something that your machine does not | the last lines of the red step say how to run it alone |

Other checks of CI you will rarely need by hand: the race detector (`CGO_ENABLED=1 go test -race ./solve`), the chart (`go test -tags chart ./deploy/helm`, needs `helm`) and the search with random input (`go test ./canon -run '^$' -fuzz FuzzYAML -fuzztime 1m`).
