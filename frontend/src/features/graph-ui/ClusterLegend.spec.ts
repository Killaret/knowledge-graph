/**
 * P11-4 F3: legend evidence — filter, layer toggle, rename entry point.
 *
 * The mutations the spec names live here: the filter must not delete data
 * from the store, the layer toggle must not change the data, and a failed
 * rename must surface the server error instead of swallowing it.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, waitFor } from "@testing-library/svelte";
import ClusterLegend from "./ClusterLegend.svelte";
import { graphStore } from "$shared/stores/graph.svelte";

vi.mock("$shared/api/graph", async (importOriginal) => {
  const original = await importOriginal<typeof import("$shared/api/graph")>();
  return {
    ...original,
    renameCluster: vi.fn(),
  };
});

import { renameCluster } from "$shared/api/graph";

const clusters = [
  { id: "c1", name: "Семантика", color: "#4cc9f0", size: 12 },
  { id: "c2", name: "Хранилища", color: "#f72585", size: 8 },
];

function seedStoreData() {
  graphStore.graphData = {
    nodes: [
      { id: "n1", title: "Alpha", cluster_id: "c1" },
      { id: "n2", title: "Beta", cluster_id: "c2" },
      { id: "n3", title: "Gamma" },
    ],
    links: [{ source: "n1", target: "n2", weight: 0.5 }],
    clusters,
    subclusters: [],
  };
}

describe("ClusterLegend", () => {
  beforeEach(() => {
    cleanup();
    vi.clearAllMocks();
    graphStore.clusterFilterId = null;
    graphStore.clusterLayerVisible = true;
    seedStoreData();
  });

  afterEach(() => {
    cleanup();
    graphStore.reset();
  });

  it("lists cluster names in their colors", () => {
    render(ClusterLegend, { props: { clusters } });
    expect(screen.getByText("Семантика")).toBeInTheDocument();
    expect(screen.getByText("Хранилища")).toBeInTheDocument();
  });

  it("clicking a row isolates the cluster, clicking again releases — data untouched", async () => {
    render(ClusterLegend, { props: { clusters } });
    const nodesBefore = graphStore.graphData.nodes.length;
    const linksBefore = graphStore.graphData.links.length;

    await fireEvent.click(screen.getByTestId("cluster-row-c1"));
    expect(graphStore.clusterFilterId).toBe("c1");
    // Mutation «фильтр удаляет данные из стора» must stay red:
    expect(graphStore.graphData.nodes).toHaveLength(nodesBefore);
    expect(graphStore.graphData.links).toHaveLength(linksBefore);
    expect(graphStore.graphData.clusters).toHaveLength(2);

    await fireEvent.click(screen.getByTestId("cluster-row-c1"));
    expect(graphStore.clusterFilterId).toBeNull();
  });

  it("show-all clears the filter", async () => {
    render(ClusterLegend, { props: { clusters } });
    graphStore.clusterFilterId = "c2";
    // The button starts disabled; wait for Svelte to flush the state change.
    await waitFor(() => {
      expect((screen.getByTestId("cluster-filter-clear") as HTMLButtonElement).disabled).toBe(
        false
      );
    });
    await fireEvent.click(screen.getByTestId("cluster-filter-clear"));
    expect(graphStore.clusterFilterId).toBeNull();
  });

  it("the layer toggle flips visibility state without touching graph data", async () => {
    render(ClusterLegend, { props: { clusters } });
    const before = JSON.stringify(graphStore.graphData);
    const toggle = screen.getByTestId("cluster-layer-toggle");
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    await fireEvent.click(toggle);
    expect(graphStore.clusterLayerVisible).toBe(false);
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    // Mutation «переключатель слоя меняет состав данных» must stay red:
    expect(JSON.stringify(graphStore.graphData)).toBe(before);
  });

  it("rename saves through the API and closes the editor", async () => {
    vi.mocked(renameCluster).mockResolvedValue(undefined);
    const onRenamed = vi.fn();
    render(ClusterLegend, { props: { clusters, onRenamed } });

    await fireEvent.click(screen.getByTestId("cluster-rename-c1"));
    const input = screen.getByTestId("cluster-rename-input") as HTMLInputElement;
    await fireEvent.input(input, { target: { value: "Новое имя" } });
    await fireEvent.click(screen.getByTestId("cluster-rename-save"));

    await waitFor(() => {
      expect(renameCluster).toHaveBeenCalledWith("c1", "Новое имя");
      expect(onRenamed).toHaveBeenCalled();
    });
    expect(screen.queryByTestId("cluster-rename-input")).not.toBeInTheDocument();
  });

  it("a failed rename maps the server validation error to localized copy", async () => {
    vi.mocked(renameCluster).mockRejectedValue(new Error("name too long"));
    render(ClusterLegend, { props: { clusters } });

    await fireEvent.click(screen.getByTestId("cluster-rename-c1"));
    const input = screen.getByTestId("cluster-rename-input") as HTMLInputElement;
    await fireEvent.input(input, { target: { value: "x".repeat(201) } });
    await fireEvent.click(screen.getByTestId("cluster-rename-save"));

    await waitFor(() => {
      expect(screen.getByTestId("cluster-rename-error")).toHaveTextContent(
        "Cluster names may contain at most 200 characters"
      );
      expect(screen.getByTestId("cluster-rename-error")).not.toHaveTextContent("name too long");
    });
    // The editor stays open so the user can fix the name.
    expect(screen.getByTestId("cluster-rename-input")).toBeInTheDocument();
  });

  it("the rename input allows the documented 200-rune ceiling", async () => {
    render(ClusterLegend, { props: { clusters } });
    await fireEvent.click(screen.getByTestId("cluster-rename-c1"));
    expect(screen.getByTestId("cluster-rename-input")).toHaveAttribute("maxlength", "200");
  });

  it("Enter on the rename button does not bubble into the row filter", async () => {
    render(ClusterLegend, { props: { clusters } });
    await fireEvent.keyDown(screen.getByTestId("cluster-rename-c1"), { key: "Enter" });
    expect(graphStore.clusterFilterId).toBeNull();
  });

  it("readonly scenes have no rename entry point", () => {
    render(ClusterLegend, { props: { clusters, readonly: true } });
    expect(screen.queryByTestId("cluster-rename-c1")).not.toBeInTheDocument();
  });

  it("renders nothing without cluster data", () => {
    const { container } = render(ClusterLegend, { props: { clusters: [] } });
    expect(container.querySelector(".cluster-legend")).toBeNull();
  });
});
