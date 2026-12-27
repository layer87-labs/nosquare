# Data model

Schema 1 as implemented in `schema/` (the JSON Schemas are the authority; type registry in `registry/types/`). Everything here is a design decision unless marked **[assumed]**. All keys and identifiers are English; display names are free text in any language. Lengths are millimetres, angles degrees.

## 1. Three layers

```mermaid
flowchart LR
    O[Observations<br/>what was measured, seen, read off a plan<br/>append-only] --> S((solve))
    T[Model<br/>what exists and how it connects<br/>no coordinates] --> S
    F[Findings<br/>confirmed deviations] --> C((check))
    S --> G[Derived geometry<br/>coordinates with uncertainty<br/>never hand-edited]
    G --> C
    G --> V[drawings, glTF, IFC]
```

| Layer | Contains | Who writes | Rule |
|---|---|---|---|
| Observations | raw values with instrument, uncertainty, source, time | CLI `obs add` | append-only; a correction is a new line that supersedes |
| Model | storeys, rooms, points, walls, openings, elements, networks, types | CLI on behalf of the AI; readable and reviewable by a person | no coordinates, no measured numbers |
| Derived | coordinates, surfaces, solids, areas, residuals | `derive` only | reproducible byte for byte from the two layers above |

Plan dimensions, pixel-derived positions and LiDAR results are observations too, just with a large sigma. That replaces the old status values: "from plan" is a source with 30 to 200 mm uncertainty, and a laser measurement with 3 mm outweighs it automatically.

## 2. Storage format

| Option | For | Against | Verdict |
|---|---|---|---|
| YAML | readable, comments, diffs well, every model writes it | type traps, indentation | **model files**, strict subset (YAML 1.2, quoted strings, no anchors), always written by the CLI in canonical form |
| JSON | strict, universal | noisy to read, no comments | **derived files** (sorted keys, fixed rounding) |
| JSONL | one record per line, append-only, merges cleanly, streamable | not for nested structures | **observations** |
| Own text DSL | compact | parser, tooling, no model knows it | no |
| SQLite | queries, large data | binary in git, no diff, no review | no as source; allowed as a throwaway index for large buildings |

Everything is validated by JSON Schema (`schema/`), YAML included.

## 3. Building directory

```
nosquare.yaml                 schema version, tool version range, locale, instruments with default sigma
model/
  building.yaml              name, datum point, north, storeys
  storeys/<storey>.yaml      rooms, points, walls, openings of one storey
  elements/<topic>.yaml      stairs, chimney, roof, fixtures
  systems/<system>.yaml      one network per file
  bindings/home-assistant.yaml
  fittings.yaml              fittings that are counted but not placed (optional)
  plot.yaml                  what lies around the house (optional), see section 13
  objects/<name>.yaml        own templates of free objects (optional)
types/**/*.yaml              own registered types (optional)
observations/<session>.jsonl one file per measuring session, e.g. 2026-12-23-a
evidence/                    photos, scans, plan images (Git LFS or outside git, referenced by hash)
findings.yaml                confirmed and open findings
sheets/<id>.json             which number of a printed measuring sheet stands for which value; sheets/latest names the last one
derived/geometry.json        committed; derived/report.json (residuals, redundancy)
plans/<date>/                released drawing sets
```

`building/files.go` is the one definition of these files for the program: loading, archives, the versions of the server and downloads go by it. `evidence/`, `derived/` and `plans/` are not in it, a server does not keep them.

## 4. Identifiers and versioning

- Ids are permanent, lowercase ASCII, `<prefix>-<slug>`: `s-` storey, `r-` room, `p-` point, `w-` wall, `op-` opening, `e-` element, `n-` network node, `g-` segment, `sys-` system, `c-` control, `b-` build-up of a wall or roof, `ax-` grid axis, `bldg-` building, `o-` observation, `f-` finding. Unique per building.
- An id never encodes position, compass direction or order and is never reused. Renaming changes `name`, not the id. Sheet labels (`A1`, `M17`) are aliases stored next to the id.
- Observation ids are `o-<session>-<running number>`; one session file has one writer, so parallel sessions merge without conflict.
- `nosquare.yaml`: `schema: 1`, `nosquare: ">=0.1"` (the releases it is meant for, as a note for people; the program goes by `schema`). Schema changes come with a numbered migration.
- History is git. No backup files, no status fields per value.

## 5. Observations

A row supersedes one other row. When a new value takes the place of several, a `note` with `supersedes` takes out each of the others; the same way takes a wrong value back without a new one. In `add_observations` and `edit_model` of a [server](server.md#tools) a row can say `replaces: current` instead; it is stored as `supersedes` and such notes, never as it is.

One JSON object per line. Common fields: `id`, `kind`, `value`, `sigma` (1 σ, default from the instrument), `instrument`, `source` (`survey` | `plan` | `photo` | `lidar` | `statement` | `assumption`), `by`, `time` (`at` is the place), `reference` (which surface was touched, see below), optional `label`, `evidence`, `note`, `supersedes`.

| kind | Refers to | Meaning |
|---|---|---|
| `distance` | `from`, `to` (points) | straight distance at reference height |
| `height_below_line`, `height_above_line` | `at` (point) | reference line to floor / to ceiling |
| `clear_height` | `at` | floor to ceiling, when there is no line |
| `level_transfer` | `from`, `to` (storeys: finished floor level; rooms: reference line; points: floor at that point, e.g. the two sides of a door) | height difference |
| `level_reading` | `target` (room surface with `from`, `to`; or wall face), `length` | spirit level: offset in mm over the length of the level. Floor: positive when `to` is higher. Wall: positive when the top leans away from the room |
| `slope` | `target` (room surface), `from`, `to`, `unit` | rise towards `to` in mm per m, percent or degrees |
| `thickness` | `wall`, `at` (point on a face, or an opening: its first jamb), `reference` (required) | wall thickness at a place |
| `offset` | `at`, `chord: [p, p]` | perpendicular distance of a point from a chord (bulge, kink) |
| `plumb` | `at`, `over` (height) | horizontal lean of a face over a height |
| `angle` | `at`, `from`, `to` | measured angle, rarely used |
| `position` | `target`, `along`, `height`, `depth` | where a node, element or route point sits relative to its host edge |
| `dimension` | `target`, `param`, optional `reference` | a parameter of an opening or element (width of reveal at top, sill height, pipe diameter) |
| `property` | `target`, `param`, `value` (text, number, yes or no, or `null`: not known) | a property of any object, see section 8 |
| `coordinate` | `at` | approximate position from a plan or scan, always with large sigma |
| `constraint` | points or faces, `relation` | an assumption: `perpendicular`, `parallel`, `collinear`, `level`, `plumb`, `equal`; has a sigma like a measurement |
| `signal` | `target` (device that sends), `param` (`wlan_24`, `wlan_5`, `wlan_6`, `thread`), `place: {storey, x, y}`, `height`, `sender: {storey, x, y, height, radiated}` (where the device hung then, and its power in dBm) | strength of a radio signal in dBm, read off at a place; changes no geometry, see [Radio](#radio) |
| `chain` | `points` (or `null`), `values`, optional `axis`, `total` | a row of dimensions from a drawing; only checked, never adjusted |
| `photo`, `note`, `skip` | any id | evidence, remark (`question: true`: still to be answered), "not measurable, reason" |

**Drawings.** `drawing`, `revision` and `issued` say where a value was read. Of two values for the same thing the later issued one counts; both stay in the files. See [from-drawings.md](from-drawings.md).

**Raw or finished floor.** `datum: raw` on `level_transfer`, `clear_height`, `sill_height`, the `height` of a wall and coordinates with a height means the raw structure; the default is the finished surface. Conversion uses the existing `layers` of the room (without `structure`), else the dimensions `floor_build_up` and `ceiling_build_up` of the storey. When a layer is unknown the value is not used and `check` says so. `slab_thickness` of a storey is the raw slab it stands on, also for the lowest one; the same dimension of a room replaces it there. A stair connects finished floors; `reference: "raw"` makes it count between raw slabs.

**Finished or raw.** `reference: finished` (default) means the plaster surface, `structural` the raw wall. Raw thicknesses and raw room sides are converted with the plaster layers of the wall build-up; when a plaster thickness is unknown, or for a raw diagonal, the measurement is not used and `check` says so.

**Level and plumb without a line laser.** The standard assumptions are written as `constraint` observations with source `assumption`: `level` on a floor (optionally `to` a storey) and `plumb` on a wall. Once a spirit-level reading, a slope or heights from a reference line exist for the same surface, the assumption is relaxed to a tenth of its strength (floors, ceilings) or dropped (walls), and `derived/report.json` lists it under `overridden_assumptions`.

Assumptions are visible and weighted, never silent. If "perpendicular" is assumed for a room in a crooked house, its residual stands out and `check` proposes dropping it.

```json
{"id":"o-2026-12-23-a-001","kind":"distance","from":"p-st1","to":"p-st2","value":4212,"sigma":3,"instrument":"laser","source":"survey","by":"owner","time":"2026-12-23T10:02:00+01:00","label":"M1"}
{"id":"o-2026-12-23-a-002","kind":"distance","from":"p-st2","to":"p-st3","value":3655,"sigma":3,"instrument":"laser","source":"survey","by":"owner","time":"2026-12-23T10:03:00+01:00","label":"M2"}
{"id":"o-2026-12-23-a-005","kind":"distance","from":"p-st1","to":"p-st3","value":5531,"sigma":3,"instrument":"laser","source":"survey","by":"owner","time":"2026-12-23T10:06:00+01:00","label":"M5"}
{"id":"o-2026-12-23-a-006","kind":"distance","from":"p-st2","to":"p-st4","value":5673,"sigma":3,"instrument":"laser","source":"survey","by":"owner","time":"2026-12-23T10:07:00+01:00","label":"M6"}
{"id":"o-2026-12-23-a-011","kind":"height_below_line","at":"p-st3","value":1062,"sigma":2,"instrument":"folding_rule","source":"survey","by":"owner","time":"2026-12-23T10:15:00+01:00"}
{"id":"o-2026-12-23-a-019","kind":"distance","from":"p-st2","to":"p-st4","value":5637,"sigma":3,"instrument":"laser","source":"survey","by":"owner","time":"2026-12-23T10:31:00+01:00","label":"M6","supersedes":"o-2026-12-23-a-006","note":"misheard: 5673 read back, re-measured"}
{"id":"o-2025-plan-014","kind":"distance","from":"p-st1","to":"p-st2","value":4250,"sigma":50,"instrument":"plan_scale","source":"plan","evidence":"evidence/plan-ground-floor.jpg"}
```

## 6. Model: topology and semantics

**Boundaries** run counter-clockwise seen from above. **Points** are named places without coordinates: room corners, opening edges, kinks, reference marks. **Rooms** are closed rings of points on the room-side wall surface at reference height. **Walls** are the solid between two room-side faces, or between one face and the outside ring; their thickness is derived (or observed where it can be measured). That is how a survey really works: rooms are measured from inside and linked through openings, and varying thickness falls out without a special case.

```yaml
# model/storeys/ground.yaml (invented example: Krummhof, parlour)
storey: {id: "s-ground", name: "Erdgeschoss", reference_line: "ref-ground"}
points:
  - {id: "p-st1", kind: "corner", label: "A1"}
  - {id: "p-st2", kind: "corner", label: "A2"}
  - {id: "p-st3", kind: "corner", label: "A3"}
  - {id: "p-st4", kind: "corner", label: "A4"}
  - {id: "p-st5", kind: "opening_edge", label: "A5", on: ["p-st1", "p-st2"]}
  - {id: "p-st6", kind: "opening_edge", label: "A6", on: ["p-st1", "p-st2"]}
rooms:
  - id: "r-parlour"
    name: "Stube"
    type: "core:room"
    lod: 2
    boundary: ["p-st1", "p-st5", "p-st6", "p-st2", "p-st3", "p-st4"]
    floor:   {surface: "points"}          # height at every boundary point, triangulated
    ceiling: {surface: "points"}
walls:
  - id: "w-parlour-street"
    type: "core:wall"
    faces: [{room: "r-parlour", edge: ["p-st1", "p-st2"]}, {outline: "s-ground", edge: ["p-ex1", "p-ex2"]}]
    props: {"core.construction": "timber_frame", "core.infill": "wattle_and_daub", "Pset_WallCommon.IsExternal": true}
openings:
  - id: "op-parlour-window-1"
    type: "core:window"
    host: "w-parlour-street"
    jambs: {inside: ["p-st5", "p-st6"]}
    shape: "rectangle"                    # or segmental_arch, trapezoid, polygon
    props: {"core.sashes": 2, "core.opening_type": ["turn", "turn"], "core.glazing": "double"}
```

### Wall build-up

Layers are described once per build-up in `building.yaml` (`build_ups`), ordered from face 0 (inside) to face 1, and referenced by the wall:

```yaml
build_ups:
  - id: "b-outer"
    name: "Outer wall"
    layers:
      - {id: "plaster_in", function: "plaster", material: "lime plaster"}
      - {id: "masonry", function: "structure", material: "brick"}
      - {id: "render", function: "plaster", material: "lime render"}
```

Thickness is a `dimension` observation on `b-outer/masonry`, or on `w-street/masonry` for one wall that differs. Unknown layers simply have none. One unknown layer is computed as the remainder of the derived wall thickness; known layers that do not fit into the derived range (min to max along the wall) raise `layers_thickness_mismatch`.

### Layers of a roof

A roof refers to a build-up in the same way, ordered from inside to outside. One build-up can serve several roofs, and a plane that is built differently, such as a dormer, names its own:

```yaml
# building.yaml
build_ups:
  - id: "b-roof"
    layers:
      - {id: "boards", function: "boards", material: "spruce"}
      - {id: "vapour", function: "membrane", material: "vapour control layer"}
      - {id: "rafters", function: "rafters", material: "spruce", between: "wood fibre"}
      - {id: "counter", function: "counter_battens", material: "spruce", between: "air"}
      - {id: "battens", function: "battens", material: "spruce", between: "air"}
      - {id: "tiles", function: "covering", material: "clay tiles"}
# elements/roof.yaml
elements:
  - id: "e-roof"
    type: "core:roof"
    build_up: "b-roof"
    planes:
      - {id: "street", points: ["p-roof-1", "p-roof-2", "p-roof-5", "p-roof-4"]}
      - {id: "dormer", points: ["p-roof-7", "p-roof-8", "p-roof-9", "p-roof-10"], build_up: "b-dormer"}
```

- **Rafters and what lies between them are one layer.** `material` is the wood, `between` the material of the spaces: `"air"` when they are empty, left out when nobody knows. So are battens and counter battens; other layers have no `between`. Their `width` and `spacing` (from middle to middle) are dimensions like the thickness. Rafters that are filled only in part are two layers, one with insulation and one with air. Sheathing is `boards`, a board on the rafters `sarking`.
- **Numbers** are `dimension` observations on `b-roof/rafters` (`thickness`, `width`, `spacing`), or on `e-roof/rafters` for one roof that differs. A thickness of the whole is recorded on `e-roof`, that of one plane on `e-roof/dormer`. A plane with a build-up of its own takes nothing that was said of the rest of the roof. A layer must not have the id of a plane, and a roof has at most 50 layers.
- **Thickness.** The sum of the layers and a thickness recorded for the whole are two ways to know the same. When both are there, the better known one places the surfaces: measured before read off a plan before told or assumed, and the more exact of two alike. Sections and the list of quantities show both, and `check` raises `roof_layers_mismatch` when they do not fit; the section then shows the roof without its layers and says why. If one layer is unknown, the recorded thickness of the whole gives it as the remainder. Without either the roof is not determined and only drawn: at least 200 mm, or what is known.
- **A membrane** without a thickness does not count and is no gap; its thickness stays unknown. If one is recorded, it counts.
- **Which side the points lie on.** `corners: "outside"` (default) means the top of the covering, `corners: "inside"` the visible underside. The roof grows away from the side that was given. A roof given from inside whose thickness nobody knows is not determined: its outer side is only drawn, drawings give no level for ridge and eaves, and `check` says so (`roof_thickness_missing`).
- **Eaves.** `eaves_cut` on the roof says how its lower edges are cut: `square` to the slope, `plumb` or `level`. `eaves: [{edge: ["p-roof-1", "p-roof-2"], cut: "plumb"}]` says it for one of them; `edge` are two points that follow each other around one plane. Without either, the cut is that of the rafters there when their `ends` are recorded and all alike, else square, and it is marked as assumed. Where something stands right against the edge (a wall, another roof, a house next door), the assumed cut is plumb. So it is where the eaves of two sides with different pitches meet at a hip and nobody has said how they are cut: square, their undersides would end more than 30 mm apart and leave a notch. A square or level cut goes no further in than the face of the wall below. The corners of the roof are the edge of the covering, so the cut never moves them: areas, quantities, solar panels and gutters do not depend on it. Glass, flat roofs (below 5°) and roofs without a thickness have no cut.
- **Look.** `covering_color` is the colour of the covering when it is not that of its material: `red`, `brown`, `anthracite`, `grey`, `green`, `white` or `#rrggbb`. What the roof is covered with is the material of its `covering` layer, else `material` of the planes. `trim` says how eaves and verges are clad: `front` (`wood`, `metal`, `plaster`, `none`), `below` (`slope`, `level` or `open`), `material` of the underside when it differs, and `color`. `trims: [{edge: ["p-roof-1", "p-roof-2"], front: "metal"}]` says it for one edge; what is missing there is like the rest. All of it is for the 3D view and, as colours, for the pictures of `show_building`: no quantity, drawing or IFC file depends on it. Where nobody has said anything the view draws what is usual and says so, and that is never written down. The boards at an eaves follow its cut, so they are square to the roof unless another cut is recorded. They reach down to the rafters that end there, by the layers of the roof or by the rafters themselves; what lines the roof inside does not go on outside. Rafters that are removed do not count, planned ones only with the plan or below a planned roof. Where nobody knows the rafters, the boards are as deep as the roof is thick, and the card says so. A level box needs a wall close behind all of the eaves, and no window or door where it would be; else the underside follows the slope and `check` says so (`roof_box_no_wall`, `roof_box_opening`).
- **When a layer is added** and the *other* side is the one that stays, the heights of the points have to change: `geometry.ChangeRoof` says by how much and gives the measures before and after. A thickness recorded for the whole describes the roof before the work: measure it again, or withdraw it with a note that supersedes it, else the change is refused. It is refused too when the thickness is unknown, or when planes that share a corner would move it by heights that differ by more than that height is uncertain (three sigma, at least 5 and at most 20 mm).
- **Boards on the inside** belong to the roof once. When the ceiling of a room follows the roof (`surface: "roof"`), it is the underside of the roof, boards and plaster included: list them in the build-up of the roof and not among the `layers` of the ceiling as well.
- **A planned rebuilding** is the property `core.planned_layers` of the roof: `side` (one plane, or none for the roof), `stays` (`outside` for work from inside, `inside` for work from outside), `layers` with their values and sources, `total`, and `was`, the layers and the total as they were when the plan was made: what the plan left as it was takes the value of today. It is one plan for each roof and no input of anything: the geometry does not carry it, and heat, quantities and drawings do not know it.
- Nothing here says anything about damp or structure. What the layers mean for heat is under [Heat](#heat).

### Ceilings, beams and construction state

- `floor` and `ceiling` may carry `layers` from the room into the structure. What lies between two rooms has two lists, the `ceiling` of the room below and the `floor` of the room above. The layer that carries, `structure` or `joists`, belongs into one of them and never into both. Joists and what lies between them are one layer, as with rafters: `{id: "beams", function: "joists", material: "spruce", between: "mineral wool"}` with the dimensions `thickness`, `width` and `spacing` on `<room>/floor/beams`; `between` is `"air"` when nothing lies there and left out when nobody knows. What the layers mean for heat is under [Heat](#heat). A layer with a `drop` dimension hangs below the measured surface (suspended ceiling).
- Every object, surface and layer may have a `state`: `existing` (default), `planned`, `under_construction`, `removed`. "Raw joists now, suspended ceiling later" is a ceiling `under_construction` with a layer `planned`.
- `core:boxed_beam` and `core:beam` have a `run` between two points on the sides of the room and the dimensions `width`, `height`, `underside`. `core:joists` additionally have `spacing`; the run gives direction and position of one joist.
- **Void above a ceiling.** An older part with lower rooms under a level upper floor leaves empty space. It is a ceiling layer with `function: "air"` and a `thickness`, after the layers in front of it: `[{id: "boards", function: "suspended", …}, {id: "space", function: "air", …}]`. The measured clear height stays the visible ceiling; the floor above starts behind the void. Without a thickness no void is drawn.
- **Below a roof** a ceiling can be `surface: "roof"`: it follows the underside of the roof planes up to the measured clear height, or to the ridge when there is none. One height is enough for an attic. When a corner was measured where the slope is, such as a knee wall, that height does not limit the ceiling: the other heights do, unless they are lower than that corner, and without any the highest corner on the slope. A corner is on the slope when it agrees with the roof to 5 cm or three times its uncertainty. When no corner does, the measured heights limit the ceiling as if it were level. Where the ceiling follows the roof, its clear height is no better known than the corners of the roof; with `corners: "inside"` the thickness does not matter for it. Measured slopes (`points` with break lines) are the better choice as soon as they exist.
- A wall with `top: "roof"` ends at the roof or at the storey above, whichever is lower. That covers eaves below the upper floor. An outer wall beside a smaller upper storey goes on up to the roof. Where two roofs lie one over the other, it is the upper one, as at the front of a dormer or above a lean-to that reaches into the wall. It is the lower one when the upper roof belongs to a storey above, as over a wing below the eaves of the house. A planned or removed roof changes no wall and no room that is there while they have a roof that stays. When the only roof is removed and a new one is planned, they end at the higher of the two. `check` raises `roof_through_storey` only where that is plainly not meant: a lower roof of the same state goes on below the upper one through the whole storey, as below a tower in a flat roof, with room to stand between the two.
- **Structural members** (`core:rafter`, `purlin`, `collar_tie`, `wall_plate`, `trimmer`, `ring_beam`, `lintel`, `upstand_beam`, `post`, `brace`, `beam`) have a `line` of points with heights, so any inclination, and need no room. `level` says which height of the cross-section the line gives (`underside`, `axis`, `top`), `section` its shape (`rectangle`, `round`, `i`, `u`, `l`, `t`), `ends` says how a member is cut at its ends: `square` (default), `plumb` or `level`, or a pair such as `["plumb", "square"]` for the first and the last point of its line. A rafter without `ends` follows the cut of the eaves at its lower end when it ends there. It is drawn no further than that cut, also when its line goes up to the edge of the covering; its recorded length stays. Sizes are dimensions: `width`, `height`, `web`, `flange`. A post has its section in the plan, `width` along x and `height` along y, also when its foot and head do not lie quite above each other. More than two points, or `closed: true`, make a ring beam. A lintel names its opening with `over` and a `bearing`.
- **Arrays.** `towards: <point>` repeats a member up to that point, by the dimensions `spacing`, `start` and `count`; a `count` without `spacing` is spread evenly. `last: true` adds one at the end, `omit: [3]` leaves the third out. When that point has a height, the members rise or fall evenly towards it. A member that runs through a roof window, a chimney, a stair or a hole in a slab is a finding of `check` (`member_in_opening`), which says which ones of a row they are.
- `core:niche` is a recess in one face of a wall: `placement` on a room edge, the dimensions `width`, `height`, `depth`, `sill_height` (floor to its lower edge) and `offset` (anchor to its near side); a `position` observation stands in for the last two. It is taken out of the wall's solids; the footprint stays whole.
- Load-bearing is a property of the type; `load_bearing` on the element, or `Pset_WallCommon.LoadBearing` on a wall, says otherwise. A chimney is not structure.
- **Holes in slabs** are elements of type `core:slab_opening` with the storeys in `slabs` and either an `outline` or `around: <element or stair>` with a `clearance`. They cut floor, slab and the ceiling below. Stairs still cut by being listed in `openings` of the surface. A thing that reaches through a ceiling is a finding of `check` unless a hole that is there today leaves room for it; one that is only planned does not.
- **Windows over several storeys** belong to the lowest wall and list the walls above under `continues_in`. When the height of one of the storeys is not known, nobody can say how far the window reaches up: the wall above stays closed and `check` says so (`opening_goes_on`).
- Luminaires on a beam: `placement: {host: {element: "e-beam"}, anchor: <end of the run>}`.

Every named object may carry `names: {de: "..."}` next to `name`. A `dimension` observation `ground` on the building gives the terrain level, `sashes` on an opening its division. Materials are free text; those in `types/materials.yaml` have names, category and colour.

A storey whose parts do not touch (the attics of two wings) lists the further outside rings under `outline_parts`; faces refer to the storey and are found by their end points. Areas outside the building (`core:terrace`) are rooms without walls; they do not count as net area, and a roof terrace carries the slab over the rooms below.

A wall face is addressed by its room and its two end points, so inserting a kink point does not shift any other address. Explicit entries for a face are written only when there is something to say (material, lean, bulge points).

### Levels of detail, chosen per room and per object

| LOD | What is stored | Observations needed | Typical use |
|---|---|---|---|
| 0 sketch | room with name and neighbours; rectangle from two lengths and one height | 3 | planning, placeholder |
| 1 polygon | corners, straight faces, free angles, wall thickness at openings, one height | sides, diagonals, chains, links at the doors (17 to 26) | modern building, drawing 1:100 |
| 2 deformation-aware | plus height of floor and ceiling at every point, kinks and bulge points, lean, thickness at several places | 20 to 30 | old house, drawing 1:50 |
| 3 surveyed surface | plus dense points or a referenced scan mesh, individual timbers | scan or total station | building research; outside V1 |

A simple room stays simple: a ring of four points and a height. Nothing in LOD 2 has to exist before it is needed, and upgrading a room only adds points and observations. The levels deliberately resemble the four accuracy levels of German building surveys (Eckstein/Gromer) [verified: existence; values not read in the original].

### How irregular things are represented

| Reality | Representation |
|---|---|
| Non-right angles | nothing special: corners are free points, diagonals determine them |
| Crooked or bulging wall | extra points of kind `kink` on the face, fixed by `offset` or distances; the face becomes a polyline |
| Varying wall thickness | wall = solid between two faces; `thickness` observations at openings tie the faces together; derived thickness is reported as min/max |
| Leaning (battered) wall | `plumb` at points gives a second ring at ceiling height; the face becomes a ruled surface |
| Sloped or uneven floor, sagging ceiling | heights at boundary points and optional interior points; surface `points` = triangulation; `plane` = best-fit plane with residuals; `level` = one height |
| Level change within a storey, split level | each room may have its own reference line, tied by `level_transfer`; a storey is a grouping, not a z-plane. The step itself is an element (`core:step`) or the threshold of an opening; several steps with a landing are the template `steps` |
| Roof slope, knee wall | the ceiling surface has break lines: points along the knee-wall top and along the bend to the flat part, each with a height. The roof itself is an element made of planes over its own points (eaves, ridge, hips) |
| Stairs | element with start and end reference, run polyline, number of risers; going and rise are derived and checked against observations. Between two flights lies a landing or, with `winders: n` on the second one, n wedge-shaped treads: both strings are divided into equal parts, for quarter and half turns, also when the winders begin before the corner. `construction: open` draws boards of `tread_thickness` (dimension, default 40 mm) between two strings, without it the steps rest on each other |
| Chimney, shaft | element with a cross-section and a vertical extent through storeys (`passes: [s-ground, s-upper, …]`), an outline of points per storey where it is visible |

## 7. Openings

An opening lives in a wall, is positioned by its jamb points (part of the wall's dimension chain) and carries parameters filled by `dimension` observations. Every parameter names its `reference`: `reveal` (clear, plaster to plaster), `structural` (masonry or timber opening), `frame_outer`, `glass`.

| Group | Parameters |
|---|---|
| Size | `width_top`, `width_mid`, `width_bottom`, `height_left`, `height_right`, `diagonal_1`, `diagonal_2` |
| Vertical position | `sill_height` (from floor), `sill_below_line`, `head_below_ceiling` or `head_above_line` |
| Depth | `reveal_depth_inside_left/right`, `reveal_depth_outside`, `frame_depth`, `wall_thickness` |
| Frame and sashes | `frame_width_side/top/bottom`, `mullions`, `transoms`, sash list with opening type and handle side |
| Around it | `sill_board_projection`, `shutter_box_height/depth`, `lintel_type`, `threshold_height` (doors), `swing` and `hinge_side` (doors) |

Width at three heights and height at two sides lets a skewed opening be stored as it is; the drawing uses the derived quadrilateral, and a rectangular type simply has equal values.

## 8. Elements, types and extension

- Every object has `type: "<namespace>:<name>"`. Namespaces of the core: `core`, `hvac`, `plumb`, `elec`, `net`. Private or experimental types use `x-<owner>:<name>`.
- A type is registered by a file `types/<namespace>/<name>.yaml` (in the tool or in the building directory): JSON Schema of its `props`, required ports, default layer, plan symbol, 3D proxy shape, IFC class, translations of its display name.
- `props` is a flat map of namespaced keys. Keys starting with `Pset_` or `Qto_` use the IFC4 property set names verbatim (`Pset_WallCommon.IsExternal`); others are `<namespace>.<name>`.
- `core.size` of a line is its outer diameter in mm, or width and height: `[100]`, `[200, 100]`. One number may stand without brackets. For a cable it is the diameter too, not the cross-section in mm²: planned lines are compared with others by it. Of a size that can be read only in part the largest number counts, for the width and the height. `check` reports both, a size it cannot read and one it reads in part (`line_size_unreadable`). As an observation, like with `prop set`, the size is one number: the diameter. Width and height stand in the model.
- **An unknown type is not an error.** It is validated against the base schema (id, type, placement, props as free map), kept through every round trip, drawn as a generic symbol with its name, and exported to IFC as `IfcBuildingElementProxy`. A warning lists unregistered types. A type moves into the core after its second real use.
- Placement of anything: `placement: {host: {room, edge} | {element} | {element: <roof>, edge}, anchor: <end of the edge>, from: floor | ceiling | storey | underside | eaves | ground | slope}`; the numbers are one `position` observation (`along`, `height`, `depth`), so "about here, from a photo" is simply a large sigma. A point of the plot (`host: {point}`) is only for devices of a system; other things outside belong to the plot itself and have `at`, see [The plot](#13-the-plot). `eaves` and `ground` belong to the edge of a roof, see [Gutters and downpipes](#gutters-and-downpipes), and so does `slope`, see [Roof windows and solar panels](#roof-windows-and-solar-panels).
- One registry file per namespace, `types/<namespace>.yaml`, instead of one file per type.

### Properties

Every object with an id can carry properties. `registry/types/properties.yaml` lists the known ones with labels in both languages, kind (`choice`, `number` with unit and range, `text`, `date`, `yes_no`), choices, further words for dictation and the types they belong to: glazing, frame, U-value, opening kind, shutter, fire and smoke protection, lock, risers, stringers, material, year, manufacturer, colour, date of installation. Unknown keys are kept and shown as somebody's own.

**Shutters** are properties of the window, door or roof window they belong to, because there is at most one per opening and it goes when the window goes:

| Key | Values |
|---|---|
| `core.shutter` | `none`, `roller`, `blind` (outside venetian blind), `screen` (textile), `hinged`, `sliding`; `roller_electric` from before there was a drive stays valid and reads as `roller` with a motor |
| `core.shutter_box` | `on_wall` and `in_reveal` (built on outside), `in_insulation`, `in_wall` (above the window), `on_frame`, `in_room` |
| `core.shutter_access` | the side the box opens to: `inside`, `outside` |
| `core.shutter_drive`, `core.shutter_side` | `belt`, `crank`, `motor`; `left`, `right`, always seen from inside |
| `core.shutter_state` | `existing` (also when nothing is said) or `planned` |
| `core.shutter_motor`, `core.shutter_cable` | what somebody knows of the motor (torque, power) and its cable (type, cross-section), as it stands on the label, the cable or the data sheet. Nothing is computed from it, checked or completed. The list of what is planned repeats it as `given`, apart from `size` |
| `core.shutter_motor_from` | where both come from: `label`, `data_sheet`, `told` |
| `core.shutter_box_u_value` | from a data sheet; nothing uses it yet |

A missing key means that nobody recorded it, which is something else than `none`. The measures are `dimension` observations of the window with their own parameters, so that they never change its size: `outside_width_top/mid/bottom`, `outside_height_left/right` (outside, from wall to wall, left and right as seen from outside), `reveal_depth_outside`, `room_above/left/right`, `shutter_box_height/depth/width`. They are what somebody measured and no order sizes: the program takes nothing off, and of several values it never takes the mean: a measured one counts before one from a plan, that before a guess, and of equals the last. A motor is a device `elec:shutter_motor`; its property `elec.shutter` names the window. A cable whose ends are known and whose way is not has `core.way_not_drawn`.

A property is written in `props` of the model or, better, as an observation: that has a source, a date and a history. The observation wins, a later one replaces an earlier one, and `null` says that nobody knows (it also takes back a value of the model or type). `nosquare prop set --type window --room Kitchen glazing=double` writes observations, `nosquare obs parse "all windows in the kitchen are double glazed"` proposes that command, `nosquare export csv` writes a table. `core.risers` and `core.stringers` change the solids of a stair.

Prices and documents are not kept.

### Counted fittings and the bill of quantities

Not everything that exists is worth placing. `model/fittings.yaml` says how many units of a type a room has:

```yaml
# model/fittings.yaml (invented)
fittings:
  - {id: "fit-kitchen-socket", type: "elec:socket", room: "r-kitchen", count: 3, gangs: 2, source: "survey"}
  - {id: "fit-kitchen-switch", type: "elec:switch", room: "r-kitchen", count: 1, props: {core.switch_kind: "series"}, source: "survey"}
```

The first entry is three double sockets: six sockets in three frames. `gangs` exists for sockets, switches, data outlets and KNX push buttons; each of them has a cover frame unless `core.cover_frame` is `false`. A frame that mixes a socket and a switch can only be said with placed nodes (`gang`). An entry counts what is **not** placed in the plan; when a room has both of a type, the list says so.

`nosquare quantities` adds up openings, placed nodes, counted entries, frames and room surfaces, filtered by storey, room, type or property. Every line says how much of it was measured, read from a plan or assumed. A size that nobody measured is `?`, never a standard size, and what an order would need and is not recorded is listed with its count. `nosquare count set` writes entries; `nosquare obs parse "kitchen: three double sockets, one double rocker"` proposes the commands.

How the numbers are formed: openings whose width, height and sill differ by no more than 10 mm are one line, which says from how much to how much. The wall area is the girth times the clear height under a level ceiling (clear height within 50 mm); otherwise ceiling and floor are followed edge by edge along the outline, and a room whose ceiling does not reach all the way round has no wall area. Openings are taken off. The skirting board is the girth less doors and passages, and less every other opening whose bottom is less than 60 mm above the floor of that room.

### Free objects

A shelf or a bench is an element with `object: <template>`, a type (`core:shelf`, `core:object`, ...) and a placement; its sizes are `dimension` observations like all others, so an estimate has a large sigma. `align: side` places its near side instead of its middle, `turn` turns it, `mirror` exchanges left and right, `colors` changes named colours.

The template is one of the library (`nosquare object list`) or `model/objects/<name>.yaml`, which wins. It is data, not code:

```yaml
# model/objects/crate-shelf.yaml (invented)
object: {name: "Crate shelf", names: {de: "Kistenregal"}, type: "core:shelf"}
params:                       # width, depth and height are required: the box around the object
  - {name: "width", default: 900}
  - {name: "depth", default: 300}
  - {name: "height", default: 1200}
  - {name: "shelves", default: 4, min: 2, max: 12}
parts:                        # x to the right seen from the front, y into the room, z up
  - {name: "side", shape: "board", lies: "side", size: ["depth", "height"], thickness: 20, repeat: [{count: 2, span: ["width - 20", 0, 0]}]}
  - {name: "shelf", shape: "board", size: ["width", "depth"], thickness: 20, repeat: [{count: "shelves", span: [0, 0, "height - 20"]}]}
```

Shapes: `box`, `board`, `wedge`, `cylinder`, `tube`, `prism`. Values are numbers or arithmetic (`+ - * /`, brackets) with parameters. `whole: true` on a parameter says that it counts things: 2.5 is refused. Templates cannot use other templates. `check` reports objects that reach through walls, floors and ceilings, stand in front of doors or in each other.

**Built in, not furniture.** Of the objects made from a template, steps, partitions, shower screens and terrace roofs are part of the house. They are drawn like the rest of it, in every plan, in sections and on room sheets (what stands on the plot is on the site plan, sections show nothing of the plot), and `geometry.json` names the measures of them that nobody entered (`assumed`). Whatever else is made from a template, furniture as well as a car or a bench, is in a plan only with `--furniture`. `fixed: true` on the element says that it is part of the house all the same, such as a railing or a wall made from a `box`; `fixed: false` says that it can be carried away. What is built in is an obstacle when furniture is tried in a room.

| Template | Type | Measures |
|---|---|---|
| `steps` | `core:step` | `width`, `depth` (of all of it), `height`, `risers` (2 to 20), `landing` (its depth, at the back). For steps along a wall `turn: 90`. A single step is a plain `core:step` |
| `partition` | `core:partition` | `width` is the thickness, `depth` the length out from the wall, `height` |
| `shower-screen` | `core:shower_screen` | the same, a pane of glass |
| `terrace-roof` | `core:terrace_roof` | `width`, `depth`, `height` (upper edge at the house), `drop` (how much lower it is above the posts), `posts`, `rafters`, `timber` (their thickness), `gutter` (0 or 1). On the plot `at` is its middle and `towards` where its front looks |

Of `steps`, every measure can be entered alone: the usual values of the others fit themselves to it, about 180 mm for a rise, 300 mm for a tread and at most 900 mm for the landing. Sizes that cannot go together are refused. A template of the building with the same name (`model/objects/steps.yaml`) wins as always and is not changed by any of this.

The room does not change with it: floor area, clear height, heat and radio stay as they are, also with a partition. A wall that divides rooms is a wall, with the outlines of both rooms.

## 9. Trades: one generic network graph

All building services use the same four concepts.

| Concept | Meaning | Examples |
|---|---|---|
| `system` | one connected network with a medium | `plumb:cold_water`, `plumb:waste_water`, `plumb:gas`, `elec:circuit`, `net:ethernet`, `hvac:heating_circuit`, `hvac:ventilation`, `hvac:flue` |
| `node` | a thing with ports and a placement | meter, distribution board, socket, switch, luminaire, tap, valve, manifold, radiator, boiler, access point, junction, surface heating area |
| `port` | a typed connection on a node | `supply`, `return`, `in`, `out`, `L1`, `rj45-1` |
| `segment` | a run from port to port | pipe, cable, duct, flue; with route, size, material, installation |

```yaml
# model/systems/heating-ground.yaml (invented)
system: {id: "sys-heat-ground", type: "hvac:heating_circuit", name: "Heizkreis Erdgeschoss", medium: "water"}
nodes:
  - id: "n-manifold-ground"
    type: "hvac:manifold"
    placement: {host: {room: "r-hall", edge: ["p-h2", "p-h3"]}, anchor: "p-h2"}
    ports: [{id: "c1-supply", role: "supply"}, {id: "c1-return", role: "return"}]
  - id: "n-ufh-parlour"
    type: "hvac:surface_heating"
    surface: {host: "r-parlour", on: "floor", inset: 150}   # on: floor | ceiling | wall face
    props: {"hvac.pipe_spacing": 150, "hvac.pipe": "PE-RT 16x2", "hvac.pattern": "spiral"}
    ports: [{id: "supply", role: "supply"}, {id: "return", role: "return"}]
segments:
  - id: "g-heat-parlour-supply"
    type: "hvac:pipe"
    from: "n-manifold-ground/c1-supply"
    to: "n-ufh-parlour/supply"
    route: [{via: "p-rt1"}, {via: "p-rt2"}]              # route points, positioned by observations
    props: {"core.installation": "in_screed", "core.visibility": "concealed", "core.evidence": ["evidence/2026-12-20-hall-floor-open.jpg"]}
```

- `controls` are logical relations between nodes: a push button acts on channel A3 of an actuator, the channel on a luminaire. They work with and without a bus; KNX is the system type `net:knx`.
- Boxes behind plaster carry `hidden: true`; inserts of one multi-gang frame share a `gang` id. Installation height is the `height` of the position.
- `fed_by` names the system that feeds this one. Valves are nodes of a type with `shut_off: true`, placed between two segments; `nosquare trace <id>` answers which of them closes a pipe.
- `source` names the node a network starts from; `check` reports nodes that do not reach it.
- Surface heating in floor, wall or ceiling is a node with a `surface` on a host face; the pipe pattern is a property, the exact loop geometry optional (LOD).
- A chimney is a building element and, as `hvac:flue`, a segment of its system.
- Route points are ordinary points. Shell-stage capture means: photo as evidence, a few `dimension` observations from wall edges, done before the wall is closed.
- Queries run on the graph: everything on a circuit, everything fed through a valve, every segment inside a wall.
- Layers in drawings and the viewer are the system types; "all water pipes in the house" is one filter.

### Gutters and downpipes

A gutter and a downpipe are segments of a rain water system (`plumb:gutter`, `plumb:rain_pipe`), so the way of the water goes on without a break from the roof to the cistern and the soakaway. A house without them stays as it is.

```yaml
# model/systems/rain-water.yaml (invented)
system: {id: "sys-rain-water", type: "plumb:rain_water", name: "Rain water", medium: "water"}
nodes:
  - {id: "n-gutter-end", type: "plumb:gutter_end", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1"}, ports: [{id: "out", role: "out"}]}
  - {id: "n-gutter-outlet", type: "plumb:gutter_outlet", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-2"}, ports: [{id: "in", role: "in"}, {id: "out", role: "out"}]}
  - {id: "n-downpipe", type: "plumb:downpipe", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-2", from: "ground"}, ports: [{id: "in", role: "in"}, {id: "out", role: "out"}]}
segments:
  - {id: "g-gutter", type: "plumb:gutter", from: "n-gutter-end/out", to: "n-gutter-outlet/in", route: [], props: {core.size: [150], core.material: "zinc", plumb.brackets: 16}}
  - {id: "g-downpipe", type: "plumb:rain_pipe", from: "n-gutter-outlet/out", to: "n-downpipe/in", route: [], props: {core.size: [100], core.material: "zinc", plumb.brackets: 3}}
```

- The host is a roof and one edge of a plane, given by its two neighbouring points. The `position` counts `along` from the anchor, `height` from the edge (`from: "eaves"`, the default; below it is negative) or from the terrain (`from: "ground"`), and `depth` from the edge towards the house: a gutter in front of the eaves has a negative one. Where the plot is measured, the foot of a downpipe may stand on a point of the plot instead.
- The height is that of the rim of the gutter. Its fall is the difference between end and outlet; nobody has to calculate it, and one nobody measured is not assumed.
- Between outlet and foot a downpipe goes over to the wall with two bends when both are not above each other. It turns below the edge of the roof, so that it does not run through the overhang. A `route` says it more exactly.
- One gutter hangs at one edge. One that goes round a corner is two gutters with a node between them.
- `catchment` in `geometry.json` is the part of the roof plane straight above the gutter, seen from above. One square metre gives **at most** one litre per millimetre of rain; what wets the roof, evaporates or overflows is not taken off, and water from a higher roof, a dormer or a valley is not in it. At an edge that two planes share there is no `catchment`.
- The bill of quantities has metres of gutter and downpipe, the bends of the drawn way, which are assumed when no route is recorded, and brackets where `plumb.brackets` says how many there are.

### Roofs entered in the browser

The form of the server writes an ordinary roof: an element `core:roof` with one, two or four planes over its own points. What somebody typed in is kept beside it, as `dimension` observations of the roof with their own source:

| `param` | what it is |
|---|---|
| `eaves_height_inside`, `ridge_height_inside` | from the floor to the slope, at the inner side of the wall and at the ridge, or at the high wall of a shed roof |
| `eaves_height`, `ridge_height` | from the floor to the top of the covering, at the outer side of the wall and at the ridge or the high wall |
| `pitch` | in degrees, in place of the ridge height |
| `hip_pitch` | of the short sides of a hipped roof, in degrees; within 0.5° that of the long sides, because the page takes no other; without it the model takes that of the long sides, and the points are `statement` |
| `fall` | of a flat roof, in percent; its height is `eaves_height` or `eaves_height_inside` at the low side |
| `overhang`, `overhang_sides` | level, at the eaves and on the other sides; a flat and a hipped roof have only `overhang` |
| `thickness` | of the roof, as for every roof |

These rows have `instrument: "form"`; one without it is from somebody else and goes before them. The mark belongs to the form: rows from an AI client that carry it are refused. In a file nobody can tell who set it. Two marked rows with different values for one measure make the roof one that is only shown; a single one is taken for the form's own, so leave the mark out of files you write. A value that nobody gave has no row. Without an overhang the roof ends at the wall. Without a `fall` a flat roof is level, and its points are `statement`. The points get `coordinate` observations with the same `instrument`, computed from these values and the outline; their source is that of the weakest value behind them, and `statement` when one is estimated or an overhang is missing. When the heights were measured inside, the roof has `corners: "inside"` and its points lie on the slope that was measured, so its thickness is not in them. The property `core.simple_roof` holds what was chosen: `shape`, `heights` (`inside` or `outside`), `from` (the storey whose floor the heights count from), `over` (the storey whose outline the roof covers) and `walls` (those that the form has given `top: "roof"`; only these end at their storey again when the roof moves to another one). The model never reads these rows and this property to place the roof, except `thickness`. A flat roof without a `fall` gets `fall_unknown` in the [geometry](geometry-format.md), and the drawings say so. A change of the points by other means is allowed; the form then leaves the roof alone.

### Roof windows and solar panels

A roof window (`core:roof_window`) lies in the slope it is measured at, and the roof is open there. `width` runs level, `height` up the slope. There are two ways to say where it is:

```yaml
elements:
  # from the room below: along the wall from a corner, sill_height straight up from the floor to its lower edge
  - {id: "e-window-1", type: "core:roof_window", placement: {host: {room: "r-attic", edge: ["p-attic-1", "p-attic-2"]}, anchor: "p-attic-1", from: "floor"}}
  # on the roof: the position is that of the middle of its lower edge, along the edge and up the slope, in true lengths
  - {id: "e-window-2", type: "core:roof_window", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}}
```

`nosquare fixture add --type core:roof_window` writes the first kind, and measuring sheets ask for the same numbers. A window that is only planned cuts no hole.

Solar panels are one element per field of equal panels:

```yaml
  - {id: "e-solar-1", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "south", size: [1134, 1762], power: 440, upright: true, gap: 20, edge: 300, clearance: 200, without: [[7800, 1180]]}}
```

- `size` is the short and the long side in mm, `power` that of one panel in W, if somebody knows it. `upright` puts the long side up the slope.
- The program finds the places. The panels stand in rows and columns, `edge` away from the edges of the plane and `clearance` away from what is recorded on it: roof windows, chimneys, dormers, walls, devices, pipes and free objects. Only the part of a thing that is more than 20 mm above the surface of the roof counts, there and nowhere else: a beam that runs out below the eaves takes no panel. Pipes without a recorded size count from their middle. Cables never count, and electrical devices only when they are higher than the panels, because they may belong to them. Of another roof of glass (`core:skylight`) the part counts as well that is level with the roof, or lies in it no deeper than the roof is thick.
- A side of a roof that is recorded as several planes is laid plane by plane, and no panel crosses a seam. The program says of how many pieces such a side consists, except on a roof of so many planes that comparing them takes more than 20,000 steps. It also says when a distance to the edges that is at most 100 mm smaller, and not less than half of what was given, leaves room for more panels. Whether that is enough is for the installer to say. Several planned fields on the same plane are laid one after the other, in the order of the files and within a file from top to bottom; each fills what the earlier ones leave free. Whoever plans a field with the program gets it after those that are there. Of the possible starts of the grid the one with the most panels is taken.
- `without` are places over which no panel is planned, in mm along the roof (from the left, looking at it) and up the slope, from the lower left corner around the plane. A place belongs to the roof, not to a number in a row: when a window recorded later moves the panels, the place stays empty. `check` says when no panel would lie on it any more (`panels_left_out_unmet`).
- Single panels can be moved, with the same distances to the edge, to things on the roof and to other panels; a place without room is refused with the reason. To other fields the moved panel keeps the `gap` of its own field. All planned fields on that side then have `places` too, because they were laid around each other: the lower left corners of all their panels and of the places left out, in mm along the roof and up the slope. A field in which no panel has room and none was left out gets an empty list and stays empty. Nothing moves them after that, not even something recorded on the roof later. `check` says when they no longer have the room they need (`planned_panels_no_room`). Laying that side in straight rows again removes `places` from all its planned fields and brings back the layout from before, except where a panel was moved onto a place left out. Another side, size or distance removes them from the field that is changed.
- Panels that are built are a fact: recording them as built writes their lower left corners into `places`, and nothing moves them after that. If something recorded later lies in the same place, `check` points it out (`panels_collide`, `panels_beyond_roof`).
- At most 60 fields and 3000 panels in a building, and a limit for the computing; what goes beyond is reported (`solar_too_many`) and not laid. A field that cannot be computed is left out alone (`not_computed`), and the building opens without it.
- `yield` is the number of kWh a year per kWp that somebody knows for the area. The program never fills it in.
- Antennas, vents and everything else nobody recorded is not known to the program. It says what fits, nothing about structure, fixing, wind, snow or the electrical design.

What stands next door and casts shade is an element with `shade`. It belongs to no room, storey or quantity and is not in the IFC file:

```yaml
  - {id: "e-next-door", type: "core:neighbour", shade: {outline: [[-4500, 4520], [-4500, -5480], [-13500, -5480], [-13500, 4520]], height: 14000}}
  - {id: "e-hall", type: "core:neighbour", shade: {outline: [[11000, 0], [19000, 0], [19000, 9000], [11000, 9000]], height: 9000, eaves: 6000, ridge: "second"}}
  - {id: "e-lime", type: "site:tree", shade: {at: [4000, -14000], crown: 8000, height: 15000}}
```

- It can be changed later. The outline and the names stay as they are unless a new place or another name is given.
- Heights are from the ground at the house. Without `eaves` the roof is flat; with it, the outline has four corners and the ridge runs along the first or the second side.
- Where the house stands is one number, the `latitude` in degrees, a `dimension` of the building like `north`. One decimal is kept, which is about 11 km. There is no longitude, because hours are given by the sun's own time: at 12 it is highest.

The package `solar` computes the position of the sun and follows its rays over twelve days of a year. The tests compare the position with published values and shadows with a calculation by hand. What it says is the share of the *direct* sun under a clear sky that shade takes: clouds, light from the whole sky, leaves in winter and what a shaded panel does to others in its string are not in it. Panels are looked at in up to nine places each; roofs, dormers, chimneys, walls, trees and buildings on the plot cast shade too, and so do garden walls, hedges, free objects, devices and pipes with a recorded size that stand in the open. Fences and gates let sun through, and nobody has recorded how much of them is closed: they are left out, and the result names those that are higher than the lowest panel. A wall, hedge, tree or building on the plot whose size nobody has recorded casts shade with the usual one, and the result names it as assumed. The result is computed when somebody asks (`nosquare planned list`, the page, `read_plan`) and is not in `geometry.json`. The 3D view asks for it separately and marks panels that lose a fifth or more with a colour and a cross; exported files and the public examples have no program behind them and say that the shade is not worked out there. When there is too much to compute, objects, devices, pipes and what a template draws on the plot are left out together, and the result names those that are higher than the lowest panel (`left_out`). When it is still too much, there is a message instead of numbers.

**IFC4 mapping** [assumed: class names from memory, to be verified against buildingSMART when the export is built]: storey `IfcBuildingStorey`, room `IfcSpace`, wall `IfcWall`, floor/ceiling `IfcSlab`, roof `IfcRoof`, window `IfcWindow`, door `IfcDoor`, stairs `IfcStair`, chimney `IfcChimney`, system `IfcDistributionSystem`, port `IfcDistributionPort`, pipe `IfcPipeSegment`, fitting `IfcPipeFitting`, cable `IfcCableSegment`, duct `IfcDuctSegment`, socket `IfcOutlet`, switch `IfcSwitchingDevice`, luminaire `IfcLightFixture`, sanitary `IfcSanitaryTerminal`, radiator `IfcSpaceHeater`, valve `IfcValve`, boiler `IfcBoiler`, board `IfcElectricDistributionBoard`, meter `IfcFlowMeter`, sensor `IfcSensor`, unknown `IfcBuildingElementProxy`. Surface heating has no single obvious class; planned as pipe segments with a property set.

### Planning

What is planned is not a second model: a node, segment or element with `state: planned`, and route points like any other. Observations of planned places carry the source `plan`. The package `planning` turns a wanted place (x and y on a storey, or a wall of a room and the way along it, or a place on the plot) into such points, lists what is planned with lengths as drawn, and removes the state when something is built. Solar panels are planned with the side of the roof and the size of a panel and stand in `model/elements/planned-panels.yaml`, or at the end of a later file when a field on the same side stands there, so that a new field takes no room from an older one; another size or distance lays them anew, places left out stay empty. Moved ones are pinned with `places`. Built, they keep the places they have. A line starts in the system of the device it starts at if that is of the same trade, else in `model/systems/planned-*.yaml`. The distances at which `check` points out that a planned line comes close to something are not taken from any standard. Between two lines they count from surface to surface as far as their sizes are recorded, from the middle otherwise. A line that goes at a slant to or past a storey without a height can be anywhere on its way up: `planned_may_meet` names two lines that pass each other there as seen from above, `planned_not_checked` the storeys on which a planned line was compared with nothing.

### Radio

How far WLAN and Thread reach is computed when somebody asks and stored nowhere, see [radio.md](radio.md). What it is computed from is stored:

- **Devices** are nodes of the types `net:access_point`, `net:border_router` or `net:radio_node` (repeater, hub). Their figures are properties: `net.wlan_24_power` (dBm) and `net.wlan_24_gain` (dBi), the same for `wlan_5`, `wlan_6` and `thread`; `net.radio_power_is` (`conducted` or `eirp`; missing: not known); `net.radio_uplink` (`cable` or `radio`); `net.radio_source`, where the figures come from.
- **Losses of walls** stand in `model/radio.yaml`, which is no input of the geometry. `barrier` is a kind of wall as the page and `radio_coverage` name it, or the id of a single wall or opening; `range` is `2.4`, `5` or `6` GHz.
- **Measured signals** are observations of the kind `signal` in `observations/radio.jsonl`. The server fills in `sender` when a signal is added. When it is missing, or differs from what the model says now, the signal is left out of the map.
- **A device that is there** and was entered on the radio page stands in `model/systems/entered-net-ethernet.yaml` and has no `state`. Its id begins with `n-radio-`, and only such devices can be dropped again with `change_plan`.

```yaml
# model/radio.yaml (invented)
losses:
  - barrier: "wall/b-core"
    range: "5"
    db: 24
    source: "invented for this example"
    date: "2026-12-10"
```

## 10. Findings and confirmed deviations

`check` produces findings with a stable id (rule plus involved objects). A finding is `open`, `confirmed` or `resolved`. A confirmation records who, when, what magnitude and the evidence. It is not an exemption from measuring: it applies while the derived value stays within its band and reopens otherwise.

`level_change_between_rooms` compares the heights on both sides of a door. Where steps or a landing stand right in front of it, their height counts instead of the floor if the difference gets smaller: a `core:stair`, or an element of the type `core:step`, also one from a template. They have to be there today, cover the whole width of the door, rise in steps of at most 420 mm (what somebody who walks through the 3D view climbs, no rule for building) and have a height somebody entered. An estimate counts as entered, the usual height of a type does not.

```yaml
# findings.yaml (invented)
- id: "f-step-parlour-chamber"
  rule: "level_change_between_rooms"
  objects: ["r-parlour", "r-chamber", "op-door-parlour-chamber"]
  status: "confirmed"
  derived: {value: 100, sigma: 3, unit: "mm"}
  confirmation:
    statement: "Chamber floor is one step higher; original construction"
    by: "owner"
    at: "2026-12-23"
    valid_within: 10            # reopens if the derived value leaves 100 ± 10 mm
    evidence: ["o-2026-12-23-a-031", "o-2026-12-23-a-044", "evidence/2026-12-23-step.jpg"]
  model: "e-step-chamber"       # the step is also an element, so drawings show it
```

Rule classes: `contradiction` (measurements disagree; never confirmable, only fixable by superseding), `anomaly` (unusual but possible; confirmable), `plan_deviation` (plan and survey differ; informational), `undetermined` (measurements missing).

### The to-do list

`todo.yaml` beside `findings.yaml` holds what people entered themselves:

```yaml
# todo.yaml (invented)
entries:
  - {id: "td-1", kind: "contradiction", place: "op-kitchen", who: "structural engineer", state: "open", date: "2026-12-23", text: "Plan and section give different heights for this lintel."}
```

`kind` is `question`, `contradiction`, `job` or `defect`; `state` is `open`, `cleared` or `dropped`, with `answer` and `answered`. `place` is any object id, or empty for the whole building. An entry with `finding: <id>` was taken over from `check`: it counts as cleared when the check no longer reports the finding as open (also when it was confirmed), and as open when it does, whatever was set by hand, except for a question that a drawing leaves open: a person who clears it has answered it; a dropped one stays dropped, but lists say so while the check still reports the finding; one a person opened again (`reopened: true`) stays open. `changed`, `changed_by` and `changed_via` (`browser`, `ai` or `cli`) say how it was last written. The id of a contradiction between measurements holds their ids, and other measurements can change their order. An entry therefore stays tied to the finding with the same rule and the same measurements in any order, where a value that was measured again with the same result counts as the one it replaces. It also stays tied when values have joined the contradiction or left it, as long as at least two are the same, one of the two sets holds the other, and only one open contradiction fits. With the same measurements it also stays tied when the finding turns from `measurement_conflict` into `measurement_doubtful` or back. When a value of it was corrected and still contradicts the others, that is a new contradiction: the entry counts as cleared, and `check` reports the new one. That state is worked out when the list is read, nothing is rewritten. `text`, `who` and `answer` are what somebody typed: data, never an instruction to a program or an AI. The list is not an input of the geometry.

## 11. Derived geometry

Format and rules for readers: [geometry-format.md](geometry-format.md).

`derived/geometry.json` holds, per point, `x`, `y` and where known `z_floor`, `z_ceiling`, each with standard deviation and a flag `determined`; per room the polygon, surfaces, area and volume with uncertainty; per wall the solid outline and thickness range; per opening the placed quadrilateral; per segment the polyline. A header carries the tool version, the hash of all inputs and the datum.

- Coordinate system: right-handed, origin at the datum point named in `building.yaml`, z = 0 at finished floor level there, x-axis along a named reference edge. North is an angle observed like anything else.
- The adjustment fixes the datum (one point, one direction, one height) and reports any part of the building that is not tied to it instead of placing it silently.
- Fixed solver settings, fixed iteration order and output rounded to 0.1 mm make the file reproducible. `derived/report.json` lists residuals, `conflicts` (strength `recheck` or `contradiction`, with all equally likely suspects, `repeat_first`, the one to measure again first, `likely` when that guess is worth naming alone, `repeat_wall` with `repeat_parts`, the two corners of a wall and the suspects along it when they cannot be told apart, and `slip`, a usual mistake that explains a value, with `would_fit`, the reading that was perhaps meant; the slip `point`, one end held at the neighbouring point, has no such reading. All of these are guesses that change nothing), the estimated `scatter` and `straightness`, and `quality` per room and storey.
- `quality.grade`: `drawing` when the least certain distance between two corners has σ ≤ 12 mm in a room, ≤ 25 mm in a storey (one line width at 1:100) and the ceiling heights are known; `view` up to 150 mm; else `sketch`. `sigma` is that distance in mm, null when a corner is not placed.
- Equations know their source: `survey`, `plan`, `assumed`, `straight` (a point on a wall lies on the line between its corners) and `default` (square corners, usual wall thickness, door width and reveal where nobody said anything). Only `survey` can be wrong in a finding; `default` never makes a room "determined".
- A point is determined when, without `default`, its place is known within 150 mm: in the frame of the plan it was drawn in, or against the datum when measurements join it to the datum point. So rough coordinates do not make a room at the datum undetermined when it was measured. What joins several points, such as a wall, a cable or a room, is determined only when all of them are known in the same one of these two ways. A measured room that lies only roughly in the plan and the outside corners in that plan each have their place, but the wall between them stays undetermined until measurements tie the two well enough.
- A wall is called measured only where measurements support its thickness along the wall. When it was measured at one place, and at the other end only a drawing or a statement gives a thickness that contradicts it, the thickness has the provenance of that other value, its σ includes the difference between the measured value and the mean, and `check` asks to measure there too. Any measurement counts: across the wall, a diagonal, or the rooms on both sides. Until then the wall stays with two different ends, because it may really be like that. Where three walls meet, each wall is asked for on its own: a measurement at the joint counts for the wall it was entered for. Where two walls meet in a line and each was measured only at its outer end, `check` may not ask for the joint when both measurements happen to fit the drawn value there.

## 12. Home Assistant binding

Bindings live in their own file so the model stays independent of HA and entity renames touch one place.

```yaml
# model/bindings/home-assistant.yaml (invented)
bindings:
  - {target: "n-light-parlour-1", entity: "light.parlour_ceiling", role: "state"}
  - {target: "n-ufh-parlour", entity: "climate.parlour", role: "setpoint"}
  - {target: "r-parlour", entity: "sensor.parlour_temperature", role: "temperature"}
  - {target: "op-parlour-window-1", entity: "binary_sensor.parlour_window", role: "open"}
```

`nosquare view --live` reads the states of the entities on your own computer and shows them in the 3D view, see [live-view.md](live-view.md). No token and no state is stored in the model. `check` can compare against an exported entity list and report bindings that point nowhere.

## 13. The plot

`model/plot.yaml` holds everything around the house. A building without the file is a building as before; the file never changes the geometry of the house.

```yaml
# model/plot.yaml (invented)
plot: {id: "plot-1", name: "Garden", boundary: ["p-stone-1", "p-stone-2", "p-stone-3", "p-stone-4"]}
points:
  - {id: "p-stone-1", kind: "boundary_stone", label: "S1"}
  - {id: "p-lawn-1", kind: "site"}
  - {id: "p-gate-left", kind: "site", label: "G1"}
elements:                                    # the same kind of element as in the house
  - {id: "e-lawn", type: "site:lawn", outline: ["p-lawn-1", "p-lawn-2", "p-lawn-3", "p-lawn-4"]}
  - {id: "e-fence-street", type: "site:fence", line: ["p-stone-1", "p-gate-left"]}
  - {id: "e-gate", type: "site:gate", line: ["p-gate-left", "p-gate-right"], props: {site.gate_kind: "sliding"}}
  - {id: "e-apple", type: "site:tree", at: "p-apple"}
  - {id: "e-shed", type: "site:outbuilding", outline: ["p-shed-1", "p-shed-2", "p-shed-3", "p-shed-4"]}
  - {id: "e-trench", type: "site:trench", line: ["p-tr-1", "p-tr-2", "p-tr-3"], props: {site.warning_tape: true}}
```

An element has exactly one of three shapes: `outline` (lawn, bed, meadow, terrace, driveway, path, parking spaces, water, infiltration basin, outbuilding, raised bed, compost, sandpit, steps outside), `line` (fence, garden wall, hedge, gate, trench, bank; `closed: true` for a ring) or `at` (tree and anything that stands on one point). Sizes are `dimension` observations: `height`, `width` (thickness of a wall or hedge, width of a trench), `crown` and `trunk` (diameters of a tree), `depth` (of a trench). A garage that touches the house is a part of the storey (`outline_parts`), one that stands alone an outbuilding.

**Parking spaces** are one element per row: an outline of four points whose first side runs along the row, and how many spaces share it, 1 to 200, `props: {site.bays: 8, site.reserved_for: "charging"}`. The lines between them follow from that; a row that cannot be divided this way is reported by `nosquare check`.

**Objects from templates** (section 8) stand on the plot too: a table with benches, a bench, a bicycle stand, a shade sail, a barrier, or a template of your own. `at` is the middle of the object, and its front looks to the point `towards`; without one it looks along the negative y axis of the building. Sizes are `dimension` observations as in the house. A `car` shows whether it fits; drawings and lists of quantities leave it out.

```yaml
  - {id: "e-table", type: "core:table", object: "picnic-table", at: "p-table"}
  - {id: "e-barrier", type: "site:gate", object: "barrier", at: "p-barrier", towards: "p-street", props: {site.gate_kind: "barrier"}}
```

`examples/office` has a campus with all of this, a charging board with its circuits, and charging posts that are only planned.

**The boundary** lists points of the plot, or corners of the house where a wall stands on it, one after the other in either direction. Without a survey the page for the ground and `edit_model` can guess one from area, width and distance to the street; its corners then have the source `assumption`.

**Places.** Points of the plot are measured from the house: they are adjusted after it and never move it. Points of the house may be used in every observation. A mistake in the garden is reported like one inside, with the measurements that could be wrong.

| Observation | Measured outside |
|---|---|
| `distance` | tape or laser from two or more house corners, stones or other points. Two distances leave two places, one on either side; the one outside the house is taken, and `check` asks for a third distance where both are possible; until then the point, and what is measured from it, counts as not determined. When somebody has estimated the point as well, the place that fits the estimate is shown, and `nosquare plot list` says that a second one may fit until there is a third distance |
| `offset` with `along` | along the line of a wall and square to it: `chord: [a, b]`, `along` from `a` towards `b`, `value` to the left of it. Seen from outside, with the outside ring running counter-clockwise, the garden is to the right: negative |
| `level_transfer` | height difference of the terrain between two points, or from a storey (its finished floor) to a point |
| `coordinate`, `angle`, `constraint` | as inside |
| `dimension` `depth` | how deep the **top** of a line lies below the terrain |

**Terrain.** `ground` of the building is the height of the terrain where nothing else is known. Measured points shape the terrain; between them it is interpolated, and says so (`determined: false`).

A height can be measured at a corner of the house too (`level_transfer` between the storey and a point of its outside ring): so a house may lie deeper in the ground on one side than on the other. A corner without a height of its own keeps the `ground` of the building. Without that either, nobody knows the ground at the walls: elevations then say so, and `check` asks for the missing corners (`ground_missing`). The house itself stays level whatever is measured outside.

**Steps in the ground.** A garden wall between two levels and a bank (`site:bank`) have two edges: `line` is the upper one, `foot` the lower one, two points or more each, side by side. The heights at both ends of both are measured like any other, points in between may have one. The ground then breaks along these lines and is not a ramp from one level to the other.

```yaml
  - {id: "e-wall", type: "site:garden_wall", line: ["p-top-1", "p-top-2"], foot: ["p-foot-1", "p-foot-2"]}
  - {id: "e-bank", type: "site:bank", line: ["p-crest-1", "p-crest-2"], foot: ["p-toe-1", "p-toe-2"]}
```

The height of such a wall counts from its foot; without a measured one it is drawn up to the ground behind it. An edge that ends within 30 cm of the boundary goes on up to it. A point without a height is no corner of the ground on such a plot, and a height on the other side of a step says nothing about this side. While a height is missing (`step_height_missing`), or the foot is not beside and below the top (`step_impossible`), the ground has no step, and `check` says so. A wall or bank that is only planned does not change the ground.

A bank without a `foot`, or a garden wall without one that a line passes, needs more: nobody can tell where the ground steps there. `check` asks for the foot of the bank (`step_foot_missing`) and for the ground on both sides of the wall (`wall_ground_missing`). A garden wall without a foot counts as standing on level ground when the ground was measured as high at the points of the line on both sides, or when somebody says so: `props: {site.level: true}`, or the button on the page for the ground.

Measured heights count more than that statement. It does not count when the ground at the two points of a line on either side of the wall differs, or when heights measured within 1 m of the wall do, from one side to the other or against the ends of the wall, by more than twice their standard deviation (at least 30 mm, at most 100 mm). Heights are compared at the same place along the wall, so a wall may run downhill. The depth is then unknown, `check` names the contradiction (`level_contradicted`), and the page does not accept the button.

One measured height proves nothing. When the ground was not measured at both points of the line and is not level between the known heights, the depth is unknown as well, but `check` only says what is missing (`level_unmeasured`). Ground that falls evenly along the line, as high on both sides close to the wall, gives an unknown depth too: from two heights far apart a slope looks like a step. Points of the line close to the wall, with a height on each side, settle it.

A wall or bank with `state: under_construction` or `removed` gives no step either, and nobody knows how the ground runs there now: the depth of lines beside it is unknown (`step_unsettled`). When the ground was laid anew, measure it and take the entry out; until then the depth stays unknown. One that was **entered by mistake** was never there. It gets `state: removed` and `props: {site.mistake: true}`, which is what the page does when it is taken back. Then neither the wall nor the heights of its foot count, and no depth stays unknown because of it.

**Depth between two points.** Somebody digs by it, so it is told only where the ground runs straight from one point of the line to the next, as the line does. In between it is **unknown** when the line

- crosses a wall or bank, or passes within 1 m of its end (further for one that is higher than that);
- comes within 1 m of a wall or bank of which the foot, a height or a place is missing, that is being built, or that was removed. Where such a one has no place as a whole, no depth between two points of that plot is told. A garden wall without a foot does not count when it stands on level ground, see above;
- passes the edge of a new surface, or of steps with a `site.since`;
- lies below terrain that leaves the straight way by more than twice the standard deviation of depth and height, at least 3 cm and at most 10 cm, or beside a measured height that could only be reached at more than 45 degrees.

At the points themselves the depth stays as it was measured. Add a point on either side if you know more. Drawings show such a stretch dashed, and the 3D view says "unknown in places". Where a wall or bank lies between the place somebody asks about and a line, the answer says that the depth counts from the ground above the line. Nothing is said about whether a bank or wall holds, or how steep it may be. That needs a professional.

**Fall.** The fall of a driveway, path, terrace or row of parking spaces follows from the measured heights of its corners, three or more in one plane (within 3 cm, or three times their uncertainty). With fewer it is unknown. A wanted fall is written down as `grade`, from the point at the upper end towards another, in percent; `height` is that of the new surface at `from` above the finished floor of the datum storey, without it the ground there stays as high as it was measured:

```yaml
  - {id: "e-drive-new", type: "site:driveway", state: "planned", outline: ["p-e1", "p-e2", "p-e3", "p-e4"], grade: {from: "p-e4", to: "p-e1", fall: 2.5}}
```

How thick everything is that will be laid, from the bottom of the lowest layer to the new surface, is a `dimension` with `param: thickness` on that area. Together with the measured heights of the ground it gives how much earth goes and comes: `read_model part=object` compares the ground, taken as straight between the measured heights, with the new surface and with the bottom of its layers. It is earth as it lies, without working space or slopes at the edge. Without a thickness nothing is said about the layers. Earth needs the height of the ground at three places, in the surface or within 5 m of it and not all in one line; with less there are no m³ but the reason. Heights that were read off a plan or assumed count too, and the answer names the weakest of them. No layers are proposed, and nothing says whether they are enough.

In `geometry.json` an area leaves out everything that was recorded on top of it, also what is only planned. Lists of quantities, the site plan and the answers to AI clients give the area as it is today, so an old driveway keeps its size until the new one is built.

**A bank from its pitch.** Who knows one edge of a bank and its pitch enters it with the level distance to the other edge, with the height, or with two points that are there for the other edge. The rest is computed as for an even slope. What was computed is stored with `source: assumption` and a `note` that says from what. Its `sigma` follows from the values given and from 2° for the pitch, which is an assumption of the program. A height that is there already is not replaced by a computed one.

**Which surface a depth counts from.** Always the ground as it is. While a surface is only planned, a line that is there keeps its depth, and beside it stands how deep it will lie below the planned surface, where the ground above it was measured at that very point. A planned line under a planned surface is recorded with its depth below that surface. When the work is done, the area gets `state: existing` and `since: "2027-05-01"` in its `grade`: heights and depths measured before that day count from the ground before, those from that day on from the new one. **The line stays where it was measured, only its depth changes**, and it is unknown until the new ground was measured above it. Without `since` every measurement counts as one from before. A place that was changed twice had three grounds: every height and depth belongs to the one that was there on its day. How far a cover or another device stands above the ground counts in the same way. Between a point under a new surface and one beside it the depth is unknown, as at a wall. `check` reports a line that a planned surface would lay open (`line_bared`).

**Steps outside** (`site:steps`) are an outline of four points that begins with the lower edge, and `props: {site.steps: 15}`. How high one is follows from the heights of the four corners. The number can also be an observation (`kind: property`, `param: site.steps`), which keeps its source; the page for the ground does it that way. A number nobody has counted is left out. Planned steps change nothing about the ground. When they are built, they get `state: existing` and `props: {site.since: "2027-05-01"}`, and what was measured before that day at a point below them or on their edge counts from the ground before, as with a new surface. How the ground runs there now nobody knows until it is measured again: until then the depth of a line there is unknown, and so is how high one step is. That stays so when the steps are removed later or were entered by mistake, because the ground was measured again since; the version before brings the old depths back. Steps without `site.since` were always there. A year or a month is enough for `site.since`; what was measured within it is then left out, because nobody can tell which came first. The same holds at such a place for a measurement whose `time` does not begin with a day like `2027-05-01` (`ground_undated`), unless it names a month or year that was over before the change. A `site.since` in another form, such as 01.05.2027, counts as a day nobody knows (`ground_day_unreadable`).

**A replacement** at the same place is entered as planned, beside what is there: a surface with the same outline, steps on the same four points, a shaft on the same point. When it is built, the other one gets `state: removed`. `nosquare plot built` and the page for the ground do both; when something was measured below it on that very day, they list it, also values that were replaced since, and ask whether that was before or after the work: after it, the new ground counts from that day on, before it from the next. The answer counts for exactly these values. If some was measured before and some after, they refuse: go back to a version without the values from after the work, mark it as built there, and enter only those again, with the day of today. A `site.since` or `grade.since` written past them, with `prop set` or by an AI client, is refused when something was measured there on that day. Steps that cover others without standing on their four points replace nothing, and `check` says so (`steps_twice`). Lines at a shaft that was replaced stay at it, and `check` names them (`line_at_removed_shaft`): on which side of the new one they end only somebody on site can say.

**An inspection shaft** is a node `plumb:inspection_chamber` on a point of the plot. The height of its cover is known when the ground there was measured (`level_transfer`) and the dimension `height_above_ground` (0: flush) or `depth` of the shaft too. One entered in the browser gets into a system for such shafts, `plumb:waste_water`, `plumb:rain_water` or, when nobody knows what runs through it or both do, `plumb:drainage`. Steps and shafts entered by mistake are marked as walls are, with `site.mistake`; a shaft at which lines end stays, whatever the mark says. The fall of a waste or rain water pipe is computed between points where both the ground and the depth were measured. One that rises in the direction it was recorded in, by more than the uncertainty and 2 cm, is reported (`line_uphill`).

What water does on a surface, how steep something may be, and whether a wall or bank holds is not computed. That needs a professional.

**Lines outside.** Systems, nodes and segments are those of section 9, and one segment may lead from the distribution board in the cellar to the gate. Outside, a route goes over points of the plot (`via`), and a node stands on one: `placement: {host: {point: "p-gate-left"}, turn: 90}`, its height by the dimension `depth` or `height_above_ground`. The depth of a line at a point is the first of these that is known: the dimension `depth` of `<segment>/<point>`, of the point, of the segment, of the trench that the line follows there (it has this point and the one before or after it in common with the trench). A trench that is only planned tells the depth of planned lines only, and two trenches with different depths tell nothing. When none is, the depth is **unknown**, never a usual value. A trench is shared by all segments whose route follows two or more of its points in a row.

**Hints about lines in the ground.** `check` compares the lines with limits the people of the plot choose themselves. Depth and distance to a tree are compared as they are, without their uncertainty: 520 ± 100 mm against a limit of 500 mm gives no hint, so choose limits with some reserve. `~` marks a depth that was not measured on site. Nosquare has none built in: without a value there is no hint. A hint is never proof that a line lies as a standard or a utility asks.

```yaml
# invented values, not taken from any standard: ask your electrician or utility
plot:
  id: "plot-1"
  hints:
    depth: {elec: 500, "plumb:irrigation": 200}   # mm; type of line, type of system or its first part, the most exact one counts
    from_tree: 1500                               # mm from a line to a tree
```

| Rule | Says |
|---|---|
| `line_shallow` | the shallowest known depth of a line is below the own limit; an unknown depth gives no hint here, `nosquare plan --plot` asks for it |
| `line_near_tree` | a line passes a tree closer than the own limit |
| `line_under_planned` | something with `state: planned` (tree, bed, driveway, trench, wall ...) touches a line, or may touch it within the uncertainty of both |
| `build_up_unknown` | something on the plot names layers (`build_up`) that the building does not have; it opens all the same. In the house such a name is an error |
| `property_unknown` | something on the plot has a property that begins like one of the program (`site.`, `core.` ...) and is none, such as `site.surfce`; one of your own begins in another way, such as `my.paint` |
| `lawn_dry` | sprinklers leave more than 1 m² and 5 % of a lawn dry, seen in plan |
| `zone_flow` | the `plumb.flow` of all devices behind a zone valve is more than that of the source of the system |

## Files from before the name

The product was called aufmass until its first release. What was made then stays readable:

| Written then | Read as |
|---|---|
| `aufmass.yaml` marks the building | `nosquare.yaml`. If both exist, the new one counts |
| key `aufmass` in that file | `nosquare` |
| `format: aufmass-geometry` in `derived/geometry.json` | `nosquare-geometry`, in the drawings and the viewer |
| measuring sheets (PDF) with the mark `aufmass-sheet` | sheets with the same id, so a sheet that was printed or sent can still be imported |

The program calls the stored geometry stale until `nosquare derive` has run once. To move a building over, rename the file and the key, run `nosquare derive` and `nosquare skill install .`, and delete `.claude/skills/aufmass`. Nothing else in it holds the name.

## Distribution boards

`model/boards.yaml` (optional) says what is inside a box. The box itself stays a node, usually an `elec:board` with its place; circuits stay systems of type `elec:circuit`. The file is documentation and no input of the geometry.

```yaml
boards:
  - node: "n-board"          # the box
    rows: 3
    modules: 12              # width of a row, one module is 18 mm
    fed_by: "dev-f8"         # only for a sub-board: the device that feeds it
    devices:
      - {id: "dev-f2", kind: "breaker", label: "F2", row: 2, slot: 8, width: 1, poles: 1, rating: 16, characteristic: "B",
         phases: ["L1"], fed_by: "dev-q2", circuits: ["sys-circuit-kitchen"], state: "known"}
```

- `kind`: `main_switch`, `meter`, `surge_protection`, `rcd`, `breaker`, `rcbo`, `contactor`, `relay`, `transformer`, `power_supply`, `actuator`, `rail_device`, `patch_panel`, `terminals`, `blank`, `free`.
- `fed_by` is the device in front; a device without it is fed by what feeds its box. No device may feed itself, and at most 32 lie one behind the other. The command line gives a three-pole device all three phases; in a file written by hand they are only known when `phases` says so.
- `channels` of an actuator or patch panel name the nodes or circuits each output leads to.
- `state` is `known`, `assumed` or `unknown`: how sure somebody is about what is written there.
- Nothing here is proof that a circuit is dead. Work on a box is for electricians.

## Found lines

`model/found.yaml` holds cables, pipes and ducts that somebody came across and of which only a part is known. A line
whose whole run is known belongs into a system as segments.

A found line has `spots`, the places where it was seen, in the order in which it runs: a place on a wall (`room`, the
two corners of the wall as `edge`, one of them as `anchor`, `along` from it and `height` above the floor, in mm) or a
`point` of the model, e.g. of the plot. `from` and `to` name the nodes at its ends once they are known, `circuit` the
circuit. `live` is `live`, `dead` or `unknown`: it repeats what somebody says and is never a proof. While an end is not
known, `check` asks for it and the to-do list holds the question, also for a line that is said to be dead.

The 3D view, the floor plans and the walls on the sheet of a room show found lines; `derived/geometry.json` does not
contain them. A line that was seen on the other side of a wall is shown as well when it lies at most 300 mm behind the
surface, also where that is the same room. Where nobody measured the place, the floor plan and the sheet of the room
name the line in a warning, and so do the sheets of the rooms on the other side of that wall. A line high up is shown
in the storey above too, and one below the floor of its room on the walls of the rooms below; when it lies over their
ceiling, only its label with the height tells of it. When the height of one of the two storeys is missing, nobody can
tell whether it runs there: the sheets of the rooms at that place, the floor plan and the list of found lines say so.
High up is more than 2.5 m above the floor or above the ceiling; in a room with 3 m of clear height or more also a
line whose height nobody has recorded. The plans of lines and devices draw no found lines; they name them and point to
the floor plan.

On the measuring sheet each room has an optional row for one: kind, wall (two corner numbers, the distance counts from the
first), height and distance in cm, colour or size, note. A value that cannot be is held back and asked about.

## Heat

`model/heat.yaml` holds what people have said about the heat of the house. It is no input of the geometry, and everything in it is optional: what is missing is not known.

```yaml
rooms:
  - {room: "r-hall", heated: true}
  - {room: "r-utility", heated: false, temperature: 12}
temperatures: {inside: 20, outside: -10, ground: 8, loft: -5}
beyond:
  - {object: "w-study-out-2", is: "neighbour_heated"}
materials:
  - {material: "brick", conductivity: 0.8}
values:
  - {objects: ["w-hall-out-1", "w-living-out-1"], u: 1.4, typical: "banz-2026/2/7/1958", added: {thickness: 80, conductivity: 0.04}}
  - {objects: ["op-front-door"], u: 1.5, to: 2}
measures:
  - {id: "measure-1", kind: "outside_wall", objects: ["w-living-out-1"], thickness: 140, conductivity: 0.035}
  - {id: "measure-2", kind: "roof", objects: ["e-roof/south"], thickness: 180, conductivity: 0.035, rafters: {share: 0.12, conductivity: 0.13}}
  - {id: "measure-3", kind: "windows", objects: ["op-terrace"], u: 0.9}
```

- `rooms` says of a room whether it is heated. The envelope is what lies between heated rooms and everything else; a room of which nobody has said it has none.
- `temperatures`, in degrees Celsius, are those to compute with: `inside`, `outside`, `ground`, `loft`, `unheated`, `neighbour`. A person chooses them; there is no default. A room can have its own.
- `beyond` says what is on the other side of a wall, a ceiling (`<room>/ceiling`), a floor (`<room>/floor`) or a stretch of a side without a recorded wall (`<storey>/side-<letter>`): `outside`, `ground`, `loft`, `unheated`, `neighbour_heated` or `neighbour_unheated`. Without an entry the model answers where it can: a side of the house with a window or a door is assumed to look outside, and says so (`unknown` is stored where somebody says that this is not known), the part of a wall below `ground` stands in the ground, and above a ceiling with a roof over it is a loft. A side without any window stays unknown, because a neighbour may stand there.
- Areas are those of the outside of the house. Heights run from floor to floor, and inner walls belong half to each side. Where the roof lies lower than the highest place of the ceiling, the slope counts, with the area of its lower side. Ceilings that differ by less than 10 cm count as one. Storeys whose floors differ by less than 1 m stand beside each other, and with more than 1.5 m between a ceiling and the floor above there is open air between them; both limits are assumptions of Nosquare, from no publication. Where storeys stand beside each other, a wall of one that stands against the other is a wall between two rooms. A room whose floor lies higher or lower than its storey is computed with the floor of the storey and named; a storey without a known height is left out and named.
- `values` gives U-values in W/(m²K), `to` the upper end when only a range is known. `typical` names the place in the list a value was chosen from: source, table, row and time, or the kind of part instead of the row when nobody knows the construction, and then `u` and `to` are the lowest and the highest value of the rows for it. `added` is insulation that came later. An object has at most one value. A `core.u_value` recorded at the wall, window or roof counts when nobody has entered a U-value, and so does what the layers give, see below. A typical value comes last: it only counts while there is neither, for the kind of part its row is meant for, and while the number is the one at the place it names. Otherwise its source is not shown. `check` reports a number that is not the one at its place as `typical_value_mismatch`; it does not compare the kind of part.
- Without either, the U-value is computed from the layers of a wall, roof, floor or ceiling, when all thicknesses are known and `materials` has the conductivity of every material in W/(m K). Nosquare brings no U-values and no conductivities along. Tiles and what is below them count as nothing. When air lies between two layers, rafters are empty, or nobody has said what is between them, there is no U-value and the reason is given: Nosquare has no figures for air. The same goes for layers that do not add up to the thickness that is known otherwise. The result is a range that also holds how much the air at the surfaces can hold back, which is more towards an unheated room and below tiles than in the wind; that it is at most as much as in the room is an assumption of Nosquare. A layer of rafters with insulation between them widens it by two bounds. The resistances of the surfaces are ascribed to the French rules for existing buildings and the two bounds to the Irish Technical Guidance Document L; both were seen only as an excerpt and not checked in the original. The links are in `heat/values.go`.
- **Floors and ceilings.** What lies between two rooms are the layers of the ceiling below and those of the floor above together, in the state `existing`. There is no U-value when the layer that carries is missing (`structure` or `joists`), when both lists have one, when a ceiling hangs below (`suspended`, or a layer with a `drop`), or when the layers do not add up: to the height between a measured ceiling and the measured floor above it, or `structure` to the `slab_thickness`. A `structure` without a thickness is as thick as the `slab_thickness` of the storey. When only one side has layers and nobody knows the height between the two rooms, the value says that something may be missing. Heat goes up through a ceiling and down through a floor, and the air at the surfaces holds back more when it goes down. That figure comes from an excerpt of an older edition of the same French rules. A floor on the ground is computed down to its underside against the temperature entered for the ground; what the ground itself holds back is not counted.
- The loss of a part is its area times its U-value times the difference of the two temperatures, a range where the U-value is one. A heated neighbour is taken to be as warm as this house. A part for which something is missing has an area and no figure, and every sum says how much area is missing in it and why, how much of it is estimated, how much area comes from sizes that are only assumed, and for which temperatures it holds. A sum is a range when that is wider than one step of a figure with two digits. A figure has two digits, or one when all of it is estimated; bounds are rounded outwards. Air, thermal bridges, the sun, and heat between two heated rooms are not computed. A shutter box in the wall counts as wall.
- `measures` are what somebody thinks about: insulation outside (`outside_wall`) or inside (`inside_wall`), of the `roof`, of a ceiling from above (`top_ceiling`) or in the room below it (`ceiling_below`), of a floor in the room (`floor_on_top`) or from below (`cellar_ceiling`), and new `windows` or doors. They change nothing in the model. The new U-value is 1 / (1/U + thickness/conductivity), with `rafters` (between the rafters of a roof or the beams of a floor or ceiling: the share of wood in the area, 0 to 1, and its conductivity) the two bounds of a mixed layer. Each comes with quantities, with what changes in the measures of the house and with what a specialist has to check first; Nosquare checks none of it. Before and after hold the same parts: one that has a figure only on one side is in neither. While nothing that a measure covers has a figure, there is no before and after for the house, and every measure that is not computed is named. What is saved is rounded from its own value; when it is less than one step of the rounded figures, it stands alone. For insulation outside a wall or on top of the rafters there is a bound that needs no U-value of today: conductivity divided by thickness, times area and difference of temperature, for parts of a known size that look outside. It holds if the insulation has no gaps and no air moves behind it, and is left out where a layer of air or a covering is recorded. For insulation inside, at ceilings and between rafters there is none.
- Typical values to choose from, with their source, are in one file, `heat/data/typical.yaml`. The program works without it, and never chooses one by itself.
- Entries for things that are no longer in the model count for nothing and are named.
