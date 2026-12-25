# Layers of a floor or ceiling

What a floor or ceiling is made of. The heat loss is computed from it, and it is what a question such as "does it fit if I
build it like this" has to start from.

- MCP: `read_model part=floor_layers` lists the rooms with the number of layers, `id=<room>/floor` or `id=<room>/ceiling` the
  layers themselves. `edit_model` with the single operation `floor_layers` enters them; the first call only shows what would
  change. Without MCP: the page "Floors and ceilings" in the browser, or `layers` of `floor` and `ceiling` with `dimension`
  observations.
- Order: from the surface one sees in the room into the structure. A floor begins with what one walks on, a ceiling with
  what one sees from below.
- **Between two rooms there are two lists**: the ceiling of the room below and the floor of the room above. Read both. The
  layer that carries, `structure` (a slab) or `joists` (beams), belongs into one of them, never into both.
- Beams and what lies between them are one layer: `material` is the wood, `between` the filling, `air` when it is empty, left
  out when nobody knows; `width` and `spacing` (middle to middle) are needed for a U-value.
- Every value needs a source: `survey` measured, `plan` read off a plan, `statement` told, `assumption` estimated. Leave out
  what nobody knows. Do not fill in usual measures or usual layers: ask.
- Send all layers with their `id`, also those that stay. A layer that is missing is removed; `remarks` names it.
- `also` copies the layers to other rooms of the storey. Only when the person says that they are the same. A measured value
  counts there as told.
- What is stored counts as there. What somebody only thinks about is tried with `heat_loss` and `try`: `top_ceiling` from
  above, `ceiling_below` under the ceiling of the heated room, `floor_on_top` on the floor of the heated room,
  `cellar_ceiling` under the floor, each with `rafter_share` and `rafter_conductivity` when the insulation lies between the beams. The answer has
  before and after, what gets thicker, which rooms get lower, and what a specialist has to check. Pass all of it on, also that
  it is an estimate.
- There is no U-value while a material has no conductivity (`write_heat`, `materials`; the person says it, never you), while the
  layer that carries is missing, when there is air between, or when the layers do not add up to the measured thickness.
  `missing` names the reason. Say it, and do not work out a value of your own instead.
- Nosquare looks at neither damp nor sound nor load. Before work on a floor or ceiling a professional has to: say it every
  time.
