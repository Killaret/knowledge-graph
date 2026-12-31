/**
 * UX-6.2: parallel same-direction links between one pair of nodes collapse
 * into one visual edge with a counter. The grouping is pure and directional:
 * a→b and b→a are different relationships and must never merge.
 */
import { describe, it, expect } from "vitest";
import { groupParallelLinks, parallelPairKey } from "./parallel-links";
import type { SimulationLink } from "./types";

function makeLink(
  source: string,
  target: string,
  weight = 0.5,
  type = "related",
  id?: string
): SimulationLink {
  return { id, source, target, weight, link_type: type } as SimulationLink;
}

describe("parallelPairKey", () => {
  it("is direction-sensitive: a→b and b→a are different pairs", () => {
    expect(parallelPairKey("a", "b")).not.toBe(parallelPairKey("b", "a"));
  });

  it("is stable for the same ordered pair", () => {
    expect(parallelPairKey("a", "b")).toBe(parallelPairKey("a", "b"));
  });
});

describe("groupParallelLinks", () => {
  it("merges two same-direction links of one pair into one group with count 2", () => {
    // The owner's Senkuro case: manual parent + gamma related, both Senkuro→manga.
    const links = [
      makeLink("senkuro", "manga", 0.9, "parent", "l1"),
      makeLink("senkuro", "manga", 0.6, "related", "l2"),
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(1);
    const group = groups.get(parallelPairKey("senkuro", "manga"))!;
    expect(group.count).toBe(2);
    expect(group.links).toHaveLength(2);
  });

  it("keeps every type of the group available for the tooltip", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l1"),
      makeLink("a", "b", 0.6, "related", "l2"),
    ];
    const group = groupParallelLinks(links).get(parallelPairKey("a", "b"))!;
    expect(group.types).toContain("parent");
    expect(group.types).toContain("related");
  });

  it("picks the strongest link as the representative edge", () => {
    const weak = makeLink("a", "b", 0.4, "related", "l-weak");
    const strong = makeLink("a", "b", 0.9, "parent", "l-strong");
    const group = groupParallelLinks([weak, strong]).get(parallelPairKey("a", "b"))!;
    expect(group.representative).toBe(strong);
  });

  it("does not merge reverse-direction links into one group", () => {
    const links = [
      makeLink("a", "b", 0.5, "related", "l1"),
      makeLink("b", "a", 0.5, "related", "l2"),
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(2);
    for (const group of groups.values()) {
      expect(group.count).toBe(1);
    }
  });

  it("does not merge links of different pairs", () => {
    const links = [
      makeLink("a", "b", 0.5, "related", "l1"),
      makeLink("a", "c", 0.5, "related", "l2"),
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(2);
  });

  it("counts three parallel links as 3, not 2 — the counter must not cap", () => {
    const links = [
      makeLink("a", "b", 0.5, "related", "l1"),
      makeLink("a", "b", 0.6, "parent", "l2"),
      makeLink("a", "b", 0.7, "dependency", "l3"),
    ];
    const group = groupParallelLinks(links).get(parallelPairKey("a", "b"))!;
    expect(group.count).toBe(3);
  });

  it("a single link forms a group of count 1 — no badge downstream", () => {
    const groups = groupParallelLinks([makeLink("a", "b", 0.5, "related", "l1")]);
    expect(groups.get(parallelPairKey("a", "b"))!.count).toBe(1);
  });

  it("handles object endpoints the way d3-force mutates them", () => {
    const a = { id: "a" };
    const b = { id: "b" };
    const links = [
      {
        id: "l1",
        source: a,
        target: b,
        weight: 0.5,
        link_type: "related",
      } as unknown as SimulationLink,
      {
        id: "l2",
        source: a,
        target: b,
        weight: 0.6,
        link_type: "parent",
      } as unknown as SimulationLink,
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(1);
    expect([...groups.values()][0].count).toBe(2);
  });
});
