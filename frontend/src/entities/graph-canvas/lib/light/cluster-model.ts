import type { Rgb } from "./palette";

export interface ClusterViewEntry {
  id: string;
  /** Null for clusters; the owning cluster id for subclusters. */
  parentId: string | null;
  name: string;
  rgb: Rgb;
  size: number;
}

/** Renderer-facing cluster model: no snake_case, no hex strings, no arrays
 * that need re-indexing per frame. */
export interface ClusterViewModel {
  clusters: ReadonlyMap<string, ClusterViewEntry>;
  subclusters: ReadonlyMap<string, ClusterViewEntry>;
}
