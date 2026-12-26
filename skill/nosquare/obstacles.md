# Furnished rooms: what cannot be measured as asked

Aim: under a minute per obstacle. Offer the alternative at once, do not discuss.

## Corner or diagonal blocked
- Value field `b` (or dictated "blocked"): recorded, not asked again. `300 b`: at least 300, kept as a bound only.
- Alternative: a mark on a free wall at a known distance from a corner, then measure from the mark:
  `nosquare point add --room kitchen --wall 1-2 --at 50 --to 3` (50 cm from corner 1 towards 2), then
  `nosquare plan --rooms kitchen --missing-only`.
- Without a diagonal the room shape rests on the plan. Say so.

## Measured between other things
Example "stair edge to wall instead of corner to corner". In a values file:
`{"17": {"value": "150", "from": "2", "to": "wall:3-4"}}` (perpendicular from point 2 to the wall between 3 and 4) or
`"to": "1a"` (another point of that room). A point that does not exist yet: `nosquare point add` first.
If neither end is a point or wall of the model, ask which corner or wall it was; do not record it.

## Roof windows
Two numbers place one: along the wall below the slope from a corner to its near side, and from the floor straight up to its
lower edge. Two are its size: width, and height up the slope.
`nosquare fixture add --room attic --type core:roof_window --wall 1-2 --from-corner 1 --distance 140 --edge near --width 66 --height 118 --sill 120`

## Solar panels
Ask which side of the roof and which panel (width, length, power from its data sheet); `nosquare planned list` names the
sides. Record roof windows, chimneys and devices on the roof first, the panels go around them. Then `nosquare planned apply` with
`panels: {roof: e-roof, plane: south, width: 1134, length: 1762, power: 440}` and say how many fit. 1134 × 1762 is only a
usual size: say so if you use it. Structure, fixing, wind, snow and the electrical design are for professionals, and no yield is
calculated: do not guess one. Single panels move with `panels: {id: e-solar-1, move: {panels: [[3, 9]], right: 0, up: 30}}` (row and
column, mm); say why if a place is refused. After that all planned panels on this side of the roof keep
their places, those of other fields too; `straight: true` lays the side in rows again.

For the shade ask for the latitude (one decimal) and for a compass reading at one side of the house (sides A, B, … in `nosquare
planned list`), and what stands next door: `sky: {latitude: 51.2, facing: {side: A, degrees: 180}}`, `shade: {height: 9000,
eaves: 6000, beside: {side: B, start: -1500, distance: 0, width: 8000, depth: 10000}}`, a tree with `crown` instead of width and
depth. The same with `id` changes one that is there; without a place it stays where it is. Look up no address. If the direction is only estimated, set `estimated: true` and say so with the result.

## A thing on no plan (chimney, column, kitchen unit)
`nosquare obs parse "chimney 34 deep, 59 wide, 3.10 from the back wall to its outer side"` returns what was understood
and at most one `question`. Find the wall numbers from the sheet's plan and the photo; say which wall you took.
Then:
`nosquare fixture add --room living --type core:chimney --wall 2-3 --from-corner 2 --distance 310 --edge far --width 59 --depth 34`
`far`: the distance reaches the far side of the thing; `near`: its near side. Sizes read from a photo: `--assumed`,
and `--evidence <photo file>`. Never state an estimate as measured.
