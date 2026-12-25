# Nosquare

[![ci](https://github.com/layer87-labs/nosquare/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/layer87-labs/nosquare/actions/workflows/ci.yml?query=branch%3Amain) [![Release](https://img.shields.io/github/v/release/layer87-labs/nosquare?label=release)](https://github.com/layer87-labs/nosquare/releases/latest) [![Licence: Apache-2.0](https://img.shields.io/badge/licence-Apache--2.0-blue.svg)](LICENSE)

Measure your house once, and know from then on what is inside its walls and under its lawn.

Nosquare turns laser and tape measurements into a 3D model and scaled drawings of a real, crooked house. It remembers every pipe, cable and breaker you tell it about.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="site/src/assets/shots/hero-dark.webp">
  <img alt="A house with transparent walls: heating, water and power in colour, and in the garden the cistern, the irrigation and the buried cables" src="site/src/assets/shots/hero-light.webp">
</picture>

The buildings in all pictures are invented. They are in [examples](examples), with every measurement they were computed from.

## Try it

**In the browser.** Look at [three example buildings](https://nosquare.layer87.de/examples) without an account, or [start your own](https://nosquare.layer87.de/sign-in). It is free, and an e-mail address is all it takes.

**On your own computer.** One program file, no account, and it sends nothing anywhere. Download it from the [releases](https://github.com/layer87-labs/nosquare/releases/latest) for Linux, macOS or Windows and put it into a folder of your `PATH`. macOS and Windows warn before the first start: [what to do, and how to check a download](SECURITY.md#check-a-download). Then:

```sh
git clone https://github.com/layer87-labs/nosquare
nosquare view nosquare/examples/detached-house        # opens your browser
```

**On your own server.** For a family, a club or a firm, with Docker Compose or Helm: [self-hosting](docs/self-hosting.md).

## What it does

- **It computes the shape from what you measured.** Nobody draws walls. Every dimension carries its margin of error.
- **It notices mistakes while you still hold the laser.** Swap two digits, and it names the value it suspects.
- **It knows where the lines run.** Click a washbasin and see which valves shut it off. Before you dig, ask what is recorded there and how deep.
- **It lets you plan.** Draw new cables, pipes and devices into the measured house, and get the lengths and the material before anything is built.
- **It prints.** Floor plans, sections and pipe plans to scale, a list of quantities, and the sheet for the door of your fuse box.

| Floor plan with dimensions | Sheet for the fuse box |
|---|---|
| ![Floor plan of an attic storey with dimensions](site/src/assets/plan-attic.webp) | ![Four rows of breakers, coloured by the residual current device they are behind](site/src/assets/board.webp) |

## Your first building

In the browser you type in the lengths of a room, or let your AI do it. On your own computer it goes like this:

```sh
nosquare init my-house --name "My house"
cd my-house
```

Describe the rooms first: how many corners, which walls have doors and windows. An [AI agent](site/src/content/docs/guide/claude-code.mdx) can do this from a photo of the floor plan, or you do it by hand, as the [guide](site/src/content/docs/guide/first-building.mdx) shows with one kitchen and one door. Then:

```sh
nosquare plan                    # a sheet with numbered lengths, on paper or as a form
nosquare obs import filled.pdf   # the values come back in
nosquare derive                  # computes the building
nosquare check                   # what contradicts, and which value is the likely culprit
nosquare view                    # 3D in the browser
nosquare draw --all              # drawings to scale
```

A room takes about 20 values. Every command names the next sensible step.

## With your own AI

Reading twenty numbers aloud is easier than typing them in with dusty hands. So Nosquare lets an AI do the typing. It never lets it do the computing.

- **On a server** you connect the AI you already use over MCP, and tick the buildings it may see. In Claude Code:

  ```sh
  claude mcp add --transport http nosquare https://nosquare.layer87.de/mcp
  ```

  Then type `/mcp` there to sign in. For your own server, use its address. [How to connect other AIs, what they can do and what they cannot](docs/connect-ai.md).
- **On your own computer** an agent uses the program directly. `nosquare skill install .` teaches it how.

What the AI reads goes to whoever runs that AI. Nosquare itself contains none, and works without. [Why it is the way it is](docs/why.md) has the reasons.

## Honest limits

- **It is young.** File formats can still change before 1.0; the [changelog](CHANGELOG.md) says when.
- **Accuracy is tested on computed houses only.** Corners within a room are typically right to a few millimetres with a laser that is good to 3 mm ([study](docs/reports/phase-0.md)). No real house has been compared with an independent survey yet.
- **It does not replace people who are liable.** The drawings are no permit documents, and the program does not know which wall carries the house.
- **An empty wall can mean that nobody looked.** Use a detector before you drill, and dig by hand near lines.
- **Missing:** drawing walls with a mouse, import of laser scans, sizing of planned lines, pipes and cables in the IFC file, languages other than English and German.

More under [limits](site/src/content/docs/guide/limits.md).

## Documentation

| Read | About |
|---|---|
| [Guide](site/src/content/docs/guide) | how it works, measuring, viewer, drawings, limits |
| [Why it is the way it is](docs/why.md) | your own AI, no chat, text files |
| [Connect your AI](docs/connect-ai.md) | Claude and others: how to connect, what they read and write, help |
| [Self-hosting](docs/self-hosting.md) | which way suits you, and a checklist; in full: [running the server](docs/operations.md) |
| [Survey method](docs/survey-workflow.md) | instruments, measurements per room, checks |
| [Data model](docs/data-model.md), [geometry format](docs/geometry-format.md) | the files of a building, for programs that want to read them |
| [Architecture](docs/architecture.md) | how the program is built |
| [Look and language](docs/design.md) | simplicity first: how pages, viewer and texts are made |

## Taking part

Something is missing, or wrong? [Open an issue](https://github.com/layer87-labs/nosquare/issues/new/choose). You want to build it yourself? [CONTRIBUTING.md](CONTRIBUTING.md) shows how. Please report security problems [in private](SECURITY.md), and never post measurements, plans or photos of a real house.

## Licence

[Apache License 2.0](LICENSE). The name Nosquare and the logo are not covered by it: if you publish a changed version, use your own. `nosquare licenses` prints the licences of the software and fonts inside.
