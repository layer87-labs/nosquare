# A new building from its drawings

For structural or architectural drawings with dimension chains, and for simple floor plans. Nothing is measured; you read,
the person confirms. Take over the building, not the people: no names, addresses, plot or file numbers, handwritten remarks
("What stays out of the model" in [SKILL.md](SKILL.md)).

1. `nosquare init <directory>`, then one YAML sheet per drawing. The format is below; `nosquare draft` refuses what does not fit and names the place.
2. Read the title block first: number, revision, date. Then ask, or read from the legend, whether the chains are
   **raw** (masonry) or **finished**. Structural drawings are raw. Never mix both in one sheet.
3. Type the chains exactly as drawn, each with its total. Do not correct a chain that does not add up.
4. Rooms by the marks of the chains, then the list of wall thicknesses, then openings by their marks.
5. Read back per chain: "x, bottom: 300, 4000, 175, 3000, 300, total 7775". Write the sheet after a yes.
6. `nosquare draft sheet.yaml <directory>`. Go through every line that starts with `look at:` with the person: a gap that is
   no wall is a shaft, a niche or a misread number. Never add a thickness only to make the message disappear.
7. `nosquare derive`, `nosquare check`.

**A plan of a house that already stands** says what was planned, not what was built. Put `sigma: 50` at the top level of the
sheet: every value then counts as read from a plan, good to about 5 cm, until somebody measures. Without it the values
count as 1 cm, which is right only for a new building. Give the drawing a number of your own such as `ground-1`; the printed
one is often a file or plot number.

**What the plan does not say:** an opening needs a height. A window whose height is not known is left out and goes under
`questions` with its place and width; it is entered as soon as somebody has measured it. Where no sill is printed, ask
whether the window reaches the floor. Doors, windows and passages in one storey are `type: door`, `window` and
`core:passage` (an opening without a door).

A floor plan without chains, or a photo of one: write down the lengths that are printed and nothing else. Chains need every
part, so ask the person for what is missing, wall thicknesses first, and mark what they say: `stated: [2]` on a chain means
that its second value was said and not read, `stated: [thickness]` on a wall, `[height, sill]` on an opening,
`[clear_height]` on a storey or room (a storey also takes `elevation`, `floor_build_up`, `ceiling_build_up` and
`slab_thickness`). Rooms that depend on it then count as told, not as read off the plan. If a length is only an estimate,
put that under `questions` as well. Several storeys go into one sheet if they share their outside walls.
Take the ids of the storeys that the building has, without `s-` (`read_model part=overview`): a new one has `ground`, one made
with more storeys also `basement`, `upper`, `upper-2`. A storey that is not there yet gets an id of its own; as long as the
ground floor has no rooms, list it beside it: `{id: ground, elevation: 0}`.

## The sheet

```yaml
draft: 1
drawing: {number: "A-101", revision: a, title: "Ground floor", issued: "2026-03-02"}   # the day of the drawing, or of the photo; number and title without names or addresses
sizes: raw                # chains go from masonry to masonry; "finished" is the default
plaster: 15               # taken off every room side, with raw sizes
chains:                   # n values have n + 1 marks, first and last included; null where nothing refers to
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
      - {id: living, name: "Living room", box: [A, K, B, N], floor: oak}
      - {id: kitchen, name: "Kitchen", box: [C, K, D, N]}
    openings:
      - {id: terrace, type: window, room: living, span: [F1, F2], side: south, height: 2300, sill: 180}
      - {id: door, type: door, room: living, to: kitchen, span: ["K+500", "K+1385"], height: 2190, sill: 0,
         opens_into: living, hinge: "K+500"}           # only when the swing of the leaf is drawn
questions:
  - "Is the terrace door 1500 or 1510 wide?"
```

**What may be left out:** in a storey everything but `id` and `elevation`; build-ups are needed only with raw sizes. In a
wall everything but `id` and `thickness`; `outside` is the insulation and render in front of the drawn outline, only with raw
sizes. `floor` of a room, `opens_into` and `hinge` of a door are written down when the drawing shows them. Leave out what you do
not know instead of filling in what is usual.

All lengths are millimetres. Marks are the lines between the dimensions; the first chain of an axis starts at 0, every
further one shares a mark with it. A place is a mark, a mark with an offset (`K+500`) or a number. `side: north` is +y, up
on the sheet. Ids are lowercase with dashes.

| You see | You do |
|---|---|
| a number you cannot read | ask before you enter anything; never fill it in from the rest. If the person does not know, leave it out and put it under `questions`; on a server these get onto the to-do list |
| two drawings that contradict | an entry under `questions`; it stays in `check` until it is answered |
| `chain_not_closed` | read the chain again; when it is really drawn like that, ask the planner |
| `drawing_difference` | name both values and both dates; the later one is in use |
| `... walls fit; name the side` | add `side: north` (+y on the sheet) to the opening |
| `opening_above_ceiling` | read height and sill again; a window that lights the storey above too gets `through` with the rooms there |
| `raw_height_not_convertible` | ask for floor build-up and ceiling lining of the storey |

A new revision is a new sheet with the same number, never an edit of the old one. `--replace` is only for your own typing
errors. Rafters, beams, stairs and holes in slabs are written into `model/elements/` afterwards.

As soon as somebody measures on site, continue with the loop in [SKILL.md](SKILL.md).
