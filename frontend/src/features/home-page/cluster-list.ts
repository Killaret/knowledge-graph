/**
 * P11-4 F4: grouping of the notes list into cluster columns.
 *
 * Pure logic extracted from +page.svelte so the mockup contract is testable:
 * with cluster data the list groups notes into per-cluster columns — named
 * clusters in API order first, the unclustered bucket always last — and inside
 * each column notes are sorted by the celestial type rank of the mockup
 * (galaxy first … debris last), ties broken by title. Without cluster data the
 * flat card grid stays exactly as before: the function returns null.
 */

import { getGraphStyle, type GraphStyle } from "$entities/graph-canvas/lib/light/style";

export interface ClusterListNote {
  id: string;
  title?: string;
}

export interface ClusterListNode {
  id: string;
  type?: string;
  cluster_id?: string;
}

export interface ClusterListMeta {
  id: string;
  name?: string;
  color?: string;
}

export interface ClusterColumn<T extends ClusterListNote> {
  id: string;
  name: string;
  color: string;
  notes: T[];
}

/**
 * Mockup LIST_ORDER — the order the list reads in, most significant bodies
 * first. Types unknown to the rank table sort after every known type.
 */
export const CLUSTER_LIST_TYPE_ORDER: Record<string, number> = {
  galaxy: 0,
  star: 1,
  planet: 2,
  moon: 3,
  nebula: 4,
  comet: 5,
  satellite: 6,
  asteroid: 7,
  blackhole: 8,
  dust: 9,
  debris: 10,
};

const UNKNOWN_TYPE_ORDER = 100;

export function groupNotesByCluster<T extends ClusterListNote>(
  notes: readonly T[],
  nodes: readonly ClusterListNode[],
  clusters: readonly ClusterListMeta[] | undefined
): ClusterColumn<T>[] | null {
  if (!clusters || clusters.length === 0) return null;

  const typeById = new Map<string, string>();
  const membership = new Map<string, string>();
  for (const node of nodes) {
    if (node.type) typeById.set(node.id, node.type);
    if (node.cluster_id) membership.set(node.id, node.cluster_id);
  }
  const order = new Map(clusters.map((c, i) => [c.id, i]));
  const meta = new Map(clusters.map((c) => [c.id, c]));

  const buckets = new Map<string, T[]>();
  for (const note of notes) {
    const cid = membership.get(note.id) ?? "";
    if (!buckets.has(cid)) buckets.set(cid, []);
    buckets.get(cid)!.push(note);
  }

  const rankOf = (note: T) =>
    CLUSTER_LIST_TYPE_ORDER[typeById.get(note.id) ?? ""] ?? UNKNOWN_TYPE_ORDER;
  const compareNotes = (a: T, b: T) =>
    rankOf(a) - rankOf(b) || (a.title ?? "").localeCompare(b.title ?? "", "ru");

  return [...buckets.entries()]
    .map(([cid, bucketNotes]) => ({
      id: cid,
      name: cid ? (meta.get(cid)?.name ?? "") : "",
      color: cid ? (meta.get(cid)?.color ?? "") : "",
      notes: [...bucketNotes].sort(compareNotes),
    }))
    .sort((a, b) => {
      if (a.id === "") return 1;
      if (b.id === "") return -1;
      return (order.get(a.id) ?? 0) - (order.get(b.id) ?? 0);
    });
}

/**
 * Cluster columns are part of the P11-4 light-style list morph. In the
 * classic visual language the list keeps its pre-P11-4 flat grid even when
 * the API supplies cluster metadata (VISUAL_LANGUAGE classic boundary).
 */
export function groupNotesByClusterForStyle<T extends ClusterListNote>(
  notes: readonly T[],
  nodes: readonly ClusterListNode[],
  clusters: readonly ClusterListMeta[] | undefined,
  style: GraphStyle = getGraphStyle()
): ClusterColumn<T>[] | null {
  if (style !== "light") return null;
  return groupNotesByCluster(notes, nodes, clusters);
}

/** Selecting a note outside the active cluster filter is an explicit request
 * to look at that note; keeping the filter would hide the selection. */
export function selectionEscapesClusterFilter(
  nodes: readonly ClusterListNode[],
  filterId: string | null,
  noteId: string
): boolean {
  if (!filterId) return false;
  return nodes.find((node) => node.id === noteId)?.cluster_id !== filterId;
}
