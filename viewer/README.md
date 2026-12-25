# Nosquare viewer

Look at a surveyed building in the browser. Reads `geometry.json` ([contract](../docs/geometry-format.md)), changes nothing, sends nothing anywhere.

## Run

```sh
npm ci
npm run dev        # http://localhost:5173, shows the buildings in ../examples
npm run build      # dist/app: static site, dist/lib/nosquare-viewer.js: the component alone
npm test           # geometry, model and link tests
npm run e2e        # needs a build and `npx playwright install --only-shell chromium`
```

`dist/app` is a folder of static files and works from any path, GitHub Pages included. Your own building: `?src=path/to/geometry.json` (same origin), or drop the file on the page; it stays in the browser.

## Component

```html
<script type="module" src="nosquare-viewer.js"></script>
<nosquare-viewer src="geometry.json" style="height: 480px"></nosquare-viewer>
```

| Attribute | Values |
|---|---|
| `src` | URL of a `geometry.json` |
| `lang`, `theme`, `units` | `en` `de`; `light` `dark` `auto`; `m` `cm` |
| `embed` | reduced controls, for a box in a page |
| `view` | the view to start with, see below |
| `full-href` | target of the "open full view" link in `embed` mode; the present view is added after `#` |
| `still` | only a picture of the view, drawn once: no controls, no running graphics. The content of the element shows until it is there, and when there is none |
| `sun` | address of the shade on planned solar panels, as `GET …/versions/{version}/sun` of the server answers it. It is asked for when the building has planned panels: those that lose 20 % or more turn brown and get a cross, and the details say how much. Without it the details say that the shade is not worked out in this view |
| `walls-href` | address of a drawing of the walls of a room, to which the id of the room is added. The card of a room then links to it |
| `roof-href` | address of a page about the layers of a roof, to which the id of the roof is added. The card of a roof then links to it |
| `place` | a click chooses a place on the plot instead of an object. Empty, or `x,y,radius` in mm to mark one |

Slot `building`: a control of your page, e.g. a list of buildings.

| Method or property | |
|---|---|
| `setElementState(id, {on, open, color})` | lamp lit, door or window open, any colour (`null` resets). `false` when the id is unknown |
| `live = {states, problem}` | present states of a home, see `src/live.ts`; `null` ends it. Nothing can be switched in the view meanwhile |
| `select(id)`, `focusRoom(id)` | `null` clears |
| `mark(ids)` | these objects stand out, everything else steps back; `[]` clears. Returns how many of them exist |
| `view` | read or set the view as text |
| `data = {…}` | show a building that is already in memory |
| `listElements(kind?)` | ids, types and names |
| `snapshot()` | PNG as data URL |

Events: `nosquare-ready`, `nosquare-select {id, kind}`, `nosquare-view {view}`, `nosquare-toggle {id, on}` (a lamp was switched in the view), `nosquare-place {x, y, sigma}` (a place was chosen, in mm; `sigma` is how exactly somebody can hit it at this zoom), `nosquare-settings`, `nosquare-error`.

## Links and iframes

The app keeps the view in the URL after `#`, so every view is a link. Only what differs from the default is written.

```html
<iframe src="viewer/?building=detached-house&embed&lang=en#mode=xray&layers=plumb:cold_water,plumb:hot_water"
        style="width:100%;height:480px;border:0" title="All water pipes"></iframe>
```

| Parameter | Meaning |
|---|---|
| `storey`, `room`, `sel` | ids: storey alone, focused room, selected object. A building with a single room opens with a look into it; `room=none` shows the whole building, with its plot if it has one |
| `mark` | ids of objects that stand out together |
| `mode` | `solid` `xray` `wire` |
| `view` | `orbit` `top` `walk` |
| `front` | `solid`: with a `room`, the walls in front of it stay solid instead of stepping back |
| `group` | quick selections: `water` `power` `control` `gas` `ventilation`, several with a comma; opens see-through |
| `layers` | systems whose runs are shown: type (`plumb:cold_water`), whole trade (`plumb`) or system id |
| `hide` | `walls` `openings` `slabs` `roofs` `stairs` `elements` `voids` `fixtures` |
| `off` | groups of elements to leave out: `structure`, `chimney`, `furniture`, … as in `types[].group` |
| `structure` | `only`: what carries the building; `none`: without beams, rafters and columns |
| `sizes` | `raw`: room sizes of the shell |
| `cutz`, `cutv` | section: height above floor in mm; `x` or `y`, position in mm, optional `flip` |
| `color` | `provenance` `uncertainty` or a property: `core.glazing` |
| `value` | with the colours of a property: only objects with this value stand out, `?` those without one |
| `states` | `existing` `under_construction` `planned` `removed` |
| `explode`, `dims`, `controls` | `1`; `cover=0` and `labels=0` switch off |
| `cam` | camera and target in mm, written when you move the camera |

## Keys

`Ctrl K` or `/` search · `1` `2` `3` orbit, top, walk · `4` `5` `6` solid, transparent, wireframe · `X` explode · `C` ceilings and roof · `F` walls in front of the room · `V` section · `M` dimensions · `L` measure · `N` names · `R` control relations · `O` switch lamps · `B` building and layers · `H` reset · `Esc` one step back (a colour mode first) · arrows, `+`, `-` move the camera.

## How it is built

- `contract.ts`, `model.ts`: types of the file, index of all objects, tracing, control relations.
- `disciplines.ts`: quick selections, shut-off valves of a pipe, lines by room, contents of a wall.
- `properties.ts`: names and values of properties, groups and colours by value.
- `geometry/`: prisms, mitred pipes, seam-free edges, section cuts, door and window parts. Pure functions in mm.
- `scene/`: one vertex buffer for the building, a handful of draw calls. An object changes colour, transparency or visibility without new geometry. Frames are drawn only when something changes.
- `ui/`, `element.ts`: interface in the shadow DOM, no framework.
- The only runtime dependency is three.js ([THIRD_PARTY.md](THIRD_PARTY.md)). What the contract is missing is collected in [CONTRACT-NOTES.md](CONTRACT-NOTES.md).
