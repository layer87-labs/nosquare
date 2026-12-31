# Changelog

What users notice, newest first. Versions follow [Semantic Versioning](https://semver.org/); before 1.0 a new minor version may change file formats, and says so here.

## Unreleased

### Fixes

- Search engines may list the example pages (`/examples`). All other pages stay marked `noindex`. The examples are on by default: set `NOSQUARE_EXAMPLES=false` if your server should show none. (#308)

## 0.16.0 — 2026-12-27

### Features

- AI clients: a new driveway, path or terrace can be planned to the end. The answer says how high each corner of the new surface lies above or below the ground, how each side falls, and how much earth goes and comes in m³; with the thickness of what is laid also down to its bottom, and the m³ of the layers. The preview shows it before anything is stored. What nobody has measured or entered is named and not made up: without the height of the ground at three places in it or near it there are no m³ of earth, and assumed heights are called assumed. Two variants on the same ground are computed each for itself. Beyond the boundary of the plot the ground is only known where its height is recorded at every corner, and without a recorded boundary it is only known between the recorded heights. How many m² the earth leaves out for that reason is said. (#258)
- AI clients: what is in the way of something planned outside: first every line, shaft, trench and found line, also those whose place is not known or for which a second place fits the measurements, then surfaces with their m², walls and trees. For a line the answer says how deep it will lie below the new surface where it lies highest, who knows that depth, and whether the layers reach down to it: yes, no or cannot be said. It is no proof that nothing else is there, and every answer says so. (#258)
- Site plan with what is planned: the new surface lies visibly over the old one, with its area, and stands in the table of areas, marked as planned. Planned garages and sheds are drawn too. (#258)
- AI clients: a picture from above reaches as far as what is planned outside. The guide has a recipe for a new driveway. (#258)
- AI clients: a new driveway, path or terrace from its middle line, its width and the radius of its bends, with `course` in `edit_model`. The width may differ from place to place, and an end can lie exactly between two points, such as the sides of a garage door. The program works out the corners, and the answer has the smallest inner and outer radius, the width at each place, and what is missing to the boundary, the house or a garage. It does not say that a car gets round. Where the boundary is only guessed or not known, it says so. The same step again gives the surface another outline; a wall, fence or line that stands on one of its corners stays where it is. What is stored is an ordinary outline. (#258)
- AI clients: `read_plan` names planned surfaces, garages, trees and the like outside, with their area or length. (#258)
- Elevations and sections with the plot and what is planned show planned garages and trees, elevations planned surfaces too, dash-dotted, with their names below the drawing. (#258)
- `nosquare check` names layers (`build_up`) of something on the plot that the building does not have, and a property there that looks like one of the program and is none, such as `site.surfce`. The building opens as before. (#258)
- 3D view: a roof looks like one. Tiles, slate, standing seams, sheets and gravel are drawn by the recorded covering, with real tiles along eaves, verge and ridge, and eaves and verges are clad in wood: at the eaves square to the roof, unless another cut is recorded, as deep as the rafters, then along the slope up to the wall. What nobody has entered is drawn as is usual, and the card of the roof says so. Quantities, drawings and IFC files stay as they are. A roof that is only planned is drawn solid too, no longer see-through with dashed edges; to see an existing roof below it, choose "Today" instead of "With plan". Pictures for AI clients have the colours of covering and cladding. (#241)
- The page "Roof" has "Look": covering, colour, and what is in front of and below the overhang, for the whole roof or for one edge: wood, sheet metal, plaster or open; along the slope, as a level box or with the rafters in sight. AI clients set `covering_color`, `trim` and `trims` with `edit_model`. `nosquare check` says where a level box has no room or would cover a window. `geometry.json` is format 1.11 for such a roof, and versions before this one refuse a building with these fields. (#241)

### Fixes

- A planned driveway can be discarded on the page "Ground" also when its thickness, a property or a note was entered. What was said about it goes with it, and so do the corners a course worked out for it. A point that somebody measured, or that something else stands on, such as a found line, stays. `edit_model` does the same with the corners. The same holds for the links to other programs when `change_plan` or `edit_model` takes something away. (#258)
- German: what does not fit together in a building is said in German, also when an entry is refused. (#258)
- The site plan with what is planned shows planned trees, fences, hedges, walls, gates and banks, dash-dotted, and names below the drawing everything that is not there yet. Floor plans, plans of lines and plans of what lies outside that have the plot name it too. Elevations show planned fences, hedges, walls, gates and banks too. (#258)
- The page "Ground" no longer lists each corner a course worked out for a planned surface: one line per surface says how many there are, and the surface is drawn dashed. The fall names what lies at its two ends, such as the gate or a side of the boundary. (#258)
- "What lies here?" calls a point outside by the name that the lists of the page have. (#258)
- An old driveway or lawn no longer has 0 m² as soon as something new is planned over it. The site plan, the list of quantities, `nosquare plot list`, the answers to AI clients and pictures without the plan show it as it is today. `geometry.json` only has something new when a shed was recorded before a surface and something is planned or gone: which surfaces lie below it. (#258)
- "What lies here?", `nosquare dig` and AI clients name lines that are drawn further away but may lie here, because a second place fits their measurements, and the point that one more distance settles. They also say when a line comes up to a device here. (#258)
- Pictures for AI clients no longer say that a place was not measured when a surface is only covered by something else. (#258)
- A roof that is only planned, or that is gone, no longer adds pieces of wall to the house as it is, in the worst case across a window. With the plan, a planned roof counts. Nothing is stored differently; the pieces are gone when a building is opened. (#267)
- No narrow slot is left any more between a dormer and the roof below it where a side wall of the dormer is too low. (#267)
- A dormer that stands ahead of the other attic walls is closed at the side from its front on, also where its side wall is missing, too low or only planned. (#281)
- A dormer above rooms whose ceiling ends below it is closed: no narrow slot is left between its front and its side, and an inner wall below it no longer leaves the whole side open. (#285)
- That also holds for a dormer roof that ends in front of the main roof, one in steps, two slopes one behind the other, and one that is narrower at the back. (#289)
- The sides of a higher part of a dormer end at the lower part beside it. Before, they went on down through the room and across the window. No piece stands across the room any more where one dormer roof goes on behind another. (#289)
- Pieces at the corners of a dormer no longer fill the same space twice. (#289)
- No strip of wall a few millimetres thick stands in front of a window any more, neither from the storey below a dormer nor where the walls lie slightly beside the outline of the house. (#279)
- Heat loss: when a room or storey cannot be computed, the estimate leaves it out, names it and goes on with the rest. Before, there was no estimate at all. The total then says "without Ground floor", the page is headed "What is known so far", and `heat_loss` and the preview of `write_heat` have `lacking` and `gaps`. The same goes for a room or storey whose dimensions are missing. (#273)
- Heat loss: a wall that is in the model but could not be computed is no longer called gone. Whoever enters a value for it reads that reason instead of "no such part of the house". (#273)
- Drawings: when one drawing cannot be made, its sheet says so and why, and all others are there. Before, a defect in one of them ended the whole program. Walls, rooms and stairs that are missing on a sheet or not exact are named in its title block. That also holds for what decides which drawings there are. (#273)
- IFC: a shape that cannot be computed is left out, and the file names it with the reason, in `Nosquare_Missing` of the building. A room stays with its size, only without a body. Windows and doors in a wall that is missing are named too. `nosquare export ifc` lists what is missing. (#273)
- Shade on solar panels: something whose shape cannot be taken apart still casts shade, a little more than it should and never less. Before, its top and all that came after it could be missing without a word. When parts of the building itself could not be computed, the note says so. (#273)
- A defect of the program in the points of the plot costs the plot and what stands on it. The house opens, and `check` does not ask for measurements or see contradictions for that reason. (#273)
- A side of a roof whose corners lie on one line is no longer listed with an area of 0 or as "measurements are missing". `check` says that a corner is wrong or missing. (#273)
- The reason why something could not be computed is in German in a German sentence. (#273)

### For programs that use the Go packages

- `draw.Model.Draw` returns `([]*fault.Panic, error)` instead of `error`, and `draw.Model.Previews` returns `([]byte, []*fault.Panic, error)` instead of `([]byte, error)`. The panics are those that cost only a part; write them to a log. `Sheet.NotMade` says why a sheet has no drawing.
- `ifc.Write` returns `(ifc.Written, error)` instead of `(ifc.Count, error)`. `Written` contains the `Count`, so its fields are read as before, and adds `Lost` and `Defects`. `With` of a `Lost` is the wall for whose sake a window or door is missing.
- `heat.Envelope` has `Lacking`, and `Partial` is also true when whole rooms or storeys are in no figure. `geometry.Geometry.Lacks` says whether a whole step could not be computed.

## 0.15.0 — 2026-12-27

### Features

- AI clients: "show me the house" works in the chat. You get a picture of the house, a storey or a room, from a side, a corner or from above, with or without the plan, in the colours of the 3D view. The words beside it say what is planned, what is only estimated and what is missing in it. It is a view and no basis for dimensions. (#229)
- AI clients: a heat pump, its pipes, the panels on the roof and the house next door are one change with one preview and one version, no longer one for each. If one step has a mistake, the answer names it and nothing is stored. (#229)
- AI clients: a new piece of furniture can be entered as planned in one step. What is only planned counts as wanted, not as measured. (#229)
- AI clients: "go back to yesterday's version" works in the chat. You first see what would change, then the earlier state is stored as a new version. Nothing is lost, and you can go forward again. (#229)
- Dark oak, larch, beech, timber and plain wood are known as materials. Beams, posts and rafters have the colour of their own wood in the 3D view, no longer one colour for every wood. (#252)
- The eaves of a roof are cut square to the slope and no longer always plumb. Sections, elevations and the 3D view change for that reason. Nobody has measured the cut, so it is shown as assumed. The page "Roof" has it under "More", for the whole roof or for one eaves: square, plumb or level. AI clients set `eaves_cut` or `eaves` on the roof with `edit_model`. Where the ends of the rafters are recorded, the roof follows them; a wall, another roof or a house next door right at the edge keeps it plumb, and so does a hip with two pitches, whose corners would stay open otherwise. Areas, quantities, solar panels and gutters stay as they are. (#227)
- `ends` of a rafter or beam takes `level` too, and a pair when both ends differ. A rafter without `ends` follows the eaves and no longer sticks out below. (#227)
- `geometry.json` is format 1.10 for a building with a pitched roof. Versions before this one refuse a building with `eaves_cut` or `eaves`, so going back needs a version of the building from before. (#227)
- 3D view: one button "Show" for everything that can be switched on and off: roof, furniture, names, ceiling, houses next door and the plan. A dot says that something is hidden, "Show everything again" brings it back. Key `S`. (#230)
- 3D view: a shorter toolbar. Wireframe, control relations, lamps and shutters are under "More", names under "Show". On a phone six buttons are in sight and nothing has to be pushed aside; X-ray, sizes, measure and reset are under "More" there. All keys stay, new are `T` for furniture, `K` for the ceiling and `U` for next door. (#230)
- 3D view: the ground floor with its garden. "With plot" now keeps that storey and shows terrace, steps, paths, plants and what else stands around the house. Links remember it (`garden=1`). (#230)
- 3D view: the ceiling of a storey or a room seen from above, its beams alone or all of it with the slab above, in the colour of the recorded material and grey as long as nobody has recorded it (`ceiling=beams`, `ceiling=whole`). (#230)
- 3D view: houses next door can be switched off, faint or solid (`around=…`). They are off at the start; with planned solar panels they show faintly as before. (#230)
- 3D view: solar panels look like panels: dark glass in a frame with a shadow on the roof, and cells when you come near. Planned ones are drawn solid too, and their card says that they are planned. They stand where they stood before, 8 cm off the roof. That distance is only drawn: the card says that nobody has entered it, and so does a measurement that ends on a panel. Area, power and shade do not change. A roof surface recorded with the material photovoltaics has the same darker colour. (#240)
- Solar panels: which rafters lie below them. The 3D view shows them through the panels as long as the field is selected, and the card says how many there are, how far apart, how far from the edge of the roof and where the numbers come from. `nosquare draw --type panels` and `drawing_link` make a drawing with dimensions, and `read_plan` and `nosquare planned list` name them. A rafter that is interrupted by a roof window, turned, at another height than its neighbours or only planned is shown as such. Only rafters that somebody recorded count; without them it says how to measure them. Hooks, rails and loads are not worked out. (#242)
- Solar panels: all panels of a building at a glance, with one line for each side of a roof: panels, kWp, share, loss by shade, and kWh a year where a yield was entered. They are on the page with the solar panels, in the card of the 3D view, in `nosquare planned list` and in `read_plan`. A click on a side in the 3D view shows its panels alone and lets the others step back. (#255)
- Solar panels: a button "Panel plan as PDF" for each field on the page with the solar panels and in its card in the 3D view. The drawing has the panels with their distances to the edges of the roof, also where nobody has entered rafters, and then says so. Everybody who may see the building can open it. `nosquare draw --type panels --field` and `field` in `drawing_link` draw one field alone. (#255)
- Solar panels: the counter battens and battens below them can be shown too, in the 3D view, on the drawing (`nosquare draw --type panels --battens`) and in `read_plan`. The card has switches for rafters, counter battens and battens side by side. The battens come from the layers of the roof; thickness, width and spacing are named with their source, and what nobody has entered is said and not drawn. (#255)
- Steps with a landing inside a room, for example up to a door that lies higher: a new template `steps`. The plan always shows them, with an arrow upwards and "3 R 18/30", and so does the section. When you walk through the building you climb them. Their details name the clear height above the landing, and which measures nobody entered, such as the number of steps. They can stand on the plot as well. (#237)
- Partitions and shower screens: new templates `partition` and `shower-screen` for what is built into a room without dividing it. They are no furniture, so every plan shows them. The room stays one room, with the same floor area. (#231)
- Terrace roof: a new template `terrace-roof` with a clear cover, rafters, posts and, if you like, a gutter. The site plan shows it dashed, with the terrace below it. Nothing is said about snow, wind or foundations. (#231)
- Doors with glass: say whether a door has none, a pane, or is all glass. The 3D view, the elevation and the room sheet show it. While the size of a pane is not known, the door is drawn without it and says so. (#231)
- Detectors for smoke, heat, carbon monoxide, gas, water or motion, as a device on the ceiling. Plans show "RM" for smoke and explain it in the legend; as long as nobody says what it detects it is just a detector. Nothing is said about where detectors belong or how many are enough. (#231)
- Double washbasins and sinks: say how many bowls and taps one has. The 3D view and the plan draw them, and the quantities name them. A wide washbasin never becomes a double one by itself. (#231)
- Say of any object that it is built in, such as a railing or a wall made from a simple box: `fixed`, on the new page **Built-in parts**, with `nosquare object set --fixed yes` or over MCP. It then no longer counts as furniture: every plan shows it, and it stays when furniture is switched off. (#231)
- A new page **Built-in parts** on the page of a building: add steps, a partition, a shower screen or a terrace roof at a wall, say which doors have glass and how large the pane is, how many bowls and taps a washbasin or sink has, and what a detector detects. A few fields first, the rest under **More**. What you leave empty is drawn with a usual value that fits what you did enter, and listed as not entered. What is possible stands at each field. (#231, #237)
- `nosquare check` names a number of steps, posts, bowls or taps that is no whole number; entering one is refused. (#231, #237)

### Fixes

- AI clients: a piece of furniture that is only planned stays an estimate when it is moved or gets another size. Before, its place and size were stored as if somebody had measured them. (#229)
- Heat loss: conductivities can be entered for a part that has insulation recorded beside its U-value, without typing the U-value again. (#229)
- Returned sheets: a value that is held back and that an assumption holds as well is stored when only "Move the whole floor" is ticked. (#229)
- The list of versions and every preview also name entries of the to-do list, answers to findings and values for radio that were added, changed or lost. (#229)
- AI clients: a height that contradicts another one of the same floor, given from another storey or room, is asked about, and the answer names the value that holds the floor. Before, both were averaged without a word. The same goes for a corner that two rooms share, and for a measured height at another corner that would no longer count. (#229)
- A measuring sheet with a step at a door says before storing when an assumption holds the floor at its storey, and how little the model would show. One tick lets the whole floor follow. (#229)
- Heat loss: a new U-value no longer drops insulation that was entered beside the old one without a word. The form has it filled in and says that it counts in addition. (#229)
- Buildings that did not open any more with 0.14.2 ("The building could not be loaded", `E_GEOMETRY`, "the boundary crosses itself") open again. It hit houses with solar panels on a roof whose walls end below it. (#265)
- A part that cannot be computed no longer keeps a building from opening. Only this part is missing or simpler, the 3D view names it, and `check` says what to look at (`not_computed`, `room_incomplete`, `roof_closings_lost`, `eaves_not_cut`, `wall_ends_lost`, `detail_missing`, `shape_simplified`, `whole_incomplete`, `step_lost`, `gone_with`, `not_checked`). `geometry.json` lists it under `broken`. Solar panels keep clear of the whole outline of a thing whose shape cannot be taken apart. (#265)
- When parts of a building could not be computed, quantities, the heat estimate, drawings, the IFC file and the answers over MCP say so and name them, instead of counting too little without a word. A window in a wall that could not be computed is named as well. (#265)
- A defect of the program is told in a plain sentence. What it was about stays out of answers and pages; where it happened is in the log of the server with the trace id. (#265)
- A page that refuses a wrong question no longer advises going back to an earlier version. Only a building that cannot be opened, or is too large, does. (#265)
- Stored plans are not checked again on an update and not when they are read: the files stay as they are, only the geometry is computed anew. New rules give findings and never keep a building from opening. (#265)
- When a building really cannot be computed, the answer names the object and the reason, and the 3D view and the page of the building say what to do: which object to look at, how to go back to an earlier version, how to get the files, and the number to report it with. (#265)
- A post whose foot and head were measured a little apart leans by that and no longer turns in the wall. (#252)
- Where a dormer, a wing or a lean-to lies under or over another roof, walls and ceilings are there once. Before, a wall was built up to both roofs, and both a full and a cut ceiling counted. A wall goes up to the roof of its own storey, through a lower roof that leans against it or that nobody has cut out. Where a lower roof goes on through a whole storey, as below a tower in a flat roof, the check says so. A storey below ends at the lower roof. A roof that is planned or gone changes nothing of the walls and rooms below a roof that stays. Where the old roof is removed and a new one planned, they go up to the higher of the two, as before. **Quantities, the heat estimate, sections and IFC files of such buildings can change**, to less wall and less ceiling. Other buildings stay as they are. (#248)
- A dormer with a hipped or gable roof that hangs over is closed at its walls. The boards at its corners, the slanting pieces below its hips and the piece inside a gable dormer are gone. (#249, #243)
- A window in a planned front wall or behind a planned extension is no longer hidden when the plan is shown. What closes the gap until then is there only without the plan. (#249)
- The gap above a front wall that is flush with the house and too low is closed when the roof of the dormer hangs over. (#249)
- A lower roof that ends some centimetres in front of the wall it leans against no longer brings back a sheet in front of a window. (#249)
- No piece of a hipped main roof stands inside the outer wall above a wing with a gable any more. (#256)
- Where an upper floor sags, the walls below end under it. Before, they came out of the floor as a dark strip, in the 3D view as well as in sections, where the clear height was too small by the same amount. (#252)
- Drawings: the timbers of a frame are drawn whole. Before, the edge of a rail broke off where it lay a few millimetres behind the wall or the post. A brace ends at the post and the beam. (#252)
- Sheet of a room: beams in the wall just below the ceiling are there, timbers that cross no longer show through each other, and joists that run at a wall are drawn as wide as they are. Rafters behind a finished ceiling or a wall are left out. In the small plan, joists end shortly behind the walls of the room. (#252)
- 3D view: rafters that end flush with the roof no longer show through it in patches, at the verge and where the eaves are cut. (#227)
- Sections: in a house that is not square, the roof that is cut no longer shows its far end beside its profile, where a line looked like a level soffit. A gutter is drawn where it is cut, at the height it has there. (#227)
- Solar panels go around a glass roof (`core:skylight`) that is level with the roof around it or lies in it. Before, they were laid over it, and nothing said so. (#254)
- When a side of the roof is recorded in several pieces, the field of panels says so: panels cannot cross the seams. It also says when a slightly smaller distance to the edges leaves room for more panels. (#254)
- A loss of shade below one percent is "less than 1 %" and no longer "0 %". (#254)
- What the shade leaves out is said once on the page of the solar panels, with up to ten names and how many more there are. The preview for AI clients does the same, so the reason at the end is no longer cut off. (#251)
- 3D view: the hint about panels with a cross says when not all shade is counted. Names with a dollar sign are shown as they are. (#251)
- Very many things with many parts on one side of the roof no longer keep a building computing for minutes. (#251)
- The shade of a thing is left out only when the whole effort is not enough for it. Before, half of it was the limit. (#251)
- When there is far too much on a roof to follow the shade, that is seen after a small part of the work, so the page comes sooner. (#251)
- The message that no panel fits names up to ten things that are in the way, and how many more there are. (#254)
- What leans over one leg of a corner bench and stands in its corner is no longer found to be inside it. (#251)
- 3D view: the button "Roof" says whether the roof is seen, and always does something. It brings back a roof that was hidden under Layers or on its card, and leaves a storey, a room or the view from the top for it. Before, it stayed lit and changed nothing. (#230)
- "With plan" makes the walls see-through only when a planned line or device lies behind them, no longer for solar panels alone. Going back to "Today", as "Existing" is now called, closes them again. (#230)
- A row of rafters, joists or other members is no better known than its spacing. With points that were measured and a spacing that is only assumed, the row said "measured"; now it says "assumed". (#242)
- Rafters below solar panels: one place without rafters, such as at a dormer, is told apart from the usual spacing, and the drawing says when rafters are recorded there that lie below no panel. The drawing shows what the panels go around, such as a dormer or a chimney, with its name. (#255)
- Rafters below solar panels: those of the main roof no longer count for a dormer with nearly the same pitch, a valley rafter beside the panels no longer counts as one below them, and rafters entered with a pitch some degrees off are no longer called "not entered". (#255)
- A drawing of solar panels with several hundred rafters fits on a sheet: the table lists the first 100 and says how many more there are. `read_plan` leaves out the single rafters where there are too many for one answer, says so, and keeps the text of each field. (#255)
- 3D view: rafters and battens below solar panels that cannot be computed are left out and no longer keep a building from opening. (#255)
- 3D view: a click on a button of the card is no longer lost when new values, such as the shade or the states of a home, arrive at that moment. (#255)

## 0.14.2 — 2026-12-26

### Features

- `check` finds rafters, joists and beams that run through a roof window, a chimney, a stair or a hole in a slab, and says which ones of the row they are (`member_in_opening`). (#233)
- AI clients: a row of `add_observations` with `replaces: current` takes the place of all values that count today for the same thing, for a height also of one at another corner of the same level floor. The answer lists them. Before, the id of every old value had to be looked up. (#223)
- AI clients: the answer to a new value names the values that count beside it, and what the model makes of all of them. A size that changes with it is in `difference` now. (#223)
- AI clients: an estimate that would take the place of a measured value is stored only after you agree. (#223)
- AI clients: the preview of solar panels says how many panels there are, in which rows, what they go around and which ones lose much sun to shade, and which things around are not counted in it. (#223, #224)
- AI clients: a device outside takes a height above the ground, such as an outdoor unit on brackets. (#222)
- AI clients: "the garage lies 42 cm lower" is one step. A height at a corner with `replaces: current` moves the whole floor. Without it, the answer says when an assumption holds the floor at its storey and how little comes out, and asks first when much of the height would be lost. The height of a floor is in `difference` too.

### Fixes

- Solar panels go around the part of a thing that stands out of the roof, and no longer around what lies below it or beside it: beams under the eaves and railings of a balcony take no panels any more. Outdoor units, flues and other devices, pipes and objects from templates on the roof now keep their place free. **The number of panels in plans that are already stored can change**, in both directions; panels that are built or were moved by hand stay where they are. (#224)
- Garden walls, hedges, objects from templates, devices and pipes cast shade on panels. Fences and gates still do not, because nobody has recorded how much of them is closed: the result now names those that are high enough to matter. (#224)
- A wall, hedge, tree or building on the plot whose size nobody has recorded casts shade with the usual size. The result now says so and names it. (#224)
- When an object has so many parts that the shade cannot be followed any more, its shade is left out and the result names it. Roofs, chimneys and trees still count. (#224)
- The list of what panels go around names every thing once, and devices with their name. (#224)
- A planned line counts as running into a beam or rafter only when it does. One that runs below sloping rafters is no finding any more. Boards thinner than 50 mm are no longer missed. A line whose size nobody has recorded counts from its middle. (#225)
- Things under a sloping ceiling are compared with the ceiling above each part of them. A board that follows the slope is no finding, and one that is low in the middle and too high at the wall is found. (#225)
- A ladder that goes through a hole in the ceiling is no finding when the hole is there and large enough. One that is only planned does not count yet. (#225)
- Leaning things are compared as they are and not with the box around them. What reaches into the storey above is now compared with the things there, so new findings can appear. (#225)
- A door in front of steps with a landing is no level change any more. `check` counts the height of the steps, on both sides of the door, when they are there today, cover the whole width, can be climbed and somebody entered their height. That holds for landings of a stair and for things of the type `core:step`, not for furniture. If the landing is too low or too high, `check` still says by how much. (#237)
- When something stands in the way of a door between floors of different heights and the height of its sill is missing, `check` says so. (#237)
- A free object at the edge of a roof, such as an own model placed at the eaves, no longer keeps a building from being planned. Solar panels beside it ended with "Something went wrong on our side". Buildings that have such an object work again without a change. (#221)
- Something other than a device, placed on a point of the plot, is refused with a message that shows the way: it belongs to the plot itself, with `at`. That also ended with an error of the program. A building that has such a thing already opens as before, `check` names it, and it can be moved or removed. A file with one is refused when it is uploaded. (#221)
- A height given for a planned device outside was dropped without a word, and so was a depth given inside. A negative height or depth outside is refused and named. (#222)
- A wall is found by its two corners also when a window or door lies in it. (#222)
- Messages about an id that does not exist name up to ten that do, the most similar first. (#222)
- AI clients: refusals have a heading that fits the mistake, no longer always "The files do not fit together". `read_model` shows place, height and room of a device. (#222)
- AI clients: solar panels of which not a single one fits are refused with the reason, instead of being offered for storing. (#223)
- AI clients: a change of a neighbouring building or tree keeps what it does not name. Before, a new height alone took its name away and made a flat roof of a pitched one. An empty value still removes the name, the eaves or the direction of the ridge.
- AI clients: a band of a radio device is entered as a whole. The answer now says which figures go because they were left out, such as the gain of the antenna.
- AI clients: the answer says when a new width of a window or door changes nothing, because it follows from the two jambs.
- AI clients: a height of 0 for a neighbouring building or tree is refused. (#223)
- AI clients: a new U-value takes insulation away that was named with the old one, because it may be in the new value. The answer says so now. The same goes for the rafters of a planned measure.
- A window in an outer wall no longer disappears behind a thin sheet when its outer edges were measured a few millimetres in front of the wall. The same goes for the side in the room. (#226)
- A dormer whose roof hangs over in front keeps its window visible. The front wall closes the gap below the roof, and no second wall stands at the edge of the roof any more, except at the corners of a dormer with a hipped roof, where a narrow piece is still left; the sides are closed from the front wall on. The same holds for any roof that hangs over a lower one, and the shade on solar panels beside it follows. Where no wall is recorded, or where it is only planned, removed or too low, the gap stays closed at the edge, also beside a dormer whose roof hangs over at the sides. A dormer door that reaches down to the lower roof is no longer walled up below its head. (#226)
- The gap between a wall and the roof of a dormer above it is closed when the wall was measured lower than the roof. Before, one looked through. (#226)
- A downpipe goes straight down until it is below the edge of the roof and only then turns to the wall. Before, it could run through a thick roof. (#227)
- 3D view: a storey shown alone has closed walls. Where a wall goes on into the next storey it had no top, and you looked between its two faces into the room. (#220)
- A storey shown alone, or a house whose roof is switched off or hidden, no longer leaves gutter ends, outlets and the upper bends of downpipes hanging in the air. What runs down the wall stays, and with the rain water switched on you see all of it. (#220)
- Rafters and posts of the storey above no longer stand on top of the storey shown alone. A column that stands in its rooms stays, and so does a beam that hangs below their ceiling. (#220)
- A flat sloping plate of an object, such as a terrace roof, is drawn whole. Before, its large faces were missing depending on which way it sloped. (#220)
- Beams in a floor or a wall no longer flicker in a section. They have the colour of their material, and stay grey as long as nobody has recorded it. (#220)
- A click or a measurement on the cut face of a wall, a floor or a beam takes that face, and no longer what lies behind it. (#220)
- Moving the mouse over a section or a storey shown alone is smooth: only the colour of what lies under it changes. (#220)
- A storey shown alone shows the floors of all its rooms, also of one that lies deeper than the others, such as a garage some steps down.
- Lawn and ground no longer show through a terrace or a yard of the building (`core:terrace`) that lies at the height of the ground. Around one that lies deeper, the ground ends in a side.
- A room that is only planned no longer shows its floor, slab and ceiling when the plan is switched off.
- 3D view: furniture has solid lines, also when it is planned or when the room around it is still being measured, and its card no longer says that a measurement is missing. A size that was told is enough. A planned piece is no longer see-through either. The card still says that it is planned and where place and size come from, and "Existing" under the plan still hides it. Walls, openings, lines, devices and sanitary fixtures keep their dashes. (#238)

## 0.14.1 — 2026-12-26

### Fixes

- A measured room with the datum point stays determined when rough coordinates are recorded for its corners as well, and so does what measurements join to it. Before, it was drawn dashed and `check` said that measurements are missing. A wall between such a room and corners that only the plan places stays dashed until measurements tie the two. (#215)

## 0.14.0 — 2026-12-25

### Features

- 3D view: a look into a single room. The walls in front of it step back as before and now keep a thin outline, without windows and doors, so the size of the room stays readable. Sockets, switches and pictures on such a wall go with it, unless they are planned and the plan is shown; furniture and radiators stay. (#208)
- "Walls in front" beside the name of the room makes all its walls solid with one tap (key `F`). The link remembers it (`front=solid`). (#208)
- A building with a single room opens with this look into the room. Closing the room, or "House", "With plot" and "Plot only", leads back out. (#208)
- `check_plan` also names what does not fit in a floor plan, such as a chain that does not add up to its total, before anything is entered. Before, only `enter_plan` said so. (#210)

### Fixes

- AI clients no longer get e-mail addresses of members. Whoever had no name in the account was in the measurements and to-do entries with the address, and an AI client could read it. It now reads "the person of this connection", "another member" or "somebody else"; only the address of a former member that somebody typed into free text stays. The pages in the browser and the stored files stay as they are. (#210)
- The descriptions of the tools for AI clients say what each tool does and give no more orders. The advice is in the answers and in a new chapter of the guide, `estimates`. (#210)
- The notes on heat loss and radio reach say more clearly that this is a rough estimate, the way Nosquare computes it at present, that nobody can rely on it, and that a professional has to check it. (#210)
- AI clients are told correctly which tools can replace something: `add_observations` and `import_sheet` can replace an earlier value, and `sheet_link` keeps a record of the sheet in place of the oldest one. Clients may ask you before they use these tools. Connections that may only read still get measuring sheets. (#210)
- `read_model` with an unknown part names the part and lists those there are, also without a building. (#210)
- A selected wall in front of a room can be looked through and no longer hides the room. (#208)
- When the view is turned slowly, a wall no longer flickers between solid and see-through. (#208)
- In a building with one storey, closing the room shows the whole building again, with its roof and plot. (#208)
- On a phone, the blue frame around the 3D view no longer appears after a tap. It comes with the keyboard only. (#208)
- On an upright tablet, the card of an object no longer covers the buttons above the view while a room is open. (#208)
- Entering a plan into a very large building needs less memory, so it is no longer refused now and then with "the computation takes too much memory" (#207).

## 0.13.0 — 2026-12-25

- There is no migration. When something is recorded between the beams of a floor or ceiling, or insulation is planned below a ceiling or on top of a floor, 0.12 cannot show or change that building any more. See [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback) before you go back.
- **After steps outside were said to be built, 0.12 shows the depths of the lines below them as before, and they are wrong.** See [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback) before you go back.

### Features

- The page "Floors and ceilings" lists the rooms. For each floor and ceiling you enter what it is made of: kind of layer, material, thickness and where the value comes from, for beams also what lies between them. The same layers can be entered for other rooms of the storey in one step; a value measured in one room counts as told in the others. Planned layers are not shown there and stay as they are.
- The heat loss computes the U-value of a floor or ceiling from its layers, as for walls and roofs. The ceiling of the room below and the floor of the room above count together. There is no U-value, and the page says why, when the slab or the beams are missing or entered on both sides, when there is air between, when nobody has said how well a material insulates, or when the layers do not add up to the known thickness. The value is an estimate; have it checked by a professional before you act on it.
- Insulation can be tried in the heat loss below a ceiling, on top of a floor and between the beams, besides the ways there were before. The answer shows before and after, what gets thicker, which rooms get lower and what a professional has to check. Nosquare looks at neither damp nor sound nor load.
- AI clients read the layers with `read_model part=floor_layers` and enter them with the operation `floor_layers` of `edit_model`. The guide has a chapter about it, `floors`.
- AI clients get the names of materials in the layers of roofs, floors and ceilings twice: in the language of the person and as the model has them. Both are accepted, also when `write_heat` records how well a material insulates. `heat_loss` names the materials for which that is missing.
- In the building format, `joists` in a floor or ceiling can say what lies between them (`between`), with `width` and `spacing`.
- The name and the boundary of a plot can be set in the browser, on the page for the ground, and through an AI client with `edit_model`. Before, only `nosquare plot boundary` could.
- For a plot nobody has measured, a rough boundary follows from its area, its width and the distance from the house to the street: a rectangle parallel to the house. You see how it was computed before it is saved. The corners count as guessed until you measure them. If the house does not fit, the page says why, and a boundary that is there is only replaced when you agree. It is no survey and says nothing about the legal boundary, and the page says so too.
- The page for the ground and `edit_model` say when a part of the house lies outside the boundary, and refuse a boundary that crosses itself.
- A bank can be entered with its pitch in per cent or degrees. Two of height, level distance and pitch are enough. The third is computed and shown before anything is saved, and it counts as a guess until somebody measures it. The known edge may be the upper or the lower one. On the page for the ground, and through an AI client with `bank` in `edit_model`.
- AI clients read more about the plot. `read_model part=object` gives a surface, bank, garden wall or flight of steps with area, slope and heights, each with its source and uncertainty. The area is given twice: the whole outline, and what is left without the house and what lies on top. Where something is not known, the answer says why.
- Of a bank and of a garden wall with a foot, clients read how high it is at both ends, because it can be higher on one side. The single height beside it is the one halfway along.
- A point that the measurements do not settle, or that hangs on a point for which two places are possible, is marked with `place_not_determined`.
- `read_model part=overview` shows the boundary and the things on the plot, and all its points with place, uncertainty and height of the ground. With `id=plot` it leaves the house out, so that one call is enough for most plots.
- The preview of `edit_model` and the answer of `add_observations` name what lies elsewhere with the new measurements: points with from where, to where and how far, also rooms, walls and what lies on the plot. Before, a corrected measurement showed `changed: []`.
- Observations that a later one has replaced are marked with `superseded_by` when an AI client reads them, and values that a later drawing changes with `outdated_by`.
- `geometry.json` has version 1.9 when a floor or ceiling says what lies between its joists, or how wide or how far apart they are, and for a plot without a boundary: `terrain.outline` then says where the measured ground ends and the strip around it begins. Any other file is written as before.
- The page **Roof** makes hipped roofs too. The height at the eaves and the ridge or the pitch are enough. All sides have to be as steep; your AI can enter a roof with steeper or flatter short sides, as points and planes, or it comes with the files of the building. If you do not know the pitch of the short sides, leave it empty: the model takes that of the long sides and says that nobody has given it.
- The page **Roof** lists the roof windows, and you can add, change and remove them there. Measure in the room or on the roof, or read the measures off a plan. A window that would not lie in the roof with these measures is not stored, and the page says why.
- Plan the rebuilding of a roof without changing the roof as it is. On the page **Layers of the roof**, "Keep as a plan" stores the new layers beside those of today: one plan for each roof, with the thickness, both pictures and the heights of the rooms before and after. Drawings, quantities and heat loss go on with the roof as it is. When the work is done, enter the plan as built, or discard it. AI clients can do the same.
- The heat loss says when the planned layers of a roof, floor or ceiling are not in it. When insulation is built that is also kept as a measure there, both count. The page and the answer to an AI client say so right after the change. The heat loss goes on saying it when both are as thick, within 1 cm. Nothing is removed by itself.
- AI clients enter a gable, hipped, shed or flat roof in one step from the measures you know, and change it the same way. The first answer says what the model assumes, which values no longer count and which rooms the roof cuts into; it is stored only after you agree. You can go on with such a roof on the page **Roof**.
- Planned steps outside can be marked as built, on the page for the ground and with `nosquare plot built`. The ground is another one then: the depth of every line below them that was measured before that day is unknown until somebody measures the ground again. The page says so before you confirm.
- A replacement for steps or an inspection shaft can be planned at the same place. The old one stays until the new one is marked as built, then it counts as removed. Lines at an old shaft stay at it, and the page and `check` name them (`line_at_removed_shaft`).

### Fixes

- An AI client that asks several things about a large building at once gets its answers much faster. Until now the server opened the building again for every question, and some calls were refused as busy. Questions that wait for the same version are now answered together. The answers are the same as before.
- When one of several measurements is wrong, nosquare says "most likely this one" only when it is sure enough. In random test houses that is now right in 9 of 10 cases. Before, it said so every time and was right in little more than half of them.
- When the parts of a wall (corner, edge of the door, other edge, corner) cannot be told apart, the check, the measuring sheet and the AI ask for the whole wall: "measure this wall again, all parts", with the room and the two corner numbers.
- "One end was held at the next point, such as the other edge of a door" is now one of the usual mistakes the program looks for.
- An entry on the to-do list made from a contradiction between measurements no longer counts as cleared because the check names the same values in another order, or because one of them was measured again with the same result. When a value was corrected and still does not fit, the check reports a new contradiction, as before.
- A value that the measuring sheet asks for again is now recorded when the result is the same as before, and counts as confirmed. Until now nothing was written down. When all values of a contradiction are confirmed like that, the next sheet still asks for them.
- When the measuring sheet asks for a whole wall again, there is a field for every part of it, also when it asks for many other values.
- When the measuring sheet asks for the size of a door or window again, the field says which one, such as "width 4". Until now it only said "width". Findings after an import and the read-back of dictated values say it too.
- Insulation between rafters or beams is no longer computed where something lies between them already, or where it is thicker than they are high. The page says which of the two it is, and `write_heat` says it in its answer.
- Rafters, beams and battens that are wider than the distance from one to the next are refused. Where files have them, the heat loss names this as the reason why there is no U-value.
- Insulating the top ceiling names doors and the last step to the loft, and says when a height is that of the lowest place below a slope.
- Trying insulation at a room of which nobody has said that it is heated says so, instead of "nothing here that it fits".
- `nosquare plot boundary` refuses fewer than three points and a point that is named twice, with a message that says so.
- `nosquare plot list` no longer says that two places are possible for a point with estimated coordinates. It says that the place is estimated, how exact it is, and that distances from corners of the house make it exact. If an estimated point has only two measurements, a second place may fit them. It says so, names both places where it knows them, and a third distance settles it. An estimate no longer counts as a check of what was measured.
- 3D view: while the boundary of a plot is not entered, the metre of ground around it follows the height of the edge beside it, with a bend at the foot of a bank or garden wall. It was stretched across from the corner of the house to the far upper corner and looked like a steep bank beside a level garden. The outline of a lawn or terrace that reaches over a bank bends there too.
- Beyond the end of a garden wall that metre of ground drops upright at the face of the wall, like the wall itself.
- That metre of ground is much paler than the plot now, because it does not belong to it.
- When a cellar stands at the edge of the plot, the ground is closed at its sides, in the same pale colour. The cellar no longer hangs in the air below it. In a section and with see-through ground it shows as before. This also holds for a cellar a few metres from the edge and for a house that stands a few centimetres over the boundary.
- A bank or garden wall whose foot stops a little short of the boundary at one end or both reaches the boundary on both sides. One side was left out, and the ground there rose too early.
- The page for the ground and the 3D view name both heights of a bank that is higher at one end, the page with the points they belong to. Until now they gave the one halfway along as the only one.
- A point of the plot of which there is only a rough estimate was shown as more certain than it is: an uncertainty of 1000 mm came back as 701. It now comes back as it was given. No point moves because of this.
- The size of a line may stand without brackets (`core.size: 100`). It was ignored without a word before, so a planned line was compared with the middle of that line only, and one that was too close could be missing in the list. `check` and the planning page name a size that cannot be read, or only in part (`line_size_unreadable`). Look at your planned lines again if you write model files by hand.
- `nosquare prop set <line> core.size=…` and AI clients take one number for the size of a line, its outer diameter in mm, and refuse everything else. `400,300` was stored as 400.3. The page for planned lines says now that the outer diameter is meant: whoever entered 95 for a cable of 95 mm² got a cable 95 mm thick.
- Lines that a planned line meets at one place are one hint with every distance in it, and "Show" leads to the storey where they meet. The hint for less than 20 mm says "touches or crosses".
- "Planned devices" and `nosquare planned list` show what was entered about the motor of a shutter.
- Walking through the house in 3D no longer shows a storey at a height nobody measured. It is left out, as in the view of the whole building, and a line says so. Choose the storey first to walk on it alone.
- The page **Roof** says before you save which values of somebody else no longer count with another shape or another way to measure.
- A fall of a flat roof below 0.01 % is refused. It is as good as level, and the page showed another side than the one chosen.
- On a phone, "fall not known" is no longer cut off in the list of roof sides on the page for solar panels.
- On the page **Found lines**, "Remove" while changing a line stored the line as a change instead of removing it.
- If something was measured below a new surface or new steps on the very day of the work, the page and `nosquare plot built` list it, also what was replaced since, and ask whether that was before or after. Depths count from it. If it was both, they say how to go on.
- A day like 12.05.2027 in the model file no longer counts as one that came before every other. `check` names it, and also a measurement without a readable day at a place where the ground was changed. The depth there stays unknown until the day is clear.
- `check` says when new steps cover old ones without standing on the same points. Then they do not replace them.
- Another fall planned over a surface that was built no longer mixes the heights of the old and the new ground. The depth of the lines below could be wrong.
- A place on the plot that was changed twice keeps the heights of all three grounds apart.
- How far a cover or a device stands above the ground counts from the ground it was measured from. After a new surface was laid, it was added to the height of the new one.
- The page for the ground lists a point as without a height when it was only measured before the ground was changed.
- In the example `detached-house`, the hot water pipes end at their devices. They ended 6 cm beside them.

## 0.12.0 — 2026-12-25

- The server needs a memory limit of 640 MB instead of 512 MB. **With the Compose file, changing the version is not enough:** take the new `compose.yaml`, or set `mem_limit` and `memswap_limit` to `640m` in yours, or set `NOSQUARE_DERIVE_MEMORY_BYTES=234881024` to keep things as they were. The chart sets the new limit by itself, unless your values have `resources` of their own; then raise it there. See [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback).

### Features

- The page **Roof** makes flat roofs too. The height is enough. If you do not know the fall, leave it empty: the model shows the roof level and says that the fall is not known. You can add it later. Drawings, the 3D view, the page for solar panels and the plan for your AI say so too.
- Whoever knows the motor of a shutter and its cable can write down what stands on them or in the data sheet, under "More" at the window, and where it comes from. The list of windows and the material list repeat it as it was entered. Nothing is computed from it or checked. AI clients enter it with `edit_model`.

### Fixes

- Entering a plan into a building as large as the office example (118 rooms) no longer fails for lack of memory (`E_DERIVE_MEMORY`) with the default settings. It failed every time, and other changes now and then. One computation may take 288 MB now instead of 224 MB. On a slow server such a change can still reach the time limit.
- When a line leads at a slant to a storey whose height nobody knows, or past one, nobody can say how close a planned line comes to it, and until now nothing said so. The planning page, `nosquare planned list` and `check` now name such a pair of lines wherever they pass each other as seen from above, and the storeys on which a planned line was compared with nothing. That nothing is named does not mean that the way is free: look for lines before you drill.
- How close a planned line comes to another one counts from their surfaces now, as far as their sizes are recorded. A pipe through the side of a wide duct was not named before. Buildings with planned lines can get more hints, and smaller distances in them.
- The planning page says when the length of a line is not known, because it leads to a storey whose height nobody knows. Until now it showed the line without a word about it.
- The list of material names such lines, "Cable, length not known: 1 pcs", so that nobody buys too little without noticing. Until now they were left out.
- The card of such a line in the 3D view says that its length is not known, instead of showing the known part as the whole. Sums with such a line in them say "at least".
- When nobody has measured how high one of two storeys lies, the window of a stair no longer cuts a hole of any size into the wall above. That wall stays closed, and `check` says that the window goes on there and nobody knows how far.
- A wall that was measured at one end only was called measured when somebody had also stated the thickness from the drawing. The warning to measure at the other end stays now, and so does the larger uncertainty.
- When a found line was recorded from the edge of a door or window, its height was lost. It counts now from the floor of the room, as it does from a corner. That also holds in a room that is open to the storey below, where the height of its corners counts. When neither is known, the height stays unknown.
- On the page **Heat loss**, a side of the house can have walls with a U-value and walls without one. The page of that side now says for how many square metres the U-value is missing and why, for example because the layers of a wall do not add up to its thickness. Until now only the overview said so.
- When you cut the house open in the 3D view, the cut through a roof with a roof window no longer has narrow slots that show what lies behind it.
- `nosquare plot add steps` refuses a second flight of steps on points that have steps already, as "Ground outside" does. Until now both were counted.

## 0.11.0 — 2026-12-25

### Features

- See roughly where a house loses heat. Say which rooms are cold, what is behind a wall (the neighbour's heated house, for example) and how warm it is, and **Heat loss** lists walls, windows, roof, ceilings and floors with the largest loss on top. U-values are entered, or computed from known layers and then marked as estimated. Nothing is filled in for you, and what is missing is named.
- If you do not know a U-value, you can choose a typical one by construction and year. They come from an official German notice (BAnz AT 20.11.2026 B1), which is linked beside them. They stay marked as typical and estimated, because nobody measured them at your house. A U-value of your own, or one that follows from the layers, comes first.
- Try insulation or new windows for a part: before and after, how much of it is needed, what gets thicker, deeper or smaller, and what a specialist has to check first. Without a U-value of today there is still an upper limit for insulation outside a wall or on top of the rafters, as long as it has no gaps and no air moves behind it. Measures can be kept and compared. AI clients do the same with `heat_loss` and `write_heat`.
- All of it is a rough estimate for one cold day, the way Nosquare computes it at present, without air, thermal bridges and sun. When little is known, the total is a range. Every figure says for which temperatures it holds and how much of it is estimated. We do not think of everything: this is no full simulation and no proof. It checks neither damp nor fire protection nor building law and names no costs. Have it checked by a professional before you act on it.

## 0.10.1 — 2026-12-25

### Fixes

- A line found below the floor of its room was not mentioned in the rooms of the storey below. The drawing of their walls shows it now, or names it with its height when it lies over the ceiling, and their measuring sheets say so. When the height of one of the two storeys is missing, they say that nobody can tell.
- The height of a storey was lost without a word when its floor plan did not show the ground floor too. It is recorded now when the storey has no height yet. One that has a height stays where it is, and the program names both values. It also says when a floor plan moves a storey that it does not show, and when a height cannot be used. Buildings that are there change only when you enter a floor plan. When you enter a floor plan again, the program says which storeys moved by it.
- New measurements sent through the API could make a building so large that nobody could open it any more. They are refused now, and nothing is stored.
- When a page cannot show a building because it is too large or takes too long, it leads to the earlier versions, if there are any. Who may not change the building reads that somebody else can go back.
- The list of planned lines says when a line leads to a storey whose height nobody knows and could not be compared with other lines, openings and beams on that way. Look there yourself before you drill.
- `nosquare planned list` says "length not known" instead of 0.00 m.
- The page and the list of solar panels name the roof windows whose place in the roof nobody knows, because panels may lie on them.
- The 3D view of the whole building leaves out a storey whose height nobody knows and says so. Shown alone, it is there as before.
- Drawings of the installations no longer count planned or removed lines in the lengths of what is there. With `--planned` the planned ones count and are drawn, as before.
- They say when a length has a line in it that is only a straight one, because nobody has drawn its way yet, for example the cable to a planned shutter motor.

## 0.10.0 — 2026-12-25

- E-mail addresses with characters that are not shown are not accepted for new accounts, requests and invitations, nor in the setting `NOSQUARE_ADMIN_EMAILS`. Accounts that have one already sign in as before. A server with such an address in that setting does not start, see [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback).
- The page **Layers of the roof** draws a small section with the thickness of every layer, and before and after beside each other when you look at what work on the roof would change. What nobody knows has a question mark, and an estimate is named as one. In the 3D view the card of a roof lists its layers and leads to that page.
- AI clients can enter and change the layers of a roof as that page does: with a look at the thickness and the heights of the rooms before anything is stored, and with a source for every value.
- One side of a roof can have layers of its own, for example a dormer: choose it under "More" on the page **Layers of the roof**. It can be made like the rest of the roof again. Work that would move a corner which other sides share has to be entered for the whole roof.
- "Ground outside" refuses a second flight of steps or a second shaft at the same place and names the one that is there; until now both were counted. It says when steps stand upside down after heights were changed. A planned shaft can be marked as built.
- The card of an inspection shaft in the 3D view says that it is drawn in the usual size, unless a size was entered that differs. Until now the usual size looked like a measured one.
- When you enter a floor plan with a new storey at the height of one that the building already has from another plan, the program now says that both lie at the same height. The plan is still taken.

### Fixes

- A wall whose thickness was measured at one end, while a floor plan or a statement gives a clearly different one for the other end, was called measured, with a small ±. It is no longer called measured, the ± includes the difference, and `check` names both values and asks to measure the other end too. The shape of the wall does not change.
- A wall thickness that somebody had stated stayed in use when the next revision of the plan shows the wall and names the corners of its rooms in another order. The wall was called stated, and `check` reported an error about a corner.
- A line found high up, for example above the ceiling or in a stairwell, was not mentioned in the rooms of the next storey when the height of a storey is missing. Their sheets, the floor plan, the measuring sheet and the list of found lines now say that it may run there and that nobody can tell.
- Layers of a roof that would make a building too large are refused. Before, such a building could be stored but no longer opened.
- On the command line, a change of the plot that could not be stored could leave a new or a half-written file behind. Now every file is put back as far as that is possible, and every problem is named.
- More characters without a shape are left out of names, PDFs and mails, and out of all that AI clients read. An emoji keeps its colour for people. A name of nothing else counts as no name.
- Pages printed while the dark colours are on had nearly white letters. On paper they are always the light ones.
- A very long word in a name made the page "Ground outside" too wide on a phone.

## 0.9.0 — 2026-12-25

- A roof can have layers, from the boards inside to the tiles, as walls have them: rafters with what lies between them, battens, membranes, sarking. The roof is as thick as its layers, or as was recorded for the whole when that is better known. A layer nobody knows stays unknown, and `check` says when the two do not fit. A dormer can be built differently. Sections and the list of quantities show the layers and where every number comes from. A roof can also be given by its underside; as long as nobody knows its thickness, drawings then give no level for ridge and eaves.
- Enter the layers of a roof in the browser, from the page of the roof, or in the files or by an AI client. The page shows what a change does before it stores anything: the thickness, how far the covering and the slope in the room move, and how high the rooms are then, for example with insulation below the rafters. The form for simple roofs writes heights measured inside as they are, and uses the thickness of the layers when there are any.
- Enter a gable roof or a shed roof in the browser, without an AI client: choose its shape, the side with the eaves and how you measure, then give the height at the eaves and the ridge or the pitch. A sketch shows what every number means, also when you can only measure from inside. Every value keeps whether it was measured, read off a plan or estimated, and what you do not know stays unknown. The page for solar panels leads there. A roof that would cut through a measured ceiling is refused, a measured knee wall or slope is not in the way, and a roof that came with files or from an AI is only shown.
- See how far WLAN and Thread probably reach, as a map of every storey, under **Planning → Radio reach** and for AI clients (`radio_coverage`). Enter what your devices send from their data sheets, plan another one, and compare the shares of the area before and after. Whoever has a router and knows no value of any wall enters it where it hangs and measures in three rooms. What walls take is entered by you or found from signals you have measured; a wall nobody knows, and a storey without a height, stay "not known" on the map. It is an estimate and has to be measured on site. How it is computed and what it leaves out: [radio.md](https://github.com/layer87-labs/nosquare/blob/main/docs/radio.md).
- Shutters and blinds outside: say at each window what is there or planned, where the box sits (on the wall, in the reveal, in the insulation, in the wall, on the frame or inside the room), and whether a belt, a crank or a motor moves it. Under **Shutters** there is a form with small drawings and a list of all windows to print, with every measure and what is still missing. These are measured sizes, no order sizes.
- The 3D view closes and opens one shutter or all of them. A box is drawn only when somebody has measured it, and the view says what is assumed. The measuring sheet asks for shutters only at windows that are to get one; other sheets stay as they were.
- Make a shutter electric: plan the motor at the window and the cable from a switch or the distribution board; both are in the material list. As long as nobody has drawn the way of such a cable, its length stands there by itself as a straight line only. Electrical work is for a qualified electrician.
- Try where furniture could stand: tell your AI client to put the bed on the left and the wardrobe on the right, and it tries that without storing anything (`try_arrangement`). It gets a picture of the room in 3D and a plan with the names of the furniture to show you. It learns what overlaps, how far a door still opens, which socket or radiator lies behind something and how wide the ways are, with measures. Left and right in both pictures are as in the plan, and under a slope it checks the height of the whole piece. What cannot be said because nobody knows a size is named. The one you like is stored after your yes and can be undone. A building of one room is enough.
- New furniture: a desk, a fridge and a chest of drawers. A new template `box` stands for any piece of which only width, depth and height are known. `nosquare object list` and AI clients offer them.
- Move single solar panels or a whole row on the solar page, on the command line and for AI clients. The distances to the edge, to roof windows, chimneys and other panels hold, and when a place has no room the page says why. After that all planned panels on this side of the roof keep their places, those of other fields too; one button lays the side in straight rows again. For this, planned solar panels in the files may have `places`.
- Several fields of solar panels without a name on one side of the roof are told apart by a number. When another change, such as a smaller distance, takes panels from a field, the page asks before it saves; `nosquare planned apply` (with `-json` under `losses`) and AI clients say from which one and how many. All of them name a field that is not laid because the building has more panels than the program can lay (3000).
- The 3D view marks planned panels that lose a fifth or more of the direct sun with a colour and a cross and says how much, on the server and in `nosquare view`. Without the direction of north it gives no result, and it calls an estimate one.
- A building or a tree next door can be changed. Its place stays when only the height or the name changes.
- The walls of a room can be printed in the browser, with the lines that somebody found and recorded in them, also from the room behind: under "Measuring sheet and drawings", at each found line and in the card of a room in the 3D view. AI clients give the link with `drawing_link`. Only what somebody has seen is on it, so check with a detector before drilling.
- A line seen at two places of a wall is now also drawn in the rooms behind the stretch between them, a line behind the end of a partition on both sides of it, and one high up beside a staircase in the rooms of the storey above. A line over the ceiling of the room behind is named with its height on the drawing of that room, but no longer drawn over the dimensions.
- Ask an AI client for the found lines of a room; lines found from the room behind are named too. The measuring sheet says when lines were found in the walls of a room, from either side, and where to see them. Its warning names the room in the language of the sheet.
- Plans of lines and devices name the found lines of their storey, which they do not draw, and say that the floor plan shows them. A drawing with too many lines for its small picture says so instead of leaving the place empty.
- An AI client can check a floor plan before there is a building (`check_plan`), also when it may only read. Nothing is stored.
- Mistakes in the sheet of a drawing (`nosquare draft`, `enter_plan`) are named together, no longer one stage after the other: format, marks, rooms, openings and types. What only follows from another mistake is not named.
- The sheet of a drawing can say that a single value was stated by a person and not read off the plan (`stated`). It and the rooms and walls that depend on it then count as told. When the next revision shows the thickness of a wall, what was told no longer counts.
- A wall whose thickness was only told or read off a plan, between corners that nobody measured, is never more certain than that value. Its ± can get larger in buildings that exist.
- The questions that a plan leaves open get onto the to-do list by themselves when an AI client enters it, once each, also when the plan is entered again. Whoever clears such a question has answered it.
- A building of one room is less work: how thick the outer walls are is asked only below the form, and the page of the measuring sheets leaves out the choice of rooms and folds the sheet for outside.
- A room below a roof is no longer drawn with a ceiling at the height of its knee wall when a measured corner of the knee wall agrees with the roof to about 5 cm, no measured corner lies higher than that, and the height of the room is known. When a corner was measured lower than the slope although the room reaches it elsewhere, the page of the roof says by how much. It also says when a ceiling measured just where the slope is could be a level one. Where the ceiling follows the roof, its clear height counts as measured only when the roof is measured too.
- When nobody measured a size, the card in the 3D view says so below width, depth and height, for example of a piece of furniture that was only placed. "Position: read off a plan" makes clear that the first label is about the place. For devices, such as a socket or a basin, the card does not say yet where their size comes from. `nosquare object view` says it too, `object walls` also when the place on the wall or above the floor is a guess.
- The table of `nosquare export csv` has a new column after the height, "Weakest source of width and height". The columns of the properties move one to the right; whoever reads the table by position has to adapt that. Two values in it are different now: the height of a roof window is its length on the slope, no longer the usual thickness of 100 mm, and the width of joists is that of one joist, no longer their length.
- Versions say more about what changed: a count of other objects after the first three kinds, and a word when only the building, an axis, a set of layers or a point changed. For versions stored by an older server they say how many rooms, storeys or measurements there are more or fewer than before, because nothing else is known.
- **What lies here:** where the ground of a plot cannot be shown, the page says so and opens the lists instead of asking for a tap. One reason is a plot of which more than 500 corners and points with a known height shape the ground. A tap from far away is shown with its real uncertainty, no longer with ± 100 m at most.
- The command line does not print control characters in names. Programs still get them with `-json`.
- Computing a large building takes about 40 MB less memory on the server. The office example came within a few MB of the limit, and a change of it failed (`E_DERIVE_MEMORY`). With the default of 224 MB some changes of a building of this size still fail: entering a plan always; a new entry on the to-do list, a distribution board, a found line or a room made by hand in up to half of the tries. 288 MB is enough for all of them. Whoever has such a building should set `NOSQUARE_DERIVE_MEMORY_BYTES` to 301989888 and give the container 60 MB more for each worker.
- Whoever builds the program should set `CGO_ENABLED=0`, as the releases do. Linked with C it needs more memory, and the server refuses the office example.
- The format of `geometry.json` is 1.8 for buildings with roof layers, a roof given by its underside, shutters, or a plot that needs one of the new things under "Plots on a slope". All others are still written as 1.7. See [geometry-format.md](https://github.com/layer87-labs/nosquare/blob/main/docs/geometry-format.md). What 0.8.0 does with files of this version is under [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback).

### Plots on a slope

- The ground can have a step: a garden wall between two levels, or a bank with its top and its foot. It breaks there, in the 3D view, sections, elevations and the site plan, and is no longer a long ramp.
- The height of the ground can be measured at the corners of the house. A corner without one keeps the height known for the whole house. Elevations and sections then end at the ground as it is, and show dashed what nobody has recorded. The house stays level.
- How deep a cable or pipe lies between two points is now told only where the ground runs straight from one to the other. It is unknown across and close beside a wall or bank, also when its foot was not recorded, and where the measured ground rises or dips in between. Until now the depth at both points was simply carried on, which could be far too deep or too shallow. Plans draw such a stretch dashed, and the 3D view says "unknown in places". This changes existing buildings: more depths are shown as unknown.
- "What lies here?" says when a wall or bank lies between the place and a line, because the depth counts from the ground above the line.
- For a garden wall that separates no levels, "Ground outside" asks whether the ground is as high on both sides. After a yes it hides no depth, unless measured heights say otherwise. When only one height was measured, `check` says which measurement is missing.
- A driveway, path, terrace or row of parking spaces shows its fall in percent, from the measured heights of its corners. A wanted fall can be planned; the site plan shows it dash-dotted with an arrow, and a section shows the planned surface beside the ground as it is.
- Depths count from the ground as it is now. Under a planned surface the drawing for a trade and the 3D view also say how deep a line will lie then. When the surface is built, lines stay where they were measured, and their depth is unknown until the new ground was measured above them. `nosquare check` names lines that a planned surface would lay open, pipes that run uphill, and walls and banks whose foot is missing.
- Steps outside, an inspection shaft with the height of its cover, and the fall of waste and rain water pipes where the ground was measured at both ends.
- On the command line: `nosquare plot point A --below-floor 45cm` for the ground at a corner of the house, `plot add --foot` and `--steps`, `plot fall` and `plot built`. On the measuring sheet a row with the letter of a corner and a height does the first of these.
- In the browser, "Ground outside" takes heights at points and house corners (60, 60 cm or 0.6 m), and under "More" walls, banks, a planned fall, steps outside and inspection shafts. The number of steps and the height of a cover may stay empty, keep their source and can be changed later. What was entered by mistake can be taken back, except a shaft at which lines end. AI clients can add and change what stands on the plot with `edit_model`; until now they could not.
- Where water runs, how steep something may be and whether a wall or bank holds is not calculated, and the drawings say so.
- A height or depth of more than 1 km is refused when a building is read.

### Fixes

- A storey whose height nobody has measured stopped every drawing ("has no elevation") as soon as a rafter or anything else belonged to it, and lines and parts of other storeys were counted to it. Everything else is drawn now, and the drawings name the storey and the stairs that lead to it.
- On such a storey, cables and pipes stay on their own floor, also on the planning page and in the 3D view. Drawings say how many lines of a circuit or network are missing and do not count their length. A planned line up to such a storey has no length in the material list, because nobody knows it. The 3D view no longer cuts the storey below away.
- The first floor plan of a new building was refused with a message that nobody could follow ("s-ground is not listed in model/building.yaml") when its storey had another id than the one the building came with, also for a plan of the upper floor alone. The upper floor alone is taken now, and for an unknown id the message names the storeys that are there and what to write.
- Entering the only drawing of a building again no longer drops where its origin lies; the same sheet gives the same building.
- A found line whose place nobody has measured was named only on the sheet of the room it was found in. The sheet of the room on the other side of the wall warns of it too.
- A found line in a thin wall that juts into a room was shown on one side of that wall only.
- `nosquare draw -all` stopped at the elevations ("nothing to draw") as long as no room of the building had a place. They are left out until there is something to see; plans and sections name the found lines. It stopped as well when nothing on the plot had a place yet. The site plan is then left out.
- `nosquare draw -room … -planned` left the planned lines out.
- The walls of a room without a floor of its own, such as a lift shaft on an upper storey, were drawn from zero up instead of from the height of their storey.
- The source of the place of a niche or a roof window left out who measured the distance to the corner and the height above the floor, and for a niche it counted the size instead. A place that somebody only told no longer counts as measured, in the 3D view, in `nosquare object walls`, in the list of quantities, in the IFC export and as `provenance` in `geometry.json`.
- A new field of solar panels on a side of the roof could take the room of one that was already planned, down to none. It now fills what the others leave free.
- A field that was not laid because the building has too many panels said that the corners of the roof are not known.
- On the solar page the N of the north arrow was cut off, the plan under "Sun and shade" left much space empty on a wide screen, and the numbers on long roofs were too small to read.
- The notes about a missing or estimated direction of north began with a small letter.
- Names in Persian, emoji of several parts and the flags of England, Scotland and Wales lost invisible characters on the server that belong to them, and were shown damaged. AI clients still get them without. PDFs leave out what no font shows, instead of printing "?" for it.
- A height measured on the boundary of a plot between two of its corners was ignored.
- A request for access that was stored while the daily mail to the administrators went out was never announced. It is in the next mail now.

## 0.8.0 — 2026-12-24

### Solar panels, sun and roof windows

- Lay solar panels on a side of the roof: choose the side and the size of a panel and see how many fit. They keep away from the edges and go around roof windows, chimneys and dormers. Single ones can be left out. In the browser under **Planning**, on the command line (`nosquare planned apply`) and for AI clients (`change_plan`).
- The panels are in the 3D view, the elevations, the roof plan and the list of quantities, marked as planned until you say that they are built. Built panels keep the places they had; when something recorded later lies in the same place, `check` says so.
- With the number of panels stands where the measures of the roof come from: measured, read off a plan or estimated.
- See where the shade is: with the latitude and a compass reading at one side of the house, the page shows how much of the direct sun of a year every panel loses, by season and hour. Panels that lose a fifth or more are marked and can be left out with one button. Without the direction of north there is no result, and an estimated one is called an estimate.
- Buildings and trees next door can be entered from a side of the house, also when they touch it or stand further to the front. They only cast shade and are counted nowhere.
- Nothing is asked of a map or weather service, and no yield is made up. Whoever knows the kWh a year per kWp for the area can enter it and gets an estimate.
- It is what fits, nothing more: structure, fixing, wind, snow and the electrical design are not looked at.
- Roof windows lie in the slope and open the roof, in 3D and in sections. They can be entered from the room or on the roof, measuring sheets ask for them, and they are counted.
- The format of `geometry.json` is 1.7, see [geometry-format.md](https://github.com/layer87-labs/nosquare/blob/main/docs/geometry-format.md). What an older version does with such buildings is under [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback).

### Fixes

- Fixed: an AI that asked several things at once was told that the server is busy. Up to eight calls of one account now wait for their turn, for 30 seconds instead of 15, and take one place in the queue however many they are. For operators: `NOSQUARE_DERIVE_QUEUE` counts accounts now, no longer calls.
- Fixed: `nosquare draw -all` stopped at the site plan ("does not fit on a sheet") as long as no storey had an outline. The site plan is left out until there is one.
- Fixed: plans came to nothing when one storey had only rooms without a place yet. Such a storey now gets a sheet that says so, and sections and elevations name it with the lines found in it. The first part is by jay23606.

## 0.7.0 — 2026-12-24

Two migrations, see [Upgrade and rollback](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback).

### Planning

Lay out lines and devices in the measured building before anything is built.

- A page **Planning** per building: a floor plan per storey and of the plot to draw planned cables, pipes and ducts on, point by point, with the height or depth of each, and to place planned devices. Points can be moved, inserted and removed, with undo, on a computer and on a phone.
- The page takes the width of the window: a floor plan with walls, doors and windows, recorded lines thin in the colour of their trade (other trades behind a switch), first only kind, height and name. Hints name what a line meets and show the place.
- The lengths and the material of the planned part, hints where a planned line crosses or comes close to a recorded line, an opening, a structural member or a tree, and buttons to drop something or to record that it is built, with what was measured. Every step is a version.
- The 3D view switches between existing, with plan and plan only; planned lines are dashed. Drawings draw the plan when asked (`--planned`, or the tick on the sheets page), dash-dotted with a note.
- The same by command line (`nosquare planned list`, `nosquare planned apply`) and for AI clients (`read_plan`, `change_plan`).
- It is a planning aid: nothing is sized or checked against a standard.

### Telemetry

- **Breaking for whoever runs a server:** `/metrics` is gone. The server speaks OpenTelemetry and sends metrics and traces to a collector itself, set up with the standard variables such as `OTEL_EXPORTER_OTLP_ENDPOINT`; without one nothing is sent. The metrics have new names, see [Figures](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#figures).
- How much an instance is used, as counts: accounts in use within 1, 7 and 30 days, accounts with a connected AI client, buildings changed and shared, open invitations. They stand on top of the administration page and are among the metrics. Nothing new is stored about people.
- A dashboard for Grafana in `deploy/grafana`.
- The trace id on an error page is always one of the server; an id in a `traceparent` header is no longer taken over.

### The campus around the example office

- The example office stands on a campus: a plot with six corners, one of them cut off, a car park with charging posts, charging board, trenches and cables, a break area, paths with lights, a bicycle stand, a barrier, trees, and rain water that runs from the roof into an infiltration basin. Three more charging posts are only planned.
- Rows of parking spaces with their lines, reserved for charging, disabled persons, visitors or delivery. They are counted in the list of quantities.
- New kinds of things: charging post, infiltration basin, flower meadow, bicycle stand, shade sail and vehicle. New templates: table with benches, bicycle stand, shade sail, barrier and car.
- Objects from templates can stand on the plot, with their front towards a point.
- The connected load of a distribution board counts wallboxes, charging posts and path lights.
- `geometry.json` is format 1.6: `object` and `direction` on things on the plot, `marks` on parking spaces.
- The fall of a gutter is left out when one of its ends was measured from the ground.

### Helm chart

The Helm chart is hardened and documented, see [its README](https://github.com/layer87-labs/nosquare/blob/main/deploy/helm/nosquare/README.md). Installations upgrade without changes, unless one of these applies:

- The chart now checks the values. A key it does not know, such as a typo, stops the upgrade with a message that names it.
- `settings.NOSQUARE_DATABASE_URL`, `NOSQUARE_DATABASE_OWNER_URL`, `NOSQUARE_SMTP_PASSWORD` and `OTEL_EXPORTER_OTLP_HEADERS` are refused: passwords and tokens belong into Secrets.
- `podLabels` with `app.kubernetes.io/name`, `instance` or `component` is refused: the Service and the NetworkPolicy select by them.
- `httpRoute.enabled` without `httpRoute.parentRefs` is refused; such a route belonged to no Gateway.
- The ServiceMonitor and the Service `<name>-ops` are gone. `serviceMonitor` and `networkPolicy.metricsFrom` are ignored: set `telemetry.endpoint` and `networkPolicy.telemetry` instead.

New:

- The server has a ServiceAccount of its own without rights or token, a startup probe, and on Kubernetes 1.30 or later keeps serving for 5 seconds while it leaves the Service.
- Released charts name their image by digest.
- `telemetry` configures OpenTelemetry.
- New values: `serviceAccount`, `podDisruptionBudget`, `topologySpreadConstraints`, `shutdownDelaySeconds`, `annotations`, `extraEnv`, `extraVolumes`, `extraVolumeMounts`, `httpRoute.annotations`, `networkPolicy.dns`, `networkPolicy.extraEgress`, `networkPolicy.migration`.
- The migration job runs on the same nodes as the server (`nodeSelector`, `tolerations`, `affinity`, `priorityClassName`).
- Fixed: a large number in `settings`, such as a limit in bytes, reached the server as `1.073741824e+10`, which it refuses.

### Messages to the users

- Administrators can write to the users, in both languages, with a preview, a test to themselves and a code by mail before anything goes out. Service messages about running the instance go to every active account; news go only to people who agreed. A message goes out slowly, never holds up a sign-in mail, can be stopped, and nobody gets it twice.
- "News by email" in the account: off until somebody ticks it, offered once, ended there or with the link in every such mail. For operators it is off until `NOSQUARE_NEWS=true`.
- New settings for the postal address below every mail, for the address that gets the answers, and for how many mails of messages leave in a day.

### Releases

- Releases are signed for `main` instead of their tag. If you check signatures with the identity of the workflow, change it as [described](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#image).
- The released image is scanned every day, and a known problem in one of its parts leads to a new release by itself.

## 0.6.1 — 2026-12-24

- The page of a building shows a still picture of the 3D view. A click opens the view over the whole window, on a computer in a new tab, with the name of the building as the way back. Tasks and picture stand side by side, and points not determined yet are a line below the name instead of a yellow box.
- Links to the 3D view carry what is marked: from distribution boards, quantities, the to-do list and "What lies here", and new from each found line. The address of the full view follows what you look at, so it can be copied for people who are signed in.
- Names of storeys are cut later in the 3D view.
- On Linux the pages no longer take over a monospace font of the desktop.

## 0.6.0 — 2026-12-24

Rain water, from the roof to the garden. There is no migration, see [Upgrade and rollback](docs/operations.md#upgrade-and-rollback).

- Gutters and downpipes can be recorded as parts of a house: at the eaves, with height, fall, diameter and material. They are in the 3D view, in elevations, floor plans and site plans, and in the bill of quantities with metres, bends and brackets. A house without them stays as it is.
- A click on a gutter, pipe, cistern, pump or sprinkler tells where the water comes from and where it goes, across all systems, and shows the whole way. For rain water it says how many litres a millimetre of rain brings at most from the roof above the gutters, and says so when something on the way is not recorded.
- New kinds of things: rain water filter, pump, wallbox, path light, robot mower dock with boundary wire, raised bed, compost and sandpit.
- The example house has a garden worth looking at: gutters and downpipes, filter, cistern with pump and overflow to a soakaway, a shed with its own sub-board, path lights, a door station at the garden gate, a wallbox, a robot mower, raised beds and a tap at the terrace. The lines have a depth and a fuse; two depths are left unknown, as in a real garden.
- The sheet with the trenches in section goes on in a second row instead of growing wider than any printer. The sheet for the door of a box with four rows fits on one page.
- `geometry.json` is format 1.5: gutters have a `catchment` and a `fall`.

## 0.5.1 — 2026-12-24

Invitations can be followed. The update adds one migration, see [Upgrade and rollback](docs/operations.md#upgrade-and-rollback).

- Members who may invite see what has become of an invitation: handed to the mail server, refused with a reason, opened, accepted, declined, withdrawn or expired. It can be sent again. The invited person is told on the page that this is seen. There is no tracking pixel.
- Whoever wants no invitations by mail can say so on the page behind the link or in the account.
- Administrators see what has become of mails, and whether somebody they have let in has signed in.
- One address gets at most 3 invitations a day and 7 in 7 days, with or without an account, and at most 2 a day and 3 in 7 days from one inviter.
- Erasing an account for good also removes its address from the list of mails.

## 0.5.0 — 2026-12-24

Everybody can sign up, if whoever runs the server wants that. Read [Open to everybody](docs/operations.md#open-to-everybody) before you switch, and [Upgrade and rollback](docs/operations.md#upgrade-and-rollback) for two new limits that hold for every server.

### Signing in

- With `NOSQUARE_REGISTRATION=open`, signing in is signing up: one field for the address, and the first sign-in leads to creating a building. Nothing about requests is shown.
- With `request`, the page after typing in an address says that only addresses with access get a mail, and leads to the request for access with the address filled in. It says so to everybody, so it does not tell who has an account.
- Nobody can keep somebody else from signing in by asking for mails to their address: a browser or a network that has been used to sign in before still gets one.
- Mails have a designed HTML part with a button, the code in large letters and links to imprint and privacy, in light and dark. The plain text stays.
- The secret of an invitation link stands behind a `#`, so it is in no log of a proxy. Links in older mails still work.
- `NOSQUARE_TERMS_URL` links to your terms of use, in the footer and beside an open sign-in.
- The invitation mail names who invites, the building, the role and until when the link works. Whoever invited gets a mail when it is accepted.

### Administration

- Accounts can be searched and leafed through, each with the day it joined, the last sign-in, the number of its buildings and the storage they take up. Names and contents of buildings are never shown.
- Accounts can be locked and unlocked, signed out everywhere and deleted; a page before the deletion says what is lost, and the account can come back for 30 days. In case of abuse an account can be erased for good at once. Somebody can be let in by address without having asked. Administrators cannot lock or delete themselves or each other.
- A log shows what administrators have done. The overview warns when mails, new accounts or storage come close to their limit.

### Limits

- New limits for the storage of all buildings together (`NOSQUARE_LIMIT_TOTAL_BYTES`, 2 GB), and on an open server for new accounts per day and network and for what an account may store in its first 30 days.
- Mails of a day are shared out: new addresses, invitations and notices can use up half of them at most, and one address gets no more than 5 a day. Sign-ins of accounts have reserves, the last one for administrators. How many mails new addresses in one network can ask for is a setting (`NOSQUARE_LIMIT_MAILS_PER_NETWORK`).
- New accounts and single networks can no longer take all places for uploads, downloads and computations on an open server.
- An account can make 3000 changes a day. Signing out other devices, removing members, taking back invitations and ending AI connections do not count.

## 0.4.1 — 2026-12-24

Corrections only.

- Found lines in a room that is only half measured are in the floor plan where their wall is known. Where it is not, the plan and the sheet of the room name them and warn that there are more lines. Before, they were missing without a word.
- The sheet of a room shows found lines on its walls, not only in the small plan: whole between two places seen on the same wall, broken where the height or the way on is not known. Lines seen from the other side of the wall are there too.
- A storey whose height nobody knows is named on the drawings that leave it out. A stair to such a storey no longer keeps every drawing from being made.
- Room by hand: each door and window has its own frame, and the next one appears when it is asked for. Beside a wall of even thickness that was measured, the measured one counts and not the one typed.
- Correcting only the note of a measurement no longer counts as measuring twice, which had put the value last among those to repeat.

## 0.4.0 — 2026-12-24

The browser is enough: measure rooms, fill distribution boards and look up what lies in the ground without an AI client. The format of a building is the same. What a server has to do stands in [Upgrade and rollback](docs/operations.md#upgrade-and-rollback).

### Without an AI client

- Rooms can be added without an AI client: name, width, depth and height are enough, doors, windows and an L shape are possible, and the new room shares a wall with one that is there or stands above it. Then follows its measuring sheet, and every measurement takes the place of a rough size.
- Distribution boards can be entered and changed in the browser, on a phone in front of the open box: rows, devices with big keys, saved as one version. A breaker without a known purpose becomes a question on the to-do list. Without an AI client.
- The page of a building begins with the three things most people come for: measure rooms, record a line, look up a fuse. An empty building shows the first three steps instead. Uploading files moved to the settings.
- Empty pages say what to do next, buttons and links are large enough for a finger, downloads are named after the building, and going back to a version says so in the list of versions.

### What lies here

- What lies here: tap the place in a plan of the plot that shows the lines, instead of looking for it in a list of points. The answer counts in how exactly the place can be hit at that zoom, and the plan marks it, also when it was measured with a tape. The lists are still there, one tap away.
- What lies here: of a line with a point nobody measured, the part that is known is shown with its distance and depth, and the missing point is named. Before, one unmeasured point in the house took the place from the whole cable. The same in `nosquare dig` and in the 3D view; `geometry.json` has it under `site.unplaced`.
- A click on a found line in the list of what lies in the ground selects it in the 3D view, also those a few metres on. Found lines in the garden are shown when the plot is shown alone.
- What lies here: a line without a place is called by its circuit and where it leads, not just "cable".

### Measuring

- One wrong measurement no longer means repeating all six of a room. Of several that explain a contradiction equally well, `check`, the measuring sheet, the import and the to-do list name the one to repeat first, and recognise usual slips: "it would fit if it were 6030 mm: two digits swapped", also a metre too many or too few, a lost first digit and metres for centimetres. It stays a guess and changes no value. A value measured again with the same result is not asked for first again.
- A first wall that was entered far too short (0.43 m for 4.31 m) no longer puts the blame on the wall opposite.
- The page that shows the values of a filled sheet says how a held value was read, also when nothing is known to compare it with.
- When a filled sheet brings no value that can be taken, the page no longer offers to store a version of nothing.
- A room keeps its area from the plan when the room next door is measured; until now the bill of quantities left it out.

### Server and AI clients

- Administrators get a mail when somebody asks for access, once a day at most.
- Signing in from the page of an invitation accepts it; there is no second button to find.
- When something cannot be stored, the reason is in the language of the person.
- The list of versions shows the latest three, the older ones on demand. A version without a message says what it has changed, e.g. "New: 2 rooms, 3 openings".
- Drawings: the choice of a drawing shows a small picture of each kind for this very building. They are made in one go when somebody scrolls to them, and kept.
- An AI client can begin a circuit or a network of pipes with `edit_model` (`kind: system`). Before, a building that was created on the server could get neither a distribution board nor a cable. Devices that are dictated without their place go on in the next row when one is full.
- `read_model` lists the points of the plot, so an AI client can lay a line outside, and `write_board` asks for the rows of a box early.

### Corrected

- Drawings of a building whose upper storey has no room yet; until now every drawing was refused until something stood on each storey.
- Walls of the lowest storeys are drawn when the height of the next storey is not known yet, as after entering a floor plan.
- A colour in a type of your own has to be written as `#rgb` or `#rrggbb`; drawings take grey for anything else. Until now it got into SVG files as it was written, markup included.

## 0.3.0 — 2026-12-24

The format of a building is the same, with new optional files: `model/plot.yaml`, `model/boards.yaml` and `model/found.yaml`. What 0.2.0 makes of them, and what a server has to do, stands in [Upgrade and rollback](docs/operations.md#upgrade-and-rollback).

### Around the house

- The plot around the house (`model/plot.yaml`): boundary, lawn, beds, terrace, driveway, fences, gates, trees, outbuildings and the height of the terrain, measured with tape and laser from the corners of the house. The garden never changes the house; a mistake in the garden is named like one inside.
- Lines outside with their depth below the terrain, in trenches they share, from the distribution board to the gate. A depth that nobody measured stays unknown. Types for irrigation, rain water, gate drives and control lines; the bill of quantities counts metres and parts outside.
- Survey the garden: `nosquare plan --plot` prints a sheet with lettered house corners, and `obs import` turns the filled sheet into points; `nosquare plot point`, `plot add`, `plot boundary` and `plot list` do the same one by one and say how certain each place is.
- `nosquare dig`: before digging, what is recorded around a place, how far away and how deep, with the uncertainty of both. The place is a point, or measured with the tape from house corners without storing it. Lines somebody came across within 10 m are named too, because nobody knows where they lead.
- Site plan to scale with boundary, setbacks, areas, trees and fences, and plans of the lines outside per trade (`nosquare draw --type site --type outdoor`): depth at every point, trenches in section, and how to find each point with a tape from the house. `--show plot` draws the plot around the house in floor plans, services plans, sections and elevations. New scales 1:10 and 1:500.
- `check` gives hints about lines in the garden: shallower than the own limit, close to a tree, where something is planned; lawns no sprinkler reaches, and zones that need more water than arrives. The limits stand in `model/plot.yaml` (`hints`); there are none built in.
- Things in the garden appear in `nosquare prop list`, in the CSV export and by name in the to-do list, like those in the house.

### Boxes and lines in the wall

- Distribution boards: record what is in a box, row by row and module by module, what each device protects or switches and what feeds it, also over sub-boards and patch panels (`nosquare board add`, `set`, `remove`, `list`). This is documentation and no proof that anything is dead.
- Questions to the boxes: what a device feeds and what else feeds the same (`nosquare board off`), which devices lie in front of a socket (`board for`), recorded load per phase (`board phases`).
- Hints of `check` about the record of the boxes, e.g. a socket circuit with no residual current device recorded. A hint is about the record and never says that an installation is safe.
- A sheet for the door of the box (`nosquare board print`): the box drawn row by row with colours for each residual current device, and a table of number, rooms, what, protection and phase; A4 portrait or landscape, German or English.
- Cover strips to cut out at scale 1:1 (`board print --format strips`) and the circuit list as CSV or XLSX.
- Found lines (`nosquare found add`, `set`, `list`): write down a cable or pipe that somebody came across. An end that nobody knows becomes a question on the to-do list.
- Found lines are visible again behind the plaster: in the 3D view and in the floor plans, broken where the height or the way on is not known, grey when said to be dead, with who says what.
- The measuring sheet has an optional row per room for what was found while the wall was open; `obs import` records it as a found line and holds implausible values back.

### Server

- Server: the distribution boards as a page. It tells which breaker a socket, a light, a line or a room is on and what goes off with a device, marks that in the 3D view, and offers the sheet for the door. AI clients ask the same with `boards`. With `write_board` they record a box, for example from a photo of it; nothing is stored before the person agrees.
- Server: a page to write down a found line on the phone, beside the open wall: choose the room, the wall in a sketch, the distance from the corner and the height. AI clients have the tools `found_lines` and `write_found_line`.
- Server: "what lies here" before somebody digs: lines around a point or a place measured with a tape, on a page beside the 3D view and for AI clients (`what_lies_here`).
- Server: the measuring sheet for outside to print, fill in and send back; site plan and plans of the lines outside, also with the plot around the house; cover strips and the circuit list of a box as a workbook or CSV.
- Server: when an AI client enters a floor plan, the preview lists the rooms and openings with their sizes and what the drawing leaves open; the guide says which tool does what a command does.

### More

- 3D view: house only, house on its plot, or the plot alone. The ground can be made see-through to show the lines below it; a click on a line tells its depth there, a click on the ground lists everything recorded within one metre.
- Live view (`nosquare view --live`): lamps, open windows and doors, temperatures and valves in the 3D view, read from your own Home Assistant. Read only, and nothing of it leaves your computer: see [docs/live-view.md](docs/live-view.md).
- IFC4 export for BIM programs (`nosquare export ifc`): storeys, rooms, walls with their layers, openings, windows, doors, slabs, roofs, stairs, beams and columns. Every object says whether it was measured. Pipes, cables and furniture are not in the file yet.
- Drawings: the sheet of a floor plan can say what covers the floor of a room (`floor`), into which room a door opens (`opens_into`) and where its hinges are (`hinge`).
- `check` names a door or window that reaches far above the ceiling of its room, as a misread sill or height does.
- `derived/geometry.json` has format 1.4: only additions, see docs/geometry-format.md.

## 0.2.0 — 2026-12-24

The format of a building is the same, with two new optional files: `model/fittings.yaml` and `todo.yaml`. 0.1.0 reads such a building without them. For a server see [Upgrade and rollback](docs/operations.md#upgrade-and-rollback).

- Bill of quantities (`nosquare quantities`): windows and doors by size and way of opening, sockets, switches and frames, radiators, floor and wall areas, with what is not recorded; as text, CSV, XLSX or PDF. Fittings can be counted per room without placing them (`nosquare count set`, or dictated).
- To-do list (`nosquare todo`): questions, contradictions, jobs and defects with place, person, due date and answer; a finding of `check` can be taken over and follows the measurements; PDF with small plans, or CSV.
- Server: measuring sheets in the browser. Print one for a storey or single rooms, upload it filled in, compare the values, store them.
- Server: bill of quantities as a page with filters and downloads (PDF, XLSX, CSV); a line marks its objects in the 3D view. AI clients can ask for it with `quantities`.
- Server: the to-do list as a page beside the 3D view. Write an entry down for a room or a selected object, take over a finding of the check, answer and clear entries, download the list as PDF or CSV. AI clients read it with `todo_list` and write with `write_entry`.
- Server: floor plans, sections and elevations as a PDF from the page of a building.
- Server: new buildings start in the browser, or by an AI client that has been allowed to create them. Such a client can draw the rooms from a floor plan: the plan is given to the AI, never to the server, and the AI is told to leave out names, addresses and scribbled notes.
- Server: AI clients may store 150 of the 200 versions a building gets a day, and 50 of them without asking the person (`NOSQUARE_LIMIT_AUTOMATIC_VERSIONS_PER_DAY`). When a building has too many versions, those stored without asking go first.
- Server: an upload keeps every file of a building. In 0.1.0 a tar.gz archive lost the content of the records of measuring sheets (`sheets/`), and own types more than one directory below `types/` were missing; upload such a building once more. Zip archives kept the records. Files that do not belong to a building are now named after the upload.
- Fixed: in rare cases areas were wrong without a message. An area with a very sharp tip could vanish, and outlines that touch in the origin of the building could give another result from run to run. The example buildings are not affected.

## 0.1.0 — 2026-12-24

First version.

- Survey: fillable measuring sheet (PDF), dictated and typed values, advice what to measure next.
- Geometry from measurements with a margin of error for every dimension; contradictions with the likely culprit.
- Rooms, walls and openings from the dimension chains of a construction drawing.
- 3D viewer in the browser, also as one file that works offline.
- Drawings to scale: floor plans, sections, elevations, site, rooms, building services, structure, as PDF, SVG and DXF.
- Pipes, cables and valves as a network: what shuts off what.
- Properties such as glazing, and free objects such as shelves from templates.
- Optional server for several people: sign-in by mail link, sharing with roles, versions, export and deletion, and a connection for AI clients (MCP). With Docker Compose and a Helm chart.
- Skill for AI agents. Messages in English and German.
