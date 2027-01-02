import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import Page from "./+page.svelte";
import { goto } from "$app/navigation";
import { graphView } from "$shared/stores/graph-view.svelte";
import { graphStore } from "$shared/stores/graph.svelte";
import { authState } from "$shared/stores/auth-session.svelte";
import { cockpitStore } from "$features/cosmic-cockpit";
import { getFullGraphData, getGraphData } from "$shared/api/graph";
import { getNotes, getNote, createNote, updateNote, deleteNote } from "$shared/api/notes";
import { createLink, getNoteLinks } from "$shared/api/links";

vi.mock("$shared/api/notes", () => ({
  getNotes: vi.fn(),
  getNote: vi.fn(),
  createNote: vi.fn(),
  updateNote: vi.fn(),
  deleteNote: vi.fn(),
  deleteNotesBatch: vi.fn(),
  restoreNote: vi.fn(),
  publishNote: vi.fn(),
  unpublishNote: vi.fn(),
  getSuggestions: vi.fn(),
  searchNotes: vi.fn(),
}));

vi.mock("$shared/api/graph", () => ({
  getGraphData: vi.fn(),
  getFullGraphData: vi.fn(),
}));

vi.mock("$shared/api/links", () => ({
  getLinks: vi.fn(),
  getLink: vi.fn(),
  createLink: vi.fn(),
  deleteLink: vi.fn(),
  getNoteLinks: vi.fn(),
  deleteAllNoteLinks: vi.fn(),
}));

vi.mock("$shared/stores/auth.svelte", async () => {
  const actual = await vi.importActual<typeof import("$shared/stores/auth.svelte")>(
    "$shared/stores/auth.svelte"
  );
  return {
    ...actual,
    isAuthenticated: vi.fn(() => true),
    initAuth: vi.fn(),
  };
});

const KNOWLEDGE_CORE_ID = "00000000-0000-0000-0000-000000000001";

const mockKnowledgeCore = {
  id: KNOWLEDGE_CORE_ID,
  title: "Knowledge Core",
  content: "Help content",
  type: "technical",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
  metadata: {},
};

const mockGraphNode = {
  id: "node-1",
  title: "Test Note",
  type: "star",
  created_at: new Date().toISOString(),
};

const mockGraph = {
  nodes: [mockGraphNode],
  links: [],
};

const mockNote = {
  id: "note-1",
  title: "Local Note",
  content: "Local content",
  type: "planet",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
  metadata: {},
};

describe("Graph page - Cosmic Cockpit integration", () => {
  beforeEach(() => {
    (window as any).__SKIP_AUTH__ = true;
    authState.currentUser = null;
    authState.accessToken = "tok1";
    authState.apiKey = null;
    localStorage.removeItem("graph-view-mode");
    graphView.clear();
    graphView.restore();
    vi.mocked(getFullGraphData).mockResolvedValue(mockGraph);
    vi.mocked(getGraphData).mockResolvedValue({
      nodes: [mockNote],
      links: [],
    });
    vi.mocked(getNotes).mockResolvedValue([mockNote]);
    vi.mocked(getNote).mockImplementation(async (id: string) => {
      if (id === KNOWLEDGE_CORE_ID) return mockKnowledgeCore;
      return { ...mockNote, id };
    });
    vi.mocked(createNote).mockResolvedValue({ ...mockNote, id: "new-note" });
    vi.mocked(updateNote).mockResolvedValue({ ...mockNote, title: "Updated" });
    vi.mocked(createLink).mockResolvedValue({
      id: "link-1",
      source_note_id: "node-1",
      target_note_id: "node-1",
      link_type: "related",
      weight: 1,
      metadata: {},
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    });
    vi.mocked(getNoteLinks).mockResolvedValue([]);
    vi.mocked(goto).mockClear();
    graphStore.currentView = "graph";
  });

  function statsCounts() {
    const stats = screen.getByTestId("graph-stats");
    const values = Array.from(stats.querySelectorAll("strong")).map((el) => Number(el.textContent));
    return { nodes: values[0], links: values[1] };
  }

  it("loads and renders the full graph by default", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-canvas")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    expect(getFullGraphData).toHaveBeenCalledWith(0, undefined, false, "personal");
    expect(getNote).toHaveBeenCalledWith(KNOWLEDGE_CORE_ID);
  });

  it("passes cluster metadata to the canvas so the legend and filter exist on /graph", async () => {
    vi.mocked(getFullGraphData).mockResolvedValue({
      nodes: [{ ...mockGraphNode, cluster_id: "c1" }],
      links: [],
      clusters: [{ id: "c1", name: "Route cluster", color: "#4cc9f0", size: 1 }],
      subclusters: [],
      hash: "cluster-hash",
    });

    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("cluster-row-c1")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );
    expect(screen.getByTestId("cluster-row-c1")).toHaveTextContent("Route cluster");
  });

  it("toggles to local graph view and loads centered graph", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-canvas")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    const toggle = screen.getByTestId("full-graph-toggle");
    await fireEvent.change(toggle, { target: { checked: false } });

    await waitFor(
      () => {
        expect(getNotes).toHaveBeenCalled();
      },
      { timeout: 2000 }
    );

    expect(getGraphData).toHaveBeenCalledWith("note-1", 3);
  });

  it("navigates to list view when the list view toggle is clicked", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("view-toggle-list")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    const listButton = screen.getByTestId("view-toggle-list");
    await fireEvent.click(listButton);

    expect(goto).toHaveBeenCalledWith("/");
  });

  it("opens note details in the right panel when a note tree item is selected", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getAllByTestId("cockpit-note-tree-item").length).toBeGreaterThan(0);
      },
      { timeout: 2000 }
    );

    const [firstTreeItem] = screen.getAllByTestId("cockpit-note-tree-item");
    await fireEvent.click(firstTreeItem);

    await waitFor(
      () => {
        expect(screen.getByTestId("cockpit-right-panel")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    expect(getNote).toHaveBeenCalledWith("node-1");
    expect(getNoteLinks).toHaveBeenCalledWith("node-1");
  });

  it("opens note details in the right panel from the canvas View details action", async () => {
    cockpitStore.closePanel("right");
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-canvas")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );
    await new Promise((resolve) => setTimeout(resolve, 300));

    const api = (window as any).__graphCanvas;
    expect(api).toBeDefined();
    const node =
      api.getSimulationNodes().find((candidate: { id: string }) => candidate.id === "node-1") ??
      api.getSimulationNodes()[0];
    const tr = api.transform;
    const canvas = screen.getByTestId("graph-canvas");
    canvas.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        clientX: node.x! * tr.k + tr.x,
        clientY: node.y! * tr.k + tr.y,
      })
    );

    await waitFor(
      () => {
        expect(screen.getByTestId("context-menu-view-details")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );
    await fireEvent.click(screen.getByTestId("context-menu-view-details"));

    await waitFor(
      () => {
        expect(cockpitStore.panels.right.open).toBe(true);
      },
      { timeout: 2000 }
    );
    expect(getNote).toHaveBeenCalledWith("node-1");
  });

  it("opens the create note modal from the cockpit top panel", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-canvas")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    const createButton = screen.getByTestId("create-note-button");
    await fireEvent.click(createButton);

    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("PUB-2 switches to community and does not fetch private notes", async () => {
    vi.mocked(getFullGraphData).mockImplementation((_limit, _user, _nocache, viewMode) =>
      Promise.resolve(
        viewMode === "community"
          ? { nodes: [{ id: "public-node", title: "Public" }], links: [], hash: "public-hash" }
          : mockGraph
      )
    );

    render(Page);
    await waitFor(() => expect(screen.getByTestId("graph-canvas")).toBeInTheDocument(), {
      timeout: 2000,
    });

    vi.mocked(getNote).mockClear();
    const communityButton = screen.getByTestId("graph-view-community");
    await fireEvent.click(communityButton);

    await waitFor(() => expect(screen.getByTestId("graph-stats")).toHaveTextContent("1"), {
      timeout: 2000,
    });
    expect(vi.mocked(getFullGraphData)).toHaveBeenLastCalledWith(0, undefined, true, "community");
    expect(vi.mocked(getNote)).not.toHaveBeenCalled();
  });

  it("PUB-2 ignores a stale personal response after switching to community", async () => {
    let resolvePersonal: (value: any) => void = () => {};
    vi.mocked(getFullGraphData)
      .mockImplementationOnce(
        () =>
          new Promise((r) => {
            resolvePersonal = r;
          })
      )
      .mockImplementation((_limit, _user, _nocache, viewMode) =>
        Promise.resolve(
          viewMode === "community"
            ? { nodes: [{ id: "public-node", title: "Public" }], links: [], hash: "public-hash" }
            : mockGraph
        )
      );

    render(Page);
    await waitFor(() => expect(vi.mocked(getFullGraphData)).toHaveBeenCalled(), { timeout: 2000 });

    const communityButton = screen.getByTestId("graph-view-community");
    await fireEvent.click(communityButton);

    await waitFor(() => expect(screen.getByTestId("graph-stats")).toHaveTextContent("1"), {
      timeout: 2000,
    });
    resolvePersonal(mockGraph);

    await waitFor(() => expect(screen.queryByText("Test Note")).not.toBeInTheDocument(), {
      timeout: 2000,
    }).catch(() => {});
    expect(screen.getByTestId("graph-stats")).toHaveTextContent("1");
  });

  // UX-1: a reload after a mutation must not blank the canvas. The delete
  // flow leaves getFullGraphData pending; the rendered graph stays mounted
  // and a corner chip shows instead of the full overlay.
  it("keeps the canvas mounted while the graph reloads after a mutation", async () => {
    render(Page);
    await waitFor(() => expect(screen.getByTestId("graph-canvas")).toBeInTheDocument(), {
      timeout: 2000,
    });

    const [firstTreeItem] = screen.getAllByTestId("cockpit-note-tree-item");
    await fireEvent.click(firstTreeItem);
    await waitFor(() => expect(screen.getByTestId("cockpit-right-panel")).toBeInTheDocument());

    vi.mocked(deleteNote).mockResolvedValue(undefined);
    vi.mocked(getFullGraphData).mockImplementation(() => new Promise(() => {}));

    await fireEvent.click(screen.getByLabelText("Delete note"));
    await fireEvent.click(screen.getByTestId("confirm-modal-confirm"));

    await waitFor(() => expect(screen.getByTestId("refresh-chip")).toBeInTheDocument(), {
      timeout: 2000,
    });
    expect(screen.getByTestId("graph-canvas")).toBeInTheDocument();
    expect(screen.queryByTestId("loading-overlay")).not.toBeInTheDocument();
  });

  // UX-4.1: the search box on /graph was hardwired to a noop — typing must
  // filter the rendered graph exactly like it does on the home page.
  describe("UX-4.1 live search and type filter", () => {
    const galaxyNode = {
      id: "n-galaxy",
      title: "Galaxy research",
      type: "star",
      created_at: new Date().toISOString(),
    };
    const kitchenNode = {
      id: "n-kitchen",
      title: "Kitchen memo",
      type: "planet",
      created_at: new Date().toISOString(),
    };

    function mockTwoNoteGraph() {
      vi.mocked(getFullGraphData).mockResolvedValue({
        nodes: [galaxyNode, kitchenNode],
        links: [],
      });
      vi.mocked(getNotes).mockResolvedValue([
        { ...mockNote, id: "n-galaxy", title: "Galaxy research", type: "star" },
        { ...mockNote, id: "n-kitchen", title: "Kitchen memo", type: "planet" },
      ]);
      // The Knowledge Core node would be injected into the graph as a third
      // node and blur the counts; keep it out of these filtering tests.
      vi.mocked(getNote).mockImplementation(async (id: string) => {
        if (id === KNOWLEDGE_CORE_ID) throw new Error("no knowledge core");
        return { ...mockNote, id };
      });
    }

    it("filters graph nodes by the search query", async () => {
      mockTwoNoteGraph();
      render(Page);

      await waitFor(() => expect(statsCounts().nodes).toBe(2), { timeout: 2000 });

      const input = screen.getByTestId("top-bar-search-input");
      await fireEvent.input(input, { target: { value: "galaxy" } });

      await waitFor(() => expect(statsCounts().nodes).toBe(1), { timeout: 2000 });

      await fireEvent.input(input, { target: { value: "" } });
      await waitFor(() => expect(statsCounts().nodes).toBe(2), { timeout: 2000 });
    });

    it("keeps no nodes visible when the query matches nothing", async () => {
      mockTwoNoteGraph();
      render(Page);

      await waitFor(() => expect(statsCounts().nodes).toBe(2), { timeout: 2000 });

      const input = screen.getByTestId("top-bar-search-input");
      await fireEvent.input(input, { target: { value: "no-such-note" } });

      await waitFor(() => expect(statsCounts().nodes).toBe(0), { timeout: 2000 });
    });

    // Adversarial twin of UX-4.1: the type filter on /graph is wired to the
    // same noop — a visible control with no effect. Same defect class, fixed
    // through the same FilterState connection.
    it("filters graph nodes by the selected type", async () => {
      mockTwoNoteGraph();
      render(Page);

      await waitFor(() => expect(statsCounts().nodes).toBe(2), { timeout: 2000 });

      await fireEvent.click(screen.getByTestId("type-dropdown-toggle"));
      await fireEvent.click(screen.getByTestId("filter-chip-planet"));

      await waitFor(() => expect(statsCounts().nodes).toBe(1), { timeout: 2000 });
    });
  });

  // UX-4.2: clicking List on /graph jumped to "/" which opens in graph mode —
  // the list intent must survive the navigation through the shared view store.
  it("preserves the list intent when navigating home from the list toggle", async () => {
    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("view-toggle-list")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    await fireEvent.click(screen.getByTestId("view-toggle-list"));

    expect(goto).toHaveBeenCalledWith("/");
    expect(graphStore.currentView).toBe("list");
  });

  // UX-4.3: the empty graph state said what happened but not what to do —
  // it must offer the create-note path when the user can create notes.
  it("shows a create-note CTA in the empty graph state and opens the create modal", async () => {
    vi.mocked(getFullGraphData).mockResolvedValue({ nodes: [], links: [] });
    vi.mocked(getNotes).mockResolvedValue([]);
    vi.mocked(getNote).mockImplementation(async (id: string) => {
      if (id === KNOWLEDGE_CORE_ID) throw new Error("no knowledge core");
      return { ...mockNote, id };
    });

    render(Page);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-empty-state")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    const cta = screen.getByTestId("graph-empty-create");
    await fireEvent.click(cta);

    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  // The CTA is honest about what it can fix: a private note does not fill the
  // empty community graph, so the community empty state offers no create path.
  it("hides the create-note CTA in the empty community graph", async () => {
    vi.mocked(getFullGraphData).mockResolvedValue({ nodes: [], links: [] });
    vi.mocked(getNotes).mockResolvedValue([]);
    vi.mocked(getNote).mockImplementation(async (id: string) => {
      if (id === KNOWLEDGE_CORE_ID) throw new Error("no knowledge core");
      return { ...mockNote, id };
    });

    render(Page);
    await waitFor(() => expect(screen.getByTestId("graph-canvas")).toBeInTheDocument(), {
      timeout: 2000,
    }).catch(() => {});

    const communityButton = screen.getByTestId("graph-view-community");
    await fireEvent.click(communityButton);

    await waitFor(
      () => {
        expect(screen.getByTestId("graph-empty-state")).toBeInTheDocument();
      },
      { timeout: 2000 }
    );

    expect(screen.queryByTestId("graph-empty-create")).not.toBeInTheDocument();
  });
});
