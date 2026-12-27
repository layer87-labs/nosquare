# Roofs

## A simple roof in one step

A gable, hipped, shed or flat roof over a house with four sides, from the few measures that people know. The rooms come
first, because the roof lies on their walls.

- MCP: `read_model part=roof` says what is missing before there can be a roof, names the sides of the house with letters
  and places, and shows the roof that is there. Then `edit_model` with the single operation `roof`. The first call shows
  the roof with its pitch, the rooms it cuts into and, in `remarks`, what the model assumes; read them out before you ask
  whether to store it. Without MCP: the page "Roof" in the browser, or points, their coordinates and an element
  `core:roof` in the files.
- Ask for the shape, the height at the eaves, the ridge or the pitch, and how they were measured. `heights: inside` is from
  the floor to the slope that one sees, `outside` to the top of the covering, as on most plans. A plan often counts from
  the ground: ask how high the floor lies above it and take that off.
- Send only what the person has given, each value with its source: `survey` measured, `plan` read off a plan, `assumption`
  estimated. Overhang, thickness, the pitch of the short sides of a hipped roof and the fall of a flat roof may be missing.
  Never fill in usual measures.
- A hipped roof has to be as steep on all sides. If the short sides are steeper or flatter, do not enter it this way and do
  not send the pitch of the long sides for them. Enter it from points and planes, see below.
- A change replaces the roof as a whole: send all values again. A value that is missing no longer counts, and `remarks`
  names it.
- It is refused when a ceiling that somebody has measured would stick out of the roof. Then one of the heights is wrong, or
  counts from another floor: ask, and do not try numbers until it fits.
- A roof whose corners somebody has measured, dormers, half-hipped roofs and several wings need points and planes.

## Any other roof, from points and planes

For a hipped roof with steeper or flatter short sides, a dormer, a half-hipped roof or several wings. With `edit_model`, in one call:

1. `read_model part=roof` gives the corners of the house on the plan, `from` and `to` of each side, in mm.
2. Ask for what fixes the corners of the roof: the height at the eaves and at the ridge, the overhang, and for the short sides
   their pitch or how long the ridge is. If one of them is missing, ask; do not take a usual one.
3. Work out each corner. With the pitch of a short side the ridge begins at its eaves plus the rise divided by the tangent of
   that pitch, measured level. With an overhang the corners lie outside the wall, and lower than the height at
   the wall: by the overhang times the tangent of the pitch. With different pitches, the same overhang and level eaves
   do not fit together: ask for the overhang of the short sides, or for the height of the eaves at the edge of the roof. Tell
   the person which corners you computed and from what.
4. `operations`: `add` a `point` for each corner (`in`: the storey below the roof, `kind: "roof"`). Then `add` one `element`
   of type `core:roof` with `planes`: a side each, with an `id` and its `points` in order around it. Sides that meet name the
   same points: a hipped roof has six, two sides with four points and two with three. A dormer is more planes with points of
   their own. When the points lie on the underside, say `corners: "inside"`; otherwise they are the top of the covering.
5. `observations`: a `coordinate` for each point, `at` the point, `value` x, y and height in mm, with `source` and `sigma`. The
   height counts from the floor from which the heights of the building count, not from the storey below the roof. The source is
   that of the weakest value the corner was computed from.
6. Rooms whose ceiling is the slope: `set` the `room` with `ceiling: {surface: "roof"}`.
7. Show the preview, let the person agree, then look at the roof with `view_link`.

Such a roof cannot be changed on the page "Roof" or with the operation `roof`; change its points and planes instead.

## Cut at the eaves

How the lower edge of the roof looks from the side: `square` to the slope, `plumb` or `level`. Every roof has it, a simple one too.

- `read_model part=roof` lists the eaves under `cuts`, with the points of each `edge`, the cut the model takes, and `assumed` when
  nobody has said it. The model then takes square, or the cut recorded for the rafters there. Where a wall or another roof
  stands right against the edge it takes plumb. `stops` means that the wall is so near that the cut goes less far.
- MCP: `edit_model` with `set`, `kind: element`, the id of the roof and `values: {eaves_cut: "plumb"}`. One eaves that differs:
  `eaves: [{edge: [the two points], cut: "level"}]`; the list is replaced as a whole. `null` takes either back. Without MCP:
  the page "Roof" in the browser under "More".
- Ask, or look at a photo of the eaves; do not enter what is only usual. The cut changes sections, elevations and the 3D view.
  Areas, quantities, solar panels and the place of a gutter stay.
- A rafter follows the eaves at its lower end unless its own `ends` say otherwise: one word for both ends, or a pair for the first
  and the last point of its line, such as `["plumb", "square"]`.

## Look of a roof

Covering, colour, and how eaves and verges are clad. It changes the 3D view, and the colours in a picture of `show_building`: no quantity, no drawing, no IFC file.

- What the roof is covered with is the material of its `covering` layer or, without layers, `material` of its planes; that decides
  whether tiles, slate, sheets or gravel are drawn. `covering_color` is a colour that is not that of the material: `red`,
  `brown`, `anthracite`, `grey`, `green`, `white` or `#rrggbb`.
- `trim: {front: "wood", below: "slope", material: "wood", color: "white"}`, each word only when somebody has said it. `front` is the
  board or sheet in front: `wood`, `metal`, `plaster` or `none`. `below` is the underside of the overhang: `slope` along the
  rafters, `level` as a box back to the wall, `open` with the rafters in sight. `material` is that of the underside when it differs.
- An edge that differs: `trims: [{edge: [the two points], front: "metal"}]`; what is missing there is like the rest.
- MCP: `edit_model` with `set`, `kind: element`, the id of the roof and these fields in `values`; `trim` and `trims` are replaced as a
  whole, `null` takes them back. `read_model part=roof` lists under `looks` what is recorded and the points of each `edge`.
  Without MCP: the page "Roof" in the browser under "Look".
- What nobody has said is drawn as is usual, and the card of the roof says so. Do not enter it as a fact: ask, or look at a photo.
- A level box needs a wall behind all of the eaves, also where the roof goes on over a terrace or a carport, and no window in its way. Where that is not so the underside follows the slope,
  and `check` says so (`roof_box_no_wall`, `roof_box_opening`).
- A building with these fields can only be opened by versions that know them.

## Layers of a roof

What a roof is made of, from the boards inside to the tiles, and what insulating it would change. The roof itself has to
be there already.

- MCP: `read_model part=roof_layers` lists the layers from inside to outside, each with an `id`, and what nobody knows is
  missing. `edit_model` with the single operation `roof_layers` enters or changes them. The first call shows the thickness
  before and after, how far both sides of the roof move, and the heights of the rooms below. Without MCP: the page "Layers
  of the roof" in the browser, or `build_ups` in `model/building.yaml` with `dimension` observations.
- **Ask first what it is about**, that is `work`. `none`: the roof has been like this all along, only the description grows;
  its heights stay. `inside`: it is rebuilt from inside, for example insulation below the rafters; the covering stays, and
  rooms may become lower. `outside`: it is rebuilt from outside; the slope in the rooms stays. Never choose for the person.
- What is stored counts as built. If the person only wants to know what insulation would change, show the first answer and
  do not confirm it.
- Work that is still to come can be kept with `plan: keep` and `work` as `inside` or `outside`: one plan for each roof, a new
  one replaces it. The roof as built, its drawings, quantities and heat loss stay as they are; say so. `read_model
  part=roof_layers` shows it under `plan`, with the thickness and the heights of the rooms before and after; `changed` says
  that the roof is another one since, and `clashes` what was entered in the meantime and the plan would replace: ask which
  value is right, before anything counts as built. `plan: drop` gives it up. `plan: done` enters it as built; before that, ask what was
  really built, and send `work` and those layers along when it differs.
- `counts_twice` in the answer to a change: a measure kept for the heat loss has insulation that counts in addition to a layer
  that was built with this change and is as thick or thicker, in a roof, wall, floor or ceiling. `heat_loss` has it at the
  measure only when both are as thick, within 1 cm. Ask whether it is the same work. Only if the person says so, remove the
  measure with `write_heat` and `drop`. `planned_not_counted` in `heat_loss` says what is only planned.
- Send all layers with their `id`, also those that stay as they are. A layer that is missing is removed and a value that is
  missing is withdrawn; `remarks` names both. Look at them before you ask the person.
- Every value needs a source: `survey` measured, `plan` read off a plan, `statement` told, `assumption` estimated. Leave
  out what nobody knows, also the thickness of a membrane. Do not fill in usual measures: ask, or say `assumption`.
- Rafters and what lies between them are one layer: `material` is the wood, `between` the filling, `air` when it is empty,
  left out when nobody knows. Rafters filled only in part are two layers. The same holds for battens.
- `total` is the thickness of the whole roof, or of the whole side when `side` is given, only when somebody has said it. Never enter the sum of the layers there.
- One side that is built differently, such as a dormer: `side` with its id from `sides`; `read_model part=roof_layers
  id=<roof>/<side>` shows what it has. A side without layers of its own (`like`) starts with those of the roof: send them
  with their `id`, changed where it differs. An empty list, without `total`, makes it like the roof again.
  Work on one side is refused when it would move a corner that another side shares: enter it for the whole roof. When only `others` is true, one
  side has layers of its own; what you change for the roof does not change them.
- Layers that something else in the building shares cannot be changed this way (`shared`).
- Nothing is said about heat, damp or load. Before work on the roof a professional has to check all three: say it every
  time.
