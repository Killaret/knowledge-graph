/**
 * UX-6.2 / UX-6-PAIR-MERGE-1: parallel links between one unordered pair of
 * nodes overlap into one indistinguishable line on the canvas. The renderer
 * merges each unordered pair into a single visual edge with a counter; the
 * grouping here is the pure, testable core of that merge.
 *
 * Direction remains significant data: the tooltip and the note-details panel
 * list a→b and b→a separately. It is only the visual grouping key that is
 * unordered — two opposite relationships of the same pair still share one
 * canvas edge instead of competing arcs.
 */
import { getLinkEndpointId, type SimulationLink } from "./types";

export interface ParallelLinkGroup {
  /** The edge that stays visible — the strongest link of the group. */
  representative: SimulationLink;
  /** All links of the group, strongest first with deterministic tie-breaks. */
  links: SimulationLink[];
  /** Number of merged links — the counter badge value. */
  count: number;
  /** Distinct link types of the group in representative order, for the tooltip. */
  types: string[];
}

export interface ParallelTooltipEntry {
  sourceId: string;
  targetId: string;
  type: string;
  sourceTitle?: string;
  targetTitle?: string;
}

export interface ParallelTooltipInfo {
  count: number;
  types: string[];
  entries: ParallelTooltipEntry[];
  mixedDirections: boolean;
}

/** Direction-insensitive pair key: endpoints sorted lexicographically. */
export function parallelPairKey(sourceId: string, targetId: string): string {
  const [a, b] = sourceId < targetId ? [sourceId, targetId] : [targetId, sourceId];
  return `${a}|${b}`;
}

function endpointPair(link: SimulationLink): string {
  return parallelPairKey(getLinkEndpointId(link.source), getLinkEndpointId(link.target));
}

function weightOf(link: SimulationLink): number {
  return link.weight ?? 0.5;
}

function compareTieText(a: string | undefined, b: string | undefined): number {
  // Missing ids/types sort after present ones, but still deterministically.
  const aa = a ?? "\uffff";
  const bb = b ?? "\uffff";
  return aa < bb ? -1 : aa > bb ? 1 : 0;
}

function compareRepresentativeCandidates(x: SimulationLink, y: SimulationLink): number {
  const byWeight = weightOf(y) - weightOf(x);
  if (byWeight !== 0) return byWeight;

  // Equal weights must not depend on array order: two API snapshots with the
  // same set but a different ordering have to choose the same visible edge.
  return (
    compareTieText(x.id, y.id) ||
    compareTieText(x.link_type, y.link_type) ||
    compareTieText(getLinkEndpointId(x.source), getLinkEndpointId(y.source)) ||
    compareTieText(getLinkEndpointId(x.target), getLinkEndpointId(y.target))
  );
}

/**
 * Group links by unordered endpoint pair. Groups are keyed by
 * `parallelPairKey(source, target)`; a lone link forms a count-1 group so the
 * caller never branches on existence.
 */
export function groupParallelLinks(links: SimulationLink[]): Map<string, ParallelLinkGroup> {
  const linksByPair = new Map<string, SimulationLink[]>();

  for (const link of links) {
    const key = endpointPair(link);
    const pairLinks = linksByPair.get(key);
    if (pairLinks) {
      pairLinks.push(link);
    } else {
      linksByPair.set(key, [link]);
    }
  }

  const groups = new Map<string, ParallelLinkGroup>();
  for (const [key, pairLinks] of linksByPair) {
    const ordered = [...pairLinks].sort(compareRepresentativeCandidates);
    const types: string[] = [];
    for (const link of ordered) {
      const type = link.link_type ?? "related";
      if (!types.includes(type)) {
        types.push(type);
      }
    }
    groups.set(key, {
      representative: ordered[0],
      links: ordered,
      count: ordered.length,
      types,
    });
  }

  return groups;
}

/**
 * Canonical edge represented by a possibly overlapping hit-test result.
 * Hit-testing still sees every physical link; the user, however, hovered the
 * single visual edge of the unordered pair — its strongest deterministic
 * representative. Scanning only this pair avoids allocating all groups on
 * every mousemove.
 */
export function canonicalParallelRepresentative(
  links: SimulationLink[],
  link: SimulationLink
): SimulationLink {
  const key = endpointPair(link);
  let best = link;
  for (const candidate of links) {
    if (endpointPair(candidate) !== key) continue;
    if (compareRepresentativeCandidates(candidate, best) < 0) {
      best = candidate;
    }
  }
  return best;
}

/**
 * Build the DOM-tooltip model for the merged group containing `hovered`.
 * The input link set is deliberately the same visible/filtered set the
 * simulation draws: hidden types, low weights and disabled gamma links must
 * not inflate the counter or appear in the tooltip.
 */
export function parallelTooltipInfoForLink(
  visibleLinks: SimulationLink[],
  hovered: { source: SimulationLink["source"]; target: SimulationLink["target"] } | null,
  resolveTitle: (id: string) => string | undefined = () => undefined
): ParallelTooltipInfo | null {
  if (!hovered) return null;

  const groups = groupParallelLinks(visibleLinks);
  const key = parallelPairKey(getLinkEndpointId(hovered.source), getLinkEndpointId(hovered.target));
  const group = groups.get(key);
  if (!group || group.count <= 1) return null;

  const entries = group.links.map((link) => {
    const sourceId = getLinkEndpointId(link.source);
    const targetId = getLinkEndpointId(link.target);
    return {
      sourceId,
      targetId,
      type: link.link_type ?? "related",
      sourceTitle: resolveTitle(sourceId),
      targetTitle: resolveTitle(targetId),
    };
  });
  const first = entries[0];
  const mixedDirections = entries.some(
    (entry) => entry.sourceId !== first.sourceId || entry.targetId !== first.targetId
  );

  return {
    count: group.count,
    types: group.types,
    entries,
    mixedDirections,
  };
}
