# Survey workflow

Measuring method for a layperson with a laser distance meter and a folding rule. Status 2026-12-23. Numbers without a source are **[assumed]** and still to be checked on a real house. Measured on synthetic houses: [accuracy report](reports/phase-0.md).

## 1. Instruments and what they deliver

| Instrument | Used for | Uncertainty per measurement (1 σ, practice) |
|---|---|---|
| Laser distance meter | room sides, diagonals, heights | 3 mm (device typ. ±1.5 mm [verified, Bosch]; the rest is placement, plaster, tilt) |
| Folding rule, tape | short lengths below 2 m: reveals, frames, thicknesses, distances to a corner | 2 mm |
| Cross-line laser (recommended) | horizontal reference line in the room | 2 mm within the room, 3 mm per transfer through a door |
| Spirit level 1 m or plumb line | wall lean | 2 mm per metre of height |
| Photos | evidence, position of pipes and cables, window division | no dimension unless a scale is in the picture |
| iPhone LiDAR | secondary source, completeness, gross errors | 20 to 50 mm (studies: 1 to 10 cm [verified]) |

## 2. Basic idea: points, measurements, redundancy

- Every room corner is a **measuring point** at reference height (about 1 m above the floor, on the line of the line laser). Opening edges and wall kinks are further points.
- What is measured are **distances between points**. A room with n corners has 2n − 3 degrees of freedom, a quadrilateral 5. Four sides and two diagonals are 6 measurements: one redundant.
- One redundant measurement shows **that** something is wrong, not **what**. An error is localised only by a second, independent check. The cheapest is the **dimension chain**: every wall once in one go and once in sections (corner, opening edge, opening edge, corner). The sum must equal the overall length. That catches transposed digits and misreadings where they arise.
- Right angles are never presupposed. They follow from the diagonals, or they do not.

## 3. Measurements per room

| Group | Measurements | Required from level |
|---|---|---|
| Sides | every wall corner to corner at reference height | 1 |
| Diagonals | with 4 corners both, at least one; with more corners every visible one, at least n − 2, so that every corner lies in a triangle | 1 |
| Dimension chain | per wall the sections to every opening edge | 1 |
| Subtotal | on a wall with two or more openings: corner to the end of the first opening. Splits a long chain, so that a wrong section can be named | 1 |
| Brace | one opening edge to a corner across the room, as a check of the whole room | 1 |
| Room height | floor to ceiling at one point | 1 |
| Heights at points | from the reference line down (floor) and up (ceiling) in every corner and in the middle of the room | 2 |
| Wall thickness | at **both** edges of every opening (inner reveal depth + frame + outer, or directly through the open door) | 1, links the rooms |
| Crosswise at a door | both diagonals through the open door, edge on this side to the opposite edge on the other | 1, stops the next room from sliding along the wall |
| Wall course | gap between a taut string (corner to corner) and the wall at the edges of the openings | 1 where walls bulge more than about 5 mm, else 3 |
| Wall lean | distance plumb line to wall at top and bottom | 2, when visibly leaning |
| Roof slope | knee-wall height, height where the ceiling turns horizontal, horizontal distance between the two | 2 |
| Roof window | corner to its near side along the wall below, floor to its lower edge straight up, width, and height up the slope | 1 |

**Order of benefit** when time is short: sides, one diagonal per room, then door by door everything that belongs to it (sections on both sides, thickness at both edges, crosswise). A single value at a door brings nothing; the set does. `nosquare status` names the next most useful ones and says what the survey is good enough for: a 3D view or a drawing.

Level 1 is the simple room (17 to 21 measurements, about 26 with the links to its neighbours), level 2 the deformation-true one (30 and more). The level is chosen per room (levels of detail in data-model.md).

## 4. Reference line and heights

1. Set up the line laser in the room, line at about 1 m. A pencil mark at every corner: this is the **room line**.
2. Two measurements at every point: line to floor, line to ceiling. Floor slope, ceiling course and clear height follow without any further assumption.
3. **Transfer into the next room:** place the laser so the line falls through the door onto both sides, or set a mark in the door frame and measure mark to room line in both rooms. Every door is a transfer; two routes to the same room form a loop that has to close.
4. **Transfer to the next storey:** measure vertically in the stairwell or along a continuous edge (room line below to room line above), preferably at two places.
5. Level ±0.00 is the top of the finished floor at a named point on the ground floor (usually behind the front door).

Without a line laser: floors are assumed level and walls plumb, as visible, weighted observations. Measure clear heights per point, floor steps at the doors with the folding rule (`level_transfer` between the two sides), storey heights in the stairwell, and lay a spirit level on every floor or wall that looks off (`level_reading`: offset in mm over the length of the level). A reading replaces the assumption for that surface.

## 5. Order

1. The topology exists (from a plan, a sketch or a description); `nosquare plan` produces the sheets.
2. Storey by storey, room by room along the sheet's walking order. Per room: mark the room line, sides, diagonals, chains, heights, then openings.
3. Report values after every room. Feedback arrives while you still stand in it.
4. Then the links: wall thicknesses at doors, height transfers, finally outside dimensions (building lengths, wall thickness at windows) as the big ring closure.

## 6. The measuring sheet

`nosquare plan` writes an A4 PDF with form fields, one field per value, to be filled in on a tablet. The program is one static binary; it writes and reads the PDF itself and needs no other software.

- Page 1: what the data are good enough for so far (per storey, and rooms that differ), and what is missing per priority. The grade comes from the uncertainty of the corners alone.
- When there is something to report: values to measure again, and blocked values with an alternative.
- Per storey: a plan with the rooms in walking order, corner numbers and numbered openings.
- Per room: a small plan (corners `1`, `2`, … clockwise from the top left; `3a`, `3b` edges of opening 3; `B1` beam ends; `H1` helper marks) next to the fields: walls, diagonals, sections along a wall, string distances at opening edges, heights, beam. Rooms with more than four corners get every visible diagonal, the ones that fix the shape first.
- Openings in one table: width, height, sill, wall thickness at both edges, and through each door the two crosswise distances. Then spirit-level readings, floor steps, storey height and a remarks field.
- `--priority 1` is the minimal set (every room's shape and how the rooms join), `2` (default) adds checks and detail, `3` is everything. `--rooms` keeps it short. Expected values are printed in grey.
- Once a room has measurements (or with `--missing-only`), the sheet asks only for what a drawing still needs: the values that help most until every point of each room, the edges of its doors and windows too, is determined and accurate enough for a drawing, one ceiling height per room, and openings, beams and stairs. Measured values are printed, not asked, except where the solver doubts them. Page 1 says how good each room is now and is expected to be afterwards. `--missing-only=false` asks everything again. For more than 30 rooms the shortest list is not worked out; what is missing is asked by priority.
- Every door between two rooms is asked for with the wall thickness at both jambs and both crosswise distances. Where the model gives the door's edges on one face only (`jambs.outside` left out), `plan` adds the two points on the other face: they are topology and carry no measure. The far room counts as open at that door until the values are in. Where their order on that side is not certain, it says why and leaves the model alone.
- When lines were found in the walls of a room, from this side or from the room behind, one line says so with their numbers and where to see them. For a room that cannot be drawn yet that is the list of found lines. A line found high up or below the floor in another storey is named with a line of its own when nobody can tell whether it runs here, because the height of a storey is missing.
- Field names are stable keys, field numbers are recorded under `sheets/` in the building directory, so a returned PDF, photo or list maps back without guessing.
- Values are in cm. A value written in metres is recognised from the expected value and marked for read-back. After a value: `~` approximate, `b` measured to furniture only (a lower bound, not a measurement); alone `b` blocked, `x` does not apply.

`nosquare obs import` reads the PDF back. Doubtful values (outside the window, factor of ten, swapped digits) are held until a person confirms them, and values that do not fit the others are reported in the language of the sheet. A scan, photo or flattened PDF is not rendered: the command lists the expected fields, a person or model reads the file itself and passes the values with `--values`.

Limits of a returned PDF: 32 MiB, 200 000 objects, 64 MiB of compressed content; encrypted files are refused.

## 7. Reporting values

**Voice format** (spoken freely; the skill understands this form reliably; German example, since that is the usual input):

> "Raum A. M17 drei Meter zweiundvierzig Komma fünf. M18 zwei sechsundachtzig. M19 fällt aus, Schrank davor. Höhe A3 unten eins null zwei, oben eins vierundfünfzig."

Rules for the AI:
- Numbers are understood as metres with decimals or as centimetres; the unit is decided by the expected value, never guessed. If a value fits the expectation window in no unit, the AI asks. German number words, "Komma", "Meter", "Zentimeter", "Milli" and digit-by-digit speech are parsed by the CLI (`nosquare obs parse`), with tests, not by the model alone.
- **Read-back is mandatory**, in millimetres and with point names, in the user's language: "M17, A1 nach A2: 3425 mm. M18, A2 nach A3: 2860 mm. M19 ausgelassen. Stimmt das?" Only after "ja" is anything written.
- A correction overwrites nothing. It is a new observation that supersedes the old one (reason: "misheard", "re-measured").
- Skipped measurements are recorded with a reason; the AI proposes a substitute.
- The AI invents no value and does not round.

**How the AI asks** (always concrete, at most three items at once):
- Missing: "Room B can still shift. The diagonal B1 to B3 (M31) helps most."
- Contradiction: "The chain on wall A2–A3 gives 2874, the overall length 2860. 14 mm difference. Nothing tells which part is wrong. Please measure this wall again, all parts." Only when the tool says "most likely this one": "Most likely M22 (corner to window edge). Please start with M22."
- Real deviation: "The floor in the chamber lies 100 mm above the hall; two routes agree within 3 mm. Is there a step? Then I record it as confirmed."

## 8. How redundancy finds errors, and the limits

| Check | Rule | Consequence |
|---|---|---|
| Expectation window | value deviates more than 15 % or 300 mm from the plan or approximate value | immediate question before saving |
| Double measurement | two measurements of the same quantity differ by more than 5 mm | both stay, a third is requested |
| Chain closure | sum of sections minus overall length greater than 3 mm + 1 mm per section | contradiction on this wall |
| Adjustment | standardised residual above 3 | "please measure again": chance can still explain it (`measurement_doubtful`, a warning) |
| Adjustment | standardised residual above 4.5 | contradiction (`measurement_conflict`, an error). The value no longer shapes the room |
| Loops | height or position loop does not close within 3 mm × square root of the number of transfers | repeat the transfer |
| Plan against measurement | more than 30 mm difference | note "plan deviates", not an error |
| Conspicuous | step above 10 mm, wall more than 10 mm per metre out of plumb, angle more than 2° off 90° | finding to confirm, not an error |

Values that explain a disagreement equally well are reported as one group ("one of these three"), not as a ranking: with a single check in a room the measurements cannot tell them apart. So that nobody has to repeat all of them, the tool says where to start. That is a guess from two things: whether a usual slip explains the value (two digits swapped, 630 for 603; a metre too many or too few or the first digit lost; ten centimetres; metres for centimetres; one end held at the neighbouring point, such as the other edge of a door), and whether the room has square corners without it, as most rooms do. A guess changes no value, and a value that was measured again with the same result is not asked for first again.

The words follow how sure the guess is:

| The tool says | When |
|---|---|
| "most likely this one: start here", with "it would fit if it were 6030 mm" where a slip explains it | the guess gives this value a chance of at least 80 % |
| "measure this wall again, all parts", with the room and its two corner numbers | no value is that likely, but the parts along one wall (corner, edge of the door, other edge, corner) together are. They explain a mistake almost equally well |
| "start with this one", and that nothing tells which one is wrong | neither |

How often that is right, in random surveys with one wrong value each, counted where several suspects explain it:

| | Rooms, one in five not square | Rooms, none square | Whole houses |
|---|---|---|---|
| Cases with several suspects | 1821 | 1808 | 1636 |
| The value named first is the wrong one | 96 % | 85 % | 64 % |
| The chance the guess gives it, on average | 92 % | 86 % | 65 % |
| "Most likely this one": how often said, how often right | 1571, 99 % | 1312, 94 % | 578, 90 % |
| "This wall again": how often said, how often the wrong value is on it | – | – | 888, 97 % (3.5 values on average) |
| "Start with this one": how often said, how often right | 250, 76 % | 496, 62 % | 170, 45 % |

`go run ./internal/cmd/benchmark -repeat -houses 100 -first-seed 20000` repeats the table (rooms of four walls and two diagonals; houses with `normal` and `full` survey, empty and lived-in, 15 wrong values each; use `GOMAXPROCS=1` for one core). The guess was tuned on seeds from 10000 to 10059. It is weakest with small mistakes in a house: there "most likely this one" is right in 74 %. One in five wrong values of the benchmark is held at a neighbouring point, exactly as the guess assumes; how often people really do that is not known. Two wrong values that affect each other are not counted here.

How much the measurements really scatter, and how straight the walls really are, is estimated from the survey itself before anything is called wrong. Plan values and assumptions give way to measurements and never accuse one. Without redundancy (sides only) no error can be noticed at all.

Limits the sheet states openly: a room without a diagonal is not determined. A room that hangs on the rest by a single wall thickness can rotate about that place; the software then asks for a second linking measurement. Nothing is guessed behind built-in furniture.

## 9. Measuring windows and doors

Each opening gets its own small sheet with an elevation sketch from inside.

| Measurement | How | Count |
|---|---|---|
| Position in the wall | left and right reveal edge to the room corners (part of the dimension chain) | 2 |
| Clear width of the reveal | top, middle, bottom | 3 |
| Clear height | left and right, sill to lintel | 2 |
| Diagonals of the opening | only when visibly skewed | 2 |
| Sill height | floor to top of sill, plus room line to sill | 2 |
| Lintel | underside of lintel to ceiling or to the room line | 1 |
| Inner reveal depth | wall face to frame, left and right | 2 |
| Frame | visible frame width at the sides, top, bottom; frame depth | 4 |
| Wall thickness | with the sash open, folding rule through the opening, at both edges | 2 |
| Outside (when reachable) | outer reveal depth, outer clear width and height, sill projection | 4 |
| Extras | roller-shutter box (height, depth), division and opening type of the sashes, handle side: by photo and spoken note | photo |
| Shutters outside | only at windows that are to get a shutter; where one is there already the sheet stays as it was. Width at the top, middle and bottom, height left and right, each from wall to wall outside, and by the kind depth of the reveal, room above and beside | folding rule |

Doors additionally: both crosswise distances through the open door, threshold or level change between the rooms, hinge side, swing direction, frame dimension, clear passage width and height.

Every measurement names its **reference** (reveal, frame outside, glass, structural opening); without a reference it is not accepted. Note on the sheet: for ordering a window the window fitter measures themselves; the model does not replace that.

## 10. iPhone LiDAR as a secondary source

- Capture with a RoomPlan-capable app, export as USDZ or JSON [assumed: export format differs per app].
- The import creates observations with large uncertainty (default 30 mm) and source "lidar". They fill gaps, improve start values and reveal gross errors (a forgotten niche, a swapped wall) but do not noticeably move a laser measurement.
- Point clouds and meshes are stored as evidence files (outside git or via Git LFS), not as a geometry source.
- Sensible use: first one scan per room for topology and the measuring sheet, then targeted laser measurements. Whether that saves time is shown in phase 8.

## 11. Outdoors

The plot is measured from the house. `nosquare plan --plot` prints a sheet for it: a plan of the house with a letter at every corner (`A`, `B`, … clockwise as seen from above, the same letters every time as long as the outline stays), a row for each point whose place is not certain or not checked yet, and empty rows for new points.

1. Give each point a short name and measure its distance from **three** corners or boundary stones, in metres, tape or laser straight and level. Two distances fix a place, the third shows a mistake. On a slope hold the tape level and plumb down.
2. Where a point lies in line with a wall, two distances leave two mirrored places. Take a third point off that line. Near a wall it is quicker to measure along the wall and square away from it.
3. Boundary stones first: from there the far end of the garden is measured with short tapes.
4. Height: how far the terrain lies below the finished floor of the ground storey, with a laser level or a string and spirit level.
5. Depth of a line: from the terrain to the top of the pipe or cable, only where it is seen, best while the trench is open. A usual depth is never written down as one.

`nosquare obs import` reads the filled sheet back, adds the new points to `model/plot.yaml` and holds what does not fit, as for a room. The letters mean the corners they had when the sheet was printed, also when the house has got another corner since. Distances are in metres, heights and depths in cm: a depth like 0,8 is held, because it was probably meant in metres. Single points go in directly:

```sh
nosquare plot list                                              # corners with their letters, points, and what is missing
nosquare plot point S1 --kind boundary_stone --from A=7.26m --from B=15.93m --from D=15.34m
nosquare plot point Tap --line B,C --along 2.40m --out 0.30m --depth 45cm
nosquare plot boundary S1,S2,S3,S4 --name Garden
nosquare plot add fence --points S1,S2 --height 1.2m
nosquare plot add tree --name "Apple tree" --points Apple --crown 4m
```

`plot list` says of a point with estimated coordinates that its place is estimated and how exact it is. That is something else than two possible places: distances from two or better three corners of the house make it exact.

A plot nobody has measured can begin with a guess: the page for the ground on the server makes a rectangle from the area, the width and the distance from the house to the street, and shows how. Its corners count as guessed until somebody measures them.

A length needs its unit (`60cm`, `4.20m`); a `~` in front marks an estimate, for example a distance that was paced off. A value that is measured again replaces the one before.

### On a slope

A row of the sheet that is named with the red letter of a house corner and has nothing but a height is the ground at that corner. Where a wall or bank separates two levels, measure points along its top and along its foot, each with its height. On the command line:

```sh
nosquare plot point A --below-floor 45cm                              # the ground at a corner of the house; the house stays level
nosquare plot add garden-wall --points W1,W2 --foot F1,F2             # the ground jumps from the top to the foot
nosquare plot add bank --points T1,T2 --foot B1,B2
nosquare prop set e-low-wall site.level=true                          # a garden wall with the same ground on both sides
nosquare plot add steps --points B1,B2,T2,T1 --steps 8                # the lower edge first
nosquare plot fall e-driveway --from E4 --to E1 --percent 2.5         # plans a surface, beside the one that is there
nosquare plot built e-driveway-planned --since 2027-05-01             # from that day on heights and depths count from it
nosquare plot built e-steps-2 --since 2027-05-01                      # the same for planned steps; steps on the same points are removed
```

When something was measured there on that very day, `plot built` lists it with a mark, also what was replaced since. Answer with `--measured before:MARK` or `--measured after:MARK` the work: depths count from it. If it was both, it says how to go on.

Before a surface is changed or steps are built, measure the ground above every line under it. Otherwise nobody can say afterwards how deep the line lies.

### Before digging

```sh
nosquare dig --from A=4.20m --from B=6.80m --from C=9.10m --within 1.5m
nosquare dig --line B,C --along 2m --out 1.50m
nosquare dig --at S1
```

It lists every line, device and trench that may lie within the distance (1 m unless `--within` says otherwise): how far away, how deep, and the uncertainty of both. A line that would lie within the circle if its place were off by twice its uncertainty is listed too. `~` marks a depth that was not measured on site; between a known and an unknown point the depth is unknown. The place asked for is not stored.

A line, device or trench that is recorded but has a point nobody measured has no place at all. It is named in every answer, whatever the distance, because it may lie here as well. Distances to devices are to their corners.

A found line (`nosquare found`) with spots in the garden is listed too: straight between its spots, although nobody knows its way there or beyond. One seen further away, up to 10 m, is named separately: it may pass here.

The answer covers what somebody recorded and nothing else. It never says that the ground is free: plans of the utilities, a detector and digging by hand stay necessary.

## Sources

- Bosch GLM 50 C, technical data: https://www.bosch-professional.com/lb/en/services/downloads/user-manuals/200356428/en-GB/5230656651.html [verified]
- Comparison of iOS LiDAR apps (ISPRS 2024): https://isprs-archives.copernicus.org/articles/XLVIII-2-W8-2024/431/2024/ [verified, abstract]
- Accuracy levels of building surveys (Eckstein/Gromer, "Genauigkeitsstufen"): https://katalog.bibliothek.kit.edu/bib/13074 [verified: existence and four levels; tolerance values differ between secondary sources, original not read]
