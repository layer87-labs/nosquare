# Nosquare

[![ci](https://github.com/layer87-labs/nosquare/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/layer87-labs/nosquare/actions/workflows/ci.yml?query=branch%3Amain) [![Licence: Apache-2.0](https://img.shields.io/badge/licence-Apache--2.0-blue.svg)](LICENSE)

Measure your house once and look inside its walls whenever you need to.

Nosquare turns laser and tape measurements into a 3D model and scaled drawings of a real, crooked house. The model knows every pipe, cable and valve you tell it about. It is made for people who renovate, and for those who help them.

![3D viewer: a house with transparent walls, its water pipes in colour, the washbasin selected and the valves that shut it off listed](site/src/assets/shots/viewer-light.webp)

- **Measurements are the source.** Nobody draws walls or types coordinates. The shape is computed from what you measured, and every dimension carries its margin of error.
- **Contradictions are found on site.** Swap two digits, and the program names the suspect while you still have the laser in your hand.
- **Your data stays with you.** A building is a folder of text files. The program is one file, needs no account and sends nothing anywhere. For several people there is an optional [server](docs/operations.md) that you run yourself.
- **An AI can do the typing, but never the computing.** With Claude Code or another agent you describe rooms and dictate values. Without one, you fill in a printed sheet or a PDF.

| Detached house | Old terraced house, crooked | Office, 118 rooms |
|---|---|---|
| ![Detached house with its pipes](site/src/assets/shots/detached-house-card-light.webp) | ![Section through a terraced house](site/src/assets/shots/terraced-house-card-light.webp) | ![Section through an office building](site/src/assets/shots/office-card-light.webp) |

These three buildings are invented. They are in [examples](examples), with every measurement they were computed from.

## Install

Nosquare is one program file for Linux, macOS and Windows. Download the archive for your system from the [releases page](https://github.com/layer87-labs/nosquare/releases/latest), unpack it and put `nosquare` into a folder of your `PATH`. macOS and Windows warn before the first start, because the program is not signed by a registered developer: [what to do, and how to check a download](SECURITY.md#check-a-download).

To see the house above, take the examples from a checkout:

```sh
git clone https://github.com/layer87-labs/nosquare
nosquare view nosquare/examples/detached-house        # opens your browser
```

For several people: the server is the image `ghcr.io/layer87-labs/nosquare` with the chart `oci://ghcr.io/layer87-labs/charts/nosquare`, see [running the server](docs/operations.md). To build the program yourself, see [contributing](CONTRIBUTING.md#set-up).

## Your first building in ten minutes

```sh
nosquare init my-house --name "My house"
cd my-house
```

Now describe the rooms: how many corners, which walls have doors and windows. No sizes yet. There are three ways:

- **With an AI agent:** `nosquare skill install .`, start the agent in this folder and show it a photo of the floor plan.
- **From a construction drawing:** `nosquare draft sheet.yaml` takes the dimension chains, see [from drawings](docs/from-drawings.md).
- **By hand:** the [guide](site/src/content/docs/guide/first-building.mdx) goes through one kitchen with one door, file by file.

Then measure and compute:

```sh
nosquare plan                       # measuring sheet (PDF) with numbered lengths, to print or to fill in on a tablet
nosquare obs import filled.pdf      # or type values, or dictate them: nosquare obs parse "Kitchen: 370, 196, 370, 197"
nosquare derive                     # computes the geometry
nosquare check                      # tells you what contradicts, and which value is the likely culprit
nosquare plan --plot                # the same for the garden: points, terrain, depth of lines
nosquare dig --from A=4.2m --from B=6.8m   # before digging: which lines are recorded here, and how deep
nosquare view                       # 3D in the browser; with --live as your Home Assistant sees it
nosquare draw --all                 # plans, sections, elevations and pipes to scale: PDF, SVG or DXF
```

A room takes about 20 values. Every command ends with the next sensible step, answers in English or German, and speaks JSON with `--json`.

![Floor plan of the detached house with dimensions, made by the program](site/src/assets/floor-plan.webp)

## What works, and what does not

Nosquare works from the first measurement to the drawing, but it is young: before version 1.0 file formats can still change, and few people have used it. What is new stands in the [changelog](CHANGELOG.md).

| Works | Does not work yet |
|---|---|
| survey, contradiction checks, advice what to measure next | drawing with the mouse; rooms are entered in a form of the server, or described in text files by you or an agent |
| 3D view, also as one file that works offline | pipes, cables and furniture in the IFC file for BIM programs |
| drawings to scale with dimensions, sections, elevations, services | curved walls (approximated by straight pieces) and sloping terrain |
| pipes, cables, valves: what shuts off what | import of laser scans |
| furniture and other objects from templates, properties such as glazing | languages other than English and German |
| planning lines and devices before they are built, with lengths and material | sizing of anything; several variants of a plan side by side |

**Accuracy** has been [tested on computed houses with known dimensions](docs/reports/phase-0.md): corners within a room are typically right to a few millimetres with a laser that is good to 3 mm. No real house has been compared with an independent survey yet.

**Not a substitute for people who are liable.** The drawings are no permit documents, the program does not know which wall carries the house, and an empty wall in the model can mean that nobody looked. Use a detector before you drill. More under [limits](site/src/content/docs/guide/limits.md).

## Documentation

| | |
|---|---|
| [Guide](site/src/content/docs/guide) | how it works, measuring, viewer, drawings, objects and properties, limits |
| [Data model](docs/data-model.md) | the files of a building |
| [Geometry format](docs/geometry-format.md) | `geometry.json`, for programs that want to read a building |
| [Survey method](docs/survey-workflow.md) | instruments, measurements per room, checks |
| [Architecture](docs/architecture.md) | how the program is built, for contributors |
| [Look and language](docs/design.md) | simplicity first: how pages, viewer and texts are made |

## Taking part

Bug reports, questions and changes are welcome: [CONTRIBUTING.md](CONTRIBUTING.md). Please report security problems [privately](SECURITY.md). Never post measurements, plans or photos of a real house in an issue.

## Licence

The code is under the [Apache License 2.0](LICENSE). The name Nosquare and the logo are not covered by it: if you publish a changed version, use your own.

`nosquare licenses` prints the licences of the software and fonts inside the program; the same text is in [internal/licenses](internal/licenses/THIRD_PARTY.txt).
