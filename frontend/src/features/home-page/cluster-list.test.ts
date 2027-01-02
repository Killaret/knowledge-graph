/**
 * P11-4 F4: proof tests of the cluster-column grouping — the mockup contract
 * of the list view. Columns follow the API order of clusters with the
 * unclustered bucket last; inside a column notes sort by the celestial type
 * rank (galaxy first … debris last), ties broken by title.
 */
import { describe, expect, it } from "vitest";
import {
  groupNotesByCluster,
  groupNotesByClusterForStyle,
  selectionEscapesClusterFilter,
} from "./cluster-list";

const clusters = [
  { id: "c1", name: "Семантика", color: "#4cc9f0" },
  { id: "c2", name: "Хранилища", color: "#f72585" },
];

describe("groupNotesByCluster", () => {
  it("returns null without cluster metadata — the flat grid stays as before", () => {
    expect(groupNotesByCluster([{ id: "n1" }], [{ id: "n1" }], undefined)).toBeNull();
    expect(groupNotesByCluster([{ id: "n1" }], [{ id: "n1" }], [])).toBeNull();
  });

  it("groups notes into columns in the API order of clusters", () => {
    const notes = [{ id: "n1" }, { id: "n2" }, { id: "n3" }];
    const nodes = [
      { id: "n1", cluster_id: "c2" },
      { id: "n2", cluster_id: "c1" },
      { id: "n3", cluster_id: "c1" },
    ];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    // c1 comes first in the API list even though its notes appear later.
    expect(columns.map((c) => c.id)).toEqual(["c1", "c2"]);
    expect(columns[0].notes.map((n) => n.id)).toEqual(["n2", "n3"]);
    expect(columns[1].notes.map((n) => n.id)).toEqual(["n1"]);
    expect(columns[0].name).toBe("Семантика");
    expect(columns[0].color).toBe("#4cc9f0");
  });

  it("the unclustered bucket is always last, even when it wins the API order", () => {
    const notes = [{ id: "loose" }, { id: "member" }];
    const nodes = [{ id: "member", cluster_id: "c2" }];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    expect(columns.map((c) => c.id)).toEqual(["c2", ""]);
    expect(columns[1].notes.map((n) => n.id)).toEqual(["loose"]);
  });

  it("inside a column notes sort by type rank — galaxy first, debris last", () => {
    const notes = [
      { id: "dust-note", title: "A" },
      { id: "galaxy-note", title: "Z" },
      { id: "planet-note", title: "M" },
    ];
    const nodes = [
      { id: "dust-note", cluster_id: "c1", type: "dust" },
      { id: "galaxy-note", cluster_id: "c1", type: "galaxy" },
      { id: "planet-note", cluster_id: "c1", type: "planet" },
    ];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    expect(columns[0].notes.map((n) => n.id)).toEqual(["galaxy-note", "planet-note", "dust-note"]);
  });

  it("equal ranks break ties by title, not by input order", () => {
    const notes = [
      { id: "n-b", title: "Яблоко" },
      { id: "n-a", title: "Апельсин" },
    ];
    const nodes = [
      { id: "n-b", cluster_id: "c1", type: "star" },
      { id: "n-a", cluster_id: "c1", type: "star" },
    ];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    expect(columns[0].notes.map((n) => n.title)).toEqual(["Апельсин", "Яблоко"]);
  });

  it("sorting never mutates the input arrays", () => {
    const notes = [
      { id: "n2", title: "B" },
      { id: "n1", title: "A" },
    ];
    const nodes = [
      { id: "n2", cluster_id: "c1", type: "star" },
      { id: "n1", cluster_id: "c1", type: "star" },
    ];
    groupNotesByCluster(notes, nodes, clusters);
    expect(notes.map((n) => n.id)).toEqual(["n2", "n1"]);
  });

  it("unknown types sort after every known type inside the column", () => {
    const notes = [
      { id: "odd", title: "A" },
      { id: "debris-note", title: "Z" },
    ];
    const nodes = [
      { id: "odd", cluster_id: "c1", type: "mystery" },
      { id: "debris-note", cluster_id: "c1", type: "debris" },
    ];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    expect(columns[0].notes.map((n) => n.id)).toEqual(["debris-note", "odd"]);
  });

  it("a cluster with no notes does not produce an empty column", () => {
    const notes = [{ id: "n1" }];
    const nodes = [{ id: "n1", cluster_id: "c1" }];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    expect(columns.map((c) => c.id)).toEqual(["c1"]);
  });

  it("notes whose cluster id is unknown to the metadata land in no named column", () => {
    // Adversarial: a node carries a cluster id the metadata list does not
    // know (stale cache, partial delta). The note must not vanish — it falls
    // into a column under that id with empty name/color rather than dropping.
    const notes = [{ id: "n1" }];
    const nodes = [{ id: "n1", cluster_id: "ghost" }];
    const columns = groupNotesByCluster(notes, nodes, clusters)!;
    const all = columns.flatMap((c) => c.notes.map((n) => n.id));
    expect(all).toContain("n1");
  });
  it("stays flat in the classic style even when cluster metadata exists", () => {
    const notes = [{ id: "n1", title: "A" }];
    const nodes = [{ id: "n1", type: "star", cluster_id: "c1" }];
    const clusters = [{ id: "c1", name: "Cluster", color: "#fff" }];
    expect(groupNotesByClusterForStyle(notes, nodes, clusters, "classic")).toBeNull();
    expect(groupNotesByClusterForStyle(notes, nodes, clusters, "light")).not.toBeNull();
  });

  it("recognizes a list selection that the active cluster filter would hide", () => {
    const nodes = [
      { id: "inside", cluster_id: "c1" },
      { id: "outside", cluster_id: "c2" },
    ];
    expect(selectionEscapesClusterFilter(nodes, "c1", "outside")).toBe(true);
    expect(selectionEscapesClusterFilter(nodes, "c1", "inside")).toBe(false);
    expect(selectionEscapesClusterFilter(nodes, null, "outside")).toBe(false);
  });
});
