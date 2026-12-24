# Outdoors

The garden is measured from the house and never changes it. Model: `model/plot.yaml`, lines in `model/systems/`.

## Points and things

1. `nosquare plot list` shows the letters of the house corners and what is known. `nosquare plan --plot` prints the sheet;
   the person fills it in, `nosquare obs import` reads it back.
2. Dictated: "the birch is 4 m 30 from A and 7 m 10 from B" is
   `nosquare plot point Birch --from A=4.30m --from B=7.10m`. Ask for a third distance: two leave a mirrored place, and
   nothing shows a mistake. `--line A,B --along 2m --out 3m` is along a wall and square away from it.
3. Things stand on points: `nosquare plot add lawn --points R1,R2,R3,R4`. Types: lawn, bed, terrace, driveway, path, water,
   hole, outbuilding (around an area), fence, garden_wall, hedge, gate, trench (along a line), tree (one point).
   `--planned` for what is not there yet.
4. Paced off or guessed: `~` in front of the length.

## Lines in the ground

A line is a segment of a system, as inside. Outside its route goes over points of the plot, a device stands on one:

```yaml
nodes:
  - {id: "n-tap", type: "plumb:garden_tap", placement: {host: {point: "p-tap"}}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-tap", type: "plumb:pipe", from: "n-valve/out", to: "n-tap/in", route: [{via: "p-out"}, {via: "p-bend"}]}
```

- One segment may lead from the cellar to the gate. Give the point where it leaves the house its own name.
- Several lines in one trench: `plot add trench --points ...` over the same points; its depth counts for all of them.
- Depth: `nosquare plot point Bend --depth 60cm`, terrain to the top of the line. Only what somebody saw or measured.
  Where nobody knows it, leave it out: it is then shown as unknown. Never fill in a usual depth.
- Conduit, cable type and warning tape are properties, see `nosquare prop list --known`.

The best moment is the open trench: photo, distances to three corners, depth, before it is filled.

## Hints

`nosquare check` compares depths and distances to trees with `hints` in `model/plot.yaml`. Only enter limits the person
names; never fill in numbers from a standard from memory. No hint does not mean that a line lies as it has to.

## "Can I dig here?"

`nosquare dig --from A=4.2m --from B=6.8m` (or `--at S1`, `--line A,B --along 2m --out 3m`), `--within 2m` for a wider
circle. Pass on distance and depth with their ±, what is unknown, everything under "nobody has measured where", and always the last line: this is what is recorded,
no proof that the ground is free. Never answer "yes, it is free".

Somebody will dig by this. Say how certain a place is, and that lines are searched with a detector and dug free by hand.
