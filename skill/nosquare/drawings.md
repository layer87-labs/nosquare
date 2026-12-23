# A new building from its drawings

For structural or architectural drawings with dimension chains, and for simple floor plans. Nothing is measured; you read,
the person confirms.

1. `nosquare init <directory>`, then one YAML sheet per drawing. The format is below; `nosquare draft` refuses what does not fit and names the place.
2. Read the title block first: number, revision, date. Then ask, or read from the legend, whether the chains are
   **raw** (masonry) or **finished**. Structural drawings are raw. Never mix both in one sheet.
3. Type the chains exactly as drawn, each with its total. Do not correct a chain that does not add up.
4. Rooms by the marks of the chains, then the list of wall thicknesses, then openings by their marks.
5. Read back per chain: "x, bottom: 300, 4000, 175, 3000, 300, total 7775". Write the sheet after a yes.
6. `nosquare draft sheet.yaml <directory>`. Go through every line that starts with `look at:` with the person: a gap that is
   no wall is a shaft, a niche or a misread number. Never add a thickness only to make the message disappear.
7. `nosquare derive`, `nosquare check`.

A floor plan without chains, or a photo of one: write down the lengths that are printed and nothing else. Chains need every
part, so ask the person for what is missing, wall thicknesses first. If a length is only an estimate, say so in the title
of the drawing and under `questions`. Several storeys go into one sheet if they share their outside walls.

## The sheet

```yaml
draft: 1
drawing: {number: "A-101", revision: a, title: "Ground floor", issued: "2026-03-02"}   # the day of the drawing, or of the photo
sizes: raw                # chains go from masonry to masonry; "finished" is the default
plaster: 15               # taken off every room side, with raw sizes
chains:                   # one mark more than values; null where nothing refers to
  - {axis: x, marks: [W, A, B, C, D, E], values: [300, 4000, 175, 3000, 300], total: 7775}
  - {axis: y, marks: [S, K, N, O], values: [300, 5000, 300], total: 5600}
  - {axis: x, marks: [W, F1, F2, E], values: [1300, 1500, 4975]}
walls:                    # every thickness that occurs
  - {id: outer, name: "Outer wall", thickness: 300, outside: 160, load_bearing: true}
  - {id: bearing, name: "Load-bearing wall", thickness: 175, load_bearing: true}
storeys:
  - id: ground            # becomes s-ground
    name: "Ground floor"
    elevation: 0
    floor_build_up: 180   # raw floor to finished floor
    ceiling_build_up: 15
    slab_thickness: 250
    clear_height: 2700
    outline: {box: [W, S, E, O]}                       # left, bottom, right, top; or corners: [[W, S], …]
    rooms:
      - {id: living, name: "Living room", box: [A, K, B, N]}
      - {id: kitchen, name: "Kitchen", box: [C, K, D, N]}
    openings:
      - {id: terrace, type: window, room: living, span: [F1, F2], side: south, height: 2300, sill: 180}
      - {id: door, type: door, room: living, to: kitchen, span: ["K+500", "K+1385"], height: 2190, sill: 0}
questions:
  - "Is the terrace door 1500 or 1510 wide?"
```

All lengths are millimetres. Marks are the lines between the dimensions; the first chain of an axis starts at 0, every
further one shares a mark with it. A place is a mark, a mark with an offset (`K+500`) or a number. `side: north` is +y, up
on the sheet. Ids are lowercase with dashes.

| You see | You do |
|---|---|
| a number you cannot read, or two drawings that contradict | an entry under `questions`; it stays in `check` until it is answered |
| `chain_not_closed` | read the chain again; when it is really drawn like that, ask the planner |
| `drawing_difference` | name both values and both dates; the later one is in use |
| `... walls fit; name the side` | add `side: north` (+y on the sheet) to the opening |
| `raw_height_not_convertible` | ask for floor build-up and ceiling lining of the storey |

A new revision is a new sheet with the same number, never an edit of the old one. `--replace` is only for your own typing
errors. Rafters, beams, stairs and holes in slabs are written into `model/elements/` afterwards.

As soon as somebody measures on site, continue with the loop in [SKILL.md](SKILL.md).
