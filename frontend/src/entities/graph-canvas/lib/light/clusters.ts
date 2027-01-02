/**
 * P11-4: cluster layer of the light style (decision 79, mockup
 * docs/product/mockups/graph-p11-4.html).
 *
 * The view-model is deliberately independent of the API shape: hex colors
 * arrive parsed, ids are plain strings, lookup is by Map. Geometry and zoom
 * math are pure functions so tests can pin the semantics without a canvas.
 */
import type { SimulationNode } from "../types";
import { hexToRgb, lightTypeColor, mixRgb, rgba, WHITE, type Rgb } from "./palette";
import { lightFrame } from "./style";
import type { ClusterViewEntry, ClusterViewModel } from "./cluster-model";

export type { ClusterViewEntry, ClusterViewModel } from "./cluster-model";

interface ApiClusterMetadata {
  id: string;
  parent_id?: string;
  name?: string;
  color?: string;
  size?: number;
}

const FALLBACK_CLUSTER_RGB: Rgb = [140, 150, 170];

function toEntry(meta: ApiClusterMetadata): ClusterViewEntry | null {
  if (!meta || typeof meta.id !== "string" || meta.id === "") return null;
  let rgb = FALLBACK_CLUSTER_RGB;
  if (typeof meta.color === "string" && /^#[0-9a-fA-F]{6}$/.test(meta.color)) {
    rgb = hexToRgb(meta.color);
  }
  return {
    id: meta.id,
    parentId: typeof meta.parent_id === "string" && meta.parent_id !== "" ? meta.parent_id : null,
    name: typeof meta.name === "string" ? meta.name : "",
    rgb,
    size: typeof meta.size === "number" ? meta.size : 0,
  };
}

/** Build the view-model from API-shaped metadata lists. Empty/invalid input
 * yields an empty model, which every consumer must treat as "no clusters":
 * the light style then keeps its pre-P11-4 type colors and draws no clouds. */
export function buildClusterViewModel(
  clusters: ApiClusterMetadata[] | undefined | null,
  subclusters: ApiClusterMetadata[] | undefined | null
): ClusterViewModel {
  const clusterMap = new Map<string, ClusterViewEntry>();
  const subclusterMap = new Map<string, ClusterViewEntry>();
  for (const meta of clusters ?? []) {
    const entry = toEntry(meta);
    if (entry) clusterMap.set(entry.id, entry);
  }
  for (const meta of subclusters ?? []) {
    const entry = toEntry(meta);
    if (entry) subclusterMap.set(entry.id, entry);
  }
  return { clusters: clusterMap, subclusters: subclusterMap };
}

export function clusterModelEmpty(vm: ClusterViewModel | null | undefined): boolean {
  return !vm || vm.clusters.size === 0;
}

/**
 * The color a node takes in the light style when clusters exist: the color of
 * its cluster. Subclusters tint clouds and areas, not the node itself.
 * Returns null when the node has no cluster or the id is unknown — the caller
 * then keeps the pre-P11-4 type color.
 */
export function clusterColorOfNode(
  node: SimulationNode,
  vm: ClusterViewModel | null | undefined
): Rgb | null {
  if (!vm || !node.cluster_id) return null;
  return vm.clusters.get(node.cluster_id)?.rgb ?? null;
}

/**
 * The single color resolver of the light style (P11-4 F1): a clustered node
 * takes the color of its cluster; without cluster data the pre-P11-4 type
 * family color applies — no visual jump before the pipeline produces a
 * partition. Node light, captions, thread endpoints and the far-zoom dot all
 * read their color here, so one meaning keeps one color carrier.
 */
export function lightNodeColor(
  node: { type?: string; cluster_id?: string },
  vm: ClusterViewModel | null | undefined
): Rgb {
  return clusterColorOfNode(node as SimulationNode, vm) ?? lightTypeColor(node.type);
}

export function clamp01(v: number): number {
  return Math.min(1, Math.max(0, v));
}

export function clamp(v: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, v));
}

/**
 * Cloud strength by normalized zoom z = k/fitK (mockup curve): full through
 * the far and middle planes, dissolving to a faint remainder as the user
 * zooms close — "вблизи области едва видны", never a hard disappearance.
 */
export function cloudStrength(z: number, dissolveZ: number): number {
  if (!(z > 0) || !(dissolveZ > 0)) return 1;
  const fadeStart = dissolveZ * 0.31; // mockup: fade runs z 1.0 -> 3.2 at dissolve 3.2
  return clamp((dissolveZ - z) / (dissolveZ - fadeStart), 0.12, 1);
}

/** Cluster names fill the far plane and are gone before the middle one. */
export function clusterNameAlpha(z: number, farBelowZ: number): number {
  const width = farBelowZ * 0.24; // mockup transition width ~0.26 at 1.1
  return clamp01((farBelowZ - z) / width);
}

/** Subcluster names live in a bell window across the middle plane. */
export function subclusterNameAlpha(z: number, aboveZ: number, belowZ: number): number {
  const inWidth = aboveZ * 0.29; // mockup: fades in over ~0.28 at 0.98
  const outWidth = belowZ * 0.21; // mockup: fades out over ~0.38 at 1.82
  return clamp01((z - aboveZ) / inWidth) * clamp01((belowZ - z) / outWidth);
}

/** Geometry of one cluster or subcluster in world coordinates. */
export interface ClusterGeometry {
  cx: number;
  cy: number;
  /** Top edge (smallest world y) — names anchor above it. */
  top: number;
  members: number;
  /** Mean member distance from the centroid — cloud radius calibration. */
  spread: number;
}

/**
 * Per-frame geometry: centroids, top edges and spreads of every cluster and
 * subcluster. Nodes are the single source of membership, so the geometry
 * follows filtering and delta updates without a second source of truth.
 */
export function computeClusterGeometry(
  nodes: SimulationNode[],
  vm: ClusterViewModel
): { clusters: Map<string, ClusterGeometry>; subclusters: Map<string, ClusterGeometry> } {
  interface Acc {
    sx: number;
    sy: number;
    n: number;
  }
  const acc = new Map<string, Acc>();
  const ensure = (key: string): Acc => {
    let entry = acc.get(key);
    if (!entry) {
      entry = { sx: 0, sy: 0, n: 0 };
      acc.set(key, entry);
    }
    return entry;
  };
  for (const node of nodes) {
    if (node.x == null || node.y == null || !node.cluster_id) continue;
    if (!vm.clusters.has(node.cluster_id)) continue;
    const c = ensure("c:" + node.cluster_id);
    c.sx += node.x;
    c.sy += node.y;
    c.n++;
    if (node.subcluster_id && vm.subclusters.has(node.subcluster_id)) {
      const s = ensure("s:" + node.subcluster_id);
      s.sx += node.x;
      s.sy += node.y;
      s.n++;
    }
  }

  const finalize = (prefix: string): Map<string, ClusterGeometry> => {
    const out = new Map<string, ClusterGeometry>();
    const centroids = new Map<string, [number, number]>();
    for (const [key, entry] of acc) {
      if (!key.startsWith(prefix) || entry.n === 0) continue;
      centroids.set(key, [entry.sx / entry.n, entry.sy / entry.n]);
    }
    const spreadAcc = new Map<string, { sum: number; n: number; top: number }>();
    for (const node of nodes) {
      if (node.x == null || node.y == null || !node.cluster_id) continue;
      const keys: string[] = [];
      if (prefix === "c:" && vm.clusters.has(node.cluster_id)) keys.push("c:" + node.cluster_id);
      if (prefix === "s:" && node.subcluster_id && vm.subclusters.has(node.subcluster_id)) {
        keys.push("s:" + node.subcluster_id);
      }
      for (const key of keys) {
        const centroid = centroids.get(key);
        if (!centroid) continue;
        let entry = spreadAcc.get(key);
        if (!entry) {
          entry = { sum: 0, n: 0, top: Infinity };
          spreadAcc.set(key, entry);
        }
        entry.sum += Math.hypot(node.x - centroid[0], node.y - centroid[1]);
        entry.n++;
        entry.top = Math.min(entry.top, node.y);
      }
    }
    for (const [key, [cx, cy]] of centroids) {
      const spreadEntry = spreadAcc.get(key);
      const n = spreadEntry?.n ?? 0;
      out.set(key.slice(2), {
        cx,
        cy,
        top: spreadEntry?.top ?? cy,
        members: n,
        spread: n > 0 ? (spreadEntry?.sum ?? 0) / n : 0,
      });
    }
    return out;
  };

  return { clusters: finalize("c:"), subclusters: finalize("s:") };
}

interface GeometryCache {
  nodes: SimulationNode[];
  vm: ClusterViewModel;
  result: { clusters: Map<string, ClusterGeometry>; subclusters: Map<string, ClusterGeometry> };
}
let stableGeometryCache: GeometryCache | null = null;

/**
 * P11-4 F2: geometry must not be recomputed every frame without need. While
 * the simulation is unstable positions move every tick, so the geometry is
 * rebuilt; once stable, positions freeze and the same inputs yield the same
 * geometry — reuse it until the node array or the view-model object changes
 * (delta application and reloads produce fresh arrays/models).
 */
export function clusterGeometryForFrame(
  nodes: SimulationNode[],
  vm: ClusterViewModel,
  stable: boolean
): { clusters: Map<string, ClusterGeometry>; subclusters: Map<string, ClusterGeometry> } {
  if (
    stable &&
    stableGeometryCache &&
    stableGeometryCache.nodes === nodes &&
    stableGeometryCache.vm === vm
  ) {
    return stableGeometryCache.result;
  }
  const result = computeClusterGeometry(nodes, vm);
  if (stable) {
    stableGeometryCache = { nodes, vm, result };
  } else {
    stableGeometryCache = null;
  }
  return result;
}

/** Test hook: drop the memoized geometry so cases do not leak into each other. */
export function resetClusterGeometryCache(): void {
  stableGeometryCache = null;
}

export interface ClusterLayerConfig {
  /** z where clouds reach their faint remainder (mockup 3.2). */
  cloudDissolveZ: number;
  /** z below which cluster names show (mockup 1.1). */
  clusterNamesBelowZ: number;
  /** z window of subcluster names (mockup 0.98..1.82). */
  subclusterNamesAboveZ: number;
  subclusterNamesBelowZ: number;
  /** Per-node cloud alpha at full strength (mockup 0.04). */
  cloudBaseAlpha: number;
}

export const DEFAULT_CLUSTER_LAYER_CONFIG: ClusterLayerConfig = {
  cloudDissolveZ: 3.2,
  clusterNamesBelowZ: 1.1,
  subclusterNamesAboveZ: 0.98,
  subclusterNamesBelowZ: 1.82,
  cloudBaseAlpha: 0.04,
};

/** Importance factor of the mockup: broader lights carry broader clouds. */
function cloudRadiusFactor(type: string | undefined): number {
  if (type === "galaxy") return 1.9;
  if (type === "star") return 1.35;
  return 1;
}

/**
 * Draw the soft cluster clouds: one low-alpha radial gradient per node in its
 * cluster's color, additively merging into an organic cloud. World space —
 * the caller has applied the pan/zoom transform. Colors drift from cluster
 * hue toward subcluster hue as z crosses into the middle plane.
 */
export function drawClusterClouds(
  ctx: CanvasRenderingContext2D,
  nodes: SimulationNode[],
  vm: ClusterViewModel,
  z: number,
  cfg: ClusterLayerConfig,
  options: {
    k: number;
    focusDimming: number;
    layerVisible: boolean;
    visibleNodeIds?: Set<string>;
  }
): void {
  if (!options.layerVisible || clusterModelEmpty(vm)) return;
  const strength = cloudStrength(z, cfg.cloudDissolveZ) * options.focusDimming;
  if (strength <= 0.01) return;

  const subMix = clamp01((z - cfg.subclusterNamesAboveZ) / 0.35);
  const k = options.k > 0 ? options.k : 1;
  // World-space radius mirroring the mockup's min(62*k, 240) screen cap.
  const base = Math.min(62, 240 / k);
  const a = cfg.cloudBaseAlpha * strength;

  // Distinct hues are bounded by clusters x subclusters, not by nodes: at a
  // thousand nodes a handful of colors repeats hundreds of times, so the mix
  // math and the rgba strings are built once per hue per frame instead of
  // once per node per frame.
  interface Stops {
    center: string;
    mid: string;
    edge: string;
  }
  const stopsCache = new Map<string, Stops>();
  const stopsFor = (clusterId: string, subId: string | undefined, clusterRgb: Rgb): Stops => {
    const key = subId ? `${clusterId}/${subId}` : clusterId;
    const cached = stopsCache.get(key);
    if (cached) return cached;
    let hue = clusterRgb;
    if (subId) {
      const sub = vm.subclusters.get(subId);
      if (sub) hue = mixRgb(clusterRgb, sub.rgb, subMix);
    }
    const stops: Stops = {
      center: rgba(hue, a),
      mid: rgba(hue, a * 0.45),
      edge: rgba(hue, 0),
    };
    stopsCache.set(key, stops);
    return stops;
  };

  ctx.save();
  ctx.globalCompositeOperation = "lighter";
  for (const node of nodes) {
    if (node.x == null || node.y == null || !node.cluster_id) continue;
    const cluster = vm.clusters.get(node.cluster_id);
    if (!cluster) continue;
    if (options.visibleNodeIds && !options.visibleNodeIds.has(node.id)) continue;
    const stops = stopsFor(node.cluster_id, node.subcluster_id, cluster.rgb);
    const w = base * cloudRadiusFactor(node.type);
    const g = ctx.createRadialGradient(node.x, node.y, 0, node.x, node.y, w);
    g.addColorStop(0, stops.center);
    g.addColorStop(0.55, stops.mid);
    g.addColorStop(1, stops.edge);
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(node.x, node.y, w, 0, Math.PI * 2);
    ctx.fill();
  }
  ctx.restore();
}

/**
 * Draw cluster names (far plane) and subcluster names (middle window).
 * Screen-constant font size, anchored above each area's top edge; subcluster
 * names skip positions that would collide.
 */
export function drawClusterNames(
  ctx: CanvasRenderingContext2D,
  geometry: { clusters: Map<string, ClusterGeometry>; subclusters: Map<string, ClusterGeometry> },
  vm: ClusterViewModel,
  z: number,
  cfg: ClusterLayerConfig,
  options: {
    k: number;
    focusDimming: number;
    layerVisible: boolean;
    /** Legend filter: only this cluster's names draw (mockup behavior). */
    filterId?: string | null;
  }
): void {
  if (!options.layerVisible || clusterModelEmpty(vm)) return;
  const k = options.k > 0 ? options.k : 1;
  const dim = options.focusDimming;
  const filterId = options.filterId ?? null;

  ctx.save();
  ctx.textAlign = "center";
  ctx.textBaseline = "bottom";

  // Collision boxes live in screen pixels, as they do for note captions.
  // The drawing itself is in world coordinates under the pan/zoom transform;
  // measureText widths are world units because the font size is divided by k.
  const m = typeof ctx.getTransform === "function" ? ctx.getTransform() : undefined;
  const toScreen = (wx: number, wy: number): [number, number] =>
    m ? [m.a * wx + m.c * wy + m.e, m.b * wx + m.d * wy + m.f] : [wx, wy];
  const textBox = (
    cx: number,
    baselineY: number,
    widthWorld: number,
    fontPx: number
  ): [number, number, number, number] => {
    const [sx, sy] = toScreen(cx, baselineY);
    const scale = m ? Math.hypot(m.a, m.b) || 1 : k;
    const widthPx = widthWorld * scale;
    return [sx - widthPx / 2 - 3, sy - fontPx - 3, widthPx + 6, fontPx + 6];
  };
  const hitsPlaced = (box: [number, number, number, number]) =>
    lightFrame.labelBoxes.some(
      ([x, y, w, h]) =>
        box[0] < x + w && box[0] + box[2] > x && box[1] < y + h && box[1] + box[3] > y
    );
  const placeBox = (box: [number, number, number, number]) => {
    lightFrame.labelBoxes.push(box);
  };

  const clusterAlpha = clusterNameAlpha(z, cfg.clusterNamesBelowZ) * 0.85 * dim;
  if (clusterAlpha > 0.01) {
    ctx.font = `500 ${12 / k}px "Segoe UI", Inter, system-ui, sans-serif`;
    const ordered = [...geometry.clusters.entries()].sort(([a], [b]) => (a < b ? -1 : 1));
    for (const [id, geo] of ordered) {
      if (filterId !== null && id !== filterId) continue;
      const entry = vm.clusters.get(id);
      if (!entry || entry.name === "" || geo.members === 0) continue;
      const y = geo.top - 18 / k;
      const box = textBox(geo.cx, y, ctx.measureText(entry.name).width, 12);
      if (hitsPlaced(box)) continue;
      placeBox(box);
      ctx.fillStyle = rgba(mixRgb(entry.rgb, WHITE, 0.3), clusterAlpha);
      ctx.fillText(entry.name, geo.cx, y);
    }
  }

  const subAlpha =
    subclusterNameAlpha(z, cfg.subclusterNamesAboveZ, cfg.subclusterNamesBelowZ) * 0.8 * dim;
  if (subAlpha > 0.01) {
    ctx.font = `500 ${10.5 / k}px "Segoe UI", Inter, system-ui, sans-serif`;
    const ordered = [...geometry.subclusters.entries()].sort(([a], [b]) => (a < b ? -1 : 1));
    for (const [id, geo] of ordered) {
      const entry = vm.subclusters.get(id);
      if (!entry || entry.name === "" || geo.members === 0) continue;
      if (filterId !== null && entry.parentId !== filterId) continue;
      const tw = ctx.measureText(entry.name).width;
      const baseY = geo.top - 14 / k;
      for (const dy of [0, -18 / k, 18 / k, -36 / k, 36 / k]) {
        const y = baseY + dy;
        const box = textBox(geo.cx, y, tw, 10.5);
        if (!hitsPlaced(box)) {
          placeBox(box);
          ctx.fillStyle = rgba(mixRgb(entry.rgb, WHITE, 0.42), subAlpha);
          ctx.fillText(entry.name, geo.cx, y);
          break;
        }
      }
    }
  }
  ctx.restore();
}
