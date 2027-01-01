/**
 * P11-4 F5: cluster layer render cost inside draw(), synthetic.
 * Measures the JS-side orchestration overhead the layer adds per frame at
 * realistic graph sizes; rasterization cost is measured on the stand (e2e).
 * Two states are measured apart: stable (the dominant one — a settled graph
 * redraws cached geometry) and unstable (layout in motion).
 */
import { afterEach, describe, expect, it } from "vitest";
import { draw } from "../renderer";
/**
 * Lightweight non-recording canvas stub. The shared assertion mock accumulates
 * every call for later inspection — at a thousand nodes over hundreds of
 * frames that is a memory bound, not a measurement. The bench only needs the
 * methods to exist; nothing here is asserted on.
 */
function createBenchCanvasContext(): CanvasRenderingContext2D {
  const gradient = { addColorStop: () => undefined };
  const target: Record<string, unknown> = {
    canvas: { width: 1600, height: 900 },
    createRadialGradient: () => gradient,
    createLinearGradient: () => gradient,
    measureText: () => ({ width: 10 }),
    getLineDash: () => [],
  };
  return new Proxy(target, {
    get(obj, prop) {
      if (prop in obj) return obj[prop as string];
      return () => undefined;
    },
    set(obj, prop, value) {
      obj[prop as string] = value;
      return true;
    },
  }) as unknown as CanvasRenderingContext2D;
}
import type { SimulationNode, SimulationLink } from "../types";
import {
  getGraphStyle,
  setGraphStyle,
  setLightClusterModel,
  setLightSimulationStable,
  setLightZoomZ,
} from "./style";
import { buildClusterViewModel, resetClusterGeometryCache } from "./clusters";

function seededRand(seed: number) {
  let s = seed;
  return () => {
    s = (s * 1103515245 + 12345) % 2147483648;
    return s / 2147483648;
  };
}

function makeClusteredNodes(count: number, clusterCount: number): SimulationNode[] {
  const rand = seededRand(42);
  return Array.from({ length: count }, (_, i) => ({
    id: `node-${i}`,
    title: `Note ${i}`,
    type: ["star", "planet", "moon"][i % 3],
    x: rand() * 2000,
    y: rand() * 1200,
    cluster_id: `cl-${i % clusterCount}`,
    subcluster_id: `sub-${i % (clusterCount * 2)}`,
  }));
}

function makeLinks(nodes: SimulationNode[]): SimulationLink[] {
  return nodes.map((n, i) => ({
    source: n.id,
    target: nodes[(i + 1) % nodes.length].id,
    weight: 0.5,
    link_type: "related",
  }));
}

function makeModel(clusterCount: number) {
  const clusters = Array.from({ length: clusterCount }, (_, i) => ({
    id: `cl-${i}`,
    name: `Cluster ${i}`,
    color: "#4cc9f0",
    size: 10,
  }));
  const subclusters = Array.from({ length: clusterCount * 2 }, (_, i) => ({
    id: `sub-${i}`,
    parent_id: `cl-${Math.floor(i / 2)}`,
    name: `Sub ${i}`,
    color: "#89d4f5",
    size: 5,
  }));
  return buildClusterViewModel(clusters, subclusters);
}

function bench(
  nodeCount: number,
  clusterCount: number,
  withClusters: boolean,
  frames = 60,
  stable = true
): number {
  const initialStyle = getGraphStyle();
  setGraphStyle("light");
  resetClusterGeometryCache();
  const nodes = makeClusteredNodes(nodeCount, clusterCount);
  const links = makeLinks(nodes);
  const model = withClusters ? makeModel(clusterCount) : null;
  setLightClusterModel(model);
  setLightZoomZ(1.2);
  setLightSimulationStable(stable);
  const ctx = createBenchCanvasContext();
  const angles = new Map(nodes.map((n) => [n.id, 0]));
  const transform = { x: 0, y: 0, k: 1 };
  draw(ctx, 1600, 900, links, nodes, angles, transform);
  const start = performance.now();
  for (let i = 0; i < frames; i++) {
    draw(ctx, 1600, 900, links, nodes, angles, transform);
  }
  const ms = (performance.now() - start) / frames;
  setLightClusterModel(null);
  setLightSimulationStable(false);
  setGraphStyle(initialStyle);
  resetClusterGeometryCache();
  return ms;
}

afterEach(() => {
  setLightClusterModel(null);
  setLightSimulationStable(false);
  resetClusterGeometryCache();
});

describe("cluster layer render cost", () => {
  it("reports per-frame cost with and without the layer at realistic sizes", () => {
    const rows: string[] = [];
    for (const count of [200, 500, 1000]) {
      const without = bench(count, 5, false);
      const stableC = bench(count, 5, true);
      const unstableC = bench(count, 5, true, 60, false);
      rows.push(
        `${count} nodes: without=${without.toFixed(2)}ms with-stable=${stableC.toFixed(2)}ms with-unstable=${unstableC.toFixed(2)}ms overhead-stable=${(stableC - without).toFixed(2)}ms`
      );
    }
    console.log("[P11-4 cluster render cost]\n" + rows.join("\n"));
    // Sanity bound: the layer must not multiply the frame cost in the steady
    // (stable) state, which is the dominant one. Mock instrumentation inflates
    // both sides of the ratio roughly equally, so the ratio is the signal.
    const overhead500 = bench(500, 5, true) - bench(500, 5, false);
    const base500 = bench(500, 5, false);
    expect(overhead500).toBeLessThan(base500 * 0.5);
  }, 120000);
});
