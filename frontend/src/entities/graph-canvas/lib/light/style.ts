/**
 * GRAPH-LIGHT-1 (decision 83): which look the 2D graph uses.
 *
 * "classic" keeps the icon renderers; "light" draws notes as sources of
 * light. The value comes from `frontend.graph.style` and can be switched at
 * runtime (tests, a future settings toggle) without reloading the page.
 */
import { graphStyle as configuredStyle } from "$shared/config";
import type { ClusterViewModel } from "./cluster-model";

export type GraphStyle = "classic" | "light";

let activeStyle: GraphStyle = configuredStyle;

export function getGraphStyle(): GraphStyle {
  return activeStyle;
}

export function setGraphStyle(style: GraphStyle): void {
  activeStyle = style;
}

export function isLightStyle(): boolean {
  return activeStyle === "light";
}

/**
 * Per-frame values the light renderers need that the classic call signatures
 * do not carry: the current zoom (to keep lines and captions at a constant
 * on-screen size), the animation clock and the deterministic snapshot flag.
 * `labelBoxes` collects caption rectangles in screen pixels so captions do not
 * overlap within one frame. `captionProbes` is the observational side of the
 * same frame: which captions the renderer considered, where each preferred to
 * sit, and whether collision suppression changed or dropped it. Measurement
 * reads this instead of re-implementing renderer geometry.
 */
export interface LightCaptionProbe {
  id: string;
  text: string;
  priority: number;
  opacity: number;
  /** Preferred right-side collision box in screen pixels, before suppression. */
  preferredBox: [number, number, number, number] | null;
  /** Actually drawn collision box; null when the caption was skipped/unmeasured. */
  finalBox: [number, number, number, number] | null;
  placement: "right" | "left" | "skipped" | "unmeasured";
}

export interface LightFrame {
  k: number;
  time: number;
  stable: boolean;
  labelBoxes: Array<[number, number, number, number]>;
  captionProbes: LightCaptionProbe[];
  /**
   * How far the hover focus has faded in, 0..1. The canvas animates it so the
   * neighbourhood lights up and the rest dims smoothly; callers that do not
   * animate leave it at 1 (instant focus).
   */
  focusMix: number;
  /** Selected note: drawn with a ring and a slow pulse. */
  selectedId: string | null;
  /** Recommendations of the hovered note (decision 81), loaded by the canvas. */
  recommendationsFor: string | null;
  recommendations: ReadonlyArray<{ id: string; score: number }>;
  /**
   * While the graph turns into the list: how much of each note's threads is
   * left, by note id (1 = fully shown). Null outside the morph.
   */
  threadFade: ReadonlyMap<string, number> | null;
  /**
   * Background motion — breathing halos, twinkling stars, the pulse around
   * the selected note. Off under prefers-reduced-motion, in snapshot mode and
   * on large graphs (see lightAmbient).
   */
  ambient: boolean;
  /**
   * P11-4: cluster view-model of the current graph, null when the backend
   * has not produced a partition — the light style then keeps its pre-P11-4
   * type colors and draws no clouds.
   */
  clusterModel: ClusterViewModel | null;
  /**
   * P11-4: zoom normalized by the fit zoom (k/fitK), the unit of the semantic
   * zoom thresholds. Falls back to k before the first fit.
   */
  zoomZ: number;
  /** P11-4: layer toggle — hides clouds and names, never the data. */
  clusterLayerVisible: boolean;
  /**
   * P11-4: simulation stability published by the canvas — while false, node
   * positions move every tick and the cloud geometry is rebuilt; once true,
   * positions freeze and the geometry is reused until the data changes.
   * Distinct from `stable`, which marks the deterministic snapshot mode.
   */
  simulationStable: boolean;
  /**
   * P11-4: the legend filter "only this cluster" — the filtered cluster id
   * and the ids of its member notes. Null means no filtering. The filter
   * hides notes in place (like fog culling); it never touches the data.
   */
  clusterFilterId: string | null;
  clusterFilterIds: ReadonlySet<string> | null;
}

export const lightFrame: LightFrame = {
  k: 1,
  time: 0,
  stable: false,
  labelBoxes: [],
  captionProbes: [],
  focusMix: 1,
  selectedId: null,
  recommendationsFor: null,
  recommendations: [],
  threadFade: null,
  ambient: true,
  clusterModel: null,
  zoomZ: 1,
  clusterLayerVisible: true,
  simulationStable: false,
  clusterFilterId: null,
  clusterFilterIds: null,
};

/** P11-4: publish the legend filter — or null to show every cluster again. */
export function setLightClusterFilter(
  filterId: string | null,
  memberIds: ReadonlySet<string> | null
): void {
  lightFrame.clusterFilterId = filterId;
  lightFrame.clusterFilterIds = filterId ? memberIds : null;
}

/** P11-4: whether the legend filter lets this node participate in the frame.
 * The filter is a view concern, so every consumer — drawing, hit-testing,
 * dragging and recommendations — must use the same predicate. */
export function lightClusterFilterAllowsNode(id: string): boolean {
  return !isLightStyle() || !lightFrame.clusterFilterIds || lightFrame.clusterFilterIds.has(id);
}

/** P11-4: a cluster-filtered graph shows only intra-cluster links. This is
 * intentionally stricter than fog culling, where one visible end is enough. */
export function lightClusterFilterAllowsLink(sourceId: string, targetId: string): boolean {
  return lightClusterFilterAllowsNode(sourceId) && lightClusterFilterAllowsNode(targetId);
}

/** P11-4: publish the simulation stability for the cloud geometry cache. */
export function setLightSimulationStable(stable: boolean): void {
  lightFrame.simulationStable = stable;
}

/** P11-4: publish the cluster view-model of the current graph. Null restores
 * the pre-P11-4 type colors; passing a model does not mutate the data. */
export function setLightClusterModel(model: LightFrame["clusterModel"]): void {
  lightFrame.clusterModel = model;
}

/** P11-4: publish the normalized zoom for the semantic zoom curves. */
export function setLightZoomZ(z: number): void {
  lightFrame.zoomZ = z > 0 && Number.isFinite(z) ? z : 1;
}

/** P11-4: the layer toggle hides clouds and names only — never the data. */
export function setLightClusterLayerVisible(visible: boolean): void {
  lightFrame.clusterLayerVisible = visible;
}

export function setLightThreadFade(fade: ReadonlyMap<string, number> | null): void {
  lightFrame.threadFade = fade;
}

export function setLightSelection(id: string | null): void {
  lightFrame.selectedId = id;
}

export function setLightRecommendations(
  forId: string | null,
  items: ReadonlyArray<{ id: string; score: number }>
): void {
  lightFrame.recommendationsFor = forId;
  lightFrame.recommendations = items;
}

export function setLightAmbient(on: boolean): void {
  lightFrame.ambient = on;
}

/**
 * Whether background motion runs: not when the system asks to reduce motion,
 * not in snapshot mode, and not on graphs larger than the configured limit
 * (`frontend.graph.ambient_max_nodes`), where every frame costs too much.
 */
export function lightAmbient(options: {
  reducedMotion: boolean;
  snapshot: boolean;
  nodeCount: number;
  maxNodes: number;
}): boolean {
  return !options.reducedMotion && !options.snapshot && options.nodeCount <= options.maxNodes;
}

/** P11-4/F2: both hover and selection count as focus sources. Selection must
 * keep the clouds dimmed after the pointer leaves; hover alone may fade out. */
export function lightFocusTarget(
  hoveredId: string | null | undefined,
  selectedId: string | null | undefined
): 0 | 1 {
  return hoveredId || selectedId ? 1 : 0;
}

export function setLightFocusMix(mix: number): void {
  lightFrame.focusMix = Math.min(1, Math.max(0, mix));
}

export function beginLightFrame(k: number, time: number, stable: boolean): void {
  lightFrame.k = k > 0 && Number.isFinite(k) ? k : 1;
  lightFrame.time = time;
  lightFrame.stable = stable;
  lightFrame.labelBoxes.length = 0;
  lightFrame.captionProbes.length = 0;
}
