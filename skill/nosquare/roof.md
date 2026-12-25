# Layers of a roof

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
