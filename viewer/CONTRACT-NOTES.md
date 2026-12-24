# What the viewer misses in geometry.json

## Done in 1.1

| Was missing | Field now |
|---|---|
| middle of ceiling devices | `node.mount` |
| level of the ground outside | `building.ground` |
| material of elements, roofs and layers | `materials`, keyed by the material text |
| window sashes | `opening.sashes` |
| storey of a segment | `segment.storeys` |
| glass and railing walls | `types[].appearance` |
| names in other languages | `names` on every named object |
| slabs ending at the walls | `slabs[].solids` with `role: "under_wall"` |
| discipline of a system | `types[].discipline` |
| shut-off valves | `types[].shut_off`, valve types and valves in all examples |
| hot water behind a storage tank | `systems[].fed_by` |
| space above a lower ceiling | elements of type `core:ceiling_void`, `ceiling.void` |

The viewer falls back to its earlier guesses when a field is absent (files of version 1.0).

## Done in 1.2

| Was missing | Field now |
|---|---|
| rafters, purlins, ring beams, lintels | elements with `section`, `count`, `pitch_deg` |
| what carries loads | `load_bearing` on elements and walls, `types[].group` |
| windows over two storeys | `opening.walls`, `opening.storeys` |
| raw sizes | `room.raw`, `surface.build_up`, `storey.raw_elevation` |

## Open

- **Light wells.** Since 1.4 `site.terrain` describes slopes; a hole beside the house is not described yet. Without a plot, `building.ground` is one level.
