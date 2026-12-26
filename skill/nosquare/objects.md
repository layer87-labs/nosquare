# Furniture and other objects from a photo

The result is recognisable, not a construction drawing. Aim: one look at the photo, one question, one template, one or
two pictures. Never write coordinates of solids yourself; the CLI computes them.

1. **Look.** Say in one sentence what is there ("shelf, open, 2 columns, 5 shelves, no back"). `Nosquare object walls
   <dir> --room <room>` lists the walls with corner numbers, windows, doors and what stands there. From inside the
   room the first corner of a wall is on the left; match windows and doors with the photo to find the right wall.
2. **Ask once** for the 2 to 4 lengths that matter: overall width, depth and height, and where it stands (corner or
   distance to the next door or window). Known sizes in the picture help to estimate: door leaf 1985, seat 450, table 750,
   worktop 900, brick course 83, A4 297 mm. No answer: estimate, write it with `~` and say so.
3. **Template.** `nosquare object list` shows the library with its parameters. Prefer a library template with `--set`.
   Only if the shape differs: `nosquare object show <nearest> > <name>.yaml` in a temporary directory, change it,
   `nosquare object save <name> <name>.yaml <dir>`. 5 to 15 parts are enough; use `repeat` for boards and slats, leave out handles, screws, contents.
4. **Place.** `Nosquare object add <name> <dir> --room <room> --wall 1-2 --from-corner 1 --distance 0
   --set width=2400,depth=~45cm,height=~900`. Numbers without `~` count as measured by the person: only what they said.
   If it replaces a plain box that is already there: `nosquare object remove <old id> <dir>` first. Width runs along the wall it is placed at, depth into the room, also for a table that is fixed to a side wall with its short end. `--out` moves it off the wall, `--above` off the floor, `--turn` turns it, `--mirror yes|no` exchanges left and right.
5. **Compare.** `nosquare object view <id> <dir> -o <id>.png --corner <n>` from the corner nearest to where the photo
   was taken (without `--corner`: from the front; `--turn`, `--eye`, `--away` move the eye). Look at both once: number of parts, proportions, left and right, colour. Correct with `object set <id> <dir>
   --set ...` or by saving the template again. Stop after the second picture.
   Steps inside a room are the template `steps` (steps with a landing), never a box: only then does the plan show them and
   a walk through the building climb them. Ask for the number of steps; what nobody says is drawn as usual and marked. `depth` is that of the steps and the landing together.
   A light wall that does not divide the room is `partition`, a pane at the shower `shower-screen` (`width` is the thickness),
   a roof over the terrace `terrace-roof`, none of them a box. A terrace roof
   at the house: give a room and its outside wall, turn it by 180 and set the distance off the wall to minus the thickness of
   the wall; if the terrace lies lower than the floor of the room, set the height above the floor to minus that. Free in the
   garden it stands on the plot instead. A railing or anything else that is built in but has no type
   of its own gets `--fixed yes` (over MCP `place` with `fixed: true`): otherwise it counts as furniture, is missing in plans and
   disappears with the furniture. For glass or clear sheets use the colour `glass`.
6. `nosquare derive <dir>`, then `nosquare check <dir>`: through a wall, in front of a door, overlapping. Move it or ask.

Report: what was built, which numbers are estimated, and the 2 to 4 worth measuring. This is no inventory: skip small
things and ask before adding more than the person named.

## Parts of a template

The file has `object`, `params`, `colors` (optional) and `parts`; `object show table` prints a short example.

x runs to the right seen from the front, y from the wall into the room, z up; `at` is the left, back, lower corner.
`width`, `depth`, `height` are required parameters: the box around everything. Values are numbers or arithmetic with
parameters (`"height - top"`). Colours: `light_wood` `wood` `dark_wood` `white` `light_grey` `grey` `dark_grey` `black`
`metal` `fabric` `dark_fabric` `stone` `brick` `glass` `green`, or a name from `colors: {<name>: <one of these>}`, which lets
`--color <name>=white` change it later. No hex values.

| shape | fields |
|---|---|
| `box` | `size: [w, d, h]` |
| `board` | `size` and `thickness`; `lies`: `flat` [w, d], `front` [w, h], `side` [d, h] |
| `wedge` | `size: [w, d, height at the back]`, `front`: height at the front |
| `cylinder` | `at` is the middle of the foot, `radius`, `length`, `radius_top` |
| `tube` | `at` and `to`: middles of the ends, `radius` |
| `prism` | `outline: [[..], ..]`, `length`, `along: z` (x and y), `x` (y and z) or `y` (x and z) |

`repeat: [{count, step: [x, y, z]}]` or `span` (from the first to the last); two entries make a grid. A count of 0 or a
thickness of 0 leaves a part out. `corner: left` (or `right`) in `object`: that end, seen from the front, belongs into a corner of the room; the CLI
mirrors the object for the other corner.

## Properties

Glazing, frame, U-value, material, lock, year and so on: `nosquare prop list --known`. Dictated sentences go through `nosquare
obs parse "all windows in the kitchen are double glazed"`, which prints the command to run after a yes. Direct: `nosquare
prop set --type window --room Kitchen glazing=double`. Whether a pane is double or triple is not visible in most photos:
ask, or record "not known" with an empty value (`glazing=`). `risers=open` and `stringers=two` change the drawn stair.

A door with glass: `core.door_glass` is `none`, `part` (a pane) or `full` (the whole door); `core.glazing` is only the kind of glass. For
`part` ask for the size of the pane and enter it as `dimension` observations of the door: `glass_width`, `glass_height` and
`glass_sill`, from the lower edge of the door. Until all three are there the door is drawn without it. Do not fill in a usual size.

A double washbasin or sink is one object with `plumb.bowls=2`, and `plumb.taps` when somebody counted them; its width says nothing
about it. A smoke alarm is a device `elec:detector` with `elec.detects=smoke` (or `heat`, `carbon_monoxide`, `gas`, `water`, `motion`);
leave it out when nobody knows. Say nothing about where detectors have to be or how many are enough.

## Counting instead of placing, and the bill of quantities

Sockets, switches, radiators and the like do not need a place to be counted: "kitchen: three double sockets, one double
rocker" goes through `nosquare obs parse`, which prints `nosquare count set` commands to run after a yes. Count only what
is not placed in the plan. `nosquare quantities` lists windows, doors, fittings, frames and surfaces
(`--type window --storey "Ground floor"`, `--format pdf`). Read out what it lists as not recorded, and ask; never guess it.
