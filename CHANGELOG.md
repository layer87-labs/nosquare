# Changelog

What users notice, newest first. Versions follow [Semantic Versioning](https://semver.org/); before 1.0 a new minor version may change file formats, and says so here.

## Unreleased

- Live view (`nosquare view --live`): lamps, open windows and doors, temperatures and valves in the 3D view, read from your own Home Assistant. Read only, and nothing of it leaves your computer: see [docs/live-view.md](docs/live-view.md).
- Distribution boards: record what is in a box, row by row and module by module, what each device protects or switches and what feeds it, also over sub-boards and patch panels (`nosquare board add`, `set`, `remove`, `list`). This is documentation and no proof that anything is dead.
- A sheet for the door of the box (`nosquare board print`): the box drawn row by row with colours for each residual current device, and a table of number, rooms, what, protection and phase; A4 portrait or landscape, German or English.
- Cover strips to cut out at scale 1:1 (`board print --format strips`) and the circuit list as CSV or XLSX.
- Found lines (`nosquare found add`, `set`, `list`): write down a cable or pipe that somebody came across. An end
  that nobody knows becomes a question on the to-do list.
- Hints of `check` about the record of the boxes, e.g. a socket circuit with no residual current device recorded.
  A hint is about the record and never says that an installation is safe.

## 0.2.0 (2026-12-24)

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
- Distribution boards: record what is in a box, row by row and module by module, what each device protects or switches and what feeds it, also over sub-boards and patch panels (`nosquare board add`, `set`, `remove`, `list`). This is documentation and no proof that anything is dead.
- A sheet for the door of the box (`nosquare board print`): the box drawn row by row with colours for each residual current device, and a table of number, rooms, what, protection and phase; A4 portrait or landscape, German or English.
- Questions to the boxes: what a device feeds and what else feeds the same (`nosquare board off`), which devices lie in front of a socket (`board for`), recorded load per phase (`board phases`).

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
