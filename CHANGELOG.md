# Changelog

What users notice, newest first. Versions follow [Semantic Versioning](https://semver.org/); before 1.0 a new minor version may change file formats, and says so here.

## Unreleased

- Server: measuring sheets in the browser. Print one for a storey or single rooms, upload it filled in, compare the values, store them.
- Server: floor plans, sections and elevations as a PDF from the page of a building.
- Server: new buildings start in the browser, or by an AI client that has been allowed to create them. Such a client can draw the rooms from a floor plan.
- Bill of quantities (`nosquare quantities`): windows and doors by size and way of opening, sockets, switches and frames, radiators, floor and wall areas, with what is not recorded; as text, CSV, XLSX or PDF. Fittings can be counted per room without placing them (`nosquare count set`, or dictated).
- To-do list (`nosquare todo`): questions, contradictions, jobs and defects with place, person, due date and answer; a finding of `check` can be taken over and follows the measurements; PDF with small plans, or CSV.
- Fixed: in rare cases areas were wrong without a message. An area with a very sharp tip could vanish, and outlines that touch in the origin of the building could give another result from run to run. The example buildings are not affected.

## 0.1.0 (2026-12-24)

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
