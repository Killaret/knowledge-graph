/**
 * UX-6.2 / UX-6-PAIR-MERGE-1: parallel links between one unordered pair of
 * nodes collapse into one visual edge with a counter. Direction remains
 * significant data in the tooltip and panel, but it no longer splits the
 * visual grouping: a→b and b→a are the same pair on canvas.
 */
import { describe, it, expect } from "vitest";
import { groupParallelLinks, parallelPairKey, parallelTooltipInfoForLink } from "./parallel-links";
import type { SimulationLink } from "./types";

function makeLink(
  source: string,
  target: string,
  weight = 0.5,
  type = "related",
  id?: string,
  sourceType = "user"
): SimulationLink {
  return { id, source, target, weight, link_type: type, source_type: sourceType } as SimulationLink;
}

function endpointId(endpoint: SimulationLink["source"]): string {
  return typeof endpoint === "object" ? endpoint.id : String(endpoint);
}

describe("parallelPairKey", () => {
  it("is direction-insensitive: a→b and b→a are the same unordered pair", () => {
    expect(parallelPairKey("a", "b")).toBe(parallelPairKey("b", "a"));
  });

  it("is stable for the same pair independent of argument order", () => {
    expect(parallelPairKey("a", "b")).toBe(parallelPairKey("a", "b"));
    expect(parallelPairKey("b", "a")).toBe(parallelPairKey("b", "a"));
  });

  it("does not collapse different pairs", () => {
    expect(parallelPairKey("a", "b")).not.toBe(parallelPairKey("a", "c"));
  });
});

describe("groupParallelLinks", () => {
  it("merges two same-direction links of one pair into one group with count 2", () => {
    // The owner's Senkuro case: manual parent + gamma related, both Senkuro→manga.
    const links = [
      makeLink("senkuro", "manga", 0.9, "parent", "l1", "user"),
      makeLink("senkuro", "manga", 0.6, "related", "l2", "gamma"),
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

  it("breaks representative weight ties deterministically, independent of input order", () => {
    const alpha = makeLink("a", "b", 0.7, "parent", "l-alpha");
    const zebra = makeLink("b", "a", 0.7, "related", "l-zebra");
    const key = parallelPairKey("a", "b");

    expect(groupParallelLinks([zebra, alpha]).get(key)!.representative.id).toBe("l-alpha");
    expect(groupParallelLinks([alpha, zebra]).get(key)!.representative.id).toBe("l-alpha");
  });

  it("merges reverse-direction links into one unordered-pair group", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l1"),
      makeLink("b", "a", 0.6, "related", "l2"),
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(1);
    const group = groups.get(parallelPairKey("a", "b"))!;
    expect(group.count).toBe(2);
    const directions = group.links.map(
      (link) => `${endpointId(link.source)}→${endpointId(link.target)}`
    );
    expect(directions).toContain("a→b");
    expect(directions).toContain("b→a");
  });

  it("merges mixed directions of three links without losing any direction or type", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l1"),
      makeLink("b", "a", 0.6, "related", "l2"),
      makeLink("a", "b", 0.7, "dependency", "l3"),
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(1);
    const group = groups.get(parallelPairKey("b", "a"))!;
    expect(group.count).toBe(3);
    expect(group.types).toEqual(expect.arrayContaining(["parent", "related", "dependency"]));
    const directions = group.links.map(
      (link) => `${endpointId(link.source)}→${endpointId(link.target)}`
    );
    expect(directions).toContain("a→b");
    expect(directions).toContain("b→a");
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

  it("handles object endpoints the way d3-force mutates them, including reverse object links", () => {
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
        source: b,
        target: a,
        weight: 0.6,
        link_type: "parent",
      } as unknown as SimulationLink,
    ];
    const groups = groupParallelLinks(links);
    expect(groups.size).toBe(1);
    expect([...groups.values()][0].count).toBe(2);
  });

  it("count follows the visible input set: a filtered reverse link does not inflate it", () => {
    const allLinks = [
      makeLink("a", "b", 0.9, "parent", "l-manual", "user"),
      makeLink("b", "a", 0.6, "related", "l-gamma", "gamma"),
    ];
    const visibleLinks = allLinks.filter((link) => link.source_type !== "gamma");
    const group = groupParallelLinks(visibleLinks).get(parallelPairKey("a", "b"))!;
    expect(group.count).toBe(1);
    expect(group.links.map((link) => link.id)).toEqual(["l-manual"]);
  });
});

describe("parallelTooltipInfoForLink", () => {
  const titles = new Map([
    ["a", "Alpha"],
    ["b", "Beta"],
  ]);
  const resolveTitle = (id: string) => titles.get(id);

  it("builds direction rows for both orientations of a mixed unordered group", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l-forward"),
      makeLink("b", "a", 0.6, "related", "l-reverse"),
    ];

    const forwardHover = parallelTooltipInfoForLink(links, links[0], resolveTitle);
    const reverseHover = parallelTooltipInfoForLink(links, links[1], resolveTitle);

    for (const info of [forwardHover, reverseHover]) {
      expect(info).not.toBeNull();
      expect(info!.count).toBe(2);
      expect(info!.mixedDirections).toBe(true);
      expect(info!.entries).toEqual(
        expect.arrayContaining([
          expect.objectContaining({
            sourceId: "a",
            targetId: "b",
            type: "parent",
            sourceTitle: "Alpha",
            targetTitle: "Beta",
          }),
          expect.objectContaining({
            sourceId: "b",
            targetId: "a",
            type: "related",
            sourceTitle: "Beta",
            targetTitle: "Alpha",
          }),
        ])
      );
    }
  });

  it("marks a same-direction group as not mixed so common From/To stays honest", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l-forward"),
      makeLink("a", "b", 0.6, "related", "l-forward-2"),
    ];

    const info = parallelTooltipInfoForLink(links, links[0], resolveTitle);

    expect(info!.count).toBe(2);
    expect(info!.mixedDirections).toBe(false);
  });

  it("returns no parallel info when the visible input contains only one link after filters", () => {
    const allLinks = [
      makeLink("a", "b", 0.9, "parent", "l-manual", "user"),
      makeLink("b", "a", 0.6, "related", "l-gamma", "gamma"),
    ];
    const visibleLinks = allLinks.filter((link) => link.source_type !== "gamma");

    expect(parallelTooltipInfoForLink(visibleLinks, visibleLinks[0], resolveTitle)).toBeNull();
  });

  it("does not leak a parallel group onto a different unordered pair", () => {
    const links = [
      makeLink("a", "b", 0.9, "parent", "l-forward"),
      makeLink("b", "a", 0.6, "related", "l-reverse"),
      makeLink("a", "c", 0.8, "dependency", "l-other"),
    ];

    expect(parallelTooltipInfoForLink(links, links[2], resolveTitle)).toBeNull();
  });
});
