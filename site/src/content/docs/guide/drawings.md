---
title: Drawings
description: Floor plans, sections, elevations, services and structure to scale as PDF, SVG and DXF, with real sheets of the example buildings.
---

```sh
nosquare draw my-house                        # one floor plan per storey, PDF
nosquare draw --all my-house                  # every kind of sheet
nosquare draw --room r-kitchen --furniture my-house
nosquare draw --type section --format dxf my-house
nosquare draw --type plan --show plot my-house     # with the plot around the house
```

The files go to `my-house/drawings`. The program chooses scale and paper; `--scale 1:50` sets the scale.

[![Floor plan of the ground floor of the detached house, with rows of dimensions](../../../assets/floor-plan.webp)](../../sheets/plan-ground.svg)

A picture opens the sheet itself. All of them are made by the program from the [invented buildings](../../demo/detached-house/) when this site is built.

## The sheets

| Kind | What is on it | Example |
|---|---|---|
| `plan` | cut 1 m above the floor: walls by material, doors with their swing, windows, stairs, three rows of dimensions, room names and areas | [ground floor](../../sheets/plan-ground.svg) |
| `section` | storeys, heights, stairs, floor build-up, roof slope. One through the stair, one across; `--at` sets your own line | [section A](../../sheets/section-a.svg) |
| `elevation` | the four sides, with levels | [south-east](../../sheets/elevation-south-east.svg) |
| `site` | the roof from above, and the plot around the house if you measured it: boundary, setbacks, areas, trees, fences. Not an official site plan | [site](../../sheets/site.svg) |
| `outdoor` | lines in the garden per trade, with the depth at every point, trenches in section, and a table that says how to find each point with a tape from the house | [power](../../sheets/outdoor-power.svg), [trenches](../../sheets/outdoor-trenches.svg) |
| `room` | one room and all its walls unrolled, with every socket and tap measured from the corner. Made for drilling, tiling and furniture | [kitchen](../../sheets/room-kitchen.svg) |
| `systems` | the floor plan in grey with one trade on top: water, heating, power, control, ventilation, gas, exhaust | [water](../../sheets/services-water-ground.svg) |
| `structure` | load-bearing parts with a list of members, as far as somebody recorded them | [roof](../../sheets/structure-roof.svg) |
| `panels` | a side of the roof with solar panels and the recorded rafters below them: how far apart, how far from the edges, and where each number comes from. With `--battens` also the counter battens and battens, as far as they are entered with the layers of the roof. No hooks, rails or loads; the maker of the mounting system and a professional work those out | |

[![All walls of the kitchen unrolled side by side, with window, sink and sockets](../../../assets/room-sheet.webp)](../../sheets/room-kitchen.svg)

## Formats

- **PDF** to print. Print at 100 %, not "fit to page", and check the scale bar with a ruler.
- **SVG** for the browser.
- **DXF** for a CAD program: full size in millimetres, layers by trade, real dimension objects.

## A model for BIM programs

```sh
nosquare export ifc my-house                  # writes <building>.ifc
```

An architect who works with Revit, ArchiCAD, Allplan or a free program can open the building as IFC4 and start from it: storeys, rooms with their area, walls with their layers, openings, windows, doors, slabs, roofs, stairs, beams and columns. Every object keeps its identity in the next export and says in the properties `Nosquare_Survey` whether it was measured, taken from a plan or assumed. Pipes, cables, furniture and the plot are not in the file. How it is built is in [IFC export](https://github.com/layer87-labs/nosquare/blob/main/docs/ifc.md).

## What the sheet tells you about itself

- The title block states how accurate the dimensions are, how many rooms are measured, and where the rest comes from.
- What nobody measured is drawn pale and dashed. It is never made up. A line in the garden whose depth nobody recorded has a question mark, not the usual 60 cm.
- Walls are drawn as measured. Opposite dimensions of a room may differ, because the room is crooked.
- Measured dimensions are rounded to 5 mm, others to 1 cm. `--precision 1` gives millimetres.

## What such a drawing is worth

It is good for planning a kitchen, for briefing a tradesperson and for your own records. **It is not a permit document**, and every sheet says so. Whoever signs drawings for an authority is liable for them and will check the dimensions first. The DXF file can shorten that work.

The rules behind the drawings are in [Architectural drawings](https://github.com/layer87-labs/nosquare/blob/main/docs/architectural-drawings.md).
