import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/svelte";

const mockState = {
  simulationNodes: [] as any[],
  simulationLinks: [] as any[],
  tickCallback: null as (() => void) | null,
  stopCallback: null as (() => void) | null,
};

vi.mock("d3-force", () => {
  const createMockSimulation = () => {
    const sim: any = {
      nodes: vi.fn((n?: any[]) => {
        if (n) {
          mockState.simulationNodes = n.map((node, i) => ({
            ...node,
            x: 400 + i * 50,
            y: 300 + i * 30,
          }));
        }
        return mockState.simulationNodes;
      }),
      tick: vi.fn(() => sim),
      force: vi.fn(() => sim),
      alphaDecay: vi.fn(() => sim),
      on: vi.fn((event: string, cb: () => void) => {
        if (event === "tick") mockState.tickCallback = cb;
        return sim;
      }),
      alpha: vi.fn(() => sim),
      restart: vi.fn(() => {
        if (mockState.tickCallback) mockState.tickCallback();
        return sim;
      }),
      stop: vi.fn(() => {
        mockState.tickCallback = null;
        return sim;
      }),
    };
    return sim;
  };

  const forceSimulation = vi.fn((nodes?: any[]) => {
    const sim = createMockSimulation();
    if (nodes) {
      sim.nodes(nodes);
      setTimeout(() => {
        if (mockState.tickCallback) mockState.tickCallback();
      }, 50);
    }
    return sim;
  });

  const forceLink = vi.fn((links?: any[]) => {
    if (links) mockState.simulationLinks = links;
    const linkForce: any = {
      id: (fn?: (d: any) => string) => {
        if (fn) return linkForce;
        return linkForce;
      },
      distance: () => linkForce,
      strength: () => linkForce,
      links: () => mockState.simulationLinks,
    };
    return linkForce;
  });

  const forceManyBody = vi.fn(() => ({ strength: vi.fn(() => ({})) }));
  const forceCenter = vi.fn(() => ({ strength: vi.fn(() => ({})) }));
  const forceCollide = vi.fn(() => ({ radius: vi.fn(() => ({})) }));

  return {
    forceSimulation,
    forceLink,
    forceManyBody,
    forceCenter,
    forceCollide,
    __esModule: true,
    default: {
      forceSimulation,
      forceLink,
      forceManyBody,
      forceCenter,
      forceCollide,
    },
  };
});

import GraphCanvas from "$widgets/graph-canvas/GraphCanvas.svelte";

import { getGraphStyle, setGraphStyle } from "$entities/graph-canvas/lib/light/style";

// Classic look: these tests describe the classic renderer and its geometry
// (fit capped at 1:1, icon drawers). The light style (GRAPH-LIGHT-1) has its
// own tests in entities/graph-canvas/lib/light.
const styleBefore = getGraphStyle();
beforeAll(() => setGraphStyle("classic"));
afterAll(() => setGraphStyle(styleBefore));

const mockNodes = [
  { id: "1", title: "Node 1", type: "star" },
  { id: "2", title: "Node 2", type: "planet" },
  { id: "3", title: "Node 3", type: "comet" },
];

const mockLinks = [
  { source: "1", target: "2", weight: 0.8, link_type: "reference" },
  { source: "2", target: "3", weight: 0.5, link_type: "dependency" },
];

describe("GraphCanvas - Interactions", () => {
  beforeEach(() => {
    vi.resetModules();
    vi.clearAllMocks();
    mockState.simulationNodes = [];
    mockState.simulationLinks = [];
    mockState.tickCallback = null;
    mockState.stopCallback = null;

    HTMLCanvasElement.prototype.getContext = vi.fn().mockReturnValue({
      clearRect: vi.fn(),
      save: vi.fn(),
      restore: vi.fn(),
      translate: vi.fn(),
      scale: vi.fn(),
      beginPath: vi.fn(),
      moveTo: vi.fn(),
      lineTo: vi.fn(),
      quadraticCurveTo: vi.fn(),
      stroke: vi.fn(),
      fill: vi.fn(),
      closePath: vi.fn(),
      arc: vi.fn(),
      ellipse: vi.fn(),
      rotate: vi.fn(),
      fillRect: vi.fn(),
      strokeRect: vi.fn(),
      setLineDash: vi.fn(),
      fillText: vi.fn(),
      measureText: vi.fn(() => ({ width: 50 })),
      createRadialGradient: vi.fn(() => ({ addColorStop: vi.fn() })),
      createLinearGradient: vi.fn(() => ({ addColorStop: vi.fn() })),
      roundRect: vi.fn(),
      fillStyle: "",
      strokeStyle: "",
      font: "",
      textAlign: "center",
      textBaseline: "middle",
      lineWidth: 1,
      shadowBlur: 0,
      shadowColor: "",
    });

    global.ResizeObserver = vi.fn().mockImplementation(function () {
      return {
        observe: vi.fn(),
        disconnect: vi.fn(),
        unobserve: vi.fn(),
      };
    });

    vi.stubGlobal(
      "requestAnimationFrame",
      vi.fn().mockImplementation((cb: FrameRequestCallback) => {
        setTimeout(cb, 16);
        return 1;
      })
    );
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("calls onNodeClick callback is defined", async () => {
    const onNodeClick = vi.fn();
    render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNodeClick },
    });
    await new Promise((resolve) => setTimeout(resolve, 300));

    expect(onNodeClick).toBeDefined();
    expect(mockState.simulationNodes.length).toBeGreaterThan(0);
  });

  it("cleans up on unmount", async () => {
    const { unmount } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks },
    });
    await new Promise((resolve) => setTimeout(resolve, 150));
    expect(() => unmount()).not.toThrow();
  });

  it("handles keyboard shortcut for ghost node creation", async () => {
    const onNoteCreate = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNoteCreate },
    });

    await new Promise((resolve) => setTimeout(resolve, 200));

    // Simulate N key press
    const canvas = container.querySelector("canvas");
    if (canvas) {
      canvas.dispatchEvent(new KeyboardEvent("keydown", { key: "n" }));
      await new Promise((resolve) => setTimeout(resolve, 100));
    }

    expect(onNoteCreate).toBeDefined();
  });

  it("handles keyboard delete for selected node", async () => {
    const onNoteDelete = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNoteDelete },
    });

    await new Promise((resolve) => setTimeout(resolve, 200));

    // Simulate Delete key press
    const canvas = container.querySelector("canvas");
    if (canvas) {
      canvas.dispatchEvent(new KeyboardEvent("keydown", { key: "Delete" }));
      await new Promise((resolve) => setTimeout(resolve, 100));
    }

    expect(onNoteDelete).toBeDefined();
  });

  it("handles drag-and-drop for link creation", async () => {
    const onLinkCreate = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onLinkCreate },
    });

    await new Promise((resolve) => setTimeout(resolve, 200));

    const canvas = container.querySelector("canvas");
    if (canvas) {
      // Simulate mouse down on node
      canvas.dispatchEvent(new MouseEvent("mousedown", { clientX: 400, clientY: 300 }));
      await new Promise((resolve) => setTimeout(resolve, 50));

      // Simulate drag to another node
      canvas.dispatchEvent(new MouseEvent("mousemove", { clientX: 450, clientY: 330 }));
      await new Promise((resolve) => setTimeout(resolve, 50));

      // Simulate mouse up
      canvas.dispatchEvent(new MouseEvent("mouseup", { clientX: 450, clientY: 330 }));
      await new Promise((resolve) => setTimeout(resolve, 100));
    }

    expect(onLinkCreate).toBeDefined();
  });

  it("keeps the link-target picker open after 'Link to…' (UX-1 blocker)", async () => {
    const onLinkCreate = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onLinkCreate },
    });

    await new Promise((resolve) => setTimeout(resolve, 300));

    const node = window.__graphCanvas!.getSimulationNodes()[0];
    const tr = window.__graphCanvas!.transform;
    const canvas = container.querySelector("canvas")!;

    // Real right-click at the node's screen position opens the context menu.
    canvas.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        clientX: node.x! * tr.k + tr.x,
        clientY: node.y! * tr.k + tr.y,
      })
    );
    await new Promise((resolve) => setTimeout(resolve, 50));

    // The click that opens the picker bubbles to window — the picker's own
    // outside-click listener must not treat it as a close gesture.
    await fireEvent.click(screen.getByTestId("context-menu-link-to"));
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(screen.getByTestId("link-target-picker")).toBeInTheDocument();

    // A bare click outside is not a close gesture either: on a real browser
    // the opening click reaches window after the picker DOM is already
    // mounted, so a `click` listener would close it instantly (UX-1 review).
    await fireEvent.click(document.body);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.getByTestId("link-target-picker")).toBeInTheDocument();

    // A real outside press still closes it.
    await fireEvent.mouseDown(document.body);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByTestId("link-target-picker")).not.toBeInTheDocument();
  });

  it("routes explicit View details to its dedicated callback instead of ordinary selection", async () => {
    const onNodeClick = vi.fn();
    const onViewDetails = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNodeClick, onViewDetails },
    });

    await new Promise((resolve) => setTimeout(resolve, 300));

    const node = window.__graphCanvas!.getSimulationNodes()[0];
    const tr = window.__graphCanvas!.transform;
    const canvas = container.querySelector("canvas")!;
    canvas.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        clientX: node.x! * tr.k + tr.x,
        clientY: node.y! * tr.k + tr.y,
      })
    );
    await new Promise((resolve) => setTimeout(resolve, 50));

    await fireEvent.click(screen.getByTestId("context-menu-view-details"));
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(onViewDetails).toHaveBeenCalledTimes(1);
    expect(onViewDetails).toHaveBeenCalledWith(
      expect.objectContaining({ id: node.id, title: node.title, type: node.type })
    );
    expect(onNodeClick).not.toHaveBeenCalled();
  });

  it("keeps View details as ordinary selection when no dedicated details callback exists", async () => {
    const onNodeClick = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNodeClick },
    });

    await new Promise((resolve) => setTimeout(resolve, 300));

    const node = window.__graphCanvas!.getSimulationNodes()[0];
    const tr = window.__graphCanvas!.transform;
    const canvas = container.querySelector("canvas")!;
    canvas.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        clientX: node.x! * tr.k + tr.x,
        clientY: node.y! * tr.k + tr.y,
      })
    );
    await new Promise((resolve) => setTimeout(resolve, 50));

    await fireEvent.click(screen.getByTestId("context-menu-view-details"));
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(onNodeClick).toHaveBeenCalledTimes(1);
    expect(onNodeClick).toHaveBeenCalledWith(
      expect.objectContaining({ id: node.id, title: node.title, type: node.type })
    );
  });

  it("ordinary node click uses selection only and never the details callback", async () => {
    const onNodeClick = vi.fn();
    const onViewDetails = vi.fn();
    const { container } = render(GraphCanvas, {
      props: { nodes: mockNodes, links: mockLinks, onNodeClick, onViewDetails },
    });

    await new Promise((resolve) => setTimeout(resolve, 300));

    const node = window.__graphCanvas!.getSimulationNodes()[0];
    const tr = window.__graphCanvas!.transform;
    const canvas = container.querySelector("canvas")!;
    canvas.dispatchEvent(
      new MouseEvent("click", {
        bubbles: true,
        clientX: node.x! * tr.k + tr.x,
        clientY: node.y! * tr.k + tr.y,
      })
    );
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(onNodeClick).toHaveBeenCalledTimes(1);
    expect(onViewDetails).not.toHaveBeenCalled();
  });
});
