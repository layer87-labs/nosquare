import {
  BackSide, BufferAttribute, BufferGeometry, Color, DirectionalLight, DoubleSide, Group, HemisphereLight, LineBasicMaterial, LineSegments, type Material, MathUtils,
  Mesh as ThreeMesh, MeshBasicMaterial, MeshDepthMaterial, MeshLambertMaterial, NoToneMapping, PCFShadowMap, PerspectiveCamera, Plane as ThreePlane, PlaneGeometry,
  RGBADepthPacking, Raycaster, Scene, ShadowMaterial, Vector2, Vector3, WebGLRenderer,
} from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import type { P2, P3 } from '../contract.ts';
import { seenOnTerrain, terrainAt } from '../ground.ts';
import { triangulate } from '../geometry/mesh.ts';
import { mergedOutline, type Plane } from '../geometry/slice.ts';
import { type Entity, inRing, Model } from '../model.ts';
import type { ViewState } from '../state.ts';
import { initialState } from '../state.ts';
import { Batch, BLOCK, type Part, type Style } from './batch.ts';
import { type Cut, cutFaces } from './caps.ts';
import { partOfWalls, wallsInFront } from './front.ts';
import { Overlay } from './overlay.ts';
import { drawPatterns } from './pattern.ts';
import { buildParts, CUT_SHADE, isMember, materialColor } from './parts.ts';
import { accent, gardenShown, linear, looksNatural, makeStyler, type StyleInput, type Theme, tokenColor } from './styles.ts';
import { Walker } from './walk.ts';

const FOV = { orbit: 32, top: 4, walk: 68 };
const EYE = 1650;

export interface Hit {
  entity: Entity;
  /** Position in mm, storeys not pulled apart. */
  point: P3;
  /** Position in the scene, m. */
  world: Vector3;
  part: Part;
}
export interface Insets {
  left: number;
  right: number;
  top: number;
  bottom: number;
}
interface Flight {
  start: number;
  duration: number;
  from: { offset: Vector3; target: Vector3; fov: number };
  to: { offset: Vector3; target: Vector3; fov: number };
}

/** The drawn faces of one plane. */
interface CutFaces {
  cuts: Cut[];
  plane: Plane;
  /** Planes that cut these faces off in turn. */
  others: Plane[];
  /** First vertex of every cut, and the end. */
  from: number[];
  colors: BufferAttribute;
  paint: (part: Part, style: Style) => number[];
}

/** Draws a building and answers "what is here". Knows nothing about panels or buttons. */
export class Engine {
  readonly model: Model;
  readonly batch: Batch;
  readonly overlay: Overlay;
  readonly camera = new PerspectiveCamera(FOV.orbit, 1, 0.1, 1000);
  readonly walker: Walker;
  state: ViewState = initialState();
  theme: Theme = 'light';
  traced = new Set<string>();
  hidden = new Set<string>();
  lit = new Set<string>();
  shut = new Set<string>();
  overrides: StyleInput['overrides'] = new Map();
  live: NonNullable<StyleInput['live']> = new Map();
  shaded: NonNullable<StyleInput['shaded']> = new Set();
  private hover: string | null = null;
  /** Called when the camera has come to rest after the person moved it. */
  onCamera: () => void = () => {};
  /** Called with every picture. */
  onFrame: () => void = () => {};
  /** Free part of the canvas, not covered by panels. */
  insets: Insets = { left: 0, right: 0, top: 0, bottom: 0 };
  reducedMotion = false;
  /** Milliseconds of the last frame, CPU side. */
  frameTime = 0;
  frames = 0;

  private readonly renderer: WebGLRenderer;
  private readonly scene = new Scene();
  private readonly controls: OrbitControls;
  private readonly explode = { value: 0 };
  private readonly patterned = { value: 1 };
  /** How many of the planes that cut the picture off are sections; those after them end a storey shown alone. */
  private readonly sections = { value: 0 };
  private explodeTarget = 0;
  private readonly sun = new DirectionalLight('#fffdf9', 1.6);
  private readonly sky = new HemisphereLight('#dcdee3', '#ecebe9', 2.95);
  private readonly ground: ThreeMesh<PlaneGeometry, ShadowMaterial>;
  private readonly caps = new Group();
  private faces: CutFaces[] = [];
  private readonly capMaterials = new Map<string, Material>();
  private hoverDirty = false;
  private shownHover: string | null = null;
  private readonly faceMaterials: MeshLambertMaterial[] = [];
  private readonly lineMaterials: LineBasicMaterial[] = [];
  private readonly ghostMaterial: MeshBasicMaterial;
  private readonly throughMaterial: MeshBasicMaterial;
  private readonly opaque: ThreeMesh;
  private readonly clear: ThreeMesh;
  private frame = 0;
  private flight: Flight | null = null;
  private cutaway = new Set<string>();
  private readonly fixed: Map<string, string>;
  private styleDirty = true;
  private readonly heldKeys = new Set<string>();
  private lastTick = 0;
  private readonly size = new Vector2(1, 1);
  private readonly raycaster = new Raycaster();
  private readonly observer: ResizeObserver;
  private disposed = false;

  constructor(private readonly host: HTMLElement, canvas: HTMLCanvasElement, model: Model) {
    this.model = model;
    const box = model.geo.building.bbox;
    const origin: P3 = [(box[0][0] + box[1][0]) / 2, (box[0][1] + box[1][1]) / 2, 0];
    this.batch = new Batch(buildParts(model), origin);
    this.walker = new Walker(model);
    this.fixed = partOfWalls(model);

    this.renderer = new WebGLRenderer({ canvas, antialias: true, alpha: true, powerPreference: 'high-performance' });
    this.renderer.toneMapping = NoToneMapping;
    this.renderer.localClippingEnabled = true;
    this.renderer.shadowMap.enabled = true;
    this.renderer.shadowMap.type = PCFShadowMap;
    this.renderer.shadowMap.autoUpdate = false;

    const opaque = this.faceMaterial({ polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1 });
    const clear = this.faceMaterial({ transparent: true, depthWrite: false, polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1 });
    this.ghostMaterial = this.patch(new MeshBasicMaterial({ color: accent('light'), transparent: true, opacity: 0.28, depthTest: false, depthWrite: false }));
    this.throughMaterial = this.patch(new MeshBasicMaterial({ vertexColors: true, transparent: true, opacity: 0.85, depthTest: false, depthWrite: false }));
    const lines = this.lineMaterial({});
    const ghostLines = this.lineMaterial({ depthTest: false, opacity: 0.45 });

    this.opaque = new ThreeMesh(this.batch.opaque, opaque);
    this.opaque.castShadow = true;
    this.opaque.receiveShadow = true;
    this.opaque.customDepthMaterial = this.patch(new MeshDepthMaterial({ depthPacking: RGBADepthPacking, side: BackSide }));
    this.clear = new ThreeMesh(this.batch.clear, clear);
    this.clear.renderOrder = 2;
    const ghost = new ThreeMesh(this.batch.ghost, this.ghostMaterial);
    ghost.renderOrder = 4;
    const through = new ThreeMesh(this.batch.through, this.throughMaterial);
    through.renderOrder = 6;
    const edgeLines = new LineSegments(this.batch.lines, lines);
    edgeLines.renderOrder = 3;
    const ghostEdges = new LineSegments(this.batch.ghostLines, ghostLines);
    ghostEdges.renderOrder = 5;
    for (const o of [this.opaque, this.clear, ghost, through, edgeLines, ghostEdges]) {
      o.frustumCulled = false;
      this.scene.add(o);
    }

    const span = Math.max(box[1][0] - box[0][0], box[1][1] - box[0][1], box[1][2] - box[0][2]) / 1000;
    this.ground = new ThreeMesh(new PlaneGeometry(span * 5, span * 5), new ShadowMaterial({ opacity: 0.13, depthWrite: false }));
    this.ground.receiveShadow = true;
    this.ground.renderOrder = -1;
    const lowest = model.storey(model.storeyIds[0] ?? null)?.elevation.value ?? 0;
    this.ground.position.z = (model.geo.building.ground?.value ?? lowest - 15) / 1000;
    this.scene.add(this.ground, this.caps, this.sky, this.sun, this.sun.target);
    this.sun.castShadow = true;
    const coarse = matchMedia('(pointer: coarse)').matches;
    this.sun.shadow.mapSize.setScalar(coarse ? 1024 : 2048);
    this.sun.shadow.normalBias = 0.03;
    this.sun.shadow.bias = -0.0004;
    this.sun.shadow.radius = 3;

    this.camera.up.set(0, 0, 1);
    this.controls = new OrbitControls(this.camera, canvas);
    this.controls.enableDamping = false;
    this.controls.zoomToCursor = true;
    this.controls.screenSpacePanning = true;
    this.controls.maxPolarAngle = Math.PI * 0.95;
    this.controls.addEventListener('change', () => this.invalidate());
    this.controls.addEventListener('start', () => (this.flight = null));
    this.controls.addEventListener('end', () => this.onCamera());

    this.renderer.setPixelRatio(Math.min(devicePixelRatio, coarse ? 1.5 : 2));
    this.overlay = new Overlay(this);
    this.scene.add(this.overlay.group);
    this.observer = new ResizeObserver(() => this.resize());
    this.observer.observe(host);
    this.resize();
    canvas.addEventListener('webglcontextrestored', () => this.restyle());
  }

  get canvas() {
    return this.renderer.domElement;
  }
  get viewport() {
    return this.size;
  }
  /** Storey shown alone: the chosen one, or that of the focused room. Of a walk only one that nobody knows the height of. */
  get level(): number | null {
    if (this.state.view === 'walk') return this.model.walkAlone(this.state.room, this.state.storey);
    const room = this.state.room ? this.model.entities.get(this.state.room) : undefined;
    const storey = room?.storey ?? this.state.storey;
    return storey ? (this.model.order.get(storey) ?? null) : null;
  }

  // Materials --------------------------------------------------------------------------------------------------------

  /** Lets a material pull storeys apart in the vertex shader. */
  private patch<T extends Material>(material: T, dashed = false, cells = false): T {
    material.onBeforeCompile = (shader) => {
      shader.uniforms.uExplode = this.explode;
      shader.vertexShader = shader.vertexShader
        .replace('#include <common>', `#include <common>\nattribute float level;\nattribute float outside;\nvarying float vOutside;\nuniform float uExplode;${dashed ? '\nattribute float dash;\nvarying float vDash;' : ''}`)
        .replace('#include <begin_vertex>', `#include <begin_vertex>\ntransformed.z += level * uExplode;\nvOutside = outside;${dashed ? '\nvDash = dash;' : ''}`);
      // A section cuts everything, a storey shown alone ends only what belongs to the house.
      shader.uniforms.uSections = this.sections;
      shader.fragmentShader = shader.fragmentShader
        .replace('#include <common>', '#include <common>\nvarying float vOutside;\nuniform int uSections;')
        .replace('#include <clipping_planes_fragment>', `#if NUM_CLIPPING_PLANES > 0
          for (int i = 0; i < NUM_CLIPPING_PLANES; i++) {
            if (i >= uSections && vOutside > 0.5) break;
            if (dot(vClipPosition, clippingPlanes[i].xyz) > clippingPlanes[i].w) discard;
          }
        #endif
        //clipped`);
      if (dashed) {
        shader.fragmentShader = shader.fragmentShader
          .replace('#include <common>', '#include <common>\nvarying float vDash;')
          .replace('//clipped', '//clipped\nif (vDash >= 0.0 && fract(vDash * 6.0) > 0.55) discard;');
      }
      if (cells) {
        // Cells of solar panels: fine lines that fade out before they are too close together to be told apart.
        shader.vertexShader = shader.vertexShader
          .replace('#include <common>', '#include <common>\nattribute vec2 cell;\nvarying vec2 vCell;')
          .replace('#include <begin_vertex>', '#include <begin_vertex>\nvCell = cell;');
        shader.fragmentShader = shader.fragmentShader
          .replace('#include <common>', '#include <common>\nvarying vec2 vCell;')
          .replace('#include <color_fragment>', `#include <color_fragment>
            vec2 cellStep = max(fwidth(vCell), vec2(1e-5));
            if (vCell.x > 0.0) {
              vec2 cellLine = 1.0 - smoothstep(0.4, 1.2, abs(fract(vCell - 0.5) - 0.5) / cellStep);
              float cellNear = 1.0 - smoothstep(0.06, 0.2, max(cellStep.x, cellStep.y));
              diffuseColor.rgb = mix(diffuseColor.rgb, vec3(1.0), 0.045 * cellNear * max(cellLine.x, cellLine.y));
            }`);
      }
    };
    material.customProgramCacheKey = () => `nosquare-${dashed}-${cells}`;
    return material;
  }
  private faceMaterial(options: ConstructorParameters<typeof MeshLambertMaterial>[0]) {
    const m = this.patch(new MeshLambertMaterial({ vertexColors: true, ...options }), false, true);
    const compile = m.onBeforeCompile;
    m.onBeforeCompile = (shader, renderer) => {
      compile.call(m, shader, renderer);
      drawPatterns(shader, this.patterned);
    };
    m.customProgramCacheKey = () => 'nosquare-patterns';
    this.faceMaterials.push(m);
    return m;
  }
  private lineMaterial(options: ConstructorParameters<typeof LineBasicMaterial>[0]) {
    const m = this.patch(new LineBasicMaterial({ vertexColors: true, transparent: true, depthWrite: false, ...options }), true);
    this.lineMaterials.push(m);
    return m;
  }

  // Drawing ----------------------------------------------------------------------------------------------------------

  invalidate() {
    if (!this.frame && !this.disposed) this.frame = requestAnimationFrame((t) => this.render(t));
  }
  get hovered(): string | null {
    return this.hover;
  }
  /** What lies under the mouse: only its colour changes, no body is cut anew for it. */
  setHover(id: string | null) {
    if (id === this.hover) return;
    this.hover = id;
    this.hoverDirty = true;
    this.invalidate();
  }
  restyle() {
    this.styleDirty = true;
    this.invalidate();
  }

  private resize() {
    const w = Math.max(1, this.host.clientWidth);
    const h = Math.max(1, this.host.clientHeight);
    this.size.set(w, h);
    this.renderer.setSize(w, h, false);
    this.applyInsets();
    // Resizing clears the canvas; draw at once so it does not flash.
    this.render(performance.now());
  }
  private applyInsets() {
    const { left, right, top, bottom } = this.insets;
    const { x: w, y: h } = this.size;
    this.camera.aspect = w / h;
    this.camera.setViewOffset(w, h, (right - left) / 2, (bottom - top) / 2, w, h);
    this.camera.updateProjectionMatrix();
  }
  setInsets(insets: Insets) {
    this.insets = insets;
    this.applyInsets();
    this.invalidate();
  }

  /** Clockwise turn (radians) of an upward arrow on the screen that shall point to a direction in plan, degrees from +x. */
  bearing(degrees: number): number {
    const m = this.camera.matrixWorld.elements;
    const [x, y] = [Math.cos((degrees * Math.PI) / 180), Math.sin((degrees * Math.PI) / 180)];
    // Ahead in plan: the upward and the viewing direction together, one of them is never vertical.
    const [ax, ay] = [m[4] - m[8], m[5] - m[9]];
    return Math.atan2(m[0] * x + m[1] * y, (ax * x + ay * y) / (Math.hypot(ax, ay) || 1));
  }

  private render(now: number) {
    this.frame = 0;
    if (this.disposed) return;
    const begin = performance.now();
    const dt = Math.min(0.1, (now - this.lastTick) / 1000 || 0.016);
    this.lastTick = now;
    let moving = false;

    if (this.explode.value !== this.explodeTarget) {
      const step = this.reducedMotion ? 1 : 1 - Math.exp(-dt * 9);
      this.explode.value += (this.explodeTarget - this.explode.value) * step;
      if (Math.abs(this.explode.value - this.explodeTarget) < 0.005) this.explode.value = this.explodeTarget;
      else moving = true;
      this.renderer.shadowMap.needsUpdate = true;
    }
    if (this.flight) moving = this.fly(now) || moving;
    if (this.heldKeys.size) moving = this.steer(dt) || moving;
    if (this.state.view !== 'walk') this.updateCutaway();
    if (this.styleDirty) this.applyStyles();
    else if (this.hoverDirty) this.applyHover();
    this.updateRange();
    this.updateLines();
    this.camera.updateMatrixWorld();
    this.renderer.render(this.scene, this.camera);
    this.overlay.place();
    this.onFrame();
    this.frameTime = performance.now() - begin;
    this.frames++;
    if (moving) this.invalidate();
    else this.lastTick = 0;
  }

  private applyStyles() {
    this.styleDirty = this.hoverDirty = false;
    this.patterned.value = looksNatural(this.state) ? 1 : 0;
    this.shownHover = this.hover;
    this.batch.apply(this.styler(this.hover));
    const solid = this.state.mode === 'solid';
    this.opaque.castShadow = solid && this.state.view !== 'top';
    this.ground.visible = solid && !gardenShown(this.state, this.model, this.level) && this.level === null && this.state.view === 'orbit';
    this.ground.material.opacity = this.theme === 'dark' ? 0.35 : 0.13;
    const indoors = this.state.view === 'walk' ? 1.14 : 1;
    this.sky.intensity = (this.theme === 'dark' ? 2.2 : 2.95) * indoors;
    this.sun.intensity = this.theme === 'dark' ? 1.8 : 1.6;
    this.ghostMaterial.color.set(accent(this.theme));
    this.placeSun();
    this.updateSection();
    this.renderer.shadowMap.needsUpdate = true;
  }
  private applyHover() {
    this.hoverDirty = false;
    this.batch.apply(this.styler(this.hover));
    this.paintCaps([this.shownHover, this.hover]);
    this.shownHover = this.hover;
  }
  /** Whether anything of this kind is drawn now, whatever switches it on or off. */
  shows(what: (part: Part) => boolean, change: Partial<ViewState> = {}): boolean {
    const style = this.styler(null, change);
    return this.batch.parts.some((p) => {
      if (!what(p)) return false;
      const s = style(p); // around a room everything stays, too faint to count
      return s.visible && Math.max(s.alpha, s.edgeAlpha) > 0.1;
    });
  }
  private styler(hover: string | null, change: Partial<ViewState> = {}) {
    return makeStyler({
      state: { ...this.state, ...change }, model: this.model, theme: this.theme, level: this.level, traced: this.traced, hover, cutaway: this.cutaway, fixed: this.fixed,
      hidden: this.hidden, lit: this.lit, shut: this.shut, overrides: this.overrides, live: this.live, shaded: this.shaded,
    });
  }

  private placeSun() {
    const b = this.visibleBox();
    const centre = new Vector3((b[0] + b[3]) / 2, (b[1] + b[4]) / 2, (b[2] + b[5]) / 2);
    const r = Math.hypot(b[3] - b[0], b[4] - b[1], b[5] - b[2]) / 2 + 0.5;
    this.sun.target.position.copy(centre);
    this.sun.position.copy(centre).add(new Vector3(0.8, -0.62, 1.25).normalize().multiplyScalar(r * 2));
    const cam = this.sun.shadow.camera;
    const reach = this.ground.visible ? r * 1.45 : r;
    cam.left = cam.bottom = -reach;
    cam.right = cam.top = reach;
    cam.near = 0.1;
    cam.far = r * 4;
    cam.updateProjectionMatrix();
  }

  /** Near and far plane around the building; keeps depth precise for the long lens of the top view too. */
  private updateRange() {
    const b = this.visibleBox();
    const centre = new Vector3((b[0] + b[3]) / 2, (b[1] + b[4]) / 2, (b[2] + b[5]) / 2);
    const r = Math.hypot(b[3] - b[0], b[4] - b[1], b[5] - b[2]) / 2 + 3;
    const d = this.camera.position.distanceTo(centre);
    this.camera.near = this.state.view === 'walk' ? 0.05 : Math.max(0.08, d - r);
    this.camera.far = Math.max(d + r * 3, 10);
    this.camera.updateProjectionMatrix();
  }

  /** Far away, one-pixel lines would swallow small shapes: let them fade with the scale of the picture. */
  private updateLines() {
    const distance = this.camera.position.distanceTo(this.controls.target);
    const scale = this.size.y / (2 * distance * Math.tan(MathUtils.degToRad(this.camera.fov / 2)));
    const walk = this.state.view === 'walk';
    this.lineMaterials[0].opacity = walk ? 1 : MathUtils.clamp(scale / 40, 0.28, 1);
    for (const [key, m] of this.capMaterials) if (key.startsWith('lid lines')) m.opacity = this.lineMaterials[0].opacity;
  }

  /** Bounds of all visible parts that carry shape, in scene metres. */
  visibleBox(filter: (p: Part) => boolean = () => true): number[] {
    const b = [Infinity, Infinity, Infinity, -Infinity, -Infinity, -Infinity];
    for (const p of this.batch.parts) {
      if (!p.style.visible || !p.vCount || !filter(p)) continue;
      const lift = p.levels[0] * this.explodeTarget;
      for (let k = 0; k < 3; k++) {
        b[k] = Math.min(b[k], p.box[k] + (k === 2 ? lift : 0));
        b[k + 3] = Math.max(b[k + 3], p.box[k + 3] + (k === 2 ? lift : 0));
      }
    }
    return b[0] === Infinity ? [-5, -5, 0, 5, 5, 3] : b;
  }

  // Coordinates ------------------------------------------------------------------------------------------------------

  toWorld(p: P3, level = 0): Vector3 {
    const o = this.batch.origin;
    return new Vector3((p[0] - o[0]) / 1000, (p[1] - o[1]) / 1000, (p[2] - o[2]) / 1000 + level * this.explode.value);
  }
  toModel(v: Vector3, level = 0): P3 {
    const o = this.batch.origin;
    return [v.x * 1000 + o[0], v.y * 1000 + o[1], (v.z - level * this.explode.value) * 1000 + o[2]];
  }
  toScreen(v: Vector3): { x: number; y: number; front: boolean } {
    const p = v.clone().project(this.camera);
    return { x: ((p.x + 1) / 2) * this.size.x, y: ((1 - p.y) / 2) * this.size.y, front: p.z < 1 && p.z > -1 };
  }

  // Section ----------------------------------------------------------------------------------------------------------

  get sectionPlanes(): Plane[] {
    const { cutZ, cutV } = this.state;
    const planes: Plane[] = [];
    if (cutZ !== null) {
      const base = this.level === null ? 0 : (this.model.geo.storeys.find((s) => this.model.order.get(s.id) === this.level)?.elevation.value ?? 0);
      planes.push({ normal: [0, 0, 1], d: base + cutZ });
    }
    if (cutV) {
      const s = cutV.flip ? -1 : 1;
      planes.push({ normal: cutV.axis === 'x' ? [-s, 0, 0] : [0, -s, 0], d: -s * cutV.at });
    }
    return planes;
  }

  /** Pipes run on through floors: a storey shown alone ends at its own floor and the next one. */
  private get storeyPlanes(): Plane[] {
    if (this.level === null) return [];
    const planes: Plane[] = [];
    const [floor, above] = [this.model.floorOf(this.level), this.model.floorAbove(this.level)];
    if (floor !== null && above !== Infinity) planes.push({ normal: [0, 0, 1], d: above + 4 });
    if (this.level > 0 && floor !== null) planes.push({ normal: [0, 0, -1], d: -this.model.bottomOf(this.level) });
    return planes;
  }

  private updateSection() {
    const planes = this.sectionPlanes;
    const o = this.batch.origin;
    const storey = this.storeyPlanes;
    this.sections.value = planes.length;
    const clip = [...planes, ...storey].map((p) => {
      const d = p.normal[0] * o[0] + p.normal[1] * o[1] + p.normal[2] * o[2];
      return new ThreePlane(new Vector3(-p.normal[0], -p.normal[1], -p.normal[2]), (p.d - d) / 1000);
    });
    const materials: Material[] = [...this.faceMaterials, ...this.lineMaterials, this.ghostMaterial, this.throughMaterial, this.opaque.customDepthMaterial!];
    for (const m of materials) {
      if ((m.clippingPlanes?.length ?? 0) !== clip.length) m.needsUpdate = true;
      m.clippingPlanes = clip;
      m.clipShadows = true;
    }
    for (const c of this.caps.children as ThreeMesh[]) c.geometry.dispose();
    this.caps.clear();
    this.faces = [];

    // Pieces of one colour share their outline: what lies under the mouse for a moment does not count.
    const plain = this.hover === null ? null : this.styler(null);
    const rest = (part: Part) => (plain && part.entity.id === this.hover ? plain(part) : part.style);
    const lift = (part: Part) => part.levels[0] * this.explode.value * 1000;
    const all = [...planes, ...storey];
    const flat = this.state.mode !== 'solid';
    planes.forEach((plane, index) => {
      const shown = this.batch.parts.filter(({ style, role }) => style.visible && (style.alpha >= 0.3 || role === 'void' || flat));
      const others = clip.filter((_, i) => i !== index);
      const faces = this.capMaterial(`section ${flat}`, others, () => new MeshBasicMaterial({ vertexColors: true, side: DoubleSide, transparent: flat }));
      const lines = this.capMaterial('section lines', others, () => new LineBasicMaterial({ vertexColors: true, transparent: true }));
      const edge = [...linear(this.theme === 'dark' ? '#fafafa' : '#18181b'), 0.55];
      this.addCaps({ cuts: cutFaces(shown, plane, lift), plane, others: all.filter((p) => p !== plane), paint: (part, style) => [...this.capColor(part, style), flat ? 0.45 : 1] }, rest, () => edge, faces, lines, 1.5);
    });
    // A wall that runs on into the next storey is cut off there, and looks like every other wall top.
    storey.forEach((plane, index) => {
      const cuts = cutFaces(this.batch.parts.filter((part) => !part.outside && rest(part).visible && rest(part).alpha > 0), plane, lift);
      const paint = (part: Part, { color, alpha }: Style) => [...color.map((c) => c * (part.role === 'wall' || part.role === 'slab' ? CUT_SHADE : 1)), alpha];
      const others = clip.filter((_, i) => i !== planes.length + index);
      for (const solid of [true, false]) {
        const some = cuts.filter(({ part }) => part.style.alpha >= 1 === solid);
        if (!some.length) continue;
        const faces = this.capMaterial(`lid ${solid}`, others, () => new MeshLambertMaterial({ vertexColors: true, side: DoubleSide, transparent: !solid, depthWrite: solid, polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1 }));
        const lines = this.capMaterial('lid lines', others, () => new LineBasicMaterial({ vertexColors: true, transparent: true, depthWrite: false }));
        this.addCaps({ cuts: some, plane, others: all.filter((p) => p !== plane), paint }, rest, ({ edge, edgeAlpha }) => [...edge, edgeAlpha], faces, lines, 0);
      }
    });
    this.paintCaps([this.hover]);
  }
  /** Materials stay when the faces are made anew: a new one would have the graphics card build its program again. */
  private capMaterial<T extends Material>(kind: string, clip: ThreePlane[], make: () => T): T {
    const key = `${kind} ${clip.map((p) => p.normal.toArray().join()).join(' ')}`;
    const m = (this.capMaterials.get(key) as T | undefined) ?? make();
    this.capMaterials.set(key, m);
    m.clippingPlanes = clip;
    return m;
  }
  /** Draws the faces of one cut, each layer a hair in front of the one behind it. `clear` is how far the first lies in front of the plane, in mm. */
  private addCaps(cut: Omit<CutFaces, 'from' | 'colors'>, rest: (part: Part) => Style, edgeOf: (style: Style) => number[], faces: Material, lines: Material, clear: number) {
    const { cuts, plane, paint } = cut;
    const [tris, colors, normals, outline, edgeColors, from]: number[][] = [[], [], [], [], [], []];
    const shapes = new Map<string, { off: number; edge: number[]; rings: P3[][] }>();
    const put = (list: number[], p: P3, off: number) => {
      const v = this.toWorld(p);
      list.push(v.x + (plane.normal[0] * off) / 1000, v.y + (plane.normal[1] * off) / 1000, v.z + (plane.normal[2] * off) / 1000);
    };
    for (const { part, layer, rings } of cuts) {
      const off = clear + layer;
      const color = paint(part, rest(part));
      const key = part.role === 'element' || part.role === 'node' ? part.entity.id : `${layer} ${color.join()}`;
      const shape = shapes.get(key) ?? { off, edge: edgeOf(rest(part)), rings: [] };
      shapes.set(key, shape);
      from.push(colors.length / 4);
      for (const ring of rings) {
        shape.rings.push(ring);
        for (const t of triangulate(ring)) {
          for (const i of t) {
            put(tris, ring[i], off);
            colors.push(...color);
            normals.push(...plane.normal);
          }
        }
      }
    }
    from.push(colors.length / 4);
    for (const { off, edge, rings } of shapes.values()) {
      if (!edge[3]) continue;
      for (const line of mergedOutline(rings, plane.normal)) {
        for (const p of line) {
          put(outline, p, off + 0.5);
          edgeColors.push(...edge);
        }
      }
    }
    const cap = new BufferGeometry();
    cap.setAttribute('position', new BufferAttribute(new Float32Array(tris), 3));
    cap.setAttribute('normal', new BufferAttribute(new Float32Array(normals), 3));
    cap.setAttribute('color', new BufferAttribute(new Float32Array(colors), 4));
    const mesh = new ThreeMesh(cap, faces);
    mesh.receiveShadow = true;
    const frame = new BufferGeometry();
    frame.setAttribute('position', new BufferAttribute(new Float32Array(outline), 3));
    frame.setAttribute('color', new BufferAttribute(new Float32Array(edgeColors), 4));
    const line = new LineSegments(frame, lines);
    line.renderOrder = 3;
    this.caps.add(mesh, line);
    this.faces.push({ ...cut, from, colors: cap.attributes.color as BufferAttribute });
  }
  /** Gives the cut faces of these objects the colour they have now. */
  private paintCaps(ids: (string | null)[]) {
    for (const { cuts, from, colors, paint } of this.faces) {
      cuts.forEach(({ part }, n) => {
        if (!ids.includes(part.entity.id)) return;
        const [r, g, b, a] = paint(part, part.style);
        for (let i = from[n]; i < from[n + 1]; i++) colors.setXYZW(i, r, g, b, a);
        colors.needsUpdate = true;
      });
    }
  }
  /** Where a ray meets a cut face first. The faces are drawn, so they are what somebody points at. */
  private hitCaps(origin: Vector3, direction: Vector3, slot: (part: Part) => { t: number; part: Part | null }, accept: (p: Part) => boolean) {
    const [o, d] = [this.toModel(origin), direction.toArray().map((x) => x * 1000)];
    const along = (n: P3, v: number[]) => n[0] * v[0] + n[1] * v[1] + n[2] * v[2];
    for (const { cuts, plane, others } of this.faces) {
      const t = (plane.d - along(plane.normal, o)) / along(plane.normal, d);
      if (!(t > 1e-3) || t === Infinity) continue;
      const p = o.map((x, k) => x + d[k] * t) as P3;
      if (others.some((q) => along(q.normal, p) > q.d + 0.1)) continue;
      const [u, v] = plane.normal[2] ? [0, 1] : plane.normal[0] ? [1, 2] : [0, 2];
      const hit = cuts.find(({ part, rings }) => accept(part) && rings.some((r) => inRing(r.map((q) => [q[u], q[v]]), p[u], p[v]))); // the front layer comes first
      if (!hit) continue;
      const near = slot(hit.part);
      if (t < near.t + 0.003) [near.t, near.part] = [t, hit.part]; // drawn a hair in front of what lies in the plane
    }
  }
  private capColor(part: Part, style: Style): [number, number, number] {
    if (this.state.color !== 'natural' || part.entity.id === this.state.sel) return style.color;
    const dark = this.theme === 'dark';
    if (part.role === 'void') return linear(dark ? '#5c4d22' : '#f0e2b6');
    if (part.role === 'node') return style.color;
    if (part.role === 'wall' || part.role === 'slab') return linear(dark ? '#e4e4e7' : '#3f3f46');
    if (part.role === 'roof') return linear(dark ? '#a1a1aa' : '#71717a');
    // A member shows what it is made of, if somebody recorded it.
    const material = part.entity.kind === 'element' && isMember(this.model, part.entity.data) ? part.entity.data.props['core.material'] : undefined;
    const token = typeof material === 'string' ? tokenColor(materialColor(this.model, material, ''), this.theme) : null;
    if (token) return token;
    return linear(dark ? '#8b8b94' : '#a1a1aa');
  }

  // Focus: walls in the way ------------------------------------------------------------------------------------------

  private updateCutaway() {
    const { room, view, front, mode } = this.state;
    const open = room !== null && view === 'orbit' && !(front && mode === 'solid');
    const next = open ? wallsInFront(this.model, room, this.camera.position.clone().sub(this.controls.target).normalize().toArray(), this.cutaway) : new Set<string>();
    if (next.size !== this.cutaway.size || [...next].some((id) => !this.cutaway.has(id))) {
      this.cutaway = next;
      this.styleDirty = true;
    }
  }

  // Camera -----------------------------------------------------------------------------------------------------------

  /** Moves the camera so that points (x, y, z, …) fill the free part of the canvas, seen from `direction`. */
  private framePoints(points: ArrayLike<number>, direction: Vector3 | null, animate = true, margin = 1.05) {
    const view = this.state.view;
    const fov = view === 'top' ? FOV.top : FOV.orbit;
    let dir = direction?.clone();
    if (!dir) dir = this.camera.position.clone().sub(this.controls.target);
    if (view === 'top') dir = new Vector3(0, -0.0001, 1);
    if (dir.lengthSq() < 1e-9) dir.set(-0.6, -1, 0.7);
    dir.normalize();
    const right = view === 'top' ? new Vector3(1, 0, 0) : new Vector3(0, 0, 1).cross(dir).normalize();
    const up = dir.clone().cross(right).normalize();
    const { x: w, y: h } = this.size;
    const { left, right: r, top, bottom } = this.insets;
    const tanY = Math.tan(MathUtils.degToRad(fov / 2));
    const freeX = (tanY * (w / h) * Math.max(0.25, (w - left - r) / w)) / margin;
    const freeY = (tanY * Math.max(0.25, (h - top - bottom) / h)) / margin;
    // A point is in the picture when |x - cx| ≤ (distance - depth) · free. The outermost point on each side gives the
    // middle and the smallest distance directly.
    const most = [-Infinity, -Infinity, -Infinity, -Infinity];
    let [near, far] = [-Infinity, Infinity];
    for (let i = 0; i < points.length; i += 3) {
      const [x, y, z] = [points[i], points[i + 1], points[i + 2]];
      const px = x * right.x + y * right.y + z * right.z;
      const py = x * up.x + y * up.y + z * up.z;
      const depth = x * dir.x + y * dir.y + z * dir.z;
      most[0] = Math.max(most[0], px + depth * freeX);
      most[1] = Math.max(most[1], -px + depth * freeX);
      most[2] = Math.max(most[2], py + depth * freeY);
      most[3] = Math.max(most[3], -py + depth * freeY);
      near = Math.max(near, depth);
      far = Math.min(far, depth);
    }
    if (near === -Infinity) return;
    const distance = Math.max((most[0] + most[1]) / (2 * freeX), (most[2] + most[3]) / (2 * freeY), near + 0.3);
    const middle = (near + far) / 2;
    const target = right.clone().multiplyScalar((most[0] - most[1]) / 2).addScaledVector(up, (most[2] - most[3]) / 2).addScaledVector(dir, middle);
    this.flyTo(target, dir.multiplyScalar(distance - middle), fov, animate);
  }
  private frameBox(b: number[], direction: Vector3 | null, animate: boolean, margin: number) {
    this.framePoints(Array.from({ length: 8 }, (_, i) => [b[i & 1 ? 3 : 0], b[i & 2 ? 4 : 1], b[i & 4 ? 5 : 2]]).flat(), direction, animate, margin);
  }
  /** What is left of the visible parts after the section, as points in the scene with the storeys pulled apart. */
  private visiblePoints(filter: (p: Part) => boolean): number[] {
    const out: number[] = [];
    const position = this.batch.faces.attributes.position.array;
    const planes = this.sectionPlanes.map((p) => ({ n: p.normal, d: (p.d - p.normal.reduce((s, k, i) => s + k * this.batch.origin[i], 0)) / 1000 }));
    for (const p of this.batch.parts) {
      if (!p.style.visible || !p.vCount || !filter(p)) continue;
      const lift = p.levels[0] * this.explodeTarget;
      for (let i = p.vStart * 3; i < (p.vStart + p.vCount) * 3; i += 3) {
        const [x, y, z] = [position[i], position[i + 1], position[i + 2] + lift];
        if (planes.some(({ n, d }) => n[0] * x + n[1] * y + n[2] * z > d + 0.01)) continue;
        out.push(x, y, z);
      }
    }
    if (this.explode.value === this.explodeTarget) for (const c of this.caps.children as ThreeMesh[]) for (const v of c.geometry.attributes.position.array) out.push(v);
    return out;
  }

  flyTo(target: Vector3, offset: Vector3, fov: number, animate = true) {
    const from = { offset: this.camera.position.clone().sub(this.controls.target), target: this.controls.target.clone(), fov: this.camera.fov };
    const to = { offset, target, fov };
    if (!animate || this.reducedMotion || from.offset.lengthSq() < 1e-6) {
      this.flight = null;
      this.setCamera(to.target, to.offset, fov);
      this.invalidate();
      return;
    }
    this.flight = { start: performance.now(), duration: 650, from, to };
    this.invalidate();
  }
  private setCamera(target: Vector3, offset: Vector3, fov: number) {
    this.camera.fov = fov;
    this.controls.target.copy(target);
    this.camera.position.copy(target).add(offset);
    this.camera.lookAt(target);
    this.camera.updateProjectionMatrix();
  }
  private fly(now: number): boolean {
    const f = this.flight!;
    const t = MathUtils.clamp((now - f.start) / f.duration, 0, 1);
    const k = 1 - (1 - t) ** 3;
    const tan = (fov: number) => Math.tan(MathUtils.degToRad(fov / 2));
    const fov = MathUtils.lerp(f.from.fov, f.to.fov, k);
    // Interpolate direction and visible size, so a change of lens does not lurch.
    const height = MathUtils.lerp(f.from.offset.length() * tan(f.from.fov), f.to.offset.length() * tan(f.to.fov), k);
    const dir = f.from.offset.clone().normalize().lerp(f.to.offset.clone().normalize(), k);
    if (dir.lengthSq() < 1e-6) dir.set(0.01, 0, 1);
    this.setCamera(f.from.target.clone().lerp(f.to.target, k), dir.normalize().multiplyScalar(height / tan(fov)), fov);
    if (t < 1) return true;
    this.flight = null;
    this.setCamera(f.to.target, f.to.offset, f.to.fov);
    this.onCamera();
    return false;
  }

  /** Automatic view of what the state shows: building, storey or room. */
  home(animate = true) {
    if (this.styleDirty) this.applyStyles();
    const room = this.state.room;
    if (this.state.view === 'walk') return;
    if (room) {
      const box = this.visibleBox((p) => p.entity.id === room && p.role === 'floor');
      const e = this.model.entities.get(room);
      for (const k of [0, 1]) [box[k], box[k + 3]] = [box[k] - 0.25, box[k + 3] + 0.25]; // its walls stand around the floor
      if (e?.kind === 'room') box[5] = box[2] + (e.data.clear_height.max / 1000) * 0.9;
      this.frameBox(box, new Vector3(-0.42, -0.72, 1.0), animate, 1.12);
      return;
    }
    const shape = (p: Part) => p.role !== 'tube' && p.role !== 'node' && p.role !== 'frame' && p.role !== 'glass';
    let direction = this.level === null ? new Vector3(-0.62, -1, 0.52) : new Vector3(-0.35, -0.8, 1.05);
    const { cutV } = this.state;
    if (cutV) {
      // Look at the cut face, a little from the side and from above.
      const [nx, ny] = this.sectionPlanes.at(-1)!.normal;
      direction = new Vector3(nx + ny * 0.32, ny - nx * 0.32, 0.3);
    }
    this.framePoints(this.visiblePoints(shape), direction, animate);
  }
  zoomTo(id: string) {
    const box = this.visibleBox((p) => p.entity.id === id);
    for (let k = 0; k < 3; k++) {
      // Leave surroundings around small things.
      const grow = Math.max(0, 1.6 - (box[k + 3] - box[k])) / 2;
      box[k] -= grow;
      box[k + 3] += grow;
    }
    if (this.state.view === 'walk') return;
    this.frameBox(box, null, true, 1.3);
  }
  get cameraMm(): number[] {
    return [...this.toModel(this.camera.position), ...this.toModel(this.controls.target)];
  }
  setCameraMm(cam: number[]) {
    const p = this.toWorld(cam.slice(0, 3) as P3);
    const t = this.toWorld(cam.slice(3) as P3);
    this.flight = null;
    this.setCamera(t, p.sub(t), this.state.view === 'top' ? FOV.top : this.state.view === 'walk' ? FOV.walk : FOV.orbit);
    this.invalidate();
  }

  applyState(state: ViewState) {
    const [before, alone] = [this.state, this.level];
    this.state = state;
    const heights = this.model.geo.storeys.map((s) => s.height?.value ?? 2800);
    this.explodeTarget = state.explode && state.view !== 'walk' && this.level === null ? (Math.max(...heights, 2000) * 1.1) / 1000 : 0;
    if (state.view === 'walk' && before.view === 'walk' && this.level !== alone) this.startWalk();
    if (state.view !== before.view) {
      const walk = state.view === 'walk';
      this.controls.enabled = !walk;
      this.controls.enableRotate = state.view === 'orbit';
      this.controls.mouseButtons.LEFT = state.view === 'top' ? 2 : 0;
      this.controls.touches.ONE = state.view === 'top' ? 1 : 0;
      if (walk) this.startWalk();
      else if (before.view === 'walk') this.controls.target.copy(this.camera.position).add(this.camera.getWorldDirection(new Vector3()).multiplyScalar(6));
    }
    this.restyle();
  }

  // Walking ----------------------------------------------------------------------------------------------------------

  private yaw = 0;
  private pitch = 0;
  private startWalk() {
    const start = this.model.walkStart(this.state.room, this.state.storey);
    if (!start) return;
    this.flight = null;
    this.walker.stayOn(this.level);
    const { feet, yaw } = this.walker.placeIn(start);
    this.yaw = yaw;
    this.pitch = -0.06;
    this.walkCamera(feet);
  }
  private walkCamera(feet: P3) {
    const dir = new Vector3(Math.cos(this.yaw) * Math.cos(this.pitch), Math.sin(this.yaw) * Math.cos(this.pitch), Math.sin(this.pitch));
    this.setCamera(this.toWorld([feet[0], feet[1], feet[2] + EYE]).add(dir), dir.clone().multiplyScalar(-1), FOV.walk);
  }
  look(dx: number, dy: number) {
    this.yaw += dx * 0.0032;
    this.pitch = MathUtils.clamp(this.pitch + dy * 0.0032, -1.3, 1.3);
    this.walkCamera(this.walker.feet);
    this.invalidate();
  }
  /** Walks to a point on a floor; used by tapping. */
  walkTo(p: P3) {
    const from = this.walker.feet;
    this.walker.feet = p;
    if (this.reducedMotion) this.walkCamera(p);
    else {
      const eye = this.toWorld([p[0], p[1], p[2] + EYE]);
      const dir = this.camera.getWorldDirection(new Vector3());
      this.walkCamera(from);
      this.flight = {
        start: performance.now(), duration: 600,
        from: { offset: dir.clone().negate(), target: this.controls.target.clone(), fov: FOV.walk },
        to: { offset: dir.clone().negate(), target: eye.add(dir), fov: FOV.walk },
      };
    }
    this.invalidate();
  }

  // Keyboard ---------------------------------------------------------------------------------------------------------

  /** Returns true when the key moves the camera. */
  keyDown(e: KeyboardEvent): boolean {
    if (e.ctrlKey || e.metaKey || e.altKey) return false;
    const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    const walk = this.state.view === 'walk';
    const keys = ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', '+', '-', '=', ...(walk ? ['w', 'a', 's', 'd', 'q', 'e'] : [])];
    if (!keys.includes(key)) return false;
    this.heldKeys.add(e.shiftKey && key.startsWith('Arrow') ? `Shift${key}` : key);
    this.flight = null;
    this.invalidate();
    return true;
  }
  keyUp(e: KeyboardEvent | null) {
    if (!this.heldKeys.size) return;
    if (!e || e.key === 'Shift') this.heldKeys.clear();
    else {
      const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
      this.heldKeys.delete(key);
      this.heldKeys.delete(`Shift${key}`);
    }
    this.onCamera();
  }
  private steer(dt: number): boolean {
    const held = (k: string) => (this.heldKeys.has(k) ? 1 : 0);
    if (this.state.view === 'walk') {
      const turn = held('ArrowLeft') + held('q') - held('ArrowRight') - held('e');
      const ahead = held('w') + held('ArrowUp') - held('s') - held('ArrowDown');
      const aside = held('d') - held('a');
      this.yaw += turn * dt * 1.6;
      const speed = 2000 * dt;
      const [c, s] = [Math.cos(this.yaw), Math.sin(this.yaw)];
      this.walker.move((c * ahead + s * aside) * speed, (s * ahead - c * aside) * speed);
      this.walkCamera(this.walker.feet);
      return true;
    }
    const offset = this.camera.position.clone().sub(this.controls.target);
    const right = new Vector3(0, 0, 1).cross(offset).normalize();
    if (this.state.view === 'top') right.set(1, 0, 0);
    const up = offset.clone().cross(right).normalize();
    const reach = offset.length() * Math.tan(MathUtils.degToRad(this.camera.fov / 2));
    const plain = this.state.view === 'top' ? '' : 'Shift';
    const px = held(`${plain}ArrowRight`) - held(`${plain}ArrowLeft`);
    const py = held(`${plain}ArrowUp`) - held(`${plain}ArrowDown`);
    this.controls.target.addScaledVector(right, px * reach * dt * 1.2).addScaledVector(up, py * reach * dt * 1.2);
    if (this.state.view !== 'top') {
      const az = Math.atan2(offset.y, offset.x) + (held('ArrowRight') - held('ArrowLeft')) * dt * 1.4;
      const polar = MathUtils.clamp(Math.acos(offset.z / offset.length()) + (held('ArrowDown') - held('ArrowUp')) * dt, 0.02, Math.PI * 0.95);
      const l = offset.length();
      offset.set(l * Math.sin(polar) * Math.cos(az), l * Math.sin(polar) * Math.sin(az), l * Math.cos(polar));
    }
    offset.multiplyScalar(Math.exp((held('-') - held('+') - held('=')) * dt * 1.5));
    this.setCamera(this.controls.target.clone(), offset, this.camera.fov);
    return true;
  }
  zoomBy(factor: number) {
    const offset = this.camera.position.clone().sub(this.controls.target).multiplyScalar(factor);
    this.setCamera(this.controls.target.clone(), offset, this.camera.fov);
    this.invalidate();
    this.onCamera();
  }

  // Picking ----------------------------------------------------------------------------------------------------------

  /**
   * What lies under a canvas position. Thin pipes and small devices get a tolerance in pixels; faded and transparent
   * things are only hit when nothing solid lies behind them.
   */
  pick(x: number, y: number, tolerance = 7, accept: (p: Part) => boolean = () => true): Hit | null {
    this.camera.updateMatrixWorld();
    this.raycaster.setFromCamera(new Vector2((x / this.size.x) * 2 - 1, 1 - (y / this.size.y) * 2), this.camera);
    const { origin, direction } = this.raycaster.ray;
    const sections = this.sectionPlanes;
    const o = this.batch.origin;
    const cut = [...sections, ...this.storeyPlanes].map((p) => ({ n: new Vector3(...p.normal), d: (p.d - (p.normal[0] * o[0] + p.normal[1] * o[1] + p.normal[2] * o[2])) / 1000 }));
    const near: { t: number; part: Part | null }[] = [{ t: Infinity, part: null }, { t: Infinity, part: null }];
    const seenAt = (t: number, planes: typeof cut) => planes.every((c) => c.n.dot(direction) * t + c.n.dot(origin) <= c.d + 1e-4);
    const outdoors = cut.slice(0, sections.length); // the storey ends only what belongs to the house
    const clearOf = (part: Part) => (t: number) => seenAt(t, part.outside ? outdoors : cut);

    for (const part of this.batch.parts) {
      if (!part.style.visible || !part.vCount || part.below || !accept(part)) continue;
      const slot = near[part.style.seeThrough ? 1 : 0];
      const lift = part.levels[0] * this.explode.value;
      const top = part.levels[part.levels.length - 1] * this.explode.value;
      if (!hitsBox(origin, direction, part.box, lift, top, slot.t)) continue;
      const t = this.hitTriangles(part, origin, direction, slot.t, clearOf(part), lift, top);
      if (t < slot.t) {
        slot.t = t;
        slot.part = part;
      }
    }
    this.hitCaps(origin, direction, (part) => near[part.style.seeThrough ? 1 : 0], accept);
    // Forgive a near miss on thin runs and small devices, but not through solid walls.
    const limit = near[0].t;
    let best: { d: number; t: number; part: Part } | null = null;
    if (tolerance > 0 && !(near[0].part && ['tube', 'node'].includes(near[0].part.role))) {
      for (const part of this.batch.parts) {
        if (!part.style.visible || part.style.alpha < 0.2 || !accept(part) || (part.role !== 'tube' && part.role !== 'node')) continue;
        const level = part.levels[0];
        const line: P3[] = part.line ?? [[((part.box[0] + part.box[3]) / 2) * 1000 + o[0], ((part.box[1] + part.box[4]) / 2) * 1000 + o[1], ((part.box[2] + part.box[5]) / 2) * 1000 + o[2]]];
        for (let i = 0; i < Math.max(1, line.length - 1); i++) {
          const wa = this.toWorld(line[i], part.lineLevels?.[i] ?? level);
          const wb = line[i + 1] ? this.toWorld(line[i + 1], part.lineLevels?.[i + 1] ?? level) : wa;
          const a = this.toScreen(wa);
          const b = this.toScreen(wb);
          if (!a.front || !b.front) continue;
          const len = (b.x - a.x) ** 2 + (b.y - a.y) ** 2;
          const k = len ? MathUtils.clamp(((x - a.x) * (b.x - a.x) + (y - a.y) * (b.y - a.y)) / len, 0, 1) : 0;
          const d = Math.hypot(a.x + (b.x - a.x) * k - x, a.y + (b.y - a.y) * k - y);
          if (d > tolerance || (best && d >= best.d)) continue;
          const t = wa.lerp(wb, k).sub(origin).dot(direction);
          if (t < limit + 0.12 && clearOf(part)(t)) best = { d, t, part };
        }
      }
    }
    const found = best ?? (near[0].part ? { t: near[0].t, part: near[0].part } : near[1].part ? { t: near[1].t, part: near[1].part } : null);
    if (!found) return null;
    const world = origin.clone().addScaledVector(direction, found.t);
    return { entity: found.part.entity, part: found.part, world, point: this.toModel(world, found.part.levels[0]) };
  }

  /** Place on the ground under a canvas position, mm, and how much of the ground one pixel covers there. */
  groundAt(x: number, y: number): { at: P3; pixel: number } | null {
    this.camera.updateMatrixWorld();
    const seen = (px: number, py: number): P3 | null => {
      this.raycaster.setFromCamera(new Vector2((px / this.size.x) * 2 - 1, 1 - (py / this.size.y) * 2), this.camera);
      const { origin, direction } = this.raycaster.ray;
      return seenOnTerrain(this.model.geo.site?.terrain.facets ?? [], this.toModel(origin), direction.toArray());
    };
    const at = seen(x, y);
    if (!at) return null;
    const beside = [seen(x + 1, y), seen(x - 1, y), seen(x, y + 1), seen(x, y - 1)].flatMap((p) => (p ? [Math.hypot(p[0] - at[0], p[1] - at[1])] : []));
    return { at, pixel: Math.max(1, ...beside) };
  }
  /** Shows the surroundings of a place, `radius` mm to each side. */
  showPlace(at: P2, radius: number, animate = true) {
    const z = (this.model.geo.site ? terrainAt(this.model.geo.site, at) : null) ?? 0;
    const [low, high] = [this.toWorld([at[0] - radius, at[1] - radius, z]), this.toWorld([at[0] + radius, at[1] + radius, z])];
    this.frameBox([...low.toArray(), ...high.toArray()], null, animate, 1.05);
  }

  private hitTriangles(part: Part, o: Vector3, d: Vector3, limit: number, visibleAt: (t: number) => boolean, lift: number, top: number): number {
    const { position: p, level } = this.batch;
    const ex = this.explode.value;
    let best = limit;
    for (let v = part.vStart; v < part.vStart + part.vCount; v += 3) {
      const block = part.blocks && (v - part.vStart) / BLOCK;
      if (block !== undefined && Number.isInteger(block) && !hitsBox(o, d, part.blocks![block], lift, top, best)) {
        v += BLOCK - 3;
        continue;
      }
      const i = v * 3;
      const [ax, ay, az] = [p[i], p[i + 1], p[i + 2] + level[v] * ex];
      const [e1x, e1y, e1z] = [p[i + 3] - ax, p[i + 4] - ay, p[i + 5] + level[v + 1] * ex - az];
      const [e2x, e2y, e2z] = [p[i + 6] - ax, p[i + 7] - ay, p[i + 8] + level[v + 2] * ex - az];
      const px = d.y * e2z - d.z * e2y;
      const py = d.z * e2x - d.x * e2z;
      const pz = d.x * e2y - d.y * e2x;
      const det = e1x * px + e1y * py + e1z * pz;
      if (det < 1e-10) continue; // back face or parallel
      const [tx, ty, tz] = [o.x - ax, o.y - ay, o.z - az];
      const u = (tx * px + ty * py + tz * pz) / det;
      if (u < 0 || u > 1) continue;
      const qx = ty * e1z - tz * e1y;
      const qy = tz * e1x - tx * e1z;
      const qz = tx * e1y - ty * e1x;
      const w = (d.x * qx + d.y * qy + d.z * qz) / det;
      if (w < 0 || u + w > 1) continue;
      const t = (e2x * qx + e2y * qy + e2z * qz) / det;
      if (t > 1e-3 && t < best && visibleAt(t)) best = t;
    }
    return best;
  }

  /** Nearest corner of the hit part within `radius` pixels, for measuring. */
  snap(hit: Hit, x: number, y: number, radius = 14): Vector3 | null {
    const { edges } = this.batch;
    const p = edges.attributes.position.array as Float32Array;
    const level = edges.attributes.level.array as Float32Array;
    let best: Vector3 | null = null;
    let least = radius;
    for (const part of this.batch.parts) {
      if (!part.style.visible || !part.eCount || part.style.edgeAlpha < 0.15) continue;
      if (part.entity.id !== hit.entity.id && !part.entity.rooms.some((r) => hit.entity.rooms.includes(r))) continue;
      for (let i = part.eStart; i < part.eStart + part.eCount; i++) {
        const v = new Vector3(p[i * 3], p[i * 3 + 1], p[i * 3 + 2] + level[i] * this.explode.value);
        if (v.distanceTo(hit.world) > 1.2) continue;
        const s = this.toScreen(v);
        const d = Math.hypot(s.x - x, s.y - y);
        if (s.front && d < least) {
          least = d;
          best = v;
        }
      }
    }
    return best;
  }

  /** PNG of the current view. */
  snapshot(): string {
    this.render(performance.now());
    return this.canvas.toDataURL('image/png');
  }
  get info() {
    const { calls, triangles } = this.renderer.info.render;
    return { calls, triangles, frameTime: this.frameTime, frames: this.frames, parts: this.batch.parts.length };
  }
  setBackground(color: string | null) {
    this.scene.background = color ? new Color(color) : null;
  }

  dispose() {
    this.disposed = true;
    cancelAnimationFrame(this.frame);
    this.observer.disconnect();
    this.controls.dispose();
    this.batch.dispose();
    for (const m of this.capMaterials.values()) m.dispose();
    this.overlay.dispose();
    this.renderer.dispose();
  }
  /** Also gives the drawing context back at once: a browser has only a few of them. */
  release() {
    this.dispose();
    this.renderer.forceContextLoss();
  }
}

function hitsBox(o: Vector3, d: Vector3, box: number[], low: number, high: number, limit: number): boolean {
  let t0 = 0;
  let t1 = limit;
  const from = [o.x, o.y, o.z];
  const dir = [d.x, d.y, d.z];
  for (let k = 0; k < 3; k++) {
    const lo = box[k] + (k === 2 ? low : 0) - 0.002;
    const hi = box[k + 3] + (k === 2 ? high : 0) + 0.002;
    if (Math.abs(dir[k]) < 1e-12) {
      if (from[k] < lo || from[k] > hi) return false;
      continue;
    }
    const a = (lo - from[k]) / dir[k];
    const b = (hi - from[k]) / dir[k];
    t0 = Math.max(t0, Math.min(a, b));
    t1 = Math.min(t1, Math.max(a, b));
    if (t0 > t1) return false;
  }
  return true;
}
