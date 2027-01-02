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

function makeScaleFixture() {
  // Same shape as the criterion-9 storage fixture in
  // scripts/testing/measure-p11-4-scale.mjs: ten semantic blobs of 100 notes,
  // ten measured clusters/subclusters and two ring links per note (2000 total).
  const themes = [
    "astrophysics",
    "cooking",
    "databases",
    "music",
    "gardening",
    "topology",
    "carpentry",
    "linguistics",
    "cycling",
    "architecture",
  ];
  const rand = seededRand(920257);
  const nodes: SimulationNode[] = [];
  const links: SimulationLink[] = [];
  for (let c = 0; c < themes.length; c++) {
    const centerAngle = (2 * Math.PI * c) / themes.length;
    const centerX = 800 + Math.cos(centerAngle) * 560;
    const centerY = 450 + Math.sin(centerAngle) * 300;
    for (let j = 0; j < 100; j++) {
      const localAngle = rand() * 2 * Math.PI;
      const radius = 35 + rand() * 95;
      const id = `scale-${c}-${j}`;
      nodes.push({
        id,
        title: `P11-4 scale ${themes[c]} ${j}`,
        type: "star",
        x: centerX + Math.cos(localAngle) * radius,
        y: centerY + Math.sin(localAngle) * radius,
        cluster_id: `scale-cl-${c}`,
        subcluster_id: `scale-sub-${c}`,
      });
      for (const [offset, weight] of [
        [1, 0.8],
        [2, 0.6],
      ] as const) {
        links.push({
          source: id,
          target: `scale-${c}-${(j + offset) % 100}`,
          weight,
          link_type: "related",
        });
      }
    }
  }
  const model = buildClusterViewModel(
    themes.map((theme, c) => ({
      id: `scale-cl-${c}`,
      name: `${theme} · ${theme} method`,
      color: "#4cc9f0",
      size: 100,
    })),
    themes.map((theme, c) => ({
      id: `scale-sub-${c}`,
      parent_id: `scale-cl-${c}`,
      name: `${theme} method`,
      color: "#89d4f5",
      size: 100,
    }))
  );
  return { nodes, links, model };
}

function runBench(
  nodes: SimulationNode[],
  links: SimulationLink[],
  model: ReturnType<typeof buildClusterViewModel> | null,
  frames = 60,
  stable = true
): number {
  const initialStyle = getGraphStyle();
  setGraphStyle("light");
  resetClusterGeometryCache();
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

function bench(
  nodeCount: number,
  clusterCount: number,
  withClusters: boolean,
  frames = 60,
  stable = true
): number {
  const nodes = makeClusteredNodes(nodeCount, clusterCount);
  const links = makeLinks(nodes);
  const model = withClusters ? makeModel(clusterCount) : null;
  return runBench(nodes, links, model, frames, stable);
}

function benchScaleFixture(withClusters: boolean, frames = 60, stable = true): number {
  const fixture = makeScaleFixture();
  return runBench(
    fixture.nodes,
    fixture.links,
    withClusters ? fixture.model : null,
    frames,
    stable
  );
}

function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
}

function measureScaleFixturePair(frames = 40, repetitions = 3) {
  // Alternate measurement order and take medians: a fixed without→with order
  // can confuse JIT/cache warm-up with the cost of the cluster layer itself.
  const without: number[] = [];
  const withClusters: number[] = [];
  for (let repetition = 0; repetition < repetitions; repetition++) {
    if (repetition % 2 === 0) {
      without.push(benchScaleFixture(false, frames));
      withClusters.push(benchScaleFixture(true, frames));
    } else {
      withClusters.push(benchScaleFixture(true, frames));
      without.push(benchScaleFixture(false, frames));
    }
  }
  return { without: median(without), withClusters: median(withClusters) };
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
      if (count === 500) {
        expect(stableC - without).toBeLessThan(without * 0.5);
      }
    }

    const scaleStablePair = measureScaleFixturePair();
    const scaleUnstable = benchScaleFixture(true, 60, false);
    rows.push(
      `1000 scale fixture: without=${scaleStablePair.without.toFixed(2)}ms with-stable=${scaleStablePair.withClusters.toFixed(2)}ms with-unstable=${scaleUnstable.toFixed(2)}ms overhead-stable=${(scaleStablePair.withClusters - scaleStablePair.without).toFixed(2)}ms`
    );
    console.log("[P11-4 cluster render cost]\n" + rows.join("\n"));
    // Sanity bound: the layer must not multiply the frame cost in the steady
    // (stable) state, which is the dominant one. Mock instrumentation inflates
    // both sides of the ratio roughly equally, so the ratio is the signal.
    expect(scaleStablePair.withClusters - scaleStablePair.without).toBeLessThan(
      scaleStablePair.without * 0.5
    );
  }, 120000);
});
