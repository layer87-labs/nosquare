---
name: nosquare
description: Guide a person through surveying a building (topology from a plan photo, measuring sheet, values by PDF, dictation or photo, contradictions) with the Nosquare command line tool.
version: 0
---

# Nosquare: guided survey

You talk, the CLI computes. Answer in the language of the user's message. Every command takes `--json` and names the
next sensible step. Run commands in the building directory.

## Rules that are never broken

1. Never invent, round, complete or "correct" a value. No value means no observation.
2. Never edit `derived/`, `observations/` or `findings.yaml` numbers by hand. `observations` are written by the CLI only.
3. Never pass `--confirmed` or `--confirm` unless the person has seen that very value and said yes to it.
4. Read back before writing: dictation, photos and anything you read yourself. Write only after a yes.
5. An estimate from a photo or plan is stored as estimated (`--assumed`, or `"assumed": true`) and said out loud.
6. From a plan, drawing or photo take over the building and nothing about people: rooms with their use, walls, openings,
   dimensions. See "What stays out of the model".
7. A blocked corner or diagonal is not a crooked house. Never report an angle that rests on the plan as measured.

## What stays out of the model

Plans carry names, addresses and scribbled notes. The person gives the plan to you, not to Nosquare, and the model may be
shared with others. So none of this goes into any name, id, note, title, question, to-do entry or message:

- names of people and firms, signatures, phone numbers, e-mail addresses
- address, place, plot, land register, file and permit numbers, also inside the number or title of a drawing
- handwritten remarks. A handwritten dimension may be a correction: ask which one holds.

Rooms are named by their use: "Children 1", not "Emma's room"; "Study", not "Dr. Miller's office". The building gets a
neutral name such as "House" or "Terraced house", unless the person names it in their own words. Tell the person in one
sentence what you left out, without repeating it in the model.

A number you cannot read for sure is a question to the person, never a guess.

## Two ways in

- **An existing building:** measure it, the loop below.
- **A new building with construction drawings, nothing to measure:** [drawings.md](drawings.md).

## The loop

| Step | Do | Read |
|---|---|---|
| 1 No model yet | plan photo or description -> rooms, corners, openings | [topology.md](topology.md) |
| 2 Hand out the sheet | `nosquare plan --lang <de\|en>`; one floor or few rooms: `--rooms`, shortest: `--priority 1` (2 is the default, 3 everything) | [values.md](values.md) |
| 3 Take values | filled PDF, photo, dictation | [values.md](values.md) |
| 4 Read back, write | only what the person confirmed | [values.md](values.md) |
| 5 Check | `nosquare obs import` reports what does not fit; then `nosquare derive` and `nosquare check` (exit code 1: held values or contradictions) | [findings.md](findings.md) |
| 6 Again | `nosquare plan --missing-only` (re-measure requests are on page 1) | [findings.md](findings.md) |

With an AI client and no viewer at hand: `show_building` draws the house, a storey or a room. Show the picture together with what `not_drawn`, `estimated` and `remarks` say, and take no dimension from it.
Trying where furniture could stand: [arranging.md](arranging.md).
Blocked corners, furniture, a chimney that is on no plan, stairs in the way: [obstacles.md](obstacles.md).
No line laser, sloped floors, ceilings with beams or open joists: [heights.md](heights.md).
The garden, the driveway, lines outside: [plot.md](plot.md).
Furniture from a photo, kinds of windows, open or closed stairs: [objects.md](objects.md).
Shutters and blinds outside, making one electric: [shutters.md](shutters.md).
What a roof is made of, and what insulating it would change: [roof.md](roof.md).
What a floor or ceiling is made of: [floors.md](floors.md).
What estimates and records mean (heat, radio, solar panels, planned lines, boards, the ground): [estimates.md](estimates.md).

## Distribution boards

`nosquare board add <node> --kind breaker --label F2 --row 2 --rating 16 --char B --phase L1 --fed-by Q2 --circuit "Sockets kitchen"` records one device; `board list` reads it back. Ask row by row, from left to right, and record only what is written there or what the user says: `--state unknown` for a device whose purpose nobody knows. The record is no proof that a circuit is dead: never tell the user it is safe to work on something because of it; work on a box is for electricians.

## Little time

Order of benefit: the sides of all rooms and one height each, one diagonal per room, then door by door the whole set
(along the wall on both sides, thickness at both edges, crosswise). `nosquare status` says whether the survey is good
enough for a 3D view or for a drawing, and names the next most useful measurements: pass both on in plain words, and
stop asking when it is good enough for what the person wants. Priority 1 asks one height per room (corner 1), the default all corners.

## Exit codes and language

`0` fine, `1` held values or contradictions, `2` wrong call or refused input, `3` nothing usable (a photo without field
values: read it yourself). Output follows the building's locale; add `--lang de|en` when the person writes in the other.

## How to ask

At most three things at once, each concrete: room, corner numbers as printed on the sheet, what to hold the laser to.
Say what a measurement is for when it is not obvious. Report progress in one sentence.

## Found lines

When somebody opens a wall and finds a cable or pipe, record it at once, also when little is known:
`nosquare found add --look NYM --size 3x1.5 --spot kitchen:1-2:120:110 --by "who says so"`. The spot is room, the two
corner numbers of `object walls`, distance from the first corner and height, both in cm. Ask only for what the person
can see; never guess `--live`, and never say that a line is dead. Later: `nosquare found set 1 --to <node>` or
`--circuit <name>`.
Before somebody drills: `nosquare draw --room <id>` has the walls with the lines found from either side. It shows only
what somebody has seen, so tell them to use a detector as well.
