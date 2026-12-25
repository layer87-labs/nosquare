# How far WLAN and Thread reach

Nosquare estimates where a device that sends is received in a building, on every storey, as a map and as shares of the area. It is an estimate from simple assumptions. It helps to compare places before a cable is laid. It replaces no measurement on site and confirms nothing.

You find it in the browser under **Planning → Radio reach**. An AI client uses `radio_coverage`.

## What is computed

For every device and every place in a grid:

    signal = radiated power − loss over the distance − losses of all walls, openings and floors on the straight way

- **Loss over the distance:** 20 · log10(4 π d f / c), the free-space loss of [Rec. ITU-R P.525](https://www.itu.int/rec/R-REC-P.525). Closer than 1 m it is the value at 1 m.
- **Losses on the way** are added up one by one. This is the form of the multi-wall model of COST 231, described for example [here](https://help.altair.com/Winprop/topics/winprop/user_guide/propagation_methods/propgation_models_indoor_mw.htm), without its factor for several floors in a row. Several floors therefore take more in this estimate than in that model.
- **The strongest device counts.** The receiver is taken as an antenna without gain, 1 m above the floor unless you say otherwise.
- **Several devices** on the same channel disturb each other. That is not looked at.

| Network | Computed at | Good from | Probably no reception below |
|---|---|---|---|
| WLAN 2.4 GHz | 2442 MHz | −65 dBm | −82 dBm |
| WLAN 5 GHz | 5500 MHz | −65 dBm | −82 dBm |
| WLAN 6 GHz | 6200 MHz | −65 dBm | −82 dBm |
| Thread | 2442 MHz | −75 dBm | −85 dBm |

The two limits decide the colours and nothing else, and can be changed under **More**. For WLAN they are the sensitivity a receiver needs at least at 20 MHz, for the slowest rate and for a fast one (IEEE 802.11). For Thread the lower one is the sensitivity IEEE 802.15.4 asks for at 2.4 GHz; the upper one is ten dB above it and our own choice. The standards themselves are not free to read, so these numbers come from descriptions of them. Real devices often receive less.

## What walls take

**There is no built-in table.** The tables we found, in the recommendations of the ITU among others, may not be copied into this repository. So the losses are yours: from a data sheet of the wall, from a planner, or from your own measured signals. Every value is stored with its source and day.

Walls are asked for by kind: all walls of the same build-up, else all of the same type, material and thickness in steps of 5 cm; windows and doors by type, material and glazing; every floor for itself. A single wall can have a value of its own. A passage takes nothing.

A wall without a value is not guessed. Where the only way leads through it, the map says "not known", except where it is too weak even if that wall took nothing.

What is missing in the building is not free either:

- **A storey without a height** lets nothing be said about ways through it: not known.
- **Two rooms with a distance between them and no wall entered** count as rooms with an unknown wall between them. Rooms that touch count as one open space, and the page names them.
- **A wall of which nobody knows how high it goes**, for example in an attic without its roof, counts up to the next storey, and the page says so.

## What devices send

Power, gain of the antenna and the source come from the data sheet. Without a power there is no result for the device, and the page says so.

Some data sheets give the power without the antenna (conducted), some with it (EIRP):

- **conducted:** power and gain are added. Without a gain there is no result.
- **EIRP:** the power is used as it is.
- **not known:** the gain is not added, so the result is the smaller of the two readings, and the page says so.

A data sheet often names the maximum of the hardware. What a device may send is limited by the country, the channel and its settings, and is often less. Nosquare does not know these limits.

**A repeater** that gets its connection by radio passes on no more than it receives itself. The estimate caps its signal at what arrives there from the strongest device with a cable. A repeater behind another repeater is not followed. That a repeater also shares its time between both sides is not in the numbers.

## Measured signals

Walk through the building with an app that shows dBm and enter what you read: place, device, network, number. Percent and bars are of no use, because every maker counts them differently.

Whoever knows no dB value of any wall starts here: enter the router where it hangs, with its power and where that comes from, choose "is there already", and measure in three rooms.

- Nosquare shows how far computed and measured values are apart, typically and at most.
- Values read less than 1 m from each other count as one place, with their median.
- From three places in clear sight on, the device is corrected: made stronger by 10 dB at most, made weaker as far as the values say. With fewer than three places of its own, a device takes the shift of all values together, only when that makes it weaker. The same holds for devices nobody has measured and for planned ones.
- From three places behind the same kind of wall on, this kind gets the loss that fits. Where you entered a value, it takes two walls of that kind if there are more. Your value stays in the file, and the page shows both. It gets smaller by 10 dB at most, and only for the devices you measured; it gets larger as far as the values say, up to 60 dB, for all.
- When typically 3 dB or more less arrives than the map shows even so, the page says it.
- Kinds that cannot be told apart, because every way passes both, are left as they are.
- Behind the correction stands how far it is off at places it has not seen: every value is foretold from those at all other places. With more than 150 values the places are split into 30 parts, and each part is foretold from the others.
- When a correction is typically further off there than the estimate without it, it is not applied, and the page says so.
- A single wall behind which 10 dB or more are missing is named. Measured at one place only, it asks for a second one. You decide whether the wall gets a value of its own.
- Where the device hangs and what it sends with is stored with every value, by the server and as the model has it at that moment. This holds for the browser, for AI clients and for the API; a value that brings its own `sender` is refused. So the figures of a device are stored first, and its values after that.
- Once the device hangs more than 30 cm away or has other figures, the value no longer counts, and the page says why. The same goes for a place that is in no room any more, and for values from uploaded files that do not say how the device was then.
- A repeater is compared with its own signal, not with what it passes on.

The map without the correction is one tick away.

## What is left out

Furniture, people, stairs, columns, railings and the roof. A roof between a low and a high part of a building is therefore missing on ways through it, which the page says. Reflections, which often help in corridors and sometimes hurt. Neighbours and their networks. Interference between your own devices, channels, channel widths, and how many people share a device. The direction in which an antenna sends: every one counts as if it sent equally to all sides, although many send less upwards and downwards. Devices outside the building. Open doors: every door counts as closed. How a loss changes when a wall is hit at an angle. Chains of Thread devices that pass messages on.

## Where it is stored

See [data model](data-model.md#radio). Limits: 200 devices, 500 measured signals (of a building uploaded with more, the last 500 count), 50 tried places at once. A map has at most 12 000 places, 25 cm apart in a house and further apart on a large storey.
