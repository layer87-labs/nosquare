# Estimates and records: how to pass them on

For the results about heat, radio, solar panels, planned lines, distribution boards and the ground. All of them are computed
or recorded the way Nosquare does it at present. None is a proof, and none replaces a professional. Every answer has its own
`note`, `notes`, `notice`, `remark`, `unchecked` or `panels_note`: pass it on with the result, in one calm sentence.

Never fill in a value that nobody has given: no temperature, U-value, neighbour, power, gain, loss, yield, latitude, compass
direction or size. Ask the person, or name the source they gave you.

## Heat loss

- Give a loss the way `text` has it, with the temperatures (`at`) and `day`. No figure is more exact than `text`.
- `partial: true`: most of the area has no figure. Do not call `total` the loss of the house. Say also that it is too low by
  whatever goes through the area in `without`.
- `unsaid`, `needs`, `missing`: ask the person. "I do not know" is an answer too.
- Insulation or new windows (`try`): say `unchecked` and the `dangers` with the result, and what `not_computed` names. With
  `only_saved` give `saved_text` alone. With `at_most` say that it only holds without gaps in the insulation and without
  moving air behind it.
- `typical` values: offer them, the person chooses. Say that they are typical and nobody measured them at this house. Whoever
  does not know the construction takes the row with `kind`, a range.
- Name no costs, savings of money, subsidies or certificates.

## Radio

Try places with `try`, compare the shares, and show them to the person. Store the one they choose with `change_plan`. Figures
of a device come from its data sheet, those of a wall from a source the person names. Somebody has to measure on site.

## Planned lines and solar panels

- Whenever you name a number of panels, say where the measures of the roof come from: `basis` is `survey` (measured), `plan`
  (read off a plan) or `assumed` (estimated). When `north_assumed` is true, say that the direction is only estimated.
- Name no yield of your own. `yearly` is there only when the person has entered a number for their area.
- `given` is what somebody read off a motor or its cable, or was told: repeat it as it is.
- Plan what the person wants and choose no sizes of your own. A professional has to check electrical, gas and structural
  work, and lines have to be looked for before drilling or digging: say so.

## Boards, found lines and the ground

- `also_fed_by` may keep part of it live: name those devices every time. Name also what is in `on_several_breakers` and
  `nothing_recorded_for`. Never say that something is dead or safe to work on.
- Into a board goes only what can be seen or what the person says. Leave out circuits nobody has tested.
- Before digging: name every line in `unplaced` and `passing` too. Never say that it is safe to dig.

## Furniture

Show the pictures of `try_arrangement`, and pass on `facts`, `unknown` and `notes`. Ask when left and right may be meant as
seen from the door. Mark an estimated size with `~`. The taste is the person's.

## Contradictions

When a finding says to start with one value or to measure a whole wall again, pass that on as it is. Do not pick a value.
