import { describe, expect, it } from "vitest";
import {
  buildClusterViewModel,
  cloudStrength,
  clusterColorOfNode,
  clusterModelEmpty,
  clusterNameAlpha,
  computeClusterGeometry,
  DEFAULT_CLUSTER_LAYER_CONFIG,
  subclusterNameAlpha,
} from "./clusters";
import type { SimulationNode } from "../types";

function node(
  id: string,
  x: number,
  y: number,
  clusterId?: string,
  subclusterId?: string
): SimulationNode {
  return { id, title: id, x, y, cluster_id: clusterId, subcluster_id: subclusterId };
}

const vm = buildClusterViewModel(
  [
    { id: "c1", name: "alpha", color: "#ff0000", size: 2 },
    { id: "c2", name: "beta", color: "#00ff00", size: 1 },
  ],
  [{ id: "s1", parent_id: "c1", name: "sub", color: "#0000ff", size: 1 }]
);

describe("buildClusterViewModel", () => {
  it("parses hex colors and keeps names", () => {
    const entry = vm.clusters.get("c1");
    expect(entry).toBeDefined();
    expect(entry!.rgb).toEqual([255, 0, 0]);
    expect(entry!.name).toBe("alpha");
    expect(entry!.parentId).toBeNull();
  });

  it("links subclusters to parents", () => {
    expect(vm.subclusters.get("s1")!.parentId).toBe("c1");
  });

  it("treats empty and invalid input as no clusters", () => {
    expect(clusterModelEmpty(buildClusterViewModel([], []))).toBe(true);
    expect(clusterModelEmpty(buildClusterViewModel(undefined, undefined))).toBe(true);
    expect(clusterModelEmpty(buildClusterViewModel([{ id: "" }], null))).toBe(true);
    expect(clusterModelEmpty(vm)).toBe(false);
  });

  it("falls back to a neutral color for malformed hex", () => {
    const broken = buildClusterViewModel([{ id: "c9", color: "red" }], []);
    expect(broken.clusters.get("c9")!.rgb).toHaveLength(3);
  });
});

describe("clusterColorOfNode", () => {
  it("returns the cluster color for a clustered node", () => {
    expect(clusterColorOfNode(node("n1", 0, 0, "c1"), vm)).toEqual([255, 0, 0]);
  });

  it("returns null without cluster data, preserving type colors", () => {
    expect(clusterColorOfNode(node("n1", 0, 0), vm)).toBeNull();
    expect(clusterColorOfNode(node("n1", 0, 0, "unknown-id"), vm)).toBeNull();
    expect(clusterColorOfNode(node("n1", 0, 0, "c1"), null)).toBeNull();
  });
});

describe("semantic zoom curves", () => {
  const cfg = DEFAULT_CLUSTER_LAYER_CONFIG;

  it("clouds are full far and mid, faint but present near", () => {
    expect(cloudStrength(0.5, cfg.cloudDissolveZ)).toBe(1);
    expect(cloudStrength(1.5, cfg.cloudDissolveZ)).toBeGreaterThan(0.5);
    const near = cloudStrength(3.5, cfg.cloudDissolveZ);
    expect(near).toBeCloseTo(0.12, 5);
    expect(near).toBeGreaterThan(0);
  });

  it("cluster names own the far plane only", () => {
    expect(clusterNameAlpha(0.5, cfg.clusterNamesBelowZ)).toBe(1);
    expect(clusterNameAlpha(cfg.clusterNamesBelowZ + 0.1, cfg.clusterNamesBelowZ)).toBe(0);
  });

  it("subcluster names live in a bell window across the mid plane", () => {
    expect(subclusterNameAlpha(0.5, cfg.subclusterNamesAboveZ, cfg.subclusterNamesBelowZ)).toBe(0);
    expect(
      subclusterNameAlpha(1.35, cfg.subclusterNamesAboveZ, cfg.subclusterNamesBelowZ)
    ).toBeGreaterThan(0.5);
    expect(subclusterNameAlpha(2.0, cfg.subclusterNamesAboveZ, cfg.subclusterNamesBelowZ)).toBe(0);
  });

  it("far and mid peak planes do not compete — crossfades only touch edges", () => {
    // At full far plane no subcluster name may show at all.
    for (const z of [0.4, 0.6, 0.8]) {
      expect(subclusterNameAlpha(z, cfg.subclusterNamesAboveZ, cfg.subclusterNamesBelowZ)).toBe(0);
    }
    // At the subcluster peak the cluster names are fully gone.
    expect(clusterNameAlpha(1.35, cfg.clusterNamesBelowZ)).toBe(0);
  });
});

describe("computeClusterGeometry", () => {
  it("computes centroids, top edges and member counts per level", () => {
    const nodes = [
      node("n1", 0, 0, "c1", "s1"),
      node("n2", 10, 20, "c1", "s1"),
      node("n3", 100, 100, "c2"),
    ];
    const geo = computeClusterGeometry(nodes, vm);
    const c1 = geo.clusters.get("c1")!;
    expect(c1.cx).toBeCloseTo(5);
    expect(c1.cy).toBeCloseTo(10);
    expect(c1.top).toBe(0);
    expect(c1.members).toBe(2);
    expect(geo.subclusters.get("s1")!.members).toBe(2);
    expect(geo.clusters.get("c2")!.cx).toBe(100);
  });

  it("ignores nodes without clusters and unknown ids", () => {
    const nodes = [node("n1", 0, 0), node("n2", 5, 5, "missing"), node("n3", 10, 10, "c1")];
    const geo = computeClusterGeometry(nodes, vm);
    expect(geo.clusters.get("c1")!.members).toBe(1);
    expect(geo.clusters.has("missing")).toBe(false);
  });

  it("ignores nodes without positions", () => {
    const nodes = [{ id: "n1", title: "n1", cluster_id: "c1" } as SimulationNode];
    const geo = computeClusterGeometry(nodes, vm);
    expect(geo.clusters.has("c1")).toBe(false);
  });
});
