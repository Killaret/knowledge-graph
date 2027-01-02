import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { render, cleanup, fireEvent } from "@testing-library/svelte";
import { tick } from "svelte";
import type { GraphDeltaData, GraphNode, GraphLink } from "$shared/api/graph";
import { transformRawGraph } from "$shared/services/graphLoader";
import { graphStore } from "$shared/stores/graph.svelte";

import { getGraphStyle, setGraphStyle } from "$entities/graph-canvas/lib/light/style";

// Classic look: these tests describe the classic renderer and its geometry
// (fit capped at 1:1, icon drawers). The light style (GRAPH-LIGHT-1) has its
// own tests in entities/graph-canvas/lib/light.
const styleBefore = getGraphStyle();
beforeAll(() => setGraphStyle("classic"));
afterAll(() => setGraphStyle(styleBefore));

// Shared state for the d3-force mock
const mockState = {
  simulationNodes: [] as any[],
  simulationLinks: [] as any[],
  tickCallback: null as (() => void) | null,
  endCallback: null as (() => void) | null,
  simulation: null as any,
};

// Unmock animation.ts so the real onUpdate callback runs; GraphCanvas is loaded
// dynamically in beforeAll so the unmock takes effect before import.
vi.unmock("$entities/graph-canvas/lib/animation.ts");

vi.mock("d3-force", () => {
  const createMockSimulation = () => {
    const sim: any = {
      nodes: vi.fn((n?: any[]) => {
        if (n) {
          // Real d3 keeps the passed node objects in place — preserve the
          // same references for nodes the simulation already holds so tests
          // can tell an in-place update from a rebuild.
          const existing = new Set(mockState.simulationNodes);
          mockState.simulationNodes = n.map((node, i) =>
            existing.has(node)
              ? node
              : {
                  ...node,
                  x: node.x ?? 400 + i * 50,
                  y: node.y ?? 300 + i * 30,
                }
          );
        }
        return mockState.simulationNodes;
      }),
      tick: vi.fn(() => sim),
      force: vi.fn(() => sim),
      alphaDecay: vi.fn(() => sim),
      on: vi.fn((event: string, cb: () => void) => {
        if (event === "tick") mockState.tickCallback = cb;
        if (event === "end") mockState.endCallback = cb;
        return sim;
      }),
      alpha: vi.fn((value?: number) => {
        if (value === undefined) return sim.alphaValue ?? 1;
        sim.alphaValue = value;
        return sim;
      }),
      restart: vi.fn(() => {
        if (mockState.tickCallback) mockState.tickCallback();
        return sim;
      }),
      stop: vi.fn(() => {
        mockState.tickCallback = null;
        mockState.endCallback = null;
        return sim;
      }),
    };
    mockState.simulation = sim;
    return sim;
  };

  const forceSimulation = vi.fn((nodes?: any[]) => {
    const sim = createMockSimulation();
    if (nodes) {
      sim.nodes(nodes);
    }
    return sim;
  });

  const forceLink = vi.fn((links?: any[]) => {
    if (links) mockState.simulationLinks = links;
    const linkForce: any = {
      id: vi.fn(() => linkForce),
      distance: vi.fn(() => linkForce),
      strength: vi.fn(() => linkForce),
      links: vi.fn(() => mockState.simulationLinks),
    };
    return linkForce;
  });

  const forceManyBody = vi.fn(() => ({
    strength: vi.fn((obj: any) => obj),
  }));
  const forceCenter = vi.fn(() => ({
    strength: vi.fn((obj: any) => obj),
  }));
  const forceCollide = vi.fn(() => ({
    radius: vi.fn((obj: any) => obj),
  }));

  return {
    forceSimulation,
    forceLink,
    forceManyBody,
    forceCenter,
    forceCollide,
  };
});

// Pre-position nodes so the initial transform is predictable and interactions
// can target known screen coordinates.
const mockNodes: any[] = [
  {
    id: "1",
    title: "Node 1",
    type: "star",
    x: 200,
    y: 300,
    fx: 200,
    fy: 300,
  },
  {
    id: "2",
    title: "Node 2",
    type: "planet",
    x: 600,
    y: 300,
    fx: 600,
    fy: 300,
  },
  {
    id: "3",
    title: "Node 3",
    type: "comet",
    x: 400,
    y: 100,
    fx: 400,
    fy: 100,
  },
  { id: "0", title: "Knowledge Core", type: "technical", x: 60, y: 60, fx: 60, fy: 60 },
];

const mockLinks: any[] = [
  { source: "1", target: "2", link_type: "reference", weight: 0.8 },
  { source: "2", target: "3", link_type: "dependency", weight: 0.6 },
];

let GraphCanvas: any;

function flushMicrotasks(): Promise<void> {
  return tick();
}

function getScreenPoint(worldX: number, worldY: number, transform: any) {
  return {
    x: worldX * transform.k + transform.x,
    y: worldY * transform.k + transform.y,
  };
}

beforeAll(async () => {
  GraphCanvas = (await import("$widgets/graph-canvas/GraphCanvas.svelte")).default;
});

describe("GraphCanvas events", () => {
  let renderResult: any;

  beforeEach(async () => {
    mockState.simulationNodes = [];
    mockState.simulationLinks = [];
    mockState.tickCallback = null;
    mockState.endCallback = null;

    // Rich enough CanvasRenderingContext2D mock for the renderer
    const ctx: any = {
      beginPath: vi.fn(),
      arc: vi.fn(),
      ellipse: vi.fn(),
      quadraticCurveTo: vi.fn(),
      fill: vi.fn(),
      stroke: vi.fn(),
      moveTo: vi.fn(),
      lineTo: vi.fn(),
      clearRect: vi.fn(),
      save: vi.fn(),
      restore: vi.fn(),
      translate: vi.fn(),
      scale: vi.fn(),
      rotate: vi.fn(),
      setTransform: vi.fn(),
      setLineDash: vi.fn(),
      fillText: vi.fn(),
      strokeText: vi.fn(),
      measureText: vi.fn(() => ({ width: 100 })),
      closePath: vi.fn(),
      rect: vi.fn(),
      fillRect: vi.fn(),
      strokeRect: vi.fn(),
      clip: vi.fn(),
      roundRect: vi.fn(),
      createLinearGradient: vi.fn(() => ({ addColorStop: vi.fn() })),
      createRadialGradient: vi.fn(() => ({ addColorStop: vi.fn() })),
      getImageData: vi.fn(() => ({ data: new Uint8ClampedArray(4) })),
      putImageData: vi.fn(),
      drawImage: vi.fn(),
      fillStyle: "",
      strokeStyle: "",
      lineWidth: 1,
      lineDashOffset: 0,
      globalAlpha: 1,
      font: "10px sans-serif",
      textAlign: "left",
      textBaseline: "alphabetic",
      shadowColor: "",
      shadowBlur: 0,
      shadowOffsetX: 1,
      shadowOffsetY: 1,
      imageSmoothingEnabled: true,
      imageSmoothingQuality: "low",
      lineCap: "butt",
      lineJoin: "miter",
    };

    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation((contextId) =>
      contextId === "2d" ? ctx : null
    );

    vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({
      x: 0,
      y: 0,
      width: 800,
      height: 600,
      top: 0,
      left: 0,
      right: 800,
      bottom: 600,
      toJSON: () => ({}),
    } as any);

    class MockResizeObserver {
      constructor(private callback: any) {}
      observe() {
        this.callback([], this);
      }
      unobserve() {}
      disconnect() {}
    }

    class MockTouch {
      [key: string]: any;
      constructor(init: any) {
        Object.assign(this, init);
      }
    }

    class MockTouchEvent extends Event {
      [key: string]: any;
      constructor(type: string, init: any = {}) {
        super(type, init);
        this.touches = init.touches ?? [];
        this.changedTouches = init.changedTouches ?? [];
        this.targetTouches = init.targetTouches ?? [];
      }
    }

    vi.stubGlobal("ResizeObserver", MockResizeObserver);
    vi.stubGlobal(
      "requestAnimationFrame",
      vi.fn(() => 1)
    );
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    vi.stubGlobal("Touch", MockTouch);
    vi.stubGlobal("TouchEvent", MockTouchEvent);

    vi.useFakeTimers();

    renderResult = render(GraphCanvas, {
      props: {
        nodes: mockNodes as GraphNode[],
        links: mockLinks as GraphLink[],
      },
    });

    await flushMicrotasks();
    vi.advanceTimersByTime(100);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("initializes simulation and exposes debug helpers", () => {
    expect(window.__graphCanvas).toBeDefined();
    expect(window.__graphCanvas!.getSimulationNodes().length).toBe(4);
    expect(window.__graphCanvas!.isSimulationRunning!()).toBe(true);
    expect(window.__graphCanvas!.simulationAlpha!()).toBe(1);
    expect(typeof window.__graphCanvas!.getCaptionProbes).toBe("function");
  });

  it("renders the canvas and overlay, without legacy top bar", () => {
    const { container } = renderResult;
    expect(container.querySelector("canvas")).toBeTruthy();
    expect(container.querySelector('[data-testid="graph-top-bar"]')).toBeFalsy();
  });

  it("pauses the simulation while hidden and resumes it when visible", async () => {
    const simulation = mockState.simulation;
    const initialRestartCalls = simulation.restart.mock.calls.length;
    const initialStopCalls = simulation.stop.mock.calls.length;
    let hidden = false;
    const originalHidden = Object.getOwnPropertyDescriptor(document, "hidden");
    Object.defineProperty(document, "hidden", {
      configurable: true,
      get: () => hidden,
    });

    try {
      hidden = true;
      document.dispatchEvent(new Event("visibilitychange"));
      expect(simulation.stop).toHaveBeenCalledTimes(initialStopCalls + 1);

      hidden = false;
      document.dispatchEvent(new Event("visibilitychange"));
      expect(simulation.restart).toHaveBeenCalledTimes(initialRestartCalls + 1);
    } finally {
      if (originalHidden) {
        Object.defineProperty(document, "hidden", originalHidden);
      } else {
        delete (document as { hidden?: boolean }).hidden;
      }
    }
  });

  it("fires onNodeClick and selects a node", async () => {
    const onNodeClick = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onNodeClick,
    });
    await flushMicrotasks();

    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);

    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("mouseup", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("click", { clientX: p1.x, clientY: p1.y }));

    expect(onNodeClick).toHaveBeenCalledWith({
      id: "1",
      title: "Node 1",
      type: "star",
    });
  });

  it("deletes the selected node on Delete key", async () => {
    const onNodeClick = vi.fn();
    const onNoteDelete = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onNodeClick,
      onNoteDelete,
    });
    await flushMicrotasks();

    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);

    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("mouseup", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("click", { clientX: p1.x, clientY: p1.y }));

    fireEvent.keyDown(window, { key: "Delete" });

    expect(onNoteDelete).toHaveBeenCalledWith("1");
  });

  it("opens help when clicking the technical node", async () => {
    const { container } = renderResult;
    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const pt = getScreenPoint(60, 60, transform);

    fireEvent.click(canvas, { clientX: pt.x, clientY: pt.y });
    await flushMicrotasks();

    expect(container.querySelector('[data-testid="help-modal"]')).toBeTruthy();

    const closeBtn = container.querySelector(".close-btn");
    expect(closeBtn).toBeTruthy();
    (closeBtn as HTMLElement).click();
    await flushMicrotasks();

    expect(container.querySelector('[data-testid="help-modal"]')).toBeFalsy();
  });

  it("creates a note from the ghost node", async () => {
    const onNoteCreate = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onNoteCreate,
    });
    await flushMicrotasks();

    fireEvent.keyDown(window, { key: "n" });
    await flushMicrotasks();

    const titleInput = container.querySelector(
      '[data-testid="ghost-note-title"]'
    ) as HTMLInputElement;
    expect(titleInput).toBeTruthy();

    await fireEvent.input(titleInput, { target: { value: "New Note" } });

    const createBtn = container.querySelector('[data-testid="ghost-note-create"]');
    expect(createBtn).toBeTruthy();
    (createBtn as HTMLElement).click();

    expect(onNoteCreate).toHaveBeenCalledWith({
      title: "New Note",
      content: "",
      type: "star",
    });
  });

  it("cancels note creation", async () => {
    const onNoteCreate = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onNoteCreate,
    });
    await flushMicrotasks();

    fireEvent.keyDown(window, { key: "n" });
    await flushMicrotasks();

    const cancelBtn = container.querySelector('[data-testid="ghost-note-cancel"]');
    expect(cancelBtn).toBeTruthy();
    (cancelBtn as HTMLElement).click();
    await flushMicrotasks();

    expect(onNoteCreate).not.toHaveBeenCalled();
    expect(container.querySelector('[data-testid="ghost-note-form"]')).toBeFalsy();
  });

  it("creates a link by dragging between nodes", async () => {
    const onLinkCreate = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onLinkCreate,
    });
    await flushMicrotasks();

    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);
    const p2 = getScreenPoint(600, 300, transform);

    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("mousemove", { clientX: p2.x, clientY: p2.y }));
    canvas.dispatchEvent(new MouseEvent("mouseup", { clientX: p2.x, clientY: p2.y }));
    await flushMicrotasks();

    const createBtn = container.querySelector('[data-testid="link-form-create"]');
    expect(createBtn).toBeTruthy();
    (createBtn as HTMLElement).click();

    expect(onLinkCreate).toHaveBeenCalledWith({
      source: "1",
      target: "2",
      link_type: "related",
      weight: 0.5,
    });
  });

  it("cancels link creation", async () => {
    const onLinkCreate = vi.fn();
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      onLinkCreate,
    });
    await flushMicrotasks();

    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);
    const p2 = getScreenPoint(600, 300, transform);

    canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: p1.x, clientY: p1.y }));
    canvas.dispatchEvent(new MouseEvent("mousemove", { clientX: p2.x, clientY: p2.y }));
    canvas.dispatchEvent(new MouseEvent("mouseup", { clientX: p2.x, clientY: p2.y }));
    await flushMicrotasks();

    const cancelBtn = container.querySelector('[data-testid="link-form-cancel"]');
    expect(cancelBtn).toBeTruthy();
    (cancelBtn as HTMLElement).click();
    await flushMicrotasks();

    expect(onLinkCreate).not.toHaveBeenCalled();
    expect(container.querySelector('[data-testid="link-form"]')).toBeFalsy();
  });

  it("preserves promoted-link provenance from graph response to delete callback", async () => {
    const onLinkEdit = vi.fn();
    const onLinkDelete = vi.fn();
    const graph = transformRawGraph({
      nodes: mockNodes as GraphNode[],
      links: [
        {
          id: "promoted-link",
          source: "1",
          target: "2",
          link_type: "reference",
          weight: 0.8,
          source_type: "user",
          gamma_origin: true,
        },
      ],
    });
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: graph.links,
      onLinkEdit,
      onLinkDelete,
    });
    await flushMicrotasks();

    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    // midpoint of link 1-2 in world coords is (400, 300)
    const midpoint = getScreenPoint(400, 300, transform);

    canvas.dispatchEvent(
      new MouseEvent("mousemove", {
        clientX: midpoint.x,
        clientY: midpoint.y,
      })
    );

    vi.advanceTimersByTime(150);
    await flushMicrotasks();

    const editBtn = container.querySelector(".link-tooltip .edit-btn");
    expect(editBtn).toBeTruthy();
    fireEvent.mouseDown(editBtn as HTMLElement);

    expect(onLinkEdit).toHaveBeenCalledWith(
      expect.objectContaining({
        source: "1",
        target: "2",
        link_type: "reference",
      })
    );

    // Hover the link again to test delete
    canvas.dispatchEvent(
      new MouseEvent("mousemove", {
        clientX: midpoint.x,
        clientY: midpoint.y,
      })
    );
    vi.advanceTimersByTime(150);
    await flushMicrotasks();

    const deleteBtn = container.querySelector(".link-tooltip .delete-btn");
    expect(deleteBtn).toBeTruthy();
    fireEvent.mouseDown(deleteBtn as HTMLElement);

    expect(onLinkDelete).toHaveBeenCalledWith(
      expect.objectContaining({
        source: "1",
        target: "2",
        link_type: "reference",
        source_type: "user",
        gamma_origin: true,
      })
    );
  });

  it("exposes a controller for external control panels", () => {
    expect(window.__graphCanvas).toBeDefined();
  });

  it("searches, focuses matches, and closes search", async () => {
    const { rerender, container } = renderResult;
    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
    });
    await flushMicrotasks();

    fireEvent.keyDown(window, { key: "f" });
    await flushMicrotasks();

    const searchBox = container.querySelector('[data-testid="search-box"]') as HTMLElement;
    expect(searchBox).toBeTruthy();

    const input = searchBox?.querySelector("input");
    expect(input).toBeTruthy();
    await fireEvent.input(input as HTMLInputElement, {
      target: { value: "Node 1" },
    });
    await flushMicrotasks();

    // Overlay shows the match count once the search query is processed.
    expect(searchBox.textContent).toContain("1/1");

    const transformBefore = window.__graphCanvas!.transform;
    fireEvent.keyDown(window, { key: "Enter" });
    await flushMicrotasks();

    // Enter cycles to the first match and re-centers the view.
    expect(transformBefore.x).toBeCloseTo(160, 1);
    expect(transformBefore.y).toBeCloseTo(-60, 1);

    fireEvent.keyDown(window, { key: "Escape" });
    await flushMicrotasks();

    expect(container.querySelector('[data-testid="search-box"]')).toBeFalsy();
  });

  it("keeps only one canvas overlay open: context menu closes graph search", async () => {
    const { container } = renderResult;
    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);

    fireEvent.keyDown(window, { key: "f" });
    await flushMicrotasks();
    expect(container.querySelector('[data-testid="search-box"]')).toBeTruthy();

    canvas.dispatchEvent(
      new MouseEvent("contextmenu", { clientX: p1.x, clientY: p1.y, bubbles: true })
    );
    await flushMicrotasks();

    expect(container.querySelector(".graph-node-context-menu")).toBeTruthy();
    expect(container.querySelector('[data-testid="search-box"]')).toBeFalsy();
  });

  it("keeps only one canvas overlay open: graph search closes the context menu", async () => {
    const { container } = renderResult;
    const canvas = container.querySelector("canvas") as HTMLCanvasElement;
    const transform = window.__graphCanvas!.transform;
    const p1 = getScreenPoint(200, 300, transform);

    canvas.dispatchEvent(
      new MouseEvent("contextmenu", { clientX: p1.x, clientY: p1.y, bubbles: true })
    );
    await flushMicrotasks();
    expect(container.querySelector(".graph-node-context-menu")).toBeTruthy();

    fireEvent.keyDown(window, { key: "f" });
    await flushMicrotasks();

    expect(container.querySelector('[data-testid="search-box"]')).toBeTruthy();
    expect(container.querySelector(".graph-node-context-menu")).toBeFalsy();
  });

  it("turning model suggestions on closes graph search without hiding the toggle state", async () => {
    const { container } = renderResult;
    graphStore.showAutoLinks = false;

    fireEvent.keyDown(window, { key: "f" });
    await flushMicrotasks();
    expect(container.querySelector('[data-testid="search-box"]')).toBeTruthy();

    fireEvent.click(container.querySelector('[data-testid="auto-links-toggle"]') as HTMLElement);
    await flushMicrotasks();

    expect(container.querySelector('[data-testid="search-box"]')).toBeFalsy();
    expect(container.querySelector('[data-testid="auto-links-toggle"]')).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  });

  it("starts the link legend collapsed and expanding it closes graph search", async () => {
    const { container } = renderResult;

    expect(container.querySelector(".link-type-legend .legend-content")).toBeFalsy();

    fireEvent.keyDown(window, { key: "f" });
    await flushMicrotasks();
    expect(container.querySelector('[data-testid="search-box"]')).toBeTruthy();

    fireEvent.click(container.querySelector(".link-type-legend .legend-header") as HTMLElement);
    await flushMicrotasks();

    expect(container.querySelector(".link-type-legend .legend-content")).toBeTruthy();
    expect(container.querySelector('[data-testid="search-box"]')).toBeFalsy();
  });

  it("handles touchstart and reports browser/ctx metrics", async () => {
    const { container } = renderResult;
    const canvas = container.querySelector("canvas") as HTMLCanvasElement;

    canvas.dispatchEvent(
      new (window as any).TouchEvent("touchstart", {
        touches: [new (window as any).Touch({ clientX: 60, clientY: 60 })],
        bubbles: true,
      })
    );

    // Touchstart should not throw and should exercise getCtx/getWidth/getHeight.
    expect(canvas).toBeTruthy();
  });

  it("applies delta updates to the simulation", async () => {
    const { rerender } = renderResult;
    // SYNC-1 stage B: the parent merges the delta into its props (PreloadService)
    // and passes the delta itself, so the canvas applies it in place — the new
    // node is both in `nodes` and in `added_nodes`.
    const delta: GraphDeltaData = {
      added_nodes: [{ id: "5", title: "Delta Node", type: "star" }],
    };

    rerender({
      nodes: [...mockNodes, { id: "5", title: "Delta Node", type: "star" }] as GraphNode[],
      links: mockLinks as GraphLink[],
      delta,
    });
    await flushMicrotasks();

    expect(window.__graphCanvas!.getSimulationNodes().length).toBe(5);
  });

  it("applies delta in place after the simulation settled (SYNC-1 B.1)", async () => {
    const { rerender } = renderResult;
    const before = window.__graphCanvas!.getSimulationNodes();
    expect(before.length).toBe(4);
    const pos1 = (() => {
      const n = before.find((n: any) => n.id === "1");
      return { x: n!.x, y: n!.y };
    })();

    // The idle state of an open graph: fade finished, isRunning is false, but
    // the simulation object still holds the laid-out nodes. A delta must land
    // on these same objects — a rebuild would replace them all.
    window.__graphCanvas!.stopSimulation!();

    const delta: GraphDeltaData = {
      added_nodes: [{ id: "5", title: "Delta Node", type: "star" }],
      updated_nodes: [{ id: "1", title: "Node 1 renamed", type: "star", x: 9999, y: 9999 }],
    };

    rerender({
      nodes: [
        { ...mockNodes[0], title: "Node 1 renamed" },
        ...mockNodes.slice(1),
        { id: "5", title: "Delta Node", type: "star" },
      ] as GraphNode[],
      links: mockLinks as GraphLink[],
      delta,
    });
    await flushMicrotasks();

    const after = window.__graphCanvas!.getSimulationNodes();
    expect(after.length).toBe(5);
    const before1 = before.find((n: any) => n.id === "1");
    const after1 = after.find((n: any) => n.id === "1");
    // Same object → in-place update, not a rebuild of the simulation.
    expect(after1).toBe(before1);
    // The rename reaches the canvas even though the sim was stopped.
    expect(after1!.title).toBe("Node 1 renamed");
    // SYNC-1 review no. 3: delta x/y are server-layout coords — the live
    // simulation position must not be overwritten by them.
    expect(after1!.x).toBe(pos1.x);
    expect(after1!.y).toBe(pos1.y);
  });

  it("marks the graph unstable while an incremental delta reheats the simulation", async () => {
    const { rerender } = renderResult;
    window.__graphCanvas!.stopSimulation!();
    expect(window.__graphCanvas!.isStable!()).toBe(true);

    const delta: GraphDeltaData = {
      added_nodes: [{ id: "5", title: "Delta Node", type: "star" }],
    };
    rerender({
      nodes: [...mockNodes, { id: "5", title: "Delta Node", type: "star" }] as GraphNode[],
      links: mockLinks as GraphLink[],
      delta,
    });
    await flushMicrotasks();

    expect(window.__graphCanvas!.getSimulationNodes().length).toBe(5);
    expect(window.__graphCanvas!.isStable!()).toBe(false);
  });

  it("does not inject delta nodes outside the filtered view", async () => {
    const { rerender } = renderResult;
    // The delta names a node the filtered props do not contain (e.g. a type
    // filter hid it) — it must not appear in the live simulation.
    const delta: GraphDeltaData = {
      added_nodes: [{ id: "5", title: "Hidden Node", type: "star" }],
    };

    rerender({
      nodes: mockNodes as GraphNode[],
      links: mockLinks as GraphLink[],
      delta,
    });
    await flushMicrotasks();

    expect(window.__graphCanvas!.getSimulationNodes().length).toBe(4);
  });

  it("fires delayed resize, inactivity, and getKeyLines timers", async () => {
    const { container } = renderResult;
    const canvas = container.querySelector("canvas") as HTMLCanvasElement;

    // Delayed resize already covered by beforeEach advance of 100ms; ensure no
    // errors and advance the remaining timers.
    vi.advanceTimersByTime(10000);
    await flushMicrotasks();

    // Trigger updateActivity to schedule the getKeyLines inactivity callback.
    canvas.dispatchEvent(new MouseEvent("mousemove", { clientX: 100, clientY: 100 }));

    vi.advanceTimersByTime(10000);
    await flushMicrotasks();

    vi.advanceTimersByTime(4000);
    await flushMicrotasks();

    // Should not throw and timers should have fired.
    expect(canvas).toBeTruthy();
  });
});
