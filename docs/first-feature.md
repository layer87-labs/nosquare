# Your first feature

This page builds a small feature from beginning to end: **how much window a room has.** It is a real one, small enough for an hour, and it goes through every place a feature can touch: the model, a list, a drawing, the 3D view, the tool for AI clients, texts in two languages and the changelog. Build it to get to know the program (it is not in the program, so please do not send it in), or read it beside your own idea.

For your own idea, [ask first](https://github.com/layer87-labs/nosquare/issues/new?template=build.yml), and look whether [docs/why.md](why.md) already says no to it.

## 1. Set up

Fork the repository on GitHub, then:

```sh
git clone https://github.com/<you>/nosquare && cd nosquare
git remote add upstream https://github.com/layer87-labs/nosquare
go run ./internal/cmd/dev setup
git switch -c window-area
./nosquare view examples/detached-house
```

What you need for that is in [How to test](testing.md). The last line opens an invented house in the browser. Click the floor of the kitchen: the card at the side shows area, perimeter and volume. The window area will stand there too.

## 2. Compute it

What is computed from the finished house belongs into `geometry`, where list and drawing find it. `Geometry` in `geometry/format.go` is what everything else reads; `Opening` is a window or door, and `Rooms` says which rooms it belongs to.

Write the test first, `geometry/windowarea_test.go`. The value is worked out by hand: the kitchen of the example has a window of 1.76 × 1.15 m and one of 1.01 × 1.15 m.

<!-- new geometry/windowarea_test.go -->
```go
package geometry_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/internal/houses"
)

func TestWindowArea(t *testing.T) {
	_, r := houses.Fresh(t, houses.Example(t, "detached-house")) // Fresh, because the test changes the result
	for room, want := range map[string]float64{"r-kitchen": 3.19, "r-landing": 0} {
		if got, known := r.Geometry.WindowArea(room); got != want || !known {
			t.Errorf("%s: %v m², known %v; want %v", room, got, known, want)
		}
	}
	for _, o := range r.Geometry.Openings {
		if o.Type == "core:window" {
			o.Height.Value = nil
		}
	}
	if got, known := r.Geometry.WindowArea("r-kitchen"); known {
		t.Errorf("%v m², although nobody has measured how high the window is", got)
	}
}
```

Then `geometry/windowarea.go`:

<!-- new geometry/windowarea.go -->
```go
package geometry

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// WindowArea is what the windows in the walls of a room add up to, in m². known is false when the size of one of them is
// not: a sum without it would be too small, and nobody would see that.
func (g *Geometry) WindowArea(room string) (area float64, known bool) {
	for _, o := range g.Openings {
		if o.Type != "core:window" || o.State == building.Removed || o.State == building.Planned ||
			!slices.ContainsFunc(o.Rooms[:], func(id *string) bool { return id != nil && *id == room }) {
			continue
		}
		if o.Width.Value == nil || o.Height.Value == nil {
			return 0, false
		}
		area += *o.Width.Value * *o.Height.Value / 1e6
	}
	return plane.Round(area, 2), true
}
```

```sh
go test ./geometry -run TestWindowArea     # after you have written the test
```

Two rules of the project are in these lines. **Never invent a value:** one window without a height makes the sum unknown, not smaller. **The same input gives the same bytes:** the value is rounded with `plane.Round`, or the last bits would differ between processors.

*When a value cannot be computed from `geometry.json`* because it needs the measurements, it becomes a field there: in `geometry/format.go`, `schema/geometry.schema.json`, `viewer/src/contract.ts` and [geometry-format.md](geometry-format.md), with a new version of the format. That changes many stored files, so ask before.

## 3. The list, and with it the command line and AI clients

`nosquare quantities`, the page of the server and the tool `quantities` for AI clients all show what `quantity/quantity.go` counts. Floor, wall and skirting board of a room are in `surfaces`, so the window area goes beside them. Four places in that file. The list of kinds at the top:

<!-- in quantity/quantity.go, instead of: var surfaces = []string{ -->
```go
var surfaces = []string{"floor", "wall", "skirting", "window_area"}
```

In `typeName`, the name that people read:

<!-- in quantity/quantity.go, after: return i18n.T(c.lang, "Skirting board") -->
```go
	case "window_area":
		return i18n.T(c.lang, "Window area")
```

In the loop of `surfaces()`, beside the other kinds:

<!-- in quantity/quantity.go, before: if c.wanted(Surfaces, "skirting", r.ID) { -->
```go
		if c.wanted(Surfaces, "window_area", r.ID) {
			area, known := c.g.Geometry.WindowArea(r.ID)
			c.expect("window_area", i18n.T(c.lang, "area"), 1, !known) // names the gap when it is not known
			if known && area > 0 {
				line("window_area", "m2", area, r.Provenance)
			}
		}
```

And in the message about an unknown type, in the function `Of`, `wall or skirting` becomes `wall, skirting or window_area`.

<!-- in quantity/quantity.go, change "wall or skirting" to "wall, skirting or window_area" -->

The units `pcs`, `m2` and `m` are there. A new one, such as m³, also needs its sign in `quantity/table.go`, in `Amount` and in the table.

An AI client learns what it can ask for from the descriptions in the code. In `internal/server/survey/quantities.go`, add `window_area` to the types that the description of `Kinds` names.

<!-- in internal/server/survey/quantities.go, change "socket, switch, radiator"`" to "socket, switch, radiator, window_area"`" -->

Tests: a line in `TestSurfaces` in `quantity/quantity_test.go`, and one for the tool in the first table of `TestQuantities` in `internal/server/survey/quantities_test.go`:

<!-- in quantity/quantity_test.go, before: {"detached-house", "floor", map -->
```go
		{"detached-house", "window_area", map[string]float64{"r-kitchen": 3.19}}, // 1.76 × 1.15 and 1.01 × 1.15
```

<!-- in internal/server/survey/quantities_test.go, before: `{"room":"kitchen","kinds":["windows"]}` -->
```go
		`{"room":"r-kitchen","kinds":["window_area"]}`: 3.19,
```

```sh
go test ./quantity -run TestSurfaces
go test ./internal/server/survey -run TestQuantities
go run ./cmd/nosquare quantities examples/detached-house --lang en
```

## 4. Texts in both languages

The English text in the code is the key. The German one goes into `internal/i18n/de.yaml`, also for the message you have changed:

<!-- in internal/i18n/de.yaml, instead of: "not a type or group, e.g. window -->
```yaml
"Window area": "Fensterfläche"
"not a type or group, e.g. window, door, socket, switch, frame, radiator, floor, wall, skirting or window_area": "keine Art oder Gruppe, z. B. window, door, socket, switch, frame, radiator, floor, wall, skirting oder window_area"
```

```sh
go test ./internal/i18n     # fails when one is missing
```

You do not speak German? Put the English text there and say so in the pull request. How texts should sound is in [design.md](design.md#texts).

## 5. The drawing

The sheet of a room shows its walls. A note below them is the calmest place. Drawings have their words in `draw/locales/en.yaml` and `draw/locales/de.yaml`:

<!-- in draw/locales/en.yaml, at the end -->
```yaml
window_area: "Windows in the walls of this room: {area}."
```

<!-- in draw/locales/de.yaml, at the end -->
```yaml
window_area: "Fenster in den Wänden dieses Raums: {area}."
```

In `draw/room.go`, in `roomSheet`, after the other notes:

<!-- in draw/room.go, after: slices.Contains(x.rooms, room.ID) })...) -->
```go
	if area, known := m.g.WindowArea(room.ID); known && area > 0 {
		notes = append(notes, strings.Replace(word["window_area"], "{area}", squareMetres(area, m), 1))
	}
```

```sh
go run ./cmd/nosquare draw examples/detached-house --room r-kitchen --lang en --format svg --out /tmp/sheets
go test ./draw -run Golden
```

Open the sheet and look at it. The test now names every sheet that has changed. It should be the sheets of rooms with a window, and no other: that is what this test is for. Then write the list again:

```sh
go test ./draw -run Golden -update
```

## 6. The 3D view

The viewer reads `geometry.json` itself, so it adds up the same windows once more. In `viewer/src/model.ts`, beside `storey`:

<!-- in viewer/src/model.ts, before: storey(id: string | null) { -->
```ts
  /** What the windows in the walls of a room add up to, in m²; null when the size of one of them is not known. */
  windowArea(room: string): number | null {
    let area = 0;
    for (const o of this.geo.openings) {
      if (o.type !== 'core:window' || o.state === 'removed' || o.state === 'planned' || !o.rooms.includes(room)) continue;
      if (o.width.value === null || o.height.value === null) return null;
      area += (o.width.value * o.height.value) / 1e6;
    }
    return area;
  }
```

In `viewer/src/ui/detail.ts`, in `case 'room'`, before the volume:

<!-- in viewer/src/ui/detail.ts, before: row(f.volume, -->
```ts
      const windows = model.windowArea(d.id);
      if (windows) row(f.windowArea, `${format.number(windows, 2)} m²`);
```

and in `viewer/src/i18n.ts` behind `perimeter`, `windowArea: 'Window area',` in the English fields and `windowArea: 'Fensterfläche',` in the German ones.

<!-- in viewer/src/i18n.ts, change "perimeter: 'Perimeter'," to "perimeter: 'Perimeter', windowArea: 'Window area'," -->
<!-- in viewer/src/i18n.ts, change "perimeter: 'Umfang'," to "perimeter: 'Umfang', windowArea: 'Fensterfläche'," -->

A test in `viewer/tests/model.test.ts`, where `raw` and `model` are the detached house:

<!-- in viewer/tests/model.test.ts, before: describe('tracing' -->
```ts
describe('windows of a room', () => {
  it('add up, and are not known when one of them has no size', () => {
    expect(model.windowArea('r-kitchen')).toBeCloseTo(3.19, 2); // 1.76 × 1.15 and 1.01 × 1.15
    const changed = structuredClone(raw);
    changed.openings.find((o: { id: string }) => o.id === 'op-kitchen-east').height.value = null;
    expect(new Model(parseGeometry(changed)).windowArea('r-kitchen')).toBeNull();
  });
});
```

```sh
npm --prefix viewer run typecheck
npm --prefix viewer test
npm --prefix viewer run dev     # shows the examples; open the address it prints and click the floor of the kitchen
```

Look at it in light and dark, and in a window as narrow as a phone.

## 7. Changelog and documentation

Users notice this one, so it gets a line in `CHANGELOG.md` under `## Unreleased`, below `### Features`. If a heading is missing, add it. One or two sentences on what people can do now, not on what you changed in the code. And [data-model.md](data-model.md) says how the numbers of the list are formed, so a sentence belongs there.

## 8. Hand it in

```sh
go run ./internal/cmd/dev quick
git add -A
git commit -m "feat(quantity): say how much window a room has"
git push -u origin window-area
```

`quick` runs the tests of every package you have touched. That takes up to ten minutes, as `geometry` and `draw` compute many houses. Without a database it says at the end that the tests of the server did not run; that is no reason to wait, CI runs them. Open the pull request on GitHub, say in a sentence why, and add a picture of the 3D view and one of the drawing. CI runs the rest. If a step is red, its last lines say what to run; [How to test](testing.md#when-something-does-not-work) has the common causes.
