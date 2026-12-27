# Architectural drawings

What the generated drawings must look like, which norms govern them, and what a generated drawing is worth legally. Status 2026-12-23. **[verified]** = page read, URL in the source list; **[unverified]** = from memory or only seen as a search hit. No norm text was read: DIN norms are paid documents. This is a fact sheet, not legal advice; for a concrete project ask the building authority or an architect.

## 1. Norms

| Norm | Subject (German title, English gloss) | Status |
|---|---|---|
| DIN 1356-1:2024-04 | "Bauzeichnungen, Teil 1: Grundregeln der Darstellung" (building drawings, general rules of representation) | **withdrawn**, replaced by DIN EN ISO 7519:2025-01 [verified]. The older edition 1995-02 is the one most textbooks describe |
| DIN EN ISO 7519:2025-01 | "Technische Produktdokumentation, Baukonstruktionszeichnungen, Allgemeine Grundlagen für Übersichts-, Anordnungs- und Zusammenbauzeichnungen" (construction drawings, general arrangement and assembly) | current; takes over the content of DIN 1356-1 [verified via search result of the DIN listing] |
| DIN 1356-1, draft 2026-09 | a new national draft appears in the DIN catalogue | [unverified: seen as a search hit only; check before phase 3, it may bring national rules back] |
| DIN 1356-6:2006-05 | "Bauaufnahmezeichnungen" (drawings of building surveys): the norm closest to what this tool produces | listed as current [verified via search result, page not opened] |
| DIN EN ISO 128 (series) | general principles of presentation, line types and widths | [unverified: current part numbers changed in recent years] |
| DIN EN ISO 7200:2004-05 | "Datenfelder in Schriftfeldern" (data fields in title blocks) | current [verified via search result] |
| DIN EN ISO 5455 | scales | [unverified] |
| DIN EN ISO 5457 | sheet sizes and layout | [unverified] |
| DIN EN ISO 9431 | "Zeichenflächen für Zeichnung, Text und Schriftfeld" on construction drawings | [unverified] |
| DIN EN ISO 3098 | lettering | [unverified] |
| DIN 406 / DIN EN ISO 129-1 | dimensioning | [unverified] |
| DIN 277 | floor areas and volumes | [unverified; needed for area tables, not for drawing] |
| DIN 18202 | tolerances in building construction: what counts as "level" or "plumb" for new work | [unverified; useful as thresholds for findings] |

Consequences:
- The textbook conventions (line weights, hatching, level marks, dimension style) come from DIN 1356-1:1995 and are what German readers expect. They are implemented first and marked in code as "convention, source textbook".
- Before the drawing phase is called conforming, DIN EN ISO 7519 and DIN 1356-6 are bought and compared point by point. Until then the title block says "nach üblicher Konvention", not "nach DIN".

## 2. What a drawing must contain

All items [unverified against the norm text; common practice per DIN 1356-1:1995].

| Item | Rule implemented |
|---|---|
| Scale | 1:100 for permit-level drawings, 1:50 for working and survey drawings, details 1:20 to 1:1. Stated in the title block and as a scale bar (a PDF may be printed at any size) |
| Floor plan cut | horizontal section about 1 m above the floor, looking down; what lies above (beams, roof windows, slope lines) dashed |
| Line weights | cut edges heavy (0.5 mm at 1:100), visible edges medium (0.25), dimension and auxiliary lines thin (0.18), hidden dashed, axes dash-dot; one line group per scale |
| Hatching | by material of cut elements: masonry diagonal, concrete, timber, insulation; at 1:100 cut walls may be filled solid. Existing/demolished/new by convention: existing grey or black, demolition yellow, new red |
| Dimension chains | outside in up to three rows (openings and piers, room/wall offsets, overall), inside per room clear dimensions; openings as width over height; units m with cm, millimetres superscript (3.62⁵) |
| Heights | level marks relative to ±0.00: finished floor (open triangle) and structural floor (filled triangle), sill heights (BRH), clear room heights |
| Openings | doors with swing arc and hinge side, windows with frame lines, stairs with walking line, arrow and riser count (e.g. 16 Stg 17.5/28) |
| Rooms | name, area in m², floor finish optional |
| Orientation | north arrow in floor plans, section lines with view direction and letter (A–A) |
| Title block | bottom right: project, content, scale, date, drawn by, sheet number, revision index; data fields per DIN EN ISO 7200 |
| Sheet | A-series format with border, folded to A4 with the title block on top |

Additions specific to this tool, shown on every sheet:
- A survey note: date of survey, instruments, level of detail, stated uncertainty.
- Dimensions are the measured values where one exists; derived dimensions are marked; undetermined parts are drawn dashed and labelled, never invented.
- Deformation-true drawing (LOD 2): walls drawn as measured, not straightened. The option "idealised" straightens within a stated tolerance and says so in the title block.
- Labels come from the locale catalogue; `de` is the default for drawings following German practice ("Schnitt A–A", "OKFF", "BRH"), `en` is the second locale.

## 3. What `nosquare draw` makes

```
nosquare draw <building> [--type plan|section|elevation|site|outdoor|room|systems|structure|panels ... | --all]
             [--scale 1:50] [--precision 1] [--format pdf|svg|dxf] [--lang de|en]
             [--storey s-ground] [--room r-kitchen] [--furniture] [--show house|plot] [--at X,Y,X,Y] [--out DIR] [--date D] [--author A]
```

Flags may stand before the command, and before or after the directory. `--furniture` shows free objects in the plans of storeys and rooms, in thin lines as seen from above. Those that are no furniture, such as steps with a landing, are always drawn, also where a section cuts them; `~` in front of "3 R 18/30" says that a measure was not entered. `--show plot` draws the plot around the house in floor plans, services plans, sections and elevations; `--show house` leaves it out of the site plan. Without the flag a site plan has the plot and everything else the house alone; lines that lead outside then end at its wall.

Input is only the geometry (`docs/geometry-format.md`): a building directory, or a `geometry.json` file. Files go to `drawings/` in the building, one per sheet. The same input gives the same bytes. Without `--scale`, buildings up to 20 m get 1:50 and larger ones 1:100; a room sheet gets 1:20 if it fits on A3, otherwise 1:25 or 1:50 on A2. The title block states the day of the last observation (`--date` sets another one); a `geometry.json` has none, so the field is left out.

| Type | Content |
|---|---|
| `plan` | one per storey: cut 1 m above the floor, walls hatched by material (layers from 1:50 up), openings with sill (BRH) or width/height, swings, stairs with cut line, walking line and riser formula, chimneys, beams and level changes above dashed, lines of 1 m and 2 m clear height under slopes, room stamps, up to three rows of dimensions in front of every part of the facade and the overall size once, clear dimensions inside, grid axes, section marks, north arrow |
| `section` | A through the main stair, B across the ridge or across A; `--at` sets a free line. Layers and floor build-up, layers of a roof with a table of their thicknesses and sources, voids, suspended and planned ceilings, clear heights (no dimension across a storey nobody measured), storey heights, levels, roof pitch, ground, everything beyond the cut with hidden lines removed |
| `elevation` | four sides with hidden lines removed, sash symbols, levels, ground. Named by compass direction if north is known, otherwise numbered with a key plan |
| `site` | roof from above over the outline, slopes, levels, roof windows and solar panels, with how many there are; buildings next door entered for their shade are not drawn. With a plot: boundary with stones, levels and lengths, setbacks from the corners of the house square to every side, areas with their size, trees, fences, outbuildings; with `--planned` also what is only planned there, dash-dotted and named below the drawing. **Not an official site plan** |
| `outdoor` | only with a plot. One plan per discipline with the lines outside and the depth at every point, trenches, crossings, and a table: what lies where, how deep, how sure, and how to find the place with a tape from the house (along a wall and out from it, or the distances to two corners, with a third where two would also fit another place). One more sheet has the trenches in section, 1:10. **A depth nobody recorded is written as `?`**, its line is dashed, and no usual depth is put in its place; one from a plan or assumed has a `~` |
| `room` | plan of one room and all its walls unrolled clockwise as seen from inside, with openings, fixtures, pipes and cables, dimensions, wall areas and a table of every item (from the left corner, above the floor). Made for drilling, tiling and furniture. Lines that somebody found are on it from both sides of the wall, as far as they were recorded, with the stretch between two places seen on the same wall; a detector is needed before drilling all the same. On a server the drawing is on the page "Measuring sheet and drawings", at every found line and in the card of a room in the 3D view |
| `systems` | per discipline (water, heating, power, control, ventilation, gas, exhaust, irrigation) and storey: lines and devices on a pale plan, sizes, risers, circuit numbers, legend, lengths. Lines on top of each other are drawn side by side, 1.1 mm apart on paper; they end at their devices, and where a device belongs to another discipline, at a stroke with its name |
| `structure` | per storey: load-bearing walls, lintels, beams, joists, columns, ring beams, openings in the slab above; for the roof: rafters, purlins, plates, collar ties and posts with their spacing. Position numbers and a member list with cross-section, length, count and material. Only where the geometry has members (group `structure`). Plans leave out rafters, lintels and ring beams, sections cut them. **No structural analysis** |
| `panels` | one per field of solar panels: its side of the roof at right angles, so that lengths up the slope are true, with the panels, roof windows and the recorded rafters below the panels. Dimensions from the left and lower edge of the roof, from the edge of the panels to the rafters, from middle to middle, and to roof windows; each says whether it is measured, read off a plan or assumed. What the panels go around, such as a dormer or a chimney, is drawn with its name, or named in the notes where it is too small. A table lists the rafters, the first 100 of them when there are more. Rafters at different heights of the roof have a row of dimensions for each height, one that is interrupted by a roof window is drawn and listed in pieces, and one that does not run quite straight is drawn as it lies, with the places of both ends in the table. Rafters at an angle, such as at a hip, are named but have no distance. Without recorded rafters the sheet says so and how to measure them. With `--battens` the counter battens and battens recorded among the layers of the roof are drawn too, with thickness, width, spacing and their sources; counter battens lie on the recorded rafters, battens are counted from the lower edge, and what nobody has entered is named instead of drawn. **No hooks, rails, screws or loads.** Planned fields are drawn when only this type is asked for; `--field` draws one of them alone |

Every sheet has a frame with filing margin, title block, scale bar, a legend of what is used on it, the smallest paper that fits (A4 to A0, strips with the height of a standard size for long drawings) with the drawing centred in the free area, and the status note. The note states two accuracies (95 %, worst case): of a dimension within one room, and of the position of the rooms to each other in the whole storey.

Rules worth knowing:
- **Cut height.** Where a window starts higher than 1 m, the cut jumps up to it (up to 1.8 m), as usual on drawings; the sill height is written beside it.
- **Unknown is visible.** Walls whose place is only assumed are cut like others, but pale with a dashed edge. A room is measured, partly measured (measured sides and height as they are, area with `~`, and what is missing) or not measured (dashed with a cross); the title block counts them. A door that nobody placed along its wall does not make a room unknown. A floor or roof without a recorded build-up is grey: "cut, build-up not recorded". Missing ground level or north direction is stated.
- **Members in a wall.** On the sheet of a room, recorded wood is drawn up to 20 mm under the plaster (in sections and elevations up to 10 mm), everything else up to 5 mm; a member without a material counts as wood but stays under the plaster like the others.
- **Measured shape.** Walls are drawn as measured, not straightened, so opposite dimensions of a room may differ.
- **Dimension text.** Metres with two decimals, below 1 m centimetres, millimetres raised (3.62⁵, 88⁵). The decimal separator follows the language: comma in German, point in English.
- **Rounding.** Measured dimensions with a standard deviation up to 10 mm are rounded to 5 mm, all others to 1 cm; `--precision 1` gives millimetres for construction drawings. The parts of a row are rounded so that they add up to the rounded whole; openings keep their own width, the wall beside them takes the rest. Thicknesses of layers and cross-sections of members appear as recorded.
- **No repetition.** A room gets no inner dimension that an outer row or the opposite side already states.
- **Lines in elevations** closer than 0.9 mm on paper beside a longer one are left out.

When a drawing cannot be computed, its sheet has the title and says so with the reason; all others are made. Only when not a single one can be made is there an error. The title block names walls, rooms and stairs that could not be computed and are missing or not exact on the sheet.

Formats: PDF (vector, fonts embedded, true to scale: 1 m is 10 mm at 1:100, tested by reading the file back), SVG (same primitives, `data-id` and `data-layer` on the objects), DXF (R2010, model space 1:1 in mm, layers such as `A-WALL`, `A-DIMS`, `S-PLUMB-COLD-WATER`, real dimension objects, a layout with the sheet). For BIM programs there is `nosquare export ifc`, see [ifc.md](ifc.md).

**Print at 100 %** ("actual size") and check the scale bar with a ruler; "fit to page" destroys the scale.

Font: Barlow Semi Condensed by The Barlow Project Authors, SIL Open Font License 1.1, reduced to the needed characters (`draw/fonts/`). DXF files refer to Arial Narrow, a common CAD font, and embed nothing.

### How the drawings are built

The package `draw` reads no files except its embedded texts and fonts.

| Part | Files | Contract |
|---|---|---|
| Input | `model.go` | reads geometry 1.x only, no observations; names, rounding step, accuracies, layers of a wall as strips |
| Projection | `solids.go` | horizontal and vertical cut of a solid (`bottom`/`top` rings), hidden lines: an edge stays where no surface lies more than a small tolerance in front of it; joints between coplanar parts vanish |
| Views | `plan.go`, `section.go`, `room.go`, `site.go`, `services.go` + `lanes.go`, `structure.go`, `plot.go`, `outdoor.go`, `trench.go` | fill a `Canvas` in building millimetres, y up |
| Primitives | `canvas.go`, `hatch.go`, `symbols.go` | path, arc, text, hatch, dimension; pens per scale; number format; hatch phase fixed to the origin of the building |
| Layout | `sheet.go` | paper size, place of the drawing, title block, legends |
| Output | `output.go` | the same item list as SVG, PDF and DXF |

What every change has to keep, in order of importance:

1. **True scale.** 1 m is 20 mm at 1:50 in PDF and SVG; DXF model space is 1:1 in mm with real dimension objects.
2. **Numbers.** Rounding steps, row sums, separators and the two stated accuracies, as in the rules above.
3. **Honesty.** Undetermined parts dashed, unknown build-up grey, status note on every sheet, nothing invented.
4. **Determinism.** The same geometry gives the same bytes: no clock, no random order, ties in a search decided by a stable order and rounded keys.
5. **Text placement.** `Canvas.take` marks used places with weights, `cost` rates a place, `place` takes the first free one of a list of candidates. No two texts may overlap and every text stands on the part it describes.
6. **Layer names** (`A-WALL`, `A-DIMS`, `S-…`, `P-…` for the plot) and `data-id`, on which other programs rely.

`draw/draw_test.go` holds literal dimensions of the examples, `draw/testdata/sheets.txt` a checksum of every sheet.

### What a professional still has to add before signing

- Control measurements on site, and the decision whether the stated accuracy is enough for the purpose.
- Everything nobody recorded: foundations, floor, ceiling and roof build-ups shown in grey, load-bearing function of walls, lintels, reinforcement, moisture and fire protection.
- The purpose of a permit drawing: official site plan from the cadastre with boundaries and distances, building class, escape routes, fire compartments, areas and volumes (DIN 277, WoFlV), proposed, existing and demolished parts in the usual colours.
- Check of services plans by the trade in question. Lines are shown as recorded; what nobody saw is missing.
- Their own title block, date, revision and signature instead of the status note.

## 4. Who may sign, and what "countersign" realistically means

Germany as the example; every state has its own building code, so check the one that applies:
- Building documents for construction or alteration of buildings that needs a permit must be authored by a person entitled to submit them ("bauvorlageberechtigt").
- Entitled are, in short: architects, engineers on the list of the chamber of engineers, interior architects within their field, and certain public employees. Many states know a limited entitlement for small buildings.
- What the documents must contain, and at which scale (usually 1:100), is regulated by an ordinance of the state.

What follows:
- **As-built plans for your own use need nobody's signature.** Planning furniture, briefing a tradesperson, documenting pipes: generate and use.
- **For anything needing a permit, an entitled person is the author of the documents** and answers for them. A homeowner's or a tool's drawing cannot be submitted on its own.
- **"Countersigning" is not a stamp on a foreign drawing.** A professional who signs takes over responsibility and liability for the content. They will therefore check the survey themselves, typically by control measurements, and redraw or import into their own CAD. Expect this, and expect it to be paid work.
- **What the tool realistically contributes:** a documented survey with stated uncertainty, traceable to individual measurements, exported as DXF or IFC. That can shorten the professional's own survey considerably. Whether they accept it as a basis is their decision; ask before relying on it.
- **Listed buildings:** the monument authority may require a survey of a defined accuracy level and form (the four-level scheme by Eckstein/Gromer is the common reference) [verified: scheme exists; requirement per authority unverified]. Ask the authority before surveying for that purpose.
- **Whether a measure needs a permit at all** (opening a wall, converting an attic, changing use) is a question for the local building authority or an architect, not for this document.

The title block of every generated sheet therefore carries: "Bestandsaufnahme, nicht geprüft. Keine Bauvorlage." ("as-built survey, not verified; not a permit document") until a named professional replaces that line with their own.

## 5. Sources

- DIN 1356-1:2024-04 withdrawn, replaced by DIN EN ISO 7519:2025-01: https://www.dinmedia.de/de/norm/din-1356-1/325728444 [verified]
- DIN EN ISO 7519:2025-01: https://www.dinmedia.de/de/norm/din-en-iso-7519/379472829 [search result]
- DIN 1356-1 draft 2026-09: https://www.dinmedia.de/en/draft-standard/din-1356-1/403956420 [search hit, not opened]
- DIN 1356-6:2006-05: https://www.dinmedia.de/en/standard/din-1356-6/87048674 [search result]
- DIN EN ISO 7200:2004-05: https://www.dinmedia.de/de/norm/iso-7200/71808672 [search result]
- Eckstein/Gromer, "Empfehlungen für Bauaufnahmen: Genauigkeitsstufen, Planinhalte, Kalkulationsrahmen": https://katalog.bibliothek.kit.edu/bib/13074 [verified: catalogue entry]
