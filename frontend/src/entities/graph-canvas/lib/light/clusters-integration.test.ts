/**
 * P11-4 F5: the cluster layer inside the real draw() pipeline.
 *
 * Proves the orchestrated frame carries clouds and names in the light style,
 * that the classic view is untouched even when cluster data exists, and that
 * the layer never activates the pre-P11-4 output when no data is present.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMockCanvasContext } from "../test-canvas-mock";
import { draw, drawAllNodes } from "../renderer";
import type { SimulationNode } from "../types";
import {
  beginLightFrame,
  getGraphStyle,
  setGraphStyle,
  setLightClusterFilter,
  setLightClusterLayerVisible,
  setLightClusterModel,
  setLightFocusMix,
  setLightZoomZ,
} from "./style";
import { buildClusterViewModel, resetClusterGeometryCache } from "./clusters";

const initialStyle = getGraphStyle();

const vm = buildClusterViewModel(
  [
    { id: "c1", name: "Семантика", color: "#4cc9f0", size: 2 },
    { id: "c2", name: "Хранилища", color: "#f72585", size: 1 },
  ],
  [{ id: "s1", parent_id: "c1", name: "Вектора", color: "#89d4f5", size: 1 }]
);

function nodes(): SimulationNode[] {
  return [
    {
      id: "n1",
      title: "Alpha",
      type: "star",
      x: 100,
      y: 100,
      cluster_id: "c1",
      subcluster_id: "s1",
    },
    {
      id: "n2",
      title: "Beta",
      type: "planet",
      x: 160,
      y: 130,
      cluster_id: "c1",
      subcluster_id: "s1",
    },
    { id: "n3", title: "Gamma", type: "star", x: 420, y: 260, cluster_id: "c2" },
  ];
}

function fillTextCalls(ctx: ReturnType<typeof createMockCanvasContext>): string[] {
  return vi.mocked(ctx.fillText).mock.calls.map((c) => String(c[0]));
}

/** Gradients whose alpha profile matches the per-node cloud stamp. */
function cloudGradients(ctx: ReturnType<typeof createMockCanvasContext>) {
  return vi
    .mocked(ctx.createRadialGradient)
    .mock.results.map((r) => r.value)
    .filter((g) => {
      const stops = g.getColorStops();
      if (stops.length !== 3) return false;
      const alpha = (c: string) => parseFloat(c.match(/,([\d.]+)\)$/)?.[1] ?? "1");
      return alpha(stops[0].color) <= 0.05 && alpha(stops[2].color) === 0;
    });
}

function drawFrame(
  ctx: ReturnType<typeof createMockCanvasContext>,
  k = 1,
  z = 0.7,
  links: Parameters<typeof draw>[3] = []
) {
  setLightZoomZ(z);
  draw(ctx, 800, 600, links, nodes(), new Map(), { x: 0, y: 0, k });
}

beforeEach(() => {
  setGraphStyle("light");
  beginLightFrame(1, 0, false);
  resetClusterGeometryCache();
  setLightClusterLayerVisible(true);
  setLightClusterFilter(null, null);
});

afterEach(() => {
  setLightClusterModel(null);
  setLightClusterFilter(null, null);
  setLightClusterLayerVisible(true);
  setLightZoomZ(1);
  setLightFocusMix(1);
  setGraphStyle(initialStyle);
  resetClusterGeometryCache();
});

describe("draw() with the cluster layer", () => {
  it("stamps clouds and draws cluster names in the light style", () => {
    setLightClusterModel(vm);
    const ctx = createMockCanvasContext();
    drawFrame(ctx);
    expect(cloudGradients(ctx).length).toBeGreaterThanOrEqual(3);
    expect(fillTextCalls(ctx)).toContain("Семантика");
  });

  it("paints clouds and names before links, and links before nodes", () => {
    setLightClusterModel(vm);
    const ctx = createMockCanvasContext() as ReturnType<typeof createMockCanvasContext> &
      Record<string, any>;
    const events: string[] = [];
    const radialEvents: Array<{ index: number; gradient: any }> = [];
    let pathHasQuadratic = false;
    let lastArcRadius = 0;

    const wrap = (name: string, record: (args: any[], result?: any) => void) => {
      const original = ctx[name] as (...args: any[]) => any;
      ctx[name] = vi.fn((...args: any[]) => {
        const result = original.apply(ctx, args);
        record(args, result);
        return result;
      });
    };
    wrap("createRadialGradient", (_args, gradient) => {
      radialEvents.push({ index: events.length, gradient });
      events.push("radial-gradient");
    });
    wrap("beginPath", () => {
      pathHasQuadratic = false;
      lastArcRadius = 0;
      events.push("begin-path");
    });
    wrap("quadraticCurveTo", () => {
      pathHasQuadratic = true;
      events.push("quadratic");
    });
    wrap("arc", (args) => {
      lastArcRadius = Number(args[2]) || 0;
      events.push("arc");
    });
    wrap("stroke", () => {
      events.push(pathHasQuadratic ? "link-stroke" : "other-stroke");
    });
    wrap("fill", () => {
      const smallDisc =
        typeof ctx.fillStyle === "string" && lastArcRadius > 0 && lastArcRadius < 30;
      events.push(smallDisc ? "node-fill" : "fill");
    });
    wrap("fillText", (args) => events.push(`text:${String(args[0])}`));

    drawFrame(ctx, 1, 0.7, [{ source: "n1", target: "n2", link_type: "manual", weight: 1 }]);

    const cloudIndexes = radialEvents
      .filter(({ gradient }) => {
        const stops = gradient.getColorStops();
        if (stops.length !== 3) return false;
        const alpha = (color: string) => parseFloat(color.match(/,([\d.]+)\)$/)?.[1] ?? "1");
        return alpha(stops[0].color) <= 0.05 && alpha(stops[2].color) === 0;
      })
      .map(({ index }) => index);
    const firstCloud = Math.min(...cloudIndexes);
    const firstLink = events.indexOf("link-stroke");
    const firstNode = events.indexOf("node-fill");
    const clusterName = events.indexOf("text:Семантика");

    expect(firstCloud).toBeGreaterThanOrEqual(0);
    expect(clusterName).toBeGreaterThan(firstCloud);
    expect(firstLink).toBeGreaterThan(clusterName);
    expect(firstNode).toBeGreaterThan(firstLink);
  });

  it("keeps the classic view free of clouds and cluster names", () => {
    setGraphStyle("classic");
    setLightClusterModel(vm);
    const ctx = createMockCanvasContext();
    drawFrame(ctx);
    expect(cloudGradients(ctx)).toHaveLength(0);
    const texts = fillTextCalls(ctx);
    expect(texts).not.toContain("Семантика");
    expect(texts).not.toContain("Вектора");
  });

  it("a stale cluster filter does not follow the user into the classic view", () => {
    setGraphStyle("classic");
    setLightClusterModel(vm);
    setLightClusterFilter("c1", new Set(["n1", "n2"]));
    const ctx = createMockCanvasContext();
    drawFrame(ctx, 1, 0.7, [{ source: "n1", target: "n3", link_type: "manual", weight: 1 }]);
    expect(vi.mocked(ctx.moveTo).mock.calls.some(([x, y]) => x === 100 && y === 100)).toBe(true);
    expect(vi.mocked(ctx.lineTo).mock.calls.some(([x, y]) => x === 420 && y === 260)).toBe(true);
  });

  it("draws neither clouds nor names without cluster data — unchanged output", () => {
    setLightClusterModel(null);
    const ctx = createMockCanvasContext();
    drawFrame(ctx);
    expect(cloudGradients(ctx)).toHaveLength(0);
    expect(fillTextCalls(ctx)).not.toContain("Семантика");
  });

  it("the layer toggle hides clouds and names but keeps the nodes", () => {
    setLightClusterModel(vm);
    setLightClusterLayerVisible(false);
    const ctx = createMockCanvasContext();
    drawFrame(ctx);
    expect(cloudGradients(ctx)).toHaveLength(0);
    expect(fillTextCalls(ctx)).not.toContain("Семантика");
    // Nodes still draw: the toggle is a view concern, never a data filter.
    expect(vi.mocked(ctx.arc).mock.calls.length).toBeGreaterThan(0);
  });

  it("hover focus dims the clouds in the pipeline — the neighbourhood wins", () => {
    setLightClusterModel(vm);
    const alphaOf = (ctx: ReturnType<typeof createMockCanvasContext>) => {
      const g = cloudGradients(ctx)[0];
      return parseFloat(g.getColorStops()[0].color.match(/,([\d.]+)\)$/)![1]);
    };
    const plain = createMockCanvasContext();
    setLightFocusMix(0);
    drawFrame(plain);
    const baseAlpha = alphaOf(plain);

    // Hovered node with the focus fully faded in: clouds must dim, not vanish.
    setLightFocusMix(1);
    const hovered = createMockCanvasContext();
    setLightZoomZ(0.7);
    draw(
      hovered,
      800,
      600,
      [],
      nodes(),
      new Map(),
      { x: 0, y: 0, k: 1 },
      undefined,
      undefined,
      undefined,
      undefined,
      false,
      0,
      "n1"
    );
    const dimAlpha = alphaOf(hovered);
    setLightFocusMix(0);
    expect(dimAlpha).toBeLessThan(baseAlpha * 0.8);
    expect(dimAlpha).toBeGreaterThan(0);
  });

  it("captions follow the semantic-zoom ladder through draw() — criterion 7 table", () => {
    setLightClusterModel(vm);
    // The spec's far plane is «заметки — мелкие точки без подписей»: no note
    // caption rests there; main bodies enter with the middle plane, tier-1
    // bodies deeper inside it, and the near plane captions everything.
    // A regression here cannot hide behind the unit ladder test: this reads
    // the captions the real pipeline actually placed.
    const ladderNodes = (): SimulationNode[] => [
      { id: "g1", title: "Galaxis", type: "galaxy", x: 80, y: 80, cluster_id: "c1" },
      { id: "st1", title: "Stellar", type: "star", x: 400, y: 80, cluster_id: "c1" },
      { id: "pl1", title: "Planetary", type: "planet", x: 80, y: 420, cluster_id: "c1" },
      { id: "as1", title: "Asteroidal", type: "asteroid", x: 400, y: 420, cluster_id: "c1" },
    ];
    const drawLadder = (z: number) => {
      const ctx = createMockCanvasContext();
      setLightZoomZ(z);
      draw(ctx, 800, 600, [], ladderNodes(), new Map(), { x: 0, y: 0, k: 1 });
      return fillTextCalls(ctx);
    };

    const far = drawLadder(0.7);
    expect(far).not.toContain("Galaxis");
    expect(far).not.toContain("Stellar");
    expect(far).not.toContain("Planetary");
    expect(far).not.toContain("Asteroidal");

    const mid = drawLadder(1.37);
    expect(mid).toContain("Galaxis");
    expect(mid).toContain("Stellar");
    expect(mid).not.toContain("Planetary");
    expect(mid).not.toContain("Asteroidal");

    const deepMid = drawLadder(1.7);
    expect(deepMid).toContain("Planetary");
    expect(deepMid).not.toContain("Asteroidal");

    const near = drawLadder(3.5);
    expect(near).toContain("Galaxis");
    expect(near).toContain("Stellar");
    expect(near).toContain("Planetary");
    expect(near).toContain("Asteroidal");
  });

  it("interaction overrides the ladder: a hovered star stays readable on the far plane", () => {
    // The ladder silences the mass, never the note under the user's cursor —
    // otherwise the far plane could not be explored at all.
    const ladderNodes = (): SimulationNode[] => [
      { id: "st1", title: "Stellar", type: "star", x: 400, y: 300, cluster_id: "c1" },
    ];
    const ctx = createMockCanvasContext();
    setLightZoomZ(0.7);
    draw(
      ctx,
      800,
      600,
      [],
      ladderNodes(),
      new Map(),
      { x: 0, y: 0, k: 1 },
      undefined,
      undefined,
      undefined,
      undefined,
      false,
      0,
      "st1"
    );
    expect(fillTextCalls(ctx)).toContain("Stellar");
  });

  it("without cluster data the pre-P11-4 label selection is unchanged", () => {
    // F0: the semantic ladder belongs to the clustered view only. A light
    // graph without a partition keeps the old selective-label contract — an
    // explicitly empty labeled set means no caption, even for a galaxy.
    setLightClusterModel(null);
    setLightZoomZ(0.7);
    const ctx = createMockCanvasContext();
    drawAllNodes(
      ctx,
      [{ id: "g0", title: "Legacy Galaxy", type: "galaxy", x: 100, y: 100 }],
      new Map(),
      false,
      undefined,
      false,
      0,
      null,
      null,
      false,
      undefined,
      undefined,
      false,
      undefined,
      new Set()
    );
    expect(fillTextCalls(ctx)).not.toContain("Legacy Galaxy");
  });

  it("the cluster filter hides links whose other end is outside the cluster", () => {
    setLightClusterModel(vm);
    setLightClusterFilter("c1", new Set(["n1", "n2"]));
    const ctx = createMockCanvasContext();
    drawFrame(ctx, 1, 0.7, [
      { id: "l-cross", source: "n1", target: "n3", link_type: "related", weight: 0.8 },
    ]);
    expect(vi.mocked(ctx.quadraticCurveTo).mock.calls).toHaveLength(0);
  });

  it("fog culling keeps its own rule: one visible end is enough for a link", () => {
    setLightClusterModel(vm);
    // No cluster filter here — only viewport culling. n1 is visible, n3 is
    // far outside the viewport; the fog contract still draws the partial edge.
    setLightClusterFilter(null, null);
    const ctx = createMockCanvasContext();
    drawFrame(ctx, 1, 0.7, [
      { id: "l-fog", source: "n1", target: "n3", link_type: "related", weight: 0.8 },
    ]);
    expect(vi.mocked(ctx.lineTo).mock.calls.length).toBeGreaterThan(0);
  });

  it("the filter hides non-member nodes in place", () => {
    setLightClusterModel(vm);
    // Only c1 members visible; n3 (c2) must vanish from the draw entirely.
    setLightClusterFilter("c1", new Set(["n1", "n2"]));
    const ctx = createMockCanvasContext();
    drawFrame(ctx);
    expect(cloudGradients(ctx).length).toBeLessThanOrEqual(2);
  });
});
