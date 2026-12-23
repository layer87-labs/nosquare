# From a plan photo or a description to the model

No coordinates and no measured numbers in the model. Start: `nosquare init <dir> --name "..." --locale de`.

1. List the storeys and rooms you see, by their use and without names of people or addresses from the plan. Let the person confirm the list and the names before writing files.
2. `model/storeys/<storey>.yaml`, shaped like the example below. Ids are permanent: `r-kitchen`, `p-kitchen-1`,
   `w-...`, `op-...`. Room boundaries run **counter-clockwise** seen from above. Every wall has two faces: two rooms,
   or a room and the outside ring (`{outline: <storey id>, edge}`). Set the storey `name` in `model/building.yaml`
   in the person's language.
3. Openings: two `opening_edge` points `on` the wall's corners, listed in the boundary of the room between those
   corners. A door or passage between two rooms needs its edges on **both** faces (`jambs: {inside, outside}`), and
   `outside[i]` lies directly opposite `inside[i]`; its measurements tie the rooms together. When `outside` is left out,
   `nosquare plan` adds the two points itself (or says why it cannot).
4. **Approximate positions for every corner and outline point.** Required: without them the sheet has no plan and its
   corner numbers are arbitrary. They are observations in mm, x to the east, y to the north, not part of the model:
   `echo '[{"kind":"coordinate","at":"p-a1","value":[0,0],"sigma":80,"source":"plan"}]' | nosquare obs add --session 2026-01-31-plan`
   Other dimensions printed on a plan are added the same way (`"kind":"distance","from":..,"to":..,"value":..`).
5. A boxed beam or exposed joists: an element (`core:boxed_beam`, `core:joists`) with `room` and `run` between two
   `beam` points on opposite walls. Elements and their `elements:` list go into `model/elements/<topic>.yaml`, never into a
   storey file; the two points go into the storey file's `points` (`on:` the two corners of their wall, not in the room
   boundary):

   ```yaml
   # model/elements/ground.yaml
   elements:
     - {id: "e-kitchen-beam", type: "core:boxed_beam", room: "r-kitchen", run: ["p-kitchen-beam-1", "p-kitchen-beam-2"]}
   ```

   A niche (below a window, for a radiator, for a shelf) is added with its numbers, never typed into a file:
   `Nosquare fixture add . --type core:niche --room <room> --wall 2-3 --from-corner 2 --distance <cm> --edge near --width <cm>
   --height <cm> --sill <cm> --depth <cm>`. The sheet asks all five again. A niche as deep as its wall, or across an
   opening, shows up in `nosquare check`: read the numbers back. A suspended or missing ceiling: `ceiling.layers` / `state: under_construction`.
6. `nosquare check` shows schema and reference errors and what is still open. `nosquare plan` refuses a model with schema or reference errors and warns about rooms without positions. Open the PDF and ask whether its plan matches the house; a wrong room is cheaper to fix now.

## Example: two rooms with a door between them

```yaml
storey: {id: s-ground, outline: [p-o1, p-o2, p-o3, p-o4]}
points:
  - {id: p-o1, kind: outline}
  - {id: p-o2, kind: outline}
  - {id: p-o3, kind: outline}
  - {id: p-o4, kind: outline}
  - {id: p-a1, kind: corner}   # room a: south-west, south-east, north-east, north-west
  - {id: p-a2, kind: corner}
  - {id: p-a3, kind: corner}
  - {id: p-a4, kind: corner}
  - {id: p-b1, kind: corner}
  - {id: p-b2, kind: corner}
  - {id: p-b3, kind: corner}
  - {id: p-b4, kind: corner}
  - {id: p-d-a1, kind: opening_edge, on: [p-a2, p-a3]}   # door, on the face of room a
  - {id: p-d-a2, kind: opening_edge, on: [p-a2, p-a3]}
  - {id: p-d-b1, kind: opening_edge, on: [p-b4, p-b1]}   # p-d-b1 is opposite p-d-a1
  - {id: p-d-b2, kind: opening_edge, on: [p-b4, p-b1]}
rooms:
  - {id: r-a, name: "Room A", type: "core:room", boundary: [p-a1, p-a2, p-d-a1, p-d-a2, p-a3, p-a4],
     lod: 2, floor: {surface: level}, ceiling: {surface: level}}
  - {id: r-b, name: "Room B", type: "core:room", boundary: [p-b1, p-b2, p-b3, p-b4, p-d-b2, p-d-b1],
     lod: 2, floor: {surface: level}, ceiling: {surface: level}}
walls:
  - {id: w-a-b, type: "core:wall", faces: [{room: r-a, edge: [p-a2, p-a3]}, {room: r-b, edge: [p-b4, p-b1]}]}
  - {id: w-a-south, type: "core:wall", faces: [{room: r-a, edge: [p-a1, p-a2]}, {outline: s-ground, edge: [p-o1, p-o2]}]}
openings:
  - {id: op-a-b, type: "core:door", host: w-a-b, reference: finished,
     jambs: {inside: [p-d-a1, p-d-a2], outside: [p-d-b1, p-d-b2]}}
```

Windows are `core:window`, a passage without a leaf `core:passage`. `reference` says what the opening's edges are:
`finished` (plaster, the usual case) or `structural` (bare masonry).
