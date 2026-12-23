// Writes everything on the site that comes from the program itself, by running the program.
//
// CLI reference from --help, the output shown in the guide, the sample measuring sheet. A guide step that no longer
// works fails here instead of misleading a reader. NOSQUARE names the program; without it, it is built with Go.
import { spawnSync } from 'node:child_process';
import { copyFileSync, cpSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const site = join(dirname(fileURLToPath(import.meta.url)), '..');
const root = join(site, '..');
const examples = join(root, 'examples');
const samples = join(site, 'samples');

class Failed extends Error {}

export function generate(target) {
  mkdirSync(target, { recursive: true });
  const tmp = realpathSync(mkdtempSync(join(tmpdir(), 'nosquare-site-')));
  try {
    const run = runner(program(tmp));
    writeFileSync(join(target, 'cli.md'), reference(run, tmp));
    for (const [name, text] of Object.entries(firstRoom(run, tmp))) writeFileSync(join(target, `first-room-${name}.txt`), `${text}\n`);
    const dictated = 'Kitchen: 370, 196, 370, 197, 419, 420, height 245';
    writeFileSync(join(target, 'dictation.txt'), `${run(tmp, ['obs', 'parse', dictated, join(examples, 'terraced-house')])}\n`);
    writeFileSync(join(target, 'trace.txt'), `${run(tmp, ['trace', 'n-basin-bath', join(examples, 'detached-house')])}\n`);
    ownType(run, tmp);
    for (const [name, text] of Object.entries(furnish(run, tmp))) writeFileSync(join(target, `${name}.txt`), `${text}\n`);
    sheets(run, tmp, join(target, 'sheets'));
    const house = join(tmp, 'terraced-house');
    cpSync(join(examples, 'terraced-house'), house, { recursive: true });
    run(house, ['plan', '--rooms', 'r-parlour,r-corridor', '--missing-only=false', '--date', '2026-01-10', '-o', join(target, 'measuring-sheet.pdf')]);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}

function program(tmp) {
  if (process.env.NOSQUARE) return process.env.NOSQUARE;
  const file = join(tmp, process.platform === 'win32' ? 'nosquare.exe' : 'nosquare');
  const built = spawnSync('go', ['build', '-o', file, './cmd/nosquare'], { cwd: root, stdio: 'inherit' });
  if (built.status !== 0) throw new Failed('cannot build the program. Install Go, or set NOSQUARE to the program');
  return file;
}

/** Runs a command and returns its output as a reader sees it, without the temporary path. */
const runner = (file) => (directory, args, expect = 0) => {
  const done = spawnSync(file, args, { cwd: directory, encoding: 'utf8' });
  const text = `${done.stdout}${done.stderr}`.replaceAll(directory + sep, '').trimEnd();
  if (done.status !== expect) throw new Failed(`nosquare ${args.join(' ')}: exit code ${done.status}, expected ${expect}\n${text}`);
  return text;
};

function reference(run, tmp) {
  const overview = run(tmp, ['--help']);
  const commands = [...overview.matchAll(/^ {2}([a-z]+(?: [a-z]+)*)(?= [ <[])/gm)].map((m) => m[1]);
  if (commands.length < 10) throw new Failed('the list of commands in --help cannot be read');
  const parts = [
    '---',
    'title: "Command line"',
    'description: "Every nosquare command with its options, taken from --help."',
    'editUrl: false',
    '---',
    '',
    'This page is the output of `--help`, written when the site is built.',
    '',
    'Every command knows `--json` and ends with one line that names the next sensible step. ' +
      'Exit codes: 0 fine, 1 contradictions, 2 input refused, 3 nothing usable found.',
    '',
    '```text',
    overview,
    '```',
  ];
  for (const name of commands) parts.push('', `## nosquare ${name}`, '', '```text', run(tmp, [...name.split(' '), '--help']), '```');
  return `${parts.join('\n')}\n`;
}

function firstRoom(run, tmp) {
  const room = join(samples, 'first-room');
  const house = join(tmp, 'my-house');
  const add = (session) => run(house, ['obs', 'add', '--session', session, '--file', join(room, `${session}.json`)]);
  const text = { init: run(tmp, ['init', '--name', 'My house', 'my-house']) };
  copyFileSync(join(room, 'building.yaml'), join(house, 'model', 'building.yaml'));
  copyFileSync(join(room, 'ground.yaml'), join(house, 'model', 'storeys', 'ground.yaml'));
  add('sketch');
  add('measured');
  text.derive = run(house, ['derive']);
  text.check = run(house, ['check']);
  text.status = run(house, ['status']);
  add('wrong');
  run(house, ['derive']);
  text.conflict = run(house, ['check'], 1);
  return text;
}

/** The commands of the page about furniture and properties. */
function furnish(run, tmp) {
  const house = join(tmp, 'furnished');
  cpSync(join(examples, 'detached-house'), house, { recursive: true });
  copyFileSync(join(samples, 'objects', 'crate-shelf.yaml'), join(house, 'crate-shelf.yaml'));
  const day = ['--date', '2026-01-12'];
  const place = ['--room', 'r-study', '--wall', '4-1', '--from-corner', '4', '--distance', '300', '--set', 'width=900,depth=300,height=1800,shelves=6'];
  const text = {
    'object-list': run(house, ['object', 'list']),
    'object-walls': run(house, ['object', 'walls', '--room', 'r-study']),
    'object-add': run(house, ['object', 'add', 'shelf', ...place, ...day]),
    'prop-set': run(house, ['prop', 'set', 'op-kitchen-south', 'glazing=triple', ...day]),
  };
  run(house, ['object', 'save', 'crate-shelf', 'crate-shelf.yaml']);
  run(house, ['object', 'view', 'crate-shelf']);
  run(house, ['export', 'csv']);
  run(house, ['derive']);
  run(house, ['check']);
  return text;
}

/** Sheets of the detached house, as SVG files a page can link to. */
function sheets(run, tmp, target) {
  const geometry = join(examples, 'detached-house', 'derived', 'geometry.json');
  const common = ['--format', 'svg', '--lang', 'en', '--date', '2026-01-12', '--out', target, geometry];
  for (const type of ['plan', 'section', 'elevation', 'site', 'outdoor', 'systems', 'structure']) run(tmp, ['draw', '--type', type, ...common]);
  run(tmp, ['draw', '--room', 'r-kitchen', '--furniture', ...common]);
}

function ownType(run, tmp) {
  const house = join(tmp, 'own-type');
  cpSync(join(examples, 'detached-house'), house, { recursive: true });
  const water = join(house, 'model', 'systems', 'cold-water.yaml');
  const old = readFileSync(water, 'utf8');
  const changed = old.replaceAll('"plumb:washing_machine"', '"x-home:water_softener"');
  if (changed === old) throw new Failed('own type: nothing to replace in the example');
  writeFileSync(water, changed);
  run(house, ['derive']);
  if (!run(house, ['check']).includes('unregistered_type')) throw new Failed('own type: an unregistered type is no longer reported');
  mkdirSync(join(house, 'types'));
  copyFileSync(join(samples, 'own-type', 'own.yaml'), join(house, 'types', 'own.yaml'));
  run(house, ['derive']);
  if (run(house, ['check']).includes('unregistered_type')) throw new Failed('own type: the registered type is still reported');
}
