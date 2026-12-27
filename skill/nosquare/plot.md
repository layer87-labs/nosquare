# Outdoors

The garden is measured from the house and never changes it. Model: `model/plot.yaml`, lines in `model/systems/`.

## Points and things

1. `nosquare plot list` shows the letters of the house corners and what is known. `nosquare plan --plot` prints the sheet;
   the person fills it in, `nosquare obs import` reads it back.
2. Dictated: "the birch is 4 m 30 from A and 7 m 10 from B" is
   `nosquare plot point Birch --from A=4.30m --from B=7.10m`. Ask for a third distance: two leave a mirrored place, and
   nothing shows a mistake. `--line A,B --along 2m --out 3m` is along a wall and square away from it.
3. Things stand on points: `nosquare plot add lawn --points R1,R2,R3,R4`. Types: lawn, bed, terrace, driveway, path, water,
   hole, steps, outbuilding (around an area), fence, garden_wall, bank, hedge, gate, trench (along a line), tree (one point).
   `--planned` for what is not there yet.
4. The boundary goes over points, one after the other: `nosquare plot boundary S1,S2,S3,S4 --name Garden`. A meadow or lawn
   over the whole plot is no boundary. The name is one the person recognises, not the
   address, without names of people and plot numbers. What is drawn is no survey and says nothing about the legal boundary.
5. When only area, width and the distance from the house to the street are known, ask which wall faces the street and how far
   the house stands from one side. On the page for the ground, or with `edit_model` and `rough_plot`, the program guesses a
   rectangle parallel to the house. Show how it was computed, and say that it is a guess. Never ask for `replace` on your own:
   the person decides whether a boundary that is there goes. Distances measured to a corner later count instead of the guess.
6. Paced off or guessed: `~` in front of the length.

## Reading it back

- MCP: `read_model part=overview id=plot` lists the things and all points with place, uncertainty and source. `part=object`
  gives a surface, bank, wall or steps with area, slope and heights. `unknown` says why something is missing: pass that on
  and do not work it out yourself.
- Say which area you mean: `area_m2` is without the house and what lies on top, `outline_m2` is the whole outline. What is only
  planned on a surface takes nothing off it.
- Of a bank or a wall with a foot, name the height at both `ends` when they differ. `height_mm` is the one halfway along.
- `place_sigma_mm` is computed from all values. It is not the `sigma` somebody entered.
  With `place_not_determined` the place is not certain, however small the number is. With `two_places_possible` ask for one more distance; an estimate does not decide it.
- The preview of a change lists under `changed` with `moved` what lies elsewhere afterwards. Show the person from where to
  where and how far.
- An observation with `superseded_by` or `outdated_by` no longer counts. Do not quote its value as the present one.

## On a slope

- Height of the ground: `nosquare plot point R1 --below-floor 80cm`, from the finished floor of the ground storey; also at a
  corner of the house (`plot point A --below-floor 45cm`). The house stays level.
- A wall or bank between two levels has a top and a foot: `plot add garden-wall|bank --points W1,W2 --foot F1,F2`. All four
  points need a height. Without `foot` nobody can tell where the ground steps, and the depth of lines beside it is unknown:
  ask for it. The same holds wherever the ground between two points of a line is not straight.
- When the person knows the pitch of a bank: with `edit_model` and `bank`, or on the page for the ground, two of pitch, level
  distance and height are enough. Ask for the unit, per cent or degrees. Show what was computed, and say that nobody measured it.
- A garden wall on level ground: ask whether the ground is as high on both sides. If the person says yes,
  `prop set e-wall site.level=true`; otherwise the depth of a line below it stays unknown. Measured heights that
  differ from one side to the other count more, and `check` says so (`level_contradicted`).
- A wall that was torn down gets `state: removed`: depths beside it are unknown until the entry is taken out. Only one
  that was never there also gets `props: {site.mistake: true}`.
- Steps outside: `plot add steps --points <lower edge, then upper> --steps 8`.
- Fall of a driveway: follows from the heights of its corners. A wanted one: `plot fall e-driveway --from E4 --to E1
  --percent 2.5`, with the percentage the person names. When it is built: `plot built e-driveway-planned --since <day>`;
  if something was measured there on that day, it lists the values. Show them to the person, ask which were measured before
  the work and which after it, and answer as it says. Never answer that yourself.
  The same for planned steps and shafts; what stood on the same points is removed. Before steps are built, have the ground
  above every line there measured: afterwards the depth is unknown until it is measured again.
- Depths count from the ground as it is now. Before a surface is changed, ask for the height of the ground above every line
  under it; afterwards the depth is unknown until the new ground is measured there.
- An inspection shaft is a node `plumb:inspection_chamber`; the height of its cover is the dimension `height_above_ground`.
  Without pipes it goes into a system `plumb:waste_water`, `plumb:rain_water` or, when nobody knows, `plumb:drainage`.
- Steps and shafts can also be entered in the browser, on the page for the ground.

In the files: `foot` beside `line`, `grade: {from, to, fall, height, since}` on an area, `props: {site.steps: 8}`. Never say
that a wall or bank holds, how steep something may be or where water runs. That needs a professional.

## A new driveway, path or terrace over MCP

What is there stays as it is; the new one is planned over it. Everything goes into one `edit_model` call with
`observations`, and its preview already has heights and amounts under `new_surfaces`.

1. Ask how wide it is to be, where it starts and ends, where a car turns, what it is made of, and which way it is to fall by how
   much. Read what is there: `read_model part=overview id=plot`, then `part=object` for each surface, line and shaft nearby.
2. The surface, with one operation `course`: its middle line place by place, from the road to the garage, its width and the
   radius of its bends. The program works out the corners:

   ```json
   {"op": "course", "id": "e-drive-new",
    "course": {"width": "3.5m", "radius": "6m", "fall_percent": 2, "height_mm": -650,
               "along": [{"at": "7200,-7000"}, {"at": "7200,1500"}, {"between": ["G1", "G2"]}]},
    "values": {"name": "New driveway", "props": {"site.surface": "grass pavers"}}}
   ```

   A place is a point or `x,y` in mm, and may have a `width` or `radius` of its own; the width changes evenly from one place
   to the next. `between` ends the surface exactly at two places, such as both sides of a garage door. `G1` and `G2` stand
   for these two here: take the points of this plot, or two places `x,y`, that lie left and right of the door, not one behind
   the other. A point you name needs its place before: enter a new one in a change of its own. The radius is that of the
   middle line; without one the edges have a corner, and `outer_corner_mm` says how far it sticks out when the turn is sharp.
   `type` can be `path` or `terrace` too. Any other shape: `add` a `point` in `plot` for every corner, each with an
   observation `coordinate` (with `sigma`, and `source: statement`), and an `element` with `type`, `state: planned` and
   `outline`. `courses` in the preview has the smallest inner and outer radius, the width at each place, and `nearby` at both
   ends: what is missing to the boundary, the house or a garage, negative where the surface goes past it. `boundary` there
   says whether the boundary is recorded, only guessed or not known, `guessed` in `nearby` that a place is assumed, and
   `without_a_place` names garages nobody has placed: pass that on too. Corners on which something else stands do not move
   with a new course; `points_that_stay` names them, so ask whether that thing is to move as well. Pass these numbers on.
   Whether a car gets round is not among them: the person compares them with the vehicle, or tries it out.
3. The fall: `fall_percent` runs from the first place straight to the last, negative when the surface rises that way, and
   `height_mm` is that of the new surface at the first place, above the floor from which heights count, so mostly negative.
   There is one fall in one direction. For another one `set` `grade: {from, to, fall, height}` of the element, with two points
   of their own that lie in the direction the water is to take.
4. Its thickness, everything that is laid together: `{"kind": "dimension", "target": "e-drive-new", "param": "thickness",
   "value": 450, "sigma": 20, "source": "statement"}`. Only a number the person names. Without it there is no volume of the layers.
5. A garage or carport: `add` with `type: site:outbuilding`, `state: planned` and an outline. An edging: `type: site:kerb` with
   a `line` gives its length.
6. A drain, its pipe and a wallbox come after it with `change_plan`; a planned pipe has its depth below the new surface. A car
   to try the space is an element with `object: car`, `at` and `towards`; no turning circle is computed. `read_plan` lists all that
   is planned outside under `on_the_plot`.
7. Read it back: `part=object` with the id of the new surface. `new_surface.corners` say how far it lies above or below the
   ground: name the step at the road and at the garage. `sides` have the fall along each edge, `dig_m3` and `fill_m3` the earth.
   `ground_source` says who knows the ground: `survey` was measured, `plan` read off, `assumed` neither. The m³ are no surer
   than that; `earth_unknown` says why there are none. They hold for `computed_over_m2`: name `left_out_m2` and its reason,
   mostly the part beyond the boundary. Heights measured at its corners there close the gap. Without a recorded boundary the
   ground counts only between recorded heights. `also_planned_here` names other plans on the same ground, such as a second
   variant: never add up their amounts. An old surface keeps its area of today.
   `in_the_way` begins with everything in the ground: lines, shafts, trenches, found lines, and what has no place yet, or a
   second possible one, and may lie here. None of them is left out; `in_the_way_not_listed` counts the rest by kind. A line
   that ends at a device in the surface comes up there, so it never gets a "no". Name every one of them, with its depth
   and `depth_source`, or with what is `unknown` and which point has to be measured. `within_the_layers` is `yes`, `no` or
   `cannot be said`; the last one is no "no". Pass on `before_digging` every time, also when the list is empty.
8. Show it: `show_building` with `from: above`, and `drawing_link` with the site plan and what is planned.
9. Change it: `course` again with the same `id` gives it another outline and keeps the rest; or `set` the point or the
   `grade`. Back: `restore_version` with the version from before.

Never say which layers are right, whether the ground carries a car, or that water runs off. Permits, the road authority and
the owner of a line are for the person to ask.

## Lines in the ground

A line is a segment of a system, as inside. Outside its route goes over points of the plot, a device stands on one:

```yaml
nodes:
  - {id: "n-tap", type: "plumb:garden_tap", placement: {host: {point: "p-tap"}}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-tap", type: "plumb:pipe", from: "n-valve/out", to: "n-tap/in", route: [{via: "p-out"}, {via: "p-bend"}]}
```

- One segment may lead from the cellar to the gate. Give the point where it leaves the house its own name.
- Several lines in one trench: `plot add trench --points ...` over the same points; its depth counts for all of them.
- Depth: `nosquare plot point Bend --depth 60cm`, terrain to the top of the line. Only what somebody saw or measured.
  Where nobody knows it, leave it out: it is then shown as unknown. Never fill in a usual depth.
- Conduit, cable type and warning tape are properties, see `nosquare prop list --known`.

The best moment is the open trench: photo, distances to three corners, depth, before it is filled.

## Hints

`nosquare check` compares depths and distances to trees with `hints` in `model/plot.yaml`. Only enter limits the person
names; never fill in numbers from a standard from memory. No hint does not mean that a line lies as it has to.

## "Can I dig here?"

`nosquare dig --from A=4.2m --from B=6.8m` (or `--at S1`, `--line A,B --along 2m --out 3m`), `--within 2m` for a wider
circle. Pass on distance and depth with their ±, what is unknown, everything under "nobody has measured where", and always the last line: this is what is recorded,
no proof that the ground is free. Never answer "yes, it is free".

Somebody will dig by this. Say how certain a place is, and that lines are searched with a detector and dug free by hand.
