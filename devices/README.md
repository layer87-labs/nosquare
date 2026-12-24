# The list of devices

Real devices with the figures of the maker's data sheet. The list is part of the program and released with it: nothing is fetched while it runs. A building keeps its own copy of the figures it uses, with maker, model, link and day, so a changed entry changes no building.

The names belong to their makers. Being in the list is no recommendation, and Nosquare has no connection with any maker. There are no prices, pictures, texts of makers or rankings.

`nosquare devices WLAN access point` searches the list, an AI client uses `read_model part=devices`. At the moment the list is empty. How to add a device: [CONTRIBUTING.md](../CONTRIBUTING.md#your-device-is-missing).

## Format

One file for one device or a small family: `catalogue/<maker>/<name>.yaml`. The [schema](../schema/device.schema.json) says what is possible, `go test ./devices` checks it. [An invented example](testdata/catalogue/example-works/sample.yaml) shows every field.

| Field | |
|---|---|
| `maker`, `kind` | the maker, spelled the same in all files of the folder; the kind is a type of [registry/types](../registry/types) |
| `id` | folder of the maker, then the model. It never changes |
| `model`, `order` | name and order number, as the maker writes them. Two versions with the same name need an order number each, which also ends their `id`: `example-works-sample-one-ew-s1` |
| `retired: true` | no longer sold. The entry stays, because houses have the device |
| `outdoor` | whether the sheet allows it outdoors |
| `size` | width, depth and height in mm as mounted; of a round one the diameter twice |
| `weight` | kg |
| `supply` | `poe` (`PoE`, `PoE+`, `PoE++`), `poe_class` when the sheet names it, `watts` for the most it draws |
| `figures` | what only this kind has, see below |
| `sheet`, `read` | link to the maker's own sheet, and the day the figures were read there |

**What the sheet does not say is left out.** It is then shown as unknown. Nothing is converted, added up or concluded, except inches to millimetres and pounds to kilograms.

### Access points: `net:access_point`

- `wifi`: the generation, 7 for Wi-Fi 7.
- `power_is`: `conducted` when the power is without the gain of the antenna, `eirp` when the gain is in it already. Only when the sheet says so; otherwise leave it out. It holds for the whole device.
- `bands`: `band` is `wlan_24`, `wlan_5`, `wlan_6` or `thread`. `power` is the highest transmit power in dBm of all chains together: a sheet that only gives it for one chain gives no `power`. `gain` is in dBi. `directional: true` when the antenna sends mostly to one side.
- `region`: `eu` or `us` when the sheet says that the figures hold there. Without it the sheet does not say where they hold, and that is what people are told. What is allowed differs, so a figure for the US is never used in the EU. The highest power of a device may also be more than is allowed where it hangs.
- A device that can be used with other antennas gets a second entry for them.

## A new kind

1. The type in `registry/types`, if there is none yet.
2. A line with further words for the search in `catalogue/kinds.yaml`.
3. In the schema: the kind in the list, and a branch under `allOf` that says what its `figures` are.

4. In `registry/types/properties.yaml`: the type in `for` of `core.model`, `core.data_sheet` and `core.data_sheet_date`.

A test says which of them is missing. No Go code is needed; `nosquare devices` then says that the figures of this kind are in `--json` only, until somebody writes them out. Add a kind when a function needs its figures, not before.

Looked at so far, without defining them: a window has no `size`, because it is made to measure, and brings U-values and the g-value. A heat pump brings a list of points (outside, flow, heat, electricity) like the bands here. A boiler or a stove brings its range of output, a radiator its output at named temperatures, with one entry for each size. All of that fits into `figures`. Further regions, a mains supply in `supply` or more signs in a model name are additions that no existing entry notices.

## Limits

16 KiB and 20 devices for one file, 60 characters for a name, 8 MiB for the whole list. Names take letters, digits and a few signs; links are https without a user, a port or a `#`. A host with two hyphens in a row is refused, because `xn--` can look like the name of somebody else. Each maker has one folder. There is no field for free text, and comments are refused.
