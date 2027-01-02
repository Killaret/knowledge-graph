/**
 * P11-4 F5: rendering evidence of the cluster layer — clouds, names,
 * semantic zoom planes, focus dimming, filter behavior and the no-cluster
 * regression guard. Mutations of the real path must redden these tests.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMockCanvasContext } from "../test-canvas-mock";
import {
  buildClusterViewModel,
  clusterGeometryForFrame,
  DEFAULT_CLUSTER_LAYER_CONFIG,
  drawClusterClouds,
  drawClusterNames,
  lightNodeColor,
  resetClusterGeometryCache,
} from "./clusters";
import { hexToRgb, lightTypeColor } from "./palette";
import { beginLightFrame, setLightClusterModel } from "./style";
import type { SimulationNode } from "../types";

const cfg = DEFAULT_CLUSTER_LAYER_CONFIG;

const vm = buildClusterViewModel(
  [
    { id: "c1", name: "Семантика", color: "#4cc9f0", size: 2 },
    { id: "c2", name: "Базы данных", color: "#f72585", size: 1 },
  ],
  [{ id: "s1", parent_id: "c1", name: "Эмбеддинги", color: "#89d4f5", size: 1 }]
);

function node(
  id: string,
  x: number,
  y: number,
  clusterId?: string,
  subclusterId?: string,
  type = "star"
): SimulationNode {
  return { id, title: id, type, x, y, cluster_id: clusterId, subcluster_id: subclusterId };
}

function gradientCalls(ctx: ReturnType<typeof createMockCanvasContext>) {
  return vi.mocked(ctx.createRadialGradient).mock.results.map((r) => r.value);
}

function fillTextCalls(ctx: ReturnType<typeof createMockCanvasContext>): string[] {
  return vi.mocked(ctx.fillText).mock.calls.map((c) => String(c[0]));
}

beforeEach(() => {
  beginLightFrame(1, 0, false);
  resetClusterGeometryCache();
});
afterEach(() => {
  setLightClusterModel(null);
  resetClusterGeometryCache();
});

describe("drawClusterClouds", () => {
  it("stamps one additive gradient per clustered node in the cluster color", () => {
    const ctx = createMockCanvasContext();
    const nodes = [
      node("n1", 0, 0, "c1", "s1"),
      node("n2", 30, 10, "c1"),
      node("n3", 200, 100, "c2"),
    ];
    drawClusterClouds(ctx, nodes, vm, 0.8, cfg, { k: 1, focusDimming: 1, layerVisible: true });
    const gradients = gradientCalls(ctx);
    expect(gradients).toHaveLength(3);
    const c1 = hexToRgb("#4cc9f0");
    const stops0 = gradients[0].getColorStops();
    expect(stops0[0].color).toContain(`${Math.round(c1[0])}`);
    expect(stops0[stops0.length - 1].color).toMatch(/0\.0+\)$/);
  });

  it("draws nothing without cluster data — pre-P11-4 output unchanged", () => {
    const ctx = createMockCanvasContext();
    const nodes = [node("n1", 0, 0)];
    drawClusterClouds(ctx, nodes, buildClusterViewModel([], []), 0.8, cfg, {
      k: 1,
      focusDimming: 1,
      layerVisible: true,
    });
    expect(gradientCalls(ctx)).toHaveLength(0);
    expect(vi.mocked(ctx.fill).mock.calls.length).toBe(0);
  });

  it("the layer toggle hides clouds without touching the data", () => {
    const ctx = createMockCanvasContext();
    const nodes = [node("n1", 0, 0, "c1")];
    drawClusterClouds(ctx, nodes, vm, 0.8, cfg, { k: 1, focusDimming: 1, layerVisible: false });
    expect(gradientCalls(ctx)).toHaveLength(0);
  });

  it("clouds dissolve but never vanish at the close plane", () => {
    const far = createMockCanvasContext();
    const near = createMockCanvasContext();
    const nodes = [node("n1", 0, 0, "c1")];
    drawClusterClouds(far, nodes, vm, 0.8, cfg, { k: 1, focusDimming: 1, layerVisible: true });
    drawClusterClouds(near, nodes, vm, 3.5, cfg, { k: 3, focusDimming: 1, layerVisible: true });
    const farAlpha = parseFloat(
      gradientCalls(far)[0]
        .getColorStops()[0]
        .color.match(/,([\d.]+)\)$/)![1]
    );
    const nearAlpha = parseFloat(
      gradientCalls(near)[0]
        .getColorStops()[0]
        .color.match(/,([\d.]+)\)$/)![1]
    );
    expect(nearAlpha).toBeLessThan(farAlpha * 0.5);
    expect(nearAlpha).toBeGreaterThan(0);
  });

  it("focus dims clouds instead of hiding them", () => {
    const plain = createMockCanvasContext();
    const dimmed = createMockCanvasContext();
    const nodes = [node("n1", 0, 0, "c1")];
    drawClusterClouds(plain, nodes, vm, 0.8, cfg, { k: 1, focusDimming: 1, layerVisible: true });
    drawClusterClouds(dimmed, nodes, vm, 0.8, cfg, {
      k: 1,
      focusDimming: 0.55,
      layerVisible: true,
    });
    const aPlain = parseFloat(
      gradientCalls(plain)[0]
        .getColorStops()[0]
        .color.match(/,([\d.]+)\)$/)![1]
    );
    const aDim = parseFloat(
      gradientCalls(dimmed)[0]
        .getColorStops()[0]
        .color.match(/,([\d.]+)\)$/)![1]
    );
    expect(aDim).toBeCloseTo(aPlain * 0.55, 3);
  });

  it("drifts cloud color toward the subcluster hue in the middle plane", () => {
    const zfar = createMockCanvasContext();
    const zmid = createMockCanvasContext();
    const nodes = [node("n1", 0, 0, "c1", "s1")];
    drawClusterClouds(zfar, nodes, vm, 0.6, cfg, { k: 1, focusDimming: 1, layerVisible: true });
    drawClusterClouds(zmid, nodes, vm, 1.6, cfg, { k: 1.6, focusDimming: 1, layerVisible: true });
    const farColor = gradientCalls(zfar)[0].getColorStops()[0].color;
    const midColor = gradientCalls(zmid)[0].getColorStops()[0].color;
    // The subcluster hue (#89d4f5) has a much higher red channel than the
    // cluster hue (#4cc9f0); the middle plane must move toward it.
    const red = (c: string) => parseInt(c.match(/rgba\((\d+)/)![1], 10);
    expect(red(midColor)).toBeGreaterThan(red(farColor));
  });
});

describe("drawClusterNames — semantic zoom planes", () => {
  const nodes = [
    node("n1", 0, 0, "c1", "s1"),
    node("n2", 30, 10, "c1", "s1"),
    node("n3", 200, 100, "c2"),
  ];

  function drawAt(z: number, filterId: string | null = null) {
    const ctx = createMockCanvasContext();
    const geometry = clusterGeometryForFrame(nodes, vm, false);
    drawClusterNames(ctx, geometry, vm, z, cfg, {
      k: 1,
      focusDimming: 1,
      layerVisible: true,
      filterId,
    });
    return fillTextCalls(ctx);
  }

  it("far plane: cluster names, no subcluster names", () => {
    const texts = drawAt(0.6);
    expect(texts).toContain("Семантика");
    expect(texts).toContain("Базы данных");
    expect(texts).not.toContain("Эмбеддинги");
  });

  it("middle plane: subcluster names, no cluster names", () => {
    const texts = drawAt(1.35);
    expect(texts).toContain("Эмбеддинги");
    expect(texts).not.toContain("Семантика");
  });

  it("close plane: no cluster or subcluster names — notes own the labels", () => {
    const texts = drawAt(2.5);
    expect(texts).not.toContain("Семантика");
    expect(texts).not.toContain("Эмбеддинги");
  });

  it("the filter draws only the chosen cluster's names", () => {
    const farTexts = drawAt(0.6, "c1");
    expect(farTexts).toContain("Семантика");
    expect(farTexts).not.toContain("Базы данных");
    const midTexts = drawAt(1.35, "c2");
    expect(midTexts).not.toContain("Эмбеддинги");
  });

  it("cluster names colliding with each other are placed once, not stacked", () => {
    const overlappingNodes = [
      node("n1", 0, 0, "c1"),
      node("n2", 4, 2, "c1"),
      node("n3", 0, 0, "c2"),
    ];
    const ctx = createMockCanvasContext();
    const geometry = clusterGeometryForFrame(overlappingNodes, vm, false);
    drawClusterNames(ctx, geometry, vm, 0.6, cfg, {
      k: 1,
      focusDimming: 1,
      layerVisible: true,
    });
    expect(fillTextCalls(ctx)).toHaveLength(1);
  });

  it("never invents names: clusters without a name draw nothing", () => {
    const nameless = buildClusterViewModel([{ id: "c9", color: "#112233" }], []);
    const ctx = createMockCanvasContext();
    const geometry = clusterGeometryForFrame([node("n1", 0, 0, "c9")], nameless, false);
    drawClusterNames(ctx, geometry, nameless, 0.6, cfg, {
      k: 1,
      focusDimming: 1,
      layerVisible: true,
    });
    expect(fillTextCalls(ctx)).toHaveLength(0);
  });
});

describe("lightNodeColor — the single resolver", () => {
  it("cluster color wins over the type family color", () => {
    const n = node("n1", 0, 0, "c1", undefined, "star");
    expect(lightNodeColor(n, vm)).toEqual(hexToRgb("#4cc9f0"));
    expect(lightNodeColor(n, vm)).not.toEqual(lightTypeColor("star"));
  });

  it("falls back to the type color without cluster data — no visual jump", () => {
    const n = node("n1", 0, 0, undefined, undefined, "star");
    expect(lightNodeColor(n, vm)).toEqual(lightTypeColor("star"));
    const clustered = node("n2", 0, 0, "c1", undefined, "star");
    expect(lightNodeColor(clustered, null)).toEqual(lightTypeColor("star"));
  });
});

describe("clusterGeometryForFrame memoization", () => {
  it("reuses geometry while stable with identical inputs", () => {
    const nodes = [node("n1", 0, 0, "c1"), node("n2", 10, 10, "c1")];
    const first = clusterGeometryForFrame(nodes, vm, true);
    const second = clusterGeometryForFrame(nodes, vm, true);
    expect(second).toBe(first);
  });

  it("recomputes while the simulation is unstable — positions are moving", () => {
    const nodes = [node("n1", 0, 0, "c1"), node("n2", 10, 10, "c1")];
    // Populate the cache in a stable frame first: an unstable frame that
    // served the cached entry would freeze the clouds of a moving layout.
    const cached = clusterGeometryForFrame(nodes, vm, true);
    const unstable = clusterGeometryForFrame(nodes, vm, false);
    expect(unstable).not.toBe(cached);
    const unstableAgain = clusterGeometryForFrame(nodes, vm, false);
    expect(unstableAgain).not.toBe(unstable);
  });

  it("recomputes when the node array or model identity changes even if stable", () => {
    const nodes = [node("n1", 0, 0, "c1")];
    const first = clusterGeometryForFrame(nodes, vm, true);
    const moved = [node("n1", 50, 50, "c1")];
    const second = clusterGeometryForFrame(moved, vm, true);
    expect(second).not.toBe(first);
    expect(second.clusters.get("c1")!.cx).toBe(50);
  });
});
