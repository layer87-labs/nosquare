/**
 * Types for geometry.json 1.x. The authority is schema/geometry.schema.json; only fields the viewer
 * reads are listed. Enumerations are open on purpose: a minor version may add values.
 */
export type P2 = [number, number];
export type P3 = [number, number, number];
export type Provenance = 'survey' | 'plan' | 'assumed';
export type BuildState = 'existing' | 'planned' | 'under_construction' | 'removed';

export interface Status {
  state: BuildState;
  determined: boolean;
  provenance: Provenance;
}
export interface Quantity {
  value: number | null;
  sigma: number | null;
  determined: boolean;
  provenance: Provenance;
}
export interface Solid {
  role: string;
  bottom: P3[];
  top: P3[];
}
export interface Layer {
  id: string;
  function: string;
  material: string;
  thickness: Quantity;
  remainder?: boolean;
  state?: BuildState;
  drop?: Quantity | null;
  /** Since 1.8, in roofs: where the thickness comes from, absent when it is not known or the remainder. */
  source?: string;
  /** Since 1.8: the material between rafters or battens, absent when nobody knows. Width and spacing are there for them alone. */
  between?: string;
  width?: Quantity;
  spacing?: Quantity;
}
export interface Surface extends Status {
  kind: string;
  facets: P3[][];
  slope: { mm_per_m: number; direction_deg: number } | null;
  layers: Layer[];
  sigma: number | null;
  /** Since 1.2: from the finished surface to the raw structure. */
  build_up?: Quantity;
}
export type Props = Record<string, unknown>;
/** Something with a name. `names` has it in other languages, like `types[].names` (since 1.1). */
export interface Named {
  name: string | null;
  names?: Record<string, string>;
}

export interface Storey {
  id: string;
  name: string;
  names?: Record<string, string>;
  order: number;
  elevation: Quantity;
  height: Quantity | null;
  outline: P2[] | null;
  outline_parts?: P2[][];
  gross_area: Quantity | null;
  net_area: number;
  rooms: string[];
  /** Since 1.2. */
  floor_build_up?: Quantity;
  raw_elevation?: Quantity;
  slab_thickness?: Quantity;
}
export interface Point {
  id: string;
  label: string | null;
  kind: string;
  storey: string | null;
  room: string | null;
  x: number | null;
  y: number | null;
  sigma_xy: number | null;
  determined?: boolean;
}
export interface Room extends Status {
  id: string;
  name: string;
  names?: Record<string, string>;
  type: string;
  storey: string;
  points: string[];
  polygon: P2[];
  floor: Surface;
  ceiling: Surface;
  area: Quantity;
  perimeter: number;
  clear_height: { min: number; max: number; sigma: number | null; determined: boolean; provenance: Provenance };
  volume: number;
  props: Props;
  /** Since 1.2: without plaster, floor and ceiling build-up. */
  raw?: { polygon: P2[]; area: number; clear_height: number | null };
}
export interface Wall extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  storey: string;
  external: boolean;
  faces: { room: string | null; line: P2[]; lean: Quantity }[];
  footprint: P2[][];
  solids: Solid[];
  thickness: { min: number; max: number; mean: number; sigma: number | null; determined: boolean; provenance: Provenance };
  layers: Layer[];
  openings: string[];
  /** Since 1.2; absent when nobody recorded it. */
  load_bearing?: boolean;
  props: Props;
}
export interface Opening extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  storey: string;
  wall: string;
  rooms: (string | null)[];
  reference: string;
  quad_inside: P3[];
  quad_outside: P3[];
  width: Quantity;
  height: Quantity;
  sill_height: Quantity;
  clear_width: Quantity | null;
  clear_height: Quantity | null;
  hinge: number | null;
  swing: number | null;
  /** Since 1.2: all walls and storeys of an opening that goes through several, from the bottom up. */
  walls?: string[];
  storeys?: string[];
  /** Since 1.1; from jamb 0 to jamb 1, positions as parts of the width. */
  sashes?: { from: number; to: number; kind: string; hinge?: number }[];
  shutter?: Shutter;
  /** Since 1.10, of a door. */
  glass?: DoorGlass;
  props: Props;
}
/** Since 1.8: a shutter or blind outside. What is absent was not recorded. */
export interface Shutter {
  kind: string;
  box?: string;
  access?: string;
  drive?: string;
  /** Seen from inside. */
  side?: string;
  state: string;
  measures: Record<string, Quantity>;
  /** What it covers when it is closed, on the outer face. */
  curtain?: P3[];
  box_solid?: Solid;
  assumed?: string[];
}
export interface Slab extends Status {
  id: string;
  storey: string;
  room: string;
  solids: Solid[];
}
export interface Eaves {
  /** From this corner of the ring to the next one. */
  side: number;
  cut: 'square' | 'plumb' | 'level';
  assumed: boolean;
  depth: number;
  /** The cut goes less far than it should: a wall stands there. */
  stops?: boolean;
}
/** What somebody has said about the edge of a roof; what is missing nobody has said. */
export interface Trim {
  front?: 'wood' | 'metal' | 'plaster' | 'none';
  below?: 'slope' | 'level' | 'open';
  /** Of the underside, when it differs from the front. */
  material?: 'wood' | 'metal' | 'plaster';
  /** red, brown, anthracite, grey, green, white or #rrggbb. */
  color?: string;
}
export interface SideTrim extends Trim {
  /** From this corner of the ring to the next one. */
  side: number;
  /** Below level eaves: the body back to the wall. */
  box?: Solid;
  /** Why there is none although it was asked for. */
  instead?: 'room' | 'opening';
}
export interface Roof extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  /** Since 1.8: the heights were given on the underside, so the top depends on the thickness. */
  corners?: 'inside';
  planes: {
    id: string;
    ring: P3[];
    underside: P3[];
    thickness: Quantity;
    pitch_deg: number;
    /** Downhill, counter-clockwise from the x axis; null: flat. */
    azimuth_deg?: number | null;
    area: number;
    material: string | null;
    /** Since 1.7: roof windows in it, on the top surface. */
    holes?: P3[][];
    /** Since 1.8: from inside to outside, and the thickness recorded for the whole. */
    build_up?: string;
    layers?: Layer[];
    total?: Quantity;
    total_source?: string;
    /** Since 1.10: how the lower edges are cut. The underside ends further in than the ring, except where it is plumb. */
    eaves?: Eaves[];
    /** Since 1.11: edges that are clad in another way than the trim of the roof says, and those with a level underside. */
    trims?: SideTrim[];
  }[];
  /** Since 1.11: named as in Trim, or absent when it is that of the material. */
  covering_color?: string;
  /** Since 1.11. */
  trim?: Trim;
  /** Since 1.8: nobody knows the fall of this flat roof, so it is level here. */
  fall_unknown?: boolean;
  /** Since 1.1: upright faces between a plane and a lower one beside it. */
  cheeks?: Solid[];
  /** Since 1.10: in the place of cheeks when the plan is shown, for a roof above planned walls. */
  cheeks_planned?: Solid[];
  props: Props;
}
export interface Stair extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  from: string;
  to: string;
  risers: number;
  rise: Quantity;
  going: Quantity;
  width: Quantity;
  walking_line: P3[];
  solids: Solid[];
  props: Props;
}
export interface BuildingElement extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  storey: string;
  storeys: string[];
  room: string | null;
  position: P3;
  direction: P2;
  size: number[];
  /** The weakest source of its sizes, without a length that comes from points; see docs/geometry-format.md. What was only told counts as assumed. */
  size_provenance: Provenance;
  axis: P3[] | null;
  spacing: number | null;
  solids: Solid[];
  /** Since 1.2: structural members. */
  load_bearing?: boolean;
  section?: string;
  count?: number;
  pitch_deg?: number;
  opening?: string;
  sigma: number | null;
  props: Props;
  /** Since 1.7: a roof window, and the plane it lies in. */
  on?: { roof: string; plane: string };
  /** Since 1.8, of a roof window; without a drawing. */
  shutter?: Shutter;
  /** Since 1.3: a free object; key in `objects` of the file, `solids` is empty. */
  object?: string;
  /** Since 1.10: of something built in, the measures nobody entered. They are drawn with a usual value. */
  assumed?: string[];
  /** Since 1.10: when somebody said it, true is part of the house and false can be carried away. */
  fixed?: boolean;
  steps?: Steps;
}
/** Since 1.10: the glass in a door. */
export interface DoorGlass {
  kind: 'part' | 'full';
  width?: Quantity;
  height?: Quantity;
  /** From the lower edge of the door. */
  sill?: Quantity;
  /** Left, bottom, right, top in mm from the foot of jamb 0. Absent when nobody knows how the pane looks. */
  panes?: [number, number, number, number][];
}
/** Since 1.10: steps within a storey, with a landing as the last one. */
export interface Steps {
  risers: number;
  rise: number;
  /** Absent when the treads differ. */
  going?: number;
  landing: number;
  /** From the landing up to the ceiling; absent when nobody knows how high that is. */
  clear_height?: number;
}
/** Since 1.7: equal solar panels on one plane of a roof. */
export interface SolarField extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  roof: string;
  plane: string;
  /** Of a panel as it lies: along the roof and up the slope. */
  size: P2;
  /** Between the panels. */
  gap: number;
  power?: number;
  /** kWh a year for one kWp here, when somebody has entered it. */
  yield?: number;
  pitch_deg: number;
  panels: { row: number; column: number; solid: Solid }[];
  props: Props;
}
/** What shade takes from planned solar panels, as the program answers it beside geometry.json. */
export interface Sunshine {
  /** latitude, north: without them there is no result. */
  missing?: string[];
  north_assumed?: boolean;
  uncounted?: string[];
  open?: string[]; // fences and gates: how much of them is closed is not known
  left_out?: string[]; // too many parts to follow their shade
  guessed?: string[]; // on the plot, with a size that is only assumed
  fields?: { id: string; too_large?: boolean; lost: number; good: number; shaded: { row: number; column: number; lost: number }[] }[];
}
/** Since 1.7: a building or a tree next door. It is no part of the house and only casts shade. */
export interface Around {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  position: P3;
  /** Of a tree as of one in the garden: crown, trunk, height. */
  size: P3;
  solids: Solid[];
  state: string;
  props: Props;
}
/** Since 1.3. x along `direction` of the element, y to its left, z up, from its `position`. */
export interface ObjectShape {
  parts: { color: string; solids: Solid[] }[];
}
export interface PropertyInfo {
  names: Record<string, string>;
  kind: string;
  unit?: string;
  /** Types, categories or kinds of objects it belongs to. */
  for: string[];
  /** Names of the values that occur. */
  choices?: Record<string, Record<string, string>>;
}
export interface Node extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  storey: string;
  room: string;
  element: string | null;
  position: P3;
  direction: P2;
  /** Since 1.1; for everything but "wall", `position` is the middle of the footprint. */
  mount?: string;
  size: number[];
  mounting_height: number;
  hidden: boolean;
  gang: { id: string; index: number; count: number } | null;
  ports: { id: string; role: string; position: P3 }[];
  surface: { on: string; polygon: P3[]; pattern: P3[] | null; area: number } | null;
  sigma: number | null;
  props: Props;
  /** Since 1.4, outside the house only; `storey` and `room` are empty then. */
  ground?: Ground;
  /** Since 1.8, of a shaft: height of its cover. */
  cover?: Quantity;
  /** Since 1.4: the ring that a sprinkler waters. */
  coverage?: P2[];
}
export interface Segment extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  from: string;
  to: string;
  polyline: P3[];
  /** Parallel to `polyline`: the point of the building it passes there, null at its ends. */
  points?: (string | null)[];
  /** Since 1.4: parallel to `polyline`, null inside the house and at the port of a device. */
  ground?: (Ground | null)[];
  length_outside?: number;
  /** Since 1.5, of a gutter: the part of the roof plane straight above it, m² seen from above. */
  catchment?: { roof: string; plane: string; area: number; determined: boolean; provenance: Provenance };
  /** Since 1.5, of a gutter: how much lower it ends than it begins, mm. */
  fall?: { value: number; sigma: number };
  length: number;
  size: number[] | null;
  sigma: number | null;
  props: Props;
}
/** Since 1.4: how deep something lies outside. */
export interface Ground {
  point: string;
  terrain: number;
  /** Of its top below the terrain, null when nobody knows. */
  depth: number | null;
  depth_sigma?: number;
  /** Who says so; absent without a depth. */
  depth_provenance?: Provenance;
  sigma: number;
  /** Since 1.8: a wall or bank follows before the next point, so nobody knows how deep the line lies in between. */
  step_after?: boolean;
  /** Since 1.8: how much a pipe falls up to the next point, percent; negative when it rises. */
  fall_after?: number;
  /** Since 1.8: a new surface is planned here, and this is how deep the line will then lie below it; negative above it. */
  planned?: { area: string; terrain: number | null; depth: number | null; depth_sigma?: number };
}
interface SiteItem extends Status {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  type: string;
  points: string[];
  sigma: number;
  props: Props;
}
export interface SiteArea extends SiteItem {
  ring: P3[];
  facets: P3[][];
  area: Quantity;
  /** Since 1.6: lines on the ground between parking spaces, or the edges of steps. */
  marks?: [P3, P3][];
  /** Since 1.8. */
  fall?: { percent: number; sigma?: number; direction?: P2; provenance: Provenance; wanted?: boolean };
  planned?: P3[];
  rise?: number;
  solids?: Solid[];
}
/** Since 1.8: a slope between two levels. */
export interface Bank extends SiteItem {
  top: P3[];
  foot: P3[];
  facets: P3[][];
  length: number;
  /** Of the top above the foot; absent when not measured. */
  height?: Quantity;
  pitch_deg?: number;
}
export interface Barrier extends SiteItem {
  /** Since 1.8: the lower ground along a wall between two levels; line is then the upper one. */
  foot?: P3[];
  line: P3[];
  closed: boolean;
  length: number;
  height: Quantity;
  width: Quantity;
  solids: Solid[];
}
export interface SiteObject extends SiteItem {
  position: P3;
  /** Width, depth and height; of a tree crown, trunk and height. */
  size: P3;
  /** The weakest source of the three. What was only told counts as assumed. */
  size_provenance: Provenance;
  ring?: P3[];
  solids: Solid[];
  /** Since 1.11, of an outbuilding: how many areas lie below it, from the first on. Absent when all do, or when nothing is planned or removed. */
  areas_below?: number;
  /** Since 1.6: key into objects, the shape of something made from a template; position is the middle of its back. */
  object?: string;
  direction?: P2;
  /** Since 1.10, as on elements of the building. */
  assumed?: string[];
  /** Since 1.10: when somebody said it, true is part of the house and false can be carried away. */
  fixed?: boolean;
  steps?: Steps;
}
export interface Trench extends SiteItem {
  line: P3[];
  ground: Ground[];
  width: Quantity;
  length: number;
  segments: string[];
}
/** Since 1.4: the plot around the house. */
export interface Site {
  id: string;
  name: string | null;
  names?: Record<string, string>;
  bbox: [P3, P3];
  /** edge since 1.8: ring with the places on its sides where the ground bends. */
  boundary?: Status & { ring: P3[]; edge?: P3[]; area: Quantity; perimeter: number; sigma: number };
  /** outline since 1.9, only while the boundary is not known: what lies outside it is a strip that belongs to nothing. */
  terrain: { facets: P3[][]; determined: boolean; at_house?: boolean; outline?: P3[] };
  areas: SiteArea[];
  barriers: Barrier[];
  objects: SiteObject[];
  trenches: Trench[];
  banks?: Bank[];
  /** Spots in the garden at which somebody came across a line. */
  found?: { id: string; kind: 'cable' | 'pipe' | 'duct'; spots: P3[]; ground: Ground[] }[];
  /** Recorded in the garden, but a point it needs has no place yet: it is nowhere else. */
  unplaced?: { id: string; name: string | null; names?: Record<string, string>; kind: 'line' | 'device' | 'trench' | 'found'; type: string; system?: string; state: Status['state'];
    /** What is known of it, each run without a gap; nobody knows the way between and beyond. */
    runs?: { line: P3[]; ground: (Ground | null)[] }[];
    /** What has to be measured. */
    missing?: { id: string; name: string | null; names?: Record<string, string>; kind: 'point' | 'device'; room?: string }[] }[];
  crossings: { segments: [string, string]; at: P2; depths: [number | null, number | null]; clearance: number | null }[];
}
export interface Control {
  id: string;
  from: string;
  to: string;
  function: string;
  channel: string | null;
}
export interface System {
  id: string;
  name: string;
  names?: Record<string, string>;
  type: string;
  medium: string | null;
  source: string | null;
  /** Since 1.1; system that feeds the source. */
  fed_by?: string | null;
  nodes: Node[];
  foreign_nodes: string[];
  segments: Segment[];
  controls: Control[];
  length: number;
}
export interface TypeInfo {
  names: Record<string, string>;
  category: string;
  layer: string;
  symbol: string;
  color: string | null;
  ifc: string;
  registered: boolean;
  /** Since 1.1: group of a system type, whether a node type shuts a line off, how a wall or element looks. */
  discipline?: string | null;
  shut_off?: boolean;
  appearance?: string;
  /** Since 1.1: areas and devices outside the building. */
  outdoor?: boolean;
  /** Since 1.2: elements are switched on and off by group. */
  group?: string;
}
export interface MaterialInfo {
  names: Record<string, string>;
  category: string;
  color: string | null;
  registered: boolean;
}
export interface Geometry {
  format: string;
  version: string;
  locale: string;
  building: { id: string; name: string; names?: Record<string, string>; north_deg: number | null; ground?: Quantity | null; bbox: [P3, P3] };
  grid: { id: string; name: string; line: P2[] }[];
  storeys: Storey[];
  points: Point[];
  rooms: Room[];
  walls: Wall[];
  openings: Opening[];
  slabs: Slab[];
  roofs: Roof[];
  stairs: Stair[];
  elements: BuildingElement[];
  systems: System[];
  solar?: SolarField[];
  around?: Around[];
  site?: Site;
  /** What could not be computed and is missing here, or simpler than it is (since 1.10). */
  broken?: { id: string; name: string | null; names?: Record<string, string>; type?: string; rule: string; reason: string; with?: string; step?: string }[];
  /** Cables and pipes of which only a part is known; only in a geometry made for showing. */
  found?: Found[];
  /** Places in rooms at which such a line was seen and that nobody can draw yet. */
  found_unplaced?: { id: string; number: number; storey: string; room: string; room_name: string }[];
  /** Rooms on the other side of the walls these lines may be in; `room_name` is where the line was found. */
  found_behind?: { room: string; number: number; room_name: string }[];
  /** Rooms of other storeys that a line found high up or below the floor may reach; nobody can tell while the height of a storey is missing.
   * `room_name` is where the line was found. */
  found_over?: { room: string; number: number; room_name: string }[];
  types: Record<string, TypeInfo>;
  /** Since 1.1, by the text used as `material`. */
  materials: Record<string, MaterialInfo>;
  /** Since 1.3: shapes shared by all free objects that look the same. */
  objects: Record<string, ObjectShape>;
  /** Since 1.3: registered properties that occur in `props`, by key. */
  properties: Record<string, PropertyInfo>;
  /** Since 1.3: id of the object -> key of the property -> where the value comes from. */
  property_sources: Record<string, Record<string, string>>;
}

/** What a file may call itself; the first one is written today, the others by earlier versions. */
const formats = [
  'nosquare-geometry',
  'aufmass-geometry',
];

/** Accepts every 1.x file; anything else is refused with a message that names what was found. */
export function parseGeometry(data: unknown): Geometry {
  const g = data as Partial<Geometry> | null;
  if (!g || typeof g !== 'object' || !formats.includes(String(g.format))) {
    throw new Error('Not a Nosquare geometry file (format is not "nosquare-geometry")');
  }
  if (!/^1\./.test(String(g.version))) throw new Error(`Unsupported geometry version ${g.version}; this viewer reads 1.x`);
  const list = ['grid', 'storeys', 'points', 'rooms', 'walls', 'openings', 'slabs', 'roofs', 'stairs', 'elements', 'systems'] as const;
  const filled = { ...g, types: g.types ?? {}, materials: g.materials ?? {}, objects: g.objects ?? {}, properties: g.properties ?? {}, property_sources: g.property_sources ?? {} } as Record<string, unknown>;
  for (const key of list) filled[key] = g[key] ?? [];
  return filled as unknown as Geometry;
}

export interface Found {
  id: string;
  number: number;
  kind: 'cable' | 'pipe' | 'duct';
  look?: string;
  color?: string;
  size?: string;
  /** What somebody says, never a proof. */
  live: 'live' | 'dead' | 'unknown';
  by?: string;
  date?: string;
  guess?: string;
  note?: string;
  circuit?: string;
  /** The line goes on there and nobody knows where. */
  open_start: boolean;
  open_end: boolean;
  points: FoundPoint[];
}
export interface FoundPoint {
  p: P3;
  /** Without it the line runs somewhere between `floor` and `top`. */
  height_known: boolean;
  floor: number;
  top: number;
  storey?: string;
  room?: string;
  /** This place and the next were seen on the same wall; every other stretch is a guess. */
  joined?: boolean;
}
