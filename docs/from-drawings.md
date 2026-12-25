# From construction drawings

For a new building there is nothing to survey: walls, openings and heights stand in the structural and the architectural
drawings. They are typed in sheet by sheet, and later measurements on site go on top as usual (see
[survey-workflow.md](survey-workflow.md)); a survey value outweighs the drawing.

```sh
nosquare init my-house
nosquare draft ground-floor.yaml my-house      # rooms, walls, openings and observations from one sheet
nosquare derive my-house
nosquare check my-house                        # chains that do not close, drawings that differ, open questions
```

`draft` writes all or nothing (in Go: `draft.Apply`). Mistakes of a sheet are named together, as far as the rest can be judged
without the part that is wrong. It returns what was written
and what the drawing leaves open. A door or passage without `sill` in raw heights stands on the raw floor.

## The sheet

Invented example, two rooms beside each other:

```yaml
draft: 1
drawing: {number: "A-101", revision: a, issued: "2026-03-02"}
sizes: raw                # chains go from masonry to masonry; "finished" is the default
plaster: 15               # taken off every room side
chains:                   # one mark more than values; null where nothing refers to
  - {axis: x, marks: [W, A, B, C, D, E], values: [300, 4000, 175, 3000, 300], total: 7775}
  - {axis: y, marks: [S, K, N, O], values: [300, 5000, 300], total: 5600}
  - {axis: x, marks: [W, F1, F2, E], values: [1300, 1500, 4975]}
walls:                    # every thickness that occurs
  - {id: outer, name: "Outer wall", thickness: 300, outside: 160, load_bearing: true}
  - {id: bearing, name: "Load-bearing wall", thickness: 175, load_bearing: true}
storeys:
  - id: ground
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

- **Marks** are the lines between the dimensions. The first chain of an axis starts at 0, every further one has to share a mark with it. A place is a mark, a mark with an offset (`K+500`) or a number.
- **x and y** are the directions of the sheet, `side: north` means +y. The real north is an observation of its own.
- **Raw or finished.** With `sizes: raw` the rooms get smaller by the plaster and the outline grows by `outside`; every wall type gets its layers. `heights` says the same for elevations, clear heights and sills and follows `sizes` when it is missing.
- **Storeys** have the ids of those in the building, without `s-`; a new building has `ground`. A further one gets an id of
  its own. As long as the ground floor has no rooms, it has to be in the sheet too, `{id: ground, elevation: 0}` is enough,
  because the heights count from it. In a sheet without the ground floor `elevation` is the height above it. That gives a
  height to a storey that has none; one that has a height already stays where it is, and the answer names both values. To
  change it, enter a sheet with all storeys, the ground floor too. The answer also says when a storey moves that is not in
  the sheet, and when a height cannot be used, such as a raw one without `floor_build_up`. A `floor_build_up`
  that would make an older raw height count and move another storey is left out, and the answer says so.
- **What a person has said** instead of the drawing is named beside it: `stated: [2]` on a chain for its second value,
  `stated: [thickness]` on a wall, `[elevation, clear_height, floor_build_up, ceiling_build_up, slab_thickness]` on a
  storey, `[clear_height]` on a room, `[height, sill]` on an opening. These values, and the rooms, walls and openings whose
  size depends on them, get the source `statement`, each value with at least ± 20 mm. When the next revision shows
  the thickness of a wall, what was told no longer counts. Older sheets without it stay valid.
- **Openings over two storeys** name the rooms above in `through: [landing]`.

## What it decides, and what it does not

| Situation | Result |
|---|---|
| the gap between two rooms, or a room and the outline, is one of the given thicknesses (`tolerance`, default 5 mm) | a wall |
| another gap up to 1 m | no wall; the gap is reported with its size |
| a side without anything in front of it | reported |
| two rooms share two walls and both contain the jambs | refused; `side` decides |
| a jamb on the corner of a room, or up to the plaster thickness beside it | the corner becomes the jamb |
| two sides in one line with different plaster | refused; one room side has one plaster |

Slopes, structural members, stairs, holes in slabs and trades are added in `model/` afterwards; see
[data-model.md](data-model.md). A structural member needs no room.

## A new revision

A changed drawing is a new sheet with the same `number`, another `revision` and a later `issued`. `draft` replaces what the
older revision has written and keeps what people added: layers, names, extra objects. Both files of observations stay.
The later value counts, `check` reports every difference as `drawing_difference`. Two *different* drawings are handled the
same way: the one issued later wins. Issued on the same day both count until somebody decides.

A thickness measured on site stays at its place when a later drawing shows another one. The other end of the wall stays as
it is drawn until somebody measures there; `check` asks for it, and the wall is not called measured before.

`--replace` writes the same revision again, for typing errors.

## Observations for drawings

Any observation may carry `drawing`, `revision` and `issued`. `draft` writes them for you; values that are typed in by hand
(`nosquare obs add`) use the same fields.

```json
{"kind": "chain", "axis": "x", "points": ["p-ground-x1", "p-living-1", "p-living-2"], "values": [300, 4000], "total": 4300, "source": "plan", "drawing": "S-02", "revision": "b", "issued": "2026-04-10"}
{"kind": "note", "note": "Beam above the kitchen: 240 or 300 high?", "question": true, "drawing": "S-02"}
```

| Rule of `check` | Meaning |
|---|---|
| `chain_not_closed` | the single dimensions miss the written total by 5 mm or more |
| `chain_geometry_difference` | the model has another distance between two points of the chain (more than 10 mm); not for raw chains, their points lie behind the plaster |
| `plan_deviation` | the same, but the building was measured and is more than 30 mm away |
| `wall_thickness_deviation` | a wall was measured at one place, and only the drawing, which contradicts it, says how thick the other end is. Measure there too |
| `wall_thickness_not_as_told` | the same, where somebody has only stated the other thickness |
| `drawing_difference` | two drawings or revisions give different values |
| `slab_below_ceiling` | floor build-up and slab need more room than there is between the ceiling below and the floor above |
| `raw_height_not_convertible` | a raw height is not used because a layer is unknown |
| `open_question` | a note with `question: true`; a server also puts it onto the to-do list when a sheet is entered, up to 50 at once; answer it with a note that `supersedes` it |

A chain is a check, it does not move anything: positions come from coordinates and distances.
