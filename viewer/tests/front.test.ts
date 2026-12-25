import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Geometry, parseGeometry } from '../src/contract.ts';
import { Model } from '../src/model.ts';
import type { Part } from '../src/scene/batch.ts';
import { partOfWalls, wallsInFront } from '../src/scene/front.ts';
import { buildParts } from '../src/scene/parts.ts';
import { makeStyler } from '../src/scene/styles.ts';
import { decodeState, encodeState } from '../src/state.ts';

const read = (id: string) => JSON.parse(readFileSync(new URL(`../../examples/${id}/derived/geometry.json`, import.meta.url), 'utf8')) as Geometry;
const house = new Model(parseGeometry(read('detached-house')));

/** The kitchen of the invented house as a building of its own. */
function oneRoom(site = true): Model {
  const geo = read('detached-house');
  geo.rooms = geo.rooms.filter((r) => r.id === 'r-kitchen');
  if (!site) delete geo.site;
  return new Model(parseGeometry(geo));
}
const from = (degrees: number) => [0.8 * Math.cos((degrees * Math.PI) / 180), 0.8 * Math.sin((degrees * Math.PI) / 180), 0.6];
const same = (a: Set<string>, b: Set<string>) => a.size === b.size && [...a].every((x) => b.has(x));

describe('walls in front of a room', () => {
  it('leave two sides solid from everywhere', () => {
    for (let at = 10; at < 370; at += 45) {
      const front = wallsInFront(house, 'r-kitchen', from(at), new Set());
      const all = house.geo.walls.filter((w) => w.faces.some((f) => f.room === 'r-kitchen'));
      expect(front.size).toBeGreaterThan(0);
      expect(all.length - front.size).toBeGreaterThanOrEqual(2);
    }
  });
  it('do not flicker where one changes', () => {
    let changes = 0;
    let before = new Set<string>();
    const trembling: number[] = [];
    for (let at = 0; at < 360; at += 0.5) {
      const next = wallsInFront(house, 'r-kitchen', from(at), before);
      if (at && !same(next, before)) {
        changes++;
        // a hand trembling by a degree
        const back = wallsInFront(house, 'r-kitchen', from(at - 1), next);
        if (!same(back, next)) trembling.push(at);
      }
      before = next;
    }
    expect(changes).toBeGreaterThanOrEqual(4);
    expect(trembling).toEqual([]);
  });
  it('are not there from straight above', () => {
    expect(wallsInFront(house, 'r-kitchen', [0, -0.0001, 1], new Set()).size).toBe(0);
  });
});

describe('a wall in front', () => {
  const parts = buildParts(house) as unknown as Part[];
  const front = wallsInFront(house, 'r-kitchen', from(250), new Set());
  const fixed = partOfWalls(house);
  const look = (view = '', cutaway = front) => {
    const state = decodeState(`room=r-kitchen&storey=s-ground&${view}`, house);
    const style = makeStyler({ state, model: house, theme: 'light', level: 0, traced: new Set(), hover: null, cutaway, fixed, hidden: new Set(), lit: new Set(), overrides: new Map() });
    return parts.filter((p) => p.levels.includes(0)).map((part) => ({ part: Object.assign(part, { outside: part.outside ?? false, state: part.state ?? part.entity.status.state, eCount: (part as unknown as { edges?: unknown[] }).edges?.length ?? 0 }), style: style(part) }));
  };
  const wall = [...front][0];
  const drawn = (list: ReturnType<typeof look>, id: string) => list.filter((x) => x.part.entity.id === id && x.style.visible);

  it('is an outline without its windows, and solid when somebody wants that', () => {
    const open = drawn(look(), wall);
    expect(open.filter((x) => x.style.edgeAlpha > 0).map((x) => x.part.when)).toEqual(['front']);
    expect(Math.max(...open.map((x) => x.style.alpha))).toBeLessThan(0.1);
    const solid = drawn(look('', new Set()), wall);
    expect(solid.some((x) => x.part.when === 'front')).toBe(false);
    expect(solid.some((x) => x.style.alpha === 1)).toBe(true);
  });
  it('has the edges of a box, whatever windows and doors it has', () => {
    for (const id of ['detached-house', 'terraced-house', 'office']) {
      const model = new Model(parseGeometry(read(id)));
      const outlines = buildParts(model).filter((p) => p.when === 'front');
      expect(outlines.length).toBeGreaterThan(0);
      for (const p of outlines) {
        const low = Math.min(...p.edges!.flat().map((q) => q[2]));
        for (const o of model.geo.openings.filter((x) => (x.walls ?? [x.wall]).includes(p.entity.id))) {
          const [a, b, c] = o.quad_inside;
          const wide = Math.hypot(b[0] - a[0], b[1] - a[1]);
          const inOpening = (q: ArrayLike<number>) => {
            const along = ((q[0] - a[0]) * (b[0] - a[0]) + (q[1] - a[1]) * (b[1] - a[1])) / wide;
            return along > -1 && along < wide + 1 && q[2] < c[2] + 1 && q[2] > low + 5;
          };
          expect(p.edges!.filter(([q, r]) => inOpening(q) && inOpening(r)), `${p.entity.id} ${o.id}`).toEqual([]);
        }
      }
    }
  });
  it('takes its sockets along and leaves what takes up room', () => {
    const on = [...fixed].filter(([id, w]) => front.has(w) && house.entities.get(id)!.rooms.includes('r-kitchen')).map(([id]) => id);
    expect(on.length).toBeGreaterThan(0);
    for (const id of on) {
      expect(drawn(look(), id), id).toEqual([]);
      expect(drawn(look('sel=' + id), id).length, id).toBeGreaterThan(0);
      if (house.entities.get(id)!.kind === 'node') expect(drawn(look('layers=' + house.entities.get(id)!.system!.type), id).length, id).toBeGreaterThan(0);
    }
    for (const e of ['e-corner-bench-1', 'e-table-1', 'e-kitchen-base-1', 'n-kitchen-sink']) {
      expect(fixed.has(e), e).toBe(false);
      expect(drawn(look(), e).length, e).toBeGreaterThan(0);
    }
  });
  it('keeps what is planned on it, for whoever asks for the plan', () => {
    const flat = [...fixed].filter(([id, w]) => front.has(w) && house.entities.get(id)!.rooms.includes('r-kitchen')).map(([id]) => id);
    expect(flat.length).toBeGreaterThan(0);
    const shown = (view: string, state: Part['state'], id: string) => {
      const mine = parts.filter((p) => p.entity.id === id);
      const before = mine.map((p) => p.state);
      for (const p of mine) p.state = state;
      const seen = drawn(look(view), id).length > 0;
      mine.forEach((p, i) => (p.state = before[i]));
      return seen;
    };
    for (const id of flat) {
      for (const states of ['planned', 'existing,under_construction,planned']) expect(shown('states=' + states, 'planned', id), id).toBe(true);
      expect(shown('states=existing,removed', 'removed', id), id).toBe(true);
      expect(shown('', 'planned', id), id).toBe(false);
      expect(shown('states=existing,planned', 'existing', id), id).toBe(false); // the others still go with the wall
    }
  });
  it('can still be looked through when it is selected', () => {
    const chosen = drawn(look('sel=' + wall), wall);
    expect(Math.max(...chosen.map((x) => x.style.alpha))).toBeLessThan(0.3);
    expect(chosen.find((x) => x.part.when === 'front')!.style.edgeAlpha).toBeGreaterThan(0.9);
  });
  it('gets no outline of its own in the see-through views', () => {
    for (const mode of ['xray', 'wire']) expect(drawn(look('mode=' + mode), wall).some((x) => x.part.when === 'front')).toBe(false);
  });
});

describe('a building with one room', () => {
  it.each([['with a plot', true], ['without one', false]])('opens with a look into it, and the link stays empty, %s', (_, site) => {
    const model = oneRoom(site);
    expect(model.geo.site !== undefined).toBe(site);
    expect(decodeState('', model)).toMatchObject({ room: 'r-kitchen', storey: 's-ground', front: false });
    expect(encodeState(decodeState('', model), model)).toBe('');
  });
  it('remembers who wants to see the whole building', () => {
    const model = oneRoom();
    const whole = { ...decodeState('', model), room: null, storey: null };
    expect(encodeState(whole, model)).toBe('room=none');
    expect(decodeState('room=none', model).room).toBeNull();
    expect(decodeState('mode=xray', model).room).toBeNull(); // a link that was there before
  });
  it('keeps what a link to the plot means', () => {
    const model = oneRoom();
    for (const [text, scope] of [['scope=house', 'house'], ['scope=plot', 'plot'], ['scope=all', 'all'], ['ground=clear', 'all']]) {
      expect(decodeState(text, model), text).toMatchObject({ room: null, storey: null, scope });
    }
    for (const scope of ['house', 'plot'] as const) expect(encodeState({ ...decodeState('room=none', model), scope }, model)).toBe('scope=' + scope);
  });
  it('is the only one that does so', () => {
    expect(decodeState('', house).room).toBeNull();
    expect(encodeState(decodeState('', house), house)).toBe('');
  });
  it('keeps solid walls in the link', () => {
    const model = oneRoom();
    const text = encodeState({ ...decodeState('', model), front: true }, model);
    expect(text).toBe('storey=s-ground&room=r-kitchen&front=solid');
    expect(decodeState(text, model)).toMatchObject({ front: true, room: 'r-kitchen' });
  });
});
