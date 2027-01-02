import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createGraphEventBridge, type GraphCanvasEventContext } from "./event-bridge";
import { createHotkeysState } from "./hotkeys";
import { createZoomPanState } from "./zoom-pan";
import { createDragDropState } from "./drag-and-drop";
import { createNoteFormState } from "$features/graph-forms/note-form";
import { createLinkFormState } from "$features/graph-forms/link-form";
import { createGhostNode } from "$entities/graph-canvas/lib/ghost-node";
import { createBlackHole } from "$entities/graph-canvas/lib/black-hole";
import type { SimulationNode, SimulationLink } from "$entities/graph-canvas/lib/types";
import { setLightClusterFilter } from "$entities/graph-canvas/lib/light/style";

function createCanvas(): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = 800;
  canvas.height = 600;
  canvas.getBoundingClientRect = () => ({
    left: 0,
    top: 0,
    width: 800,
    height: 600,
    right: 800,
    bottom: 600,
    x: 0,
    y: 0,
    toJSON: () => "",
  });
  return canvas;
}

function createMockContext(canvas: HTMLCanvasElement) {
  let hoveredNodeId: string | null = null;
  let hoveredLink: any = null;
  let tooltipPosition = { x: 0, y: 0 };
  let focusMode = false;
  let selectedNodeId: string | null = null;
  let ghostNode = createGhostNode(800, 600, [{ id: "g1", title: "G" }]);

  const blackHole = createBlackHole(800, 600);
  const simNodes: SimulationNode[] = [
    { id: "n2", x: 200, y: 10, title: "B" },
    { id: "n1", x: 0, y: 10, title: "A" },
  ];
  const simLinks: SimulationLink[] = [
    {
      id: "660e8400-e29b-41d4-a716-446655440000",
      source: simNodes[1],
      target: simNodes[0],
      link_type: "related",
      weight: 1,
      source_type: "user",
      gamma_origin: true,
    },
  ];

  return {
    readonly: false,
    browser: true,
    isTechnicalNode: vi.fn(() => false),
    getCanvas: () => canvas,
    getCtx: () => ({}) as CanvasRenderingContext2D,
    getWidth: () => 800,
    getHeight: () => 600,
    transform: { x: 0, y: 0, k: 1 },
    dragState: { dragging: false, dragStart: { x: 0, y: 0 } },
    dragDropState: createDragDropState(),
    simState: {
      simulation: { nodes: () => simNodes },
      simLinks,
    },
    hotkeysState: createHotkeysState(),
    noteFormState: createNoteFormState(),
    linkFormState: createLinkFormState(),
    zoomPanState: createZoomPanState(),
    getGhostNode: () => ghostNode,
    getBlackHole: () => blackHole,
    getGravitySystem: () => null,
    getHoveredNodeId: () => hoveredNodeId,
    setHoveredNodeId: vi.fn((value: string | null) => {
      hoveredNodeId = value;
    }),
    getHoveredLink: () => hoveredLink,
    setHoveredLink: vi.fn((value: any) => {
      hoveredLink = value;
    }),
    getTooltipPosition: () => tooltipPosition,
    setTooltipPosition: vi.fn((value: { x: number; y: number }) => {
      tooltipPosition = value;
    }),
    getFocusMode: () => focusMode,
    setFocusMode: vi.fn((value: boolean) => {
      focusMode = value;
    }),
    getSelectedNodeId: () => selectedNodeId,
    setSelectedNodeId: vi.fn((value: string | null) => {
      selectedNodeId = value;
    }),
    redraw: vi.fn(),
    toggleFocus: vi.fn(),
    openSearch: vi.fn(),
    closeSearch: vi.fn(),
    openHelp: vi.fn(),
    toggleHelp: vi.fn(),
    setGhostNode: vi.fn((node: any) => {
      ghostNode = node;
    }),
    onNodeClick: vi.fn(),
    onBackgroundClick: vi.fn(),
    onNodeContextMenu: vi.fn(),
    onNoteDelete: vi.fn(),
    onSingularityDrop: vi.fn(),
    isOverSingularity: vi.fn(() => false),
    setSingularityHovered: vi.fn(),
    getKeyLines: () => ["tip1"],
  };
}

describe("event-bridge", () => {
  let canvas: HTMLCanvasElement;
  let context: ReturnType<typeof createMockContext>;
  let bridge: ReturnType<typeof createGraphEventBridge>;

  beforeEach(() => {
    vi.useFakeTimers();
    canvas = createCanvas();
    context = createMockContext(canvas);
    bridge = createGraphEventBridge(context as unknown as GraphCanvasEventContext);
  });

  afterEach(() => {
    bridge.cleanup();
    setLightClusterFilter(null, null);
    vi.useRealTimers();
  });

  it("creates bridge with all handlers", () => {
    expect(bridge.onMouseDown).toBeTypeOf("function");
    expect(bridge.onMouseMove).toBeTypeOf("function");
    expect(bridge.onMouseUp).toBeTypeOf("function");
    expect(bridge.onContextMenu).toBeTypeOf("function");
    expect(bridge.handleKeyDown).toBeTypeOf("function");
  });

  it("handles an explicit node drag and opens link form on drop in the target core", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    expect(context.dragDropState.draggedNodeId).toBeNull();

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 80, clientY: 10 }));
    expect(context.dragDropState.draggedNodeId).toBe("n1");
    expect(context.getBlackHole().armed).toBe(true);

    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 200, clientY: 10 }));
    expect(context.linkFormState.showLinkForm).toBe(true);
    expect(context.linkFormState.linkSourceNodeId).toBe("n1");
    expect(context.linkFormState.linkTargetNodeId).toBe("n2");
    expect(context.getBlackHole().armed).toBe(false);
  });

  it("disarms a cancelled drag without deleting and never arms for the knowledge core", () => {
    const press = () =>
      bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    press();
    bridge.cancelLightDrag();
    expect(context.getBlackHole().armed).toBe(false);
    expect(context.dragDropState.draggedNodeId).toBeNull();
    expect(context.onSingularityDrop).not.toHaveBeenCalled();
    context.isTechnicalNode.mockReturnValue(true);
    press();
    expect(context.getBlackHole().armed).toBe(false);
  });

  it("handles ghost node click to open note form", () => {
    // With one note the ghost is positioned at (80, 80)
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 80, clientY: 80 }));
    expect(context.noteFormState.showNoteForm).toBe(true);
  });

  it("pans canvas", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 400, clientY: 300 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 50 }));

    expect(context.transform.x).toBe(-300);
    expect(context.transform.y).toBe(-250);
  });

  it("drags a node past the activation threshold and detects link target", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 80, clientY: 10 }));
    expect(context.dragDropState.draggedNodeId).toBe("n1");

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));

    expect(context.dragDropState.isDraggingForLink).toBe(true);
    expect(context.dragDropState.linkTargetNodeId).toBe("n2");
  });

  it("pans when the press is in the generous hover ring but outside the node drag core", () => {
    // n1 is at (0,10); (0,30) is inside the legacy 30px hover hitbox but
    // outside the visible 16px node core and away from the horizontal link.
    // This edge press is a pan gesture.
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 0, clientY: 30 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 50, clientY: 80 }));

    expect(context.dragDropState.draggedNodeId).toBeNull();
    expect(context.transform.x).toBe(50);
    expect(context.transform.y).toBe(50);
  });

  it("does not turn a press on a link into canvas panning", () => {
    // The fixture link runs horizontally at y=10 from x=0 to x=200.
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 100, clientY: 10 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 70, clientY: 40 }));

    expect(context.dragDropState.draggedNodeId).toBeNull();
    expect(context.transform.x).toBe(0);
    expect(context.transform.y).toBe(0);
  });

  it("does not arm node dragging before the activation threshold", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 4, clientY: 12 }));

    expect(context.dragDropState.draggedNodeId).toBeNull();
    expect(context.dragDropState.isDraggingForLink).toBe(false);
  });

  it("drops a pending node gesture when the mouse is released outside the canvas", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onWindowMouseUp(new MouseEvent("mouseup", { clientX: 900, clientY: 700 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 80, clientY: 10 }));

    expect(context.dragDropState.pendingNodeId).toBeNull();
    expect(context.dragDropState.draggedNodeId).toBeNull();
  });

  it("finds the target node in overlapping hit areas when the source is first in simulation order", () => {
    const nodes = context.simState.simulation.nodes();
    nodes.reverse();
    nodes.find((n) => n.id === "n1")!.x = 0;
    nodes.find((n) => n.id === "n1")!.y = 10;
    nodes.find((n) => n.id === "n2")!.x = 10;
    nodes.find((n) => n.id === "n2")!.y = 10;

    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 10, clientY: 10 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 10, clientY: 10 }));

    expect(context.linkFormState.showLinkForm).toBe(true);
    expect(context.linkFormState.linkTargetNodeId).toBe("n2");
  });

  it("does not create a link on the outer hover ring of the target node", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 80, clientY: 10 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 224, clientY: 10 }));

    expect(context.linkFormState.showLinkForm).toBe(false);
  });

  it("the cluster filter removes hidden nodes and boundary links from hover, click and drag", () => {
    // n1 is the only visible member. n2 is hidden in place: it must not be
    // hoverable/clickable/draggable, and the n1—n2 boundary link must not
    // produce a tooltip in empty space.
    setLightClusterFilter("c1", new Set(["n1"]));

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));
    vi.advanceTimersByTime(150);
    expect(context.getHoveredNodeId()).toBeNull();

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    vi.advanceTimersByTime(150);
    expect(context.getHoveredLink()).toBeNull();

    bridge.onClick(new MouseEvent("click", { clientX: 200, clientY: 10 }));
    expect(context.onNodeClick).not.toHaveBeenCalled();
    expect(context.getSelectedNodeId()).toBeNull();

    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 200, clientY: 10 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 230, clientY: 10 }));
    expect(context.dragDropState.draggedNodeId).toBeNull();
  });

  it("schedules node hover", () => {
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));
    expect(context.getHoveredNodeId()).toBeNull();

    vi.advanceTimersByTime(150);
    expect(context.getHoveredNodeId()).toBe("n2");
  });

  it("repaints when node hover clears — the idle gate must not freeze the glowing frame", () => {
    // On an idle reduced-motion graph nothing in the frame loop counts as
    // interaction once the hover is gone, so without an explicit redraw the
    // last glowing frame would stay on screen forever (found capturing the
    // P11-4 zoom evidence: hover chains froze into every plane).
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));
    vi.advanceTimersByTime(150);
    expect(context.getHoveredNodeId()).toBe("n2");

    vi.mocked(context.redraw).mockClear();
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 400, clientY: 400 }));

    expect(context.getHoveredNodeId()).toBeNull();
    expect(context.redraw).toHaveBeenCalled();
  });

  it("does not repaint on empty-space mousemove when nothing was hovered", () => {
    // The redraw on hover clear exists for the glowing frame, not for plain
    // cursor motion: repainting on every empty mousemove would defeat the
    // idle gate that saves CPU on a settled graph.
    vi.mocked(context.redraw).mockClear();
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 400, clientY: 400 }));

    expect(context.getHoveredNodeId()).toBeNull();
    expect(context.redraw).not.toHaveBeenCalled();
  });

  it("repaints when link hover clears", () => {
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    vi.advanceTimersByTime(150);
    expect(context.getHoveredLink()).not.toBeNull();

    vi.mocked(context.redraw).mockClear();
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 400, clientY: 400 }));

    expect(context.getHoveredLink()).toBeNull();
    expect(context.redraw).toHaveBeenCalled();
  });

  it("schedules link hover", () => {
    // (100,10) lies on the link segment but outside both endpoint hit radii (UX-3)
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    expect(context.getHoveredLink()).toBeNull();

    vi.advanceTimersByTime(150);
    expect(context.getHoveredLink()).not.toBeNull();
  });

  it("does not schedule link hover over a node a foreign link passes through (UX-3)", () => {
    // The n1—n2 segment runs straight through n3 at (100,10); hovering n3
    // must show the node, not the foreign link's tooltip.
    context.simState.simulation.nodes().push({ id: "n3", x: 100, y: 10, title: "C" });
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    vi.advanceTimersByTime(150);

    expect(context.getHoveredNodeId()).toBe("n3");
    expect(context.getHoveredLink()).toBeNull();
  });

  it("carries id and gamma_origin into the hovered link", () => {
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    vi.advanceTimersByTime(150);

    const link = context.getHoveredLink();
    expect(link.id).toBe("660e8400-e29b-41d4-a716-446655440000");
    expect(link.gamma_origin).toBe(true);
  });

  it("canonicalizes a merged parallel hover to the strongest visible representative", () => {
    const strong = {
      id: "l-strong",
      source: context.simState.simulation.nodes()[1],
      target: context.simState.simulation.nodes()[0],
      link_type: "parent",
      weight: 0.9,
      source_type: "user",
    } as SimulationLink;
    const weakReverse = {
      id: "l-weak-reverse",
      source: context.simState.simulation.nodes()[0],
      target: context.simState.simulation.nodes()[1],
      link_type: "related",
      weight: 0.6,
      source_type: "user",
    } as SimulationLink;
    context.simState.simLinks.splice(0, context.simState.simLinks.length, strong, weakReverse);

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 10 }));
    vi.advanceTimersByTime(150);

    const link = context.getHoveredLink();
    expect(link.id).toBe("l-strong");
    expect(link.link_type).toBe("parent");
    expect(link.weight).toBe(0.9);
  });

  it("handles node click", () => {
    bridge.onClick(new MouseEvent("click", { clientX: 1, clientY: 11 }));
    expect(context.setSelectedNodeId).toHaveBeenCalledWith("n1");
    expect(context.onNodeClick).toHaveBeenCalledWith({
      id: "n1",
      title: "A",
      type: undefined,
    });
  });

  it("fires onBackgroundClick on empty-space click (UI-PANELS-1)", () => {
    bridge.onClick(new MouseEvent("click", { clientX: 400, clientY: 300 }));
    expect(context.setSelectedNodeId).toHaveBeenCalledWith(null);
    expect(context.onBackgroundClick).toHaveBeenCalled();
    expect(context.onNodeClick).not.toHaveBeenCalled();
  });

  it("does not fire onBackgroundClick when a node is hit", () => {
    bridge.onClick(new MouseEvent("click", { clientX: 1, clientY: 11 }));
    expect(context.onBackgroundClick).not.toHaveBeenCalled();
  });

  it("suppresses the click after a real canvas pan so panels are not closed mid-gesture", () => {
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 400, clientY: 300 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 370, clientY: 270 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 370, clientY: 270 }));
    bridge.onClick(new MouseEvent("click", { clientX: 370, clientY: 270 }));

    expect(context.transform.x).not.toBe(0);
    expect(context.onBackgroundClick).not.toHaveBeenCalled();
    expect(context.setSelectedNodeId).not.toHaveBeenCalledWith(null);
  });

  it("handles node context menu", () => {
    const event = new MouseEvent("contextmenu", { clientX: 1, clientY: 11 });
    const preventDefault = vi.spyOn(event, "preventDefault");
    bridge.onContextMenu(event);
    expect(preventDefault).toHaveBeenCalled();
    expect(context.onNodeContextMenu).toHaveBeenCalledWith(
      { id: "n1", title: "A", type: undefined },
      1,
      11
    );
  });

  it("ignores context menu outside of a node", () => {
    const event = new MouseEvent("contextmenu", { clientX: 400, clientY: 300 });
    const preventDefault = vi.spyOn(event, "preventDefault");
    bridge.onContextMenu(event);
    expect(preventDefault).not.toHaveBeenCalled();
    expect(context.onNodeContextMenu).not.toHaveBeenCalled();
  });

  it("highlights singularity zone while dragging node over it", () => {
    context.isOverSingularity.mockReturnValue(true);
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 750, clientY: 550 }));
    expect(context.setSingularityHovered).toHaveBeenLastCalledWith(true);
  });

  it("calls onSingularityDrop when node is dropped on singularity zone", () => {
    context.isOverSingularity.mockReturnValue(true);
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 750, clientY: 550 }));
    expect(context.onSingularityDrop).toHaveBeenCalledWith("n1");
    expect(context.setSingularityHovered).toHaveBeenLastCalledWith(false);
  });

  it("does not call onSingularityDrop outside of singularity zone", () => {
    context.isOverSingularity.mockReturnValue(false);
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 50, clientY: 10 }));
    expect(context.onSingularityDrop).not.toHaveBeenCalled();
  });

  it("prefers an explicit target node over the singularity drop zone", () => {
    context.isOverSingularity.mockReturnValue(true);
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));
    bridge.onMouseUp(new MouseEvent("mouseup", { clientX: 200, clientY: 10 }));

    expect(context.linkFormState.showLinkForm).toBe(true);
    expect(context.linkFormState.linkSourceNodeId).toBe("n1");
    expect(context.linkFormState.linkTargetNodeId).toBe("n2");
    expect(context.onSingularityDrop).not.toHaveBeenCalled();
  });

  it("does not advertise the singularity while an explicit target node wins", () => {
    const blackHole = context.getBlackHole();
    const target = context.simState.simulation.nodes().find((node) => node.id === "n2")!;
    target.x = blackHole.x;
    target.y = blackHole.y;

    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: blackHole.x, clientY: blackHole.y }));

    expect(context.dragDropState.linkTargetNodeId).toBe("n2");
    expect(blackHole.hovered).toBe(false);
    expect(context.setSingularityHovered).toHaveBeenLastCalledWith(false);
  });

  it("zooms on double click", () => {
    bridge.onDblClick(new MouseEvent("dblclick", { clientX: 400, clientY: 300 }));
    expect(context.transform.k).toBeGreaterThan(1);
    expect(context.redraw).toHaveBeenCalled();
  });

  it("zooms on wheel", () => {
    bridge.onZoom(new WheelEvent("wheel", { deltaY: -100, clientX: 400, clientY: 300 }));
    expect(context.transform.k).toBeGreaterThan(1);
  });

  it("handles touch double tap", () => {
    const touch = { clientX: 100, clientY: 100, identifier: 0 };
    bridge.onTouchStart({
      touches: [touch],
      preventDefault: vi.fn(),
    } as unknown as TouchEvent);

    vi.advanceTimersByTime(100);

    bridge.onTouchStart({
      touches: [touch],
      preventDefault: vi.fn(),
    } as unknown as TouchEvent);

    expect(context.transform.k).toBe(2);
  });

  it("handles keyboard shortcuts", () => {
    bridge.handleKeyDown(new KeyboardEvent("keydown", { key: "f" }));
    expect(context.openSearch).toHaveBeenCalled();

    bridge.handleKeyDown(new KeyboardEvent("keydown", { key: "?" }));
    expect(context.toggleHelp).toHaveBeenCalled();

    context.setSelectedNodeId("n1");
    bridge.handleKeyDown(new KeyboardEvent("keydown", { key: "Delete" }));
    expect(context.onNoteDelete).toHaveBeenCalledWith("n1");

    bridge.handleKeyDown(new KeyboardEvent("keydown", { key: "n" }));
    expect(context.noteFormState.showNoteForm).toBe(true);
  });

  it("zooms on wheel in readonly mode", () => {
    context.readonly = true;
    bridge.onZoom(new WheelEvent("wheel", { deltaY: -100, clientX: 400, clientY: 300 }));
    expect(context.transform.k).toBeGreaterThan(1);
    expect(context.redraw).toHaveBeenCalled();
  });

  it("pans on empty space in readonly mode", () => {
    context.readonly = true;
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 400, clientY: 300 }));
    expect(context.dragState.dragging).toBe(true);
    expect(context.dragDropState.draggedNodeId).toBeNull();

    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 100, clientY: 50 }));
    expect(context.transform.x).toBe(-300);
    expect(context.transform.y).toBe(-250);
  });

  it("does not drag a node in readonly mode", () => {
    context.readonly = true;
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 1, clientY: 11 }));
    expect(context.dragDropState.draggedNodeId).toBeNull();
  });

  it("does not open note form on ghost node in readonly mode", () => {
    context.readonly = true;
    bridge.onMouseDown(new MouseEvent("mousedown", { clientX: 80, clientY: 80 }));
    expect(context.noteFormState.showNoteForm).toBe(false);
  });

  it("does not select a node on click in readonly mode", () => {
    context.readonly = true;
    bridge.onClick(new MouseEvent("click", { clientX: 1, clientY: 11 }));
    expect(context.setSelectedNodeId).not.toHaveBeenCalled();
    expect(context.onNodeClick).not.toHaveBeenCalled();
  });

  it("cleanup cancels hover timeouts", () => {
    bridge.onMouseMove(new MouseEvent("mousemove", { clientX: 200, clientY: 10 }));
    bridge.cleanup();
    vi.advanceTimersByTime(1000);
    expect(context.getHoveredNodeId()).toBeNull();
  });
});
