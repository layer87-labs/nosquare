# Shutters and blinds outside

Ask per window, only what the person wants to know about. "Not recorded" and `none` are two things: never write `none`
because nobody mentioned a shutter.

| Property of the window | Values |
|---|---|
| `core.shutter` | none, roller, blind (outside venetian blind), screen (textile), hinged, sliding |
| `core.shutter_state` | existing, planned |
| `core.shutter_box` | on_wall or in_reveal (built on outside), in_insulation, in_wall (above the window), on_frame, in_room (old box in the room) |
| `core.shutter_access` | the side the box opens to: inside, outside |
| `core.shutter_drive`, `core.shutter_side` | belt, crank, motor; left, right, seen from inside |
| `core.shutter_motor`, `core.shutter_cable` | what the person reads off the motor, the cable or a data sheet, word for word; `read_plan` and `nosquare planned list -json` repeat it as `given`, which is no size that was worked out |
| `core.shutter_motor_from` | label, data_sheet, told |

- MCP: `edit_model` with `set_properties` on the window, `read_model part=shutters` for the list with what is missing.
  Command line: `nosquare prop set`.
- Measures are `dimension` observations of the window in mm: `outside_width_top`, `outside_width_mid`,
  `outside_width_bottom`, `outside_height_left`, `outside_height_right`, `reveal_depth_outside`, `room_above`,
  `room_left`, `room_right`, `shutter_box_height`, `shutter_box_depth`, `shutter_box_width`. They are taken outside, left
  and right as seen from outside. Never fill them in from the size of the window inside.
- Of several values for one measure the last measured one counts, never a mean. To correct one, give the new row
  `supersedes` with the id of the old one.
- The next measuring sheet asks for what is missing where a shutter is planned.
- **Measured sizes are no order sizes.** Take nothing off, add nothing, and say so: before ordering, somebody measures
  again or follows the instructions of the manufacturer.
- To make one electric: `change_plan` (command line: `nosquare planned apply`) with a device
  `{type: "elec:shutter_motor", opening: "<window>"}`, or a line `elec:cable` that ends there. The
  place of the motor is assumed (`place_assumed`). A line without `via` is straight only (`way_not_drawn`): the cable
  will be longer. Say both. Do not suggest a motor, a
  cable cross-section or a fuse, and do not judge or complete what the person enters: the list repeats it as it is. Electrical work is for a qualified electrician: say it every time.
- Whether a shutter saves heat is not computed yet. Make no promise.
