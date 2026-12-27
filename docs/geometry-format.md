# geometry.json, format 1.11

The contract between the core and every view (viewer, drawings, exports). The authority is the JSON Schema
[`schema/geometry.schema.json`](../schema/geometry.schema.json); every field has its meaning there. This page explains the ideas behind it. Real files: `examples/*/derived/geometry.json`.

## Versioning

- `format` is always `nosquare-geometry`, `version` is `major.minor`.
- A minor version only adds fields or enum values. A reader accepts every minor version of its major version, ignores unknown keys and draws unknown enum values and types generically.
- A renamed or removed field is a new major version.
- 1.1 added `names`, `building.ground`, `materials`, `node.mount`, `segment.storeys`, `opening.sashes`, `system.fed_by`, the solid roles `under_wall` and `string`, `roof.cheeks` and `discipline`, `shut_off`, `appearance`, `mount` on types.

**1.1** adds `ceiling.void`, `storeys[].outline_parts`, `types[].outdoor` and the ceiling kind `roof`. The first three are present only where they apply.

**1.11** adds what somebody has said about the look of a roof: `roofs[].covering_color`, `roofs[].trim` with `front`, `below`, `material` and `color`, and `roofs[].planes[].trims` for the edges that differ and for those with a level underside, with `side` as in `eaves`. Such an edge has `box`, the body between the eaves and the wall, or `instead`, why there is none: `room` or `opening`. When a box could not be computed, `broken` names the roof with the rule `roof_look_lost`; drawings, quantities, IFC files and estimates lack nothing then. What nobody has said is absent; a view that draws the usual look has to say so. It also adds `site.objects[].areas_below` for an outbuilding with an outline: how many of `site.areas`, from the first on, lie below it. The others were recorded later and lie on top. `area` and `facets` leave out what lies on top, also when it is planned or removed; whoever wants the surface as it is today has to know this order. It is absent when all areas lie below the outbuilding, and when nothing on the plot is planned or removed. Only a file with one of these fields is written as 1.11; any other is written as before.

**1.10** adds how the eaves of a roof are cut: `roofs[].planes[].eaves` is a list with `side` (from this corner of `ring` to the next one), `cut` (`square` to the slope, `plumb` or `level`), `assumed`, `depth` (how much further in the lower edge lies than the upper one, level and in mm; at its deeper end when it does not run alongside) and `stops`, true when the cut goes less far than it should, everywhere or at one of its ends: because a wall is near, the plane is small, or the eaves goes on almost straight with another cut. `underside` is cut accordingly, so at an eaves it no longer lies straight below `ring`; the pitch and the thickness are those of `ring` and `thickness`. It also adds `roofs[].cheeks_planned`, for a roof above planned walls or roofs: the `cheeks` of the house with the plan, where a planned wall closes a gap that a piece closes until then, or a planned roof makes a gap. A reader shows one of the two lists; it is absent when the plan changes nothing. So far only the viewer does: IFC files have `cheeks`, and drawings, quantities and the heat estimate use neither list.

It adds `fixed` to an object made from a template when somebody said it: `true` is part of the house although its type is furniture, `false` can be carried away; it goes before the group of its type. It also adds to steps, partitions, shower screens and terrace roofs made from a template, and to what is `fixed: true`: `assumed`, the names of the measures nobody entered, which are drawn with the usual value of the template, and for steps inside a storey `steps` with `risers`, `rise`, `going` (absent when the treads differ), `landing` (its depth) and `clear_height` from the landing up to the ceiling, absent when nobody knows how high that is. Doors with glass have `glass`: `kind` (`part` or `full`), what is known of `width`, `height` and `sill` of the pane, and `panes`, where they are drawn. Without `panes` nobody knows how the glass looks, and a view shows the leaf closed and says so.

It also adds `broken`: what the program could not compute and what is missing or simpler here for that reason, each with `id`, `name`, `type`, `rule` and `reason`, the technical reason in English. The rules are `not_computed` (the object is missing), `room_incomplete`, `roof_closings_lost`, `eaves_not_cut`, `wall_ends_lost` (of a storey), `detail_missing` (the glass of a door, or `assumed` and `steps` of an object), `whole_incomplete` (of the building or its plot: something that follows from everything together, such as its extent), `step_lost` (of the building: all or a part of what `step` names is missing), `shape_simplified` and `gone_with` (missing only because the object in `with` is, such as a window in a lost wall); `check` explains them. Everything else in the file is as it should be. Only a file with a pitched roof that has a thickness, with `cheeks_planned`, with one of these, or with something in `broken`, is written as 1.10; any other is written as before.

**1.9** adds to the layers of a floor or ceiling what lies between joists: `between`, the material, absent when nobody knows, and `width` and `spacing` of the joists, absent when unknown. It also adds `terrain.outline`, for a plot whose boundary is not known. Only a file with one of them is written as 1.9; any other is written as before.

**1.8** adds what a plot on a slope needs, the layers of a roof, and shutters and blinds outside. A file is written as 1.8 when it has at least one of these:

- a shutter or blind at an opening or a roof window
- a roof with the layers of its planes, or one given by its underside (`corners`)
- a flat roof whose fall nobody knows (`fall_unknown`); its planes are level in the file, which says nothing about the real one
- on the plot: a bank, a wall with a `foot`, an area with a `fall`, steps outside, an inspection shaft, or a height of the ground measured at a corner of the house (`terrain.at_house`) or on the boundary between two corners (`boundary.edge`)
- a line, a trench, a found line or a device outside whose depth is unknown up to the next point (`step_after`), that lies below a planned surface (`planned`), or a drain with a fall (`fall_after`)

Any other building without something newer is still written as 1.7, byte for byte as before.

The ground: `site.banks` are slopes between two levels with `top`, `foot`, `facets`, `length`, `height` and `pitch_deg`. A garden wall between two levels has `foot`, and `boundary.edge` is the ring with the places on its sides where the ground bends. `step_after` on the `ground` of a line says that the ground does not run straight to the next point, or that nobody can tell: how deep the line lies in between is **unknown**, and a reader must not interpolate there. It is set where a wall or bank is crossed or passed within 1 m of its end, or within 1 m when its foot, its place or its heights are missing, when it is being built, or when it was removed; at the edge of a new surface; and where the terrain in between leaves the straight way by more than twice the standard deviation of depth and height (at least 30 mm, at most 100 mm). The property `site.level` of a wall is left out where measured heights speak against it. `terrain.at_house` says that the ground was measured at a corner of the house and is known at the others. Areas have a `fall`, steps outside `marks`, `rise` and `solids`, an area with a wanted fall `planned`, the points of lines `fall_after` and `planned`, and an inspection shaft `cover`.

The roof: `roofs[].planes[]` have `build_up`, `layers` from inside to outside and `total`, the thickness recorded for the whole if there is one; `thickness` is the better known of `total` and the sum of the layers; `total_source` says where `total` comes from. A layer has `source`, where its thickness comes from (`survey`, `lidar`, `photo`, `plan`, `statement`, `assumption`; absent when it is unknown or the remainder). Layers of rafters and battens have `width`, `spacing` and `between`, the material of the spaces, absent when nobody knows. A `membrane` without a thickness is not part of the sum. `roofs[].corners` is `"inside"` when the heights were given on the underside; the top then depends on the thickness, and `determined` and `provenance` of the roof include it.

Shutters and blinds: `openings[].shutter` (and `elements[].shutter` of a roof window, without a drawing) has `kind`, `box`, `access`, `drive`, `side`, `state` and `measures` with what is known. `curtain` is what it covers when it is closed, on the outer face. `box_solid` is there only when place, height and depth of the box are known. `assumed` says what of the two nobody has measured: `curtain_place` how far out the curtain runs, `box_place` where exactly the box sits, `box_width` that it is as wide as the opening.

**1.7** adds what lies on a roof. `roofs[].planes[].holes` are the roof windows cut into a plane, on its top surface; `ring` and `underside` stay uncut. Elements in or on a slope have `on` with `roof` and `plane`. `solar` lists fields of equal solar panels: `size` as they lie (along the roof, up the slope), `pitch_deg`, `azimuth_deg` as for the plane, `panels` with `row`, `column` and `solid`, `without` for the places left out, `unmet` for the number of places left out by hand on which no panel would lie, `collides` with what lies where panels are that are there already, and with what planned panels moved by hand come too near to (the roof itself stands for its edge), and `kept_free` with the outlines of what they go around, each the part that stands out of the roof (a thing can have several, and it can be an element, a device or a line). `around` lists buildings and trees next door that only cast shade: `position`, `size` and `solids` as for things on the plot, a tree without solids. `building` has `latitude` and `north_provenance`, which says whether north is measured, read off a plan or assumed.

**1.6** adds on things that stand on the plot `object` and `direction`, for those made from a template: `object` is a key into `objects` as for elements in the house, `solids` is then empty, `position` is the middle of the back, `direction` runs along it and the front lies to the left. Rows of parking spaces have `marks`, the lines between the spaces.

**1.5** adds on gutters `catchment`, the part of the roof plane straight above them, seen from above, and `fall`, how much lower they end than they begin. `catchment` is absent where it cannot be told, for example at an edge that two planes share. What hangs at the edge of a roof (gutter ends and outlets) has an empty `room` and no `ground`.

**1.4** adds the plot: the key `site`, and `ground` and `coverage` on lines and devices outside. All of it is absent without a plot.

**1.3** adds properties, objects of one's own and niches. Files of buildings without them differ from 1.2 in the version only.

**1.2** adds what a building from construction drawings needs. All of it is absent where nothing is known:

| Where | New |
|---|---|
| `elements` | `load_bearing`, and for structural members `section`, `count`, `pitch_deg`, `opening` (of a lintel) |
| `types` | `group` of elements for switching them on and off: `structure`, `chimney`, `furniture`, … |
| `walls` | `load_bearing` |
| `openings` | `walls` and `storeys` when an opening goes through several, from the bottom up; the quads show the whole opening |
| `storeys` | `floor_build_up`, `raw_elevation`, `slab_thickness` |
| `floor`, `ceiling` | `build_up`: from the finished surface to the raw structure |
| `rooms` | `raw`: polygon, area and clear height without plaster and floor |
| `stairs` | `reference: raw` when the risers divide the height between raw slabs |
| top level | `slab_openings` |
| solids | role `build_up`: floor layers on top of the raw slab. Without a `slab_thickness` a slab is one `body` as before |

## Conventions

| Topic | Rule |
|---|---|
| Units | mm, degrees, m² (`area`), m³ (`volume`) |
| Axes | right-handed, x and y in plan, z up. Origin at `building.datum.point`, z = 0 at the finished floor of `building.datum.storey` |
| Rounding | coordinates to 0.1 mm, areas to 0.01 m² |
| Rings | not closed (last point ≠ first point), counter-clockwise seen from above, **never with holes**: a surface with a hole is split into several rings |
| Solids | prisms: `bottom` and `top` have the same number of vertices and `bottom[i]` belongs to `top[i]`. Tops may slope. Draw both rings and one quad per side |
| Names | `name` is always there; `names` holds translations by language (`{"de": "Küche"}`) and may be missing. Show `names[lang]`, else `name` |
| Ids | permanent; use them as the key for selection, never the name |
| Angles | counter-clockwise from +x. `north_deg` is the direction of north; `null` when unknown |

## The plot

`site` is there when the building has a plot. The house does not change with it: `building.bbox`, storeys and rooms are the same with and without. Everything in `site` carries `sigma` (place in plan, mm), `provenance`, `determined` and, where it is an object, `state` and `props`.

| Key | Content |
|---|---|
| `id`, `name`, `names`, `bbox` | the plot, and the box around everything on it including lines |
| `boundary` | `points` (ids), `ring` (with the terrain height), `area` (quantity, m²), `perimeter`; absent when the boundary is not known |
| `terrain` | `facets` of the surface without the house, `determined: false` when no height was measured, `at_house` when it was at the corners of the house. `outline`, since 1.9, is there only while the boundary is not known: the ring around everything that has a place, with the places on its sides where the ground bends. What `facets` hold outside it is a strip of about 1 m that belongs to nothing and that nobody measured: it is as high as the edge beside it, and beyond the end of a garden wall with a `foot` as high as the wall's top up to its face, where it drops within 1 mm. A view has to set it apart from the plot |
| `areas` | lawn, bed, terrace, driveway, path, water: `ring`, `facets` (on the terrain), `area` |
| `areas`, since 1.8 | `fall`: `percent`, `sigma`, `direction` (downhill, absent on level ground), `provenance`; with `wanted` it is what somebody wants, not what was measured. `planned`: the outline at the height of the surface to come, while `ring` lies on the ground as it is. Steps outside: `marks` are the edges from the bottom up, `rise` the height of one, `solids` their bodies; the last two only when all four corners have a height |
| `barriers` | fence, garden wall, hedge, gate: `line` on the terrain, `closed`, `length` (of a gate its opening), `height`, `width`, `solids` |
| `banks` | since 1.8: `top` and `foot` with their heights, `facets` of the slope, `length`, `height`, `pitch_deg` |
| `objects` | trees (`crown`, `trunk`, `height`) and outbuildings (`ring`, `solids`): `position` |
| `trenches` | `line` on the terrain, `width`, `ground` per point of the line as for lines below, `segments` that lie in it, `length` |
| `found` | spots in the garden at which a found line was seen: `id`, `kind` (`cable`, `pipe`, `duct`), `spots`, `ground`. Between spots it probably runs straight, beyond them nobody knows. Absent when there are none |
| `unplaced` | lines, devices and trenches recorded in the garden that are nowhere else in the file, because a point they need has no place yet: `id`, `name`, `kind`, `type`, `system`, `state`; `missing`: the points and devices that need a place; `runs`: the parts that are known (`line`, `ground` as for lines below), with nothing known between and beyond them. Absent when there are none. A reader that shows what lies in the ground has to name them |
| `crossings` | two segments that cross or run into each other in plan: `segments`, `at` (x, y), `depths` of both (`null`: unknown), `clearance` between them in height. Between two points of a line both numbers are interpolated in a straight line, as long as the terrain follows it. Behind a `step_after` they are `null` |

**Lines outside** are segments of their system like all others. `ground` is parallel to `polyline`: `null` for a point inside the house or at the port of a device, otherwise

```json
{"point": "p-tr-2", "terrain": -420, "depth": 620, "depth_sigma": 30, "depth_provenance": "survey", "sigma": 41}
```

`terrain` is the height of the surface there, `depth` how far the top of the line lies below it, `null` when nobody knows; the polyline then runs at the surface, and a view has to show that. `sigma` is how far the place in plan may be off. A device outside has `storey` and `room` empty and the same `ground`. `length_outside` is the part of the length from the wall on. A device counts from its top: `depth` is how far that lies below the terrain. A sprinkler has `coverage`: the ring it waters.

Since 1.8, `depth` and `terrain` always count from the ground as it is now. Where a new surface is planned, `planned` holds the area, the height of that surface and the depth below it, negative when the line would lie above it, `null` when nobody can tell. Where a surface was changed after a line was measured, the polyline stays where it was; `depth` is `null` until the new ground was measured at that point. `fall_after` is how much a waste or rain water pipe falls up to the next point in percent, negative when it rises. It is only there where the ground was measured at both points and the depth is known at both. `cover` of a shaft is the height of its cover above the floor of the datum storey, a quantity whose `value` is `null` when nobody knows it.

## How sure is it

Every object carries `determined` and `provenance`, every measured value `sigma` (1 σ) as well.

- `provenance`: `survey` (measured on site), `plan` (read off a drawing), `assumed` (or only told).
- `determined: false`: a measurement is missing. The values are placeholders (e.g. 2500 mm clear height) and a view must show that, for example dashed. A wall, a line or a room can be `false` although all its points are `true`: then two parts of the building each have their place, but nothing says how far one is from the other. Furniture (types with the group `furniture`) need not be measured: it is `false` as long as the wall it was placed at is, but the 3D view does not draw it dashed.
- A storey whose `elevation` has no value: nobody has measured how high it lies. Heights (`z`) of what is in its rooms fit each other, and nothing else: where they start is a number without meaning. Do not compare them with the ground, the roof or another storey. What does not count from its floor, such as a rafter, a gutter or a window placed on the slope, has a proper height.
- `measured` on a room that is not determined says what of it was measured on site: `sides` as pairs of corners, `height` true for the clear height, and `missing`, what it takes to determine the room: `sides`, `diagonal`, `openings` (their places along the walls), `height`. Without the key nothing was measured. The corners in `points` say on their own whether the shape is known.
- A *quantity* is `{"value": 360, "sigma": 5.2, "provenance": "plan", "determined": true}`; `value` is `null` when nothing is known.
- `assumptions` on floors, ceilings and wall faces lists the observations that assume "level" or "plumb". The list becomes empty when a spirit-level reading replaces the assumption.
- `state` on every object: `existing`, `planned`, `under_construction`, `removed`. Views show `existing` by default.

An object that cannot be placed at all is left out; `derived/report.json` and `nosquare check` name it.

## Top level

| Key | Content |
|---|---|
| `building`, `units`, `generator`, `input_hash`, `locale` | header. `building.bbox` is the lower and upper corner of everything solid, `building.ground` the level of the terrain (or `null`) |
| `storeys` | elevation, height to the next storey, outside `outline`, areas, room ids. Order: bottom to top |
| `rooms` | `polygon` (finished wall surface), `floor` and `ceiling` surfaces, area, clear height, volume. `polygon_top` only when a wall leans |
| `walls` | `solids` (openings already cut), `footprint` (uncut plan shape with junctions), two `faces`, `thickness` as min/max/mean, `layers` |
| `openings` | quads on both wall faces, width, height, sill, clear passage, hinge and swing |
| `slabs` | construction below each room's floor, continued under the walls (role `under_wall`). A storey that lies on the ground, also one over a small cellar, has one flat underside 250 mm below its lowest floor; nobody measured that thickness, so these slabs are `assumed`. With a `slab_thickness` of the storey or room the slab has exactly that; walls then reach down to the raw slab |
| `roofs` | planes with top surface and underside, `holes` for roof windows, and since 1.8 `layers` |
| `solar` | since 1.7: solar panels on the planes |
| `around` | since 1.7: what stands next door; part of no quantity |
| `stairs` | risers, rise, going, walking line, one solid per step and landing. Where the height of one of the two storeys is not known, `rise` has no value, `solids` is empty and the walking line lies flat on the other floor |
| `elements` | columns, beams, joists, chimneys, lifts, fixtures: a box or a set of solids |
| `slab_openings` | holes in slabs that belong to no stair; everything is already cut, the outline is for plans |
| `systems` | one entry per network: `nodes`, `segments`, `controls` |
| `site` | since 1.4: the plot around the house, see below; absent without one |
| `grid` | named axes |
| `found`, `found_unplaced`, `found_behind`, `found_over` | only in a geometry made for showing, never in `derived/geometry.json`: lines somebody came across with the places where they were seen, the ones whose place nobody has measured, the rooms on the other side of their walls, and the rooms of other storeys that a line high up or below the floor may reach, which nobody can tell while the height of a storey is missing |
| `objects` | since 1.3: shapes of free objects by key, shared by all elements that look the same |
| `properties` | since 1.3: the registered properties that occur in `props`: names, kind, unit, the types they belong to (`for`), names of the values that occur |
| `property_sources` | since 1.3: id -> key -> where a recorded property comes from |
| `points` | all named points with position and uncertainty; for measuring sheets and dimension chains |
| `types` | display names per locale, category, layer, symbol, colour and IFC class of every type in use; also `discipline`, `mount`, `shut_off`, `appearance` |
| `materials` | every material text in use: names, `category` and colour. `registered: false`: not in the registry, draw it neutrally |

Home Assistant bindings are deliberately **not** in this file. They stay in `model/bindings/` and are joined by id.

## Rooms and surfaces

`floor.facets` and `ceiling.facets` are planar rings with a height per vertex; together they cover the surface. A level floor has one facet, a roof slope one per bend, an uneven floor is triangulated. `kind: none` means open: an atrium has no floor on its upper storeys. Stairwells are cut out.

`kind: roof` means the ceiling follows the roof; its facets may end at different heights where a dormer begins. `void` on a ceiling is empty space behind it: `start` mm into the structure, `height` as a quantity. The slab above ends at its far side, so a section shows the gap. The same space is listed in `elements` as `void-<room>` with the type `core:ceiling_void` and one solid per facet; it is empty and never counts as material.

`layers` describes the build-up from the room into the structure. A layer with a `drop` hangs that far in front of the measured surface: a suspended ceiling. Raw joists today and a ceiling later is the same room with a layer `state: planned`. `clear_height` counts existing layers only.

## Walls and openings

- Face 0 is the inside; for an inner wall it is one of the two rooms. `faces[].room` is `null` outside.
- `layers` run from face 0 to face 1. `remainder: true`: the thickness was not measured but follows from the wall thickness minus the other layers.
- Solid roles: `body` (wall without opening), `pier`, `below_opening`, `above_opening`, `junction`. A plan cut at height h consists of the solids with bottom ≤ h < top.
- `quad_inside` and `quad_outside` list the same corners: bottom at jamb 0, bottom at jamb 1, top at jamb 1, top at jamb 0.
- `reference` says whether width and height mean the finished reveal or the raw opening. A door with `reference: structural` and 885 × 2010 has its passage in `clear_width` and `clear_height`.
- `sashes` divide the width: `from` and `to` run from 0 (jamb 0) to 1, `kind` is how the sash opens, `hinge` its jamb. Without the list nothing is known about the division.
- `hinge` is the jamb index, `swing` the face to whose side the leaf opens.

## Elements

`size` is width, depth, height; for beams run length and cross-section. `provenance` is about the place, `size_provenance` is the weakest source of the measures in `size`, with these exceptions:

| | `size` | what `size_provenance` covers |
|---|---|---|
| beams, joists, members | length, width, height | width and height; the length comes from points |
| roof windows (`on`) | width, length on the slope, usual thickness | width and length |
| a row of members (`towards`) | as above | as above; its `provenance` is the weakest source of its points and of what says how far apart they are (`spacing` or `count`, and `start`), and `assumed` when nobody recorded that. Up to 0.14.2 only the points counted |
| ceiling voids | extent in x and y, height | the height |

Where the height of the underside of a beam comes from is not in this file, nor is the source of the size of devices.

For niches and roof windows placed from the room, `provenance` is the weakest source of the corners of the wall, the distance along it (`offset`) and the height of the lower edge (`sill_height`). Up to 0.8.0 it left out the last two, and for niches it counted the size instead.

`position` is the middle of the back side at the bottom, `direction` the unit vector along the width. Beams have an `axis` (middle of the underside), joists a `spacing` and one solid per joist.

Free objects (since 1.3) have an `object`, a key in `objects`, and empty `solids`. The parts of the shape are solids with a colour name (`wood`, `white`, `metal`, ...); x runs along `direction`, y to its left, z up, from `position`. With `u = direction` and `v = (-u.y, u.x)` a point is at `position + x·u + y·v + z`. In Go: `Geometry.ObjectSolids`.

`props` of any object holds its properties. A value of `null` means: not known.

Structural members with a `section` have `size` = length, width, height of the cross-section; `axis` is the middle of the underside of the first one, `count` and `spacing` describe the array. Profiles (`i`, `u`, `l`, `t`) and round members consist of several solids, so there may be more solids than `count`. The sides of a solid are flat, its ends may be inclined: `bottom` and `top` are not above each other for a rafter.

## Systems

- The layer of everything in a system is its `type` (`plumb:cold_water`, `elec:circuit`, `net:knx`).
- A node belongs to one system. Other systems connect to it by listing it in `foreign_nodes`: the heat pump belongs to the heating and is also the end of a circuit.
- `segments[].polyline` runs from port to port; its first and last point equal the `position` of the ports named in `from` and `to` (`<node>/<port>`).
- `source` is the node a network starts from. Follow the segments from there to trace a pipe; `nosquare.network.trace` does it and uses planned segments only where no existing way leads to the source.
- `fed_by` names the system that feeds this one: hot water is fed by the cold water in front of the tank.
- A node whose type has `shut_off: true` closes the pipe. `nosquare.network.shut_off`, or `nosquare trace <id>`, returns the nearest valves towards the source, continuing in the `fed_by` system. No answer means that no valve is recorded, not that there is none.
- `types[].discipline` of the system type groups networks: `water`, `power`, `control`, `gas`, `ventilation`, `exhaust`.
- `mount` says what `position` means: `wall` the middle of the back, `ceiling` and `floor` the middle of the footprint, `inline` a fitting in a pipe.
- `segments[].storeys` lists every storey a run passes.
- A line to a room of a storey of unknown height passes that storey. Its `length` then lacks the way up or down that nobody has measured, and it is `determined: false`.
- `controls` are logical relations, not cables: a push button acts on an actuator channel, the channel on a luminaire.
- `hidden: true`: behind plaster. `gang` groups the inserts of a multi-gang frame. `mounting_height` counts from the finished floor. `element` names the beam a luminaire is mounted on.
- `surface` with `pattern`: heated area and a schematic pipe run, not the real one.

## Example

Shortened: one wall with a door, one circuit. A complete file has every top-level key.

```json
{
 "format": "nosquare-geometry", "version": "1.3",
 "units": {"length": "mm", "angle": "deg", "area": "m2", "volume": "m3"},
 "walls": [{
  "id": "w-study-hall", "type": "core:wall", "storey": "s-ground", "external": false, "state": "existing",
  "faces": [
   {"room": "r-study", "points": ["p-study-2", "p-study-door-j1", "p-study-door-j2", "p-study-3"],
    "line": [[3360, 4360], [3360, 8360]], "assumptions": ["o-assumed-0025"],
    "lean": {"value": 0, "sigma": 5, "provenance": "assumed", "determined": true}},
   {"room": "r-hall", "points": ["p-hall-4", "p-hall-1"], "line": [[3505, 4360], [3505, 8360]], "assumptions": ["o-assumed-0025"],
    "lean": {"value": 0, "sigma": 5, "provenance": "assumed", "determined": true}}],
  "solids": [{"role": "above_opening",
   "bottom": [[3360, 4467.5, 2010], [3505, 4467.5, 2010], [3505, 5352.5, 2010], [3360, 5352.5, 2010]],
   "top": [[3360, 4467.5, 2800], [3505, 4467.5, 2800], [3505, 5352.5, 2800], [3360, 5352.5, 2800]]}],
  "thickness": {"min": 145, "max": 145, "mean": 145, "sigma": 30, "provenance": "plan", "determined": true},
  "openings": ["op-study-door"], "provenance": "plan", "determined": true
 }],
 "systems": [{
  "id": "sys-circuit-cooker", "type": "elec:circuit", "name": "Cooker", "source": "n-board", "foreign_nodes": ["n-board"],
  "nodes": [{"id": "n-cooker", "type": "elec:connection", "room": "r-kitchen", "position": [10360, 1460, 400],
   "mounting_height": 400, "hidden": false, "ports": [{"id": "in", "role": "in", "position": [10360, 1460, 400]}]}],
  "segments": [{"id": "g-circuit-cooker-1", "from": "n-board/out-4", "to": "n-cooker/in",
   "polyline": [[6965, 6060, 1400], [6965, 6060, 2650], [10360, 6060, 2650], [10360, 1460, 2650], [10360, 1460, 400]]}],
  "controls": []
 }]
}
```
