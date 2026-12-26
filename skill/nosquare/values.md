# Taking values

The sheet asks for cm, comma allowed. Fields are numbered; `sheets/latest` and `sheets/<id>.json` know which number
means what. After a value: `~` approximate, `b` measured only to furniture (the wall is farther). Alone: `b` blocked,
`x` does not apply.

## Filled PDF

`nosquare obs import filled.pdf` writes what is plausible and lists the rest as held. People often write metres
(`4,40`): the CLI notices this from the expected value and marks the line `read as metres`. Say that in the read-back.
For each held value: state what was written, what was expected, and the reason (`unit`, `swapped_digits`,
`implausible`, `was_replaced_before`, `unreadable`). Only after a yes: repeat with `--confirm <key>`.
Each room has an optional row for what was found while the wall was open. `obs import` records a complete row as a
found line (field names `found|<room>|<what>`, lengths in cm); read it back like every value.
Read the `remark` lines: a remark may say that a value was taken between other things (see obstacles.md).

## Photo of the sheet or of a tablet screen, scan, PDF with handwriting

`nosquare obs import photo.jpg` (or the PDF) says that nothing is machine readable and prints the expected fields.
The program renders nothing: open the photo or the PDF yourself and read it.

1. Open the file. A photo may be rotated or skewed: read it in the right orientation. Read a PDF page by page.
2. Read field by field using the printed field numbers. A character you are not sure of is a question, not a guess.
3. Show a table: number, what it is, value as you read it. Ask for a yes or corrections.
4. Save `{"17": "370", "18": "4,40", "21": "b"}` to a file outside the building's `observations/`, then
   `nosquare obs import photo.jpg --values read.json`.

## Dictation

`nosquare obs parse "Bad: 370, 196, 370, 197, 419, 420, Höhe 245" <dir>` (use `--room` if no room was named).
Unlabelled values fill sides clockwise from corner 1, then diagonals. Keywords work: height/Höhe, diagonal, beam/Balken,
`Feld 17`, `1-3`, `Fenster 4 Breite`, `Tür 2 quer` (crosswise through the door), `Tür 2 Wand` (thickness), ungefähr/about, bis zum Schrank, blockiert, entfällt.

- `ambiguous` (for example "drei zweiundvierzig fünf"): read the candidates out and ask. Never pick one yourself.
- Read back every assignment, then save the JSON output to a file and run `nosquare obs import --values <file>`.
- A correction is just a new import: the old value is superseded, nothing is overwritten.
- With `add_observations` a second value for the same thing counts beside the first: 1000 and 1200 give 1100. When the new one
  is meant instead, give it `replaces: current`. `values` in the answer says what counts now.
- A floor that lies lower or higher than its storey ("the garage is 42 cm lower"): `level_transfer` from the storey to one corner
  of the room, with `replaces: current`. Without it the assumption that the floor is level with its storey holds it.
