/**
 * UX-6.2: parallel same-direction links between one pair of nodes.
 *
 * Two links a→b overlap into one indistinguishable line on the canvas, so the
 * owner sees one relationship where two exist. The renderer merges each
 * same-direction group into a single visual edge with a counter; the grouping
 * here is the pure, testable core of that merge.
 *
 * Direction is significant: a→b and b→a are different relationships and never
 * merge — reverse pairs already render as two curved lines
 * (BIDIRECTIONAL_LINK_OFFSET).
 */
import { getLinkEndpointId, type SimulationLink } from "./types";

export interface ParallelLinkGroup {
  /** The edge that stays visible — the strongest link of the group. */
  representative: SimulationLink;
  /** All links of the group, strongest first. */
  links: SimulationLink[];
  /** Number of merged links — the counter badge value. */
  count: number;
  /** Distinct link types of the group in first-seen order, for the tooltip. */
  types: string[];
}

/** Direction-sensitive pair key: the ordered endpoints joined as-is. */
export function parallelPairKey(sourceId: string, targetId: string): string {
  return `${sourceId}|${targetId}`;
}

function endpointPair(link: SimulationLink): string {
  return parallelPairKey(getLinkEndpointId(link.source), getLinkEndpointId(link.target));
}

function weightOf(link: SimulationLink): number {
  return link.weight ?? 0.5;
}

/**
 * Group links by ordered endpoint pair. Groups are keyed by
 * `parallelPairKey(source, target)`; a lone link forms a count-1 group so the
 * caller never branches on existence.
 */
export function groupParallelLinks(links: SimulationLink[]): Map<string, ParallelLinkGroup> {
  const groups = new Map<string, ParallelLinkGroup>();

  for (const link of links) {
    const key = endpointPair(link);
    const existing = groups.get(key);
    if (!existing) {
      groups.set(key, {
        representative: link,
        links: [link],
        count: 1,
        types: [link.link_type ?? "related"],
      });
      continue;
    }

    existing.links.push(link);
    existing.count += 1;
    const type = link.link_type ?? "related";
    if (!existing.types.includes(type)) {
      existing.types.push(type);
    }
    if (weightOf(link) > weightOf(existing.representative)) {
      existing.representative = link;
    }
    // Strongest-first ordering for consumers that list the merged links.
    existing.links.sort((x, y) => weightOf(y) - weightOf(x));
  }

  return groups;
}
