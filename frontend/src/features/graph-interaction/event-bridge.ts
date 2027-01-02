import {
  getLinkEndpointId,
  type SimulationNode,
  type SimulationLink,
  type TransformState,
  type DragState,
} from "$entities/graph-canvas/lib";
import type { BlackHoleState, GhostNodeState, GravitySystem } from "$entities/graph-canvas/lib";
import {
  findLinkAtPosition,
  getSimulationNodes,
  isNodeOverBlackHole,
  isPointOverBlackHole,
} from "$entities/graph-canvas/lib";
import { createGhostNode } from "$entities/graph-canvas/lib/ghost-node";
import { canonicalParallelRepresentative } from "$entities/graph-canvas/lib/parallel-links";
import { isLightStyle, lightClusterFilterAllowsNode } from "$entities/graph-canvas/lib/light/style";
import { graphConfig2D } from "$shared/config";
import type { DragDropState } from "$features/graph-interaction/drag-and-drop";
import {
  activatePendingNodeDrag,
  clearPendingNodeDrag,
  findNodeAtPosition,
  getMouseWorldPosition,
  handleMouseDown,
  LINK_TARGET_HIT_RADIUS,
  markPanMoved,
} from "$features/graph-interaction/drag-and-drop";
import type { HotkeysState } from "$features/graph-interaction/hotkeys";
import {
  handleKeyDownEvent,
  updateActivity,
  showRandomTip,
} from "$features/graph-interaction/hotkeys";
import type { ZoomPanState } from "$features/graph-interaction/zoom-pan";
import { handleZoom, handleTouchStart } from "$features/graph-interaction/zoom-pan";
import type { NoteFormState } from "$features/graph-forms/note-form";
import { openNoteForm, closeNoteForm } from "$features/graph-forms/note-form";
import type { LinkFormState } from "$features/graph-forms/link-form";
import { openLinkForm, closeLinkForm } from "$features/graph-forms/link-form";
import type { SimulationState } from "$entities/graph-canvas/lib/types";

export interface HoveredLinkInfo {
  id?: string;
  source: string;
  target: string;
  link_type: string;
  weight: number;
  source_type: string;
  gamma_origin?: boolean;
  last_weight_update?: string;
}

export interface GraphCanvasEventContext {
  readonly: boolean;
  browser: boolean;
  isTechnicalNode(nodeId: string): boolean;

  getCanvas(): HTMLCanvasElement | null;
  getCtx(): CanvasRenderingContext2D | null;
  getWidth(): number;
  getHeight(): number;

  transform: TransformState;
  dragState: DragState;
  dragDropState: DragDropState;
  simState: SimulationState;
  hotkeysState: HotkeysState;
  noteFormState: NoteFormState;
  linkFormState: LinkFormState;
  zoomPanState: ZoomPanState;

  getGhostNode(): GhostNodeState;
  getBlackHole(): BlackHoleState;
  getGravitySystem(): GravitySystem | null;

  getHoveredNodeId(): string | null;
  setHoveredNodeId(value: string | null): void;
  getHoveredLink(): HoveredLinkInfo | null;
  setHoveredLink(value: HoveredLinkInfo | null): void;
  getTooltipPosition(): { x: number; y: number };
  setTooltipPosition(value: { x: number; y: number }): void;
  getFocusMode(): boolean;
  setFocusMode(value: boolean): void;
  getSelectedNodeId(): string | null;
  setSelectedNodeId(value: string | null): void;

  redraw(): void;
  toggleFocus(): void;
  openSearch(): void;
  closeSearch(): void;
  openHelp(): void;
  toggleHelp(): void;
  setGhostNode(node: GhostNodeState): void;

  onNodeClick?(node: { id: string; title: string; type?: string }): void;
  /** Click on empty graph space — used to dismiss unpinned cockpit panels. */
  onBackgroundClick?(): void;
  onNodeContextMenu?(
    node: { id: string; title: string; type?: string },
    x: number,
    y: number
  ): void;
  onNoteDelete?(nodeId: string): void;
  onSingularityDrop?(nodeId: string): void;
  isOverSingularity(clientX: number, clientY: number): boolean;
  setSingularityHovered(hovered: boolean): void;

  getKeyLines(): string[];
}

export interface GraphEventBridge {
  onMouseDown: (e: MouseEvent) => void;
  onMouseMove: (e: MouseEvent) => void;
  onMouseUp: (e: MouseEvent) => void;
  onClick: (e: MouseEvent) => void;
  onDblClick: (e: MouseEvent) => void;
  onContextMenu: (e: MouseEvent) => void;
  onZoom: (e: WheelEvent) => void;
  onTouchStart: (e: TouchEvent) => void;
  onWindowMouseUp: (e: MouseEvent) => void;
  cancelLightDrag: () => void;
  handleKeyDown: (e: KeyboardEvent) => void;
  cleanup: () => void;
}

export function createGraphEventBridge(context: GraphCanvasEventContext): GraphEventBridge {
  const HOVER_DELAY_MS = graphConfig2D.hover_delay_ms;

  let hoverNodeTimeout: ReturnType<typeof setTimeout> | null = null;
  let hoverCandidateNodeId: string | null = null;
  let hoverLinkTimeout: ReturnType<typeof setTimeout> | null = null;
  let hoverCandidateLink: HoveredLinkInfo | null = null;
  let hoverCandidateLinkKey: string | null = null;
  let suppressClickUntil = 0;

  function getLinkKey(
    link:
      | HoveredLinkInfo
      | SimulationLink
      | { source: string | { id: string }; target: string | { id: string } }
  ): string {
    const s = getLinkEndpointId(link.source);
    const t = getLinkEndpointId(link.target);
    return `${s}|${t}`;
  }

  function clearNodeHover() {
    if (hoverNodeTimeout) {
      clearTimeout(hoverNodeTimeout);
      hoverNodeTimeout = null;
    }
    hoverCandidateNodeId = null;
    if (context.getHoveredNodeId() !== null) {
      context.setHoveredNodeId(null);
      // Idle-gate escape: with the hover gone nothing in the frame loop counts
      // as interaction anymore, so without an explicit repaint the last glowing
      // frame stays frozen on an idle reduced-motion graph. The redraw is
      // conditional — plain cursor motion over empty space must not repaint,
      // or the idle gate that saves CPU would be defeated.
      context.redraw();
    }
  }

  function scheduleNodeHover(nodeId: string) {
    if (hoverCandidateNodeId === nodeId && hoverNodeTimeout) {
      return;
    }
    if (hoverNodeTimeout) {
      clearTimeout(hoverNodeTimeout);
    }
    hoverCandidateNodeId = nodeId;
    hoverNodeTimeout = setTimeout(() => {
      if (hoverCandidateNodeId === nodeId) {
        context.setHoveredNodeId(nodeId);
      }
      hoverNodeTimeout = null;
    }, HOVER_DELAY_MS);
  }

  function clearLinkHover() {
    if (hoverLinkTimeout) {
      clearTimeout(hoverLinkTimeout);
      hoverLinkTimeout = null;
    }
    hoverCandidateLink = null;
    hoverCandidateLinkKey = null;
    if (context.getHoveredLink() !== null) {
      context.setHoveredLink(null);
      // Same idle-gate escape as clearNodeHover — a hovered link's highlight
      // is canvas ink too and would freeze without the repaint.
      context.redraw();
    }
  }

  function scheduleLinkHover(link: HoveredLinkInfo, mouseX: number, mouseY: number) {
    const linkKey = getLinkKey(link);
    if (hoverCandidateLinkKey === linkKey && hoverLinkTimeout) {
      return;
    }
    if (hoverLinkTimeout) {
      clearTimeout(hoverLinkTimeout);
    }
    hoverCandidateLink = link;
    hoverCandidateLinkKey = linkKey;
    hoverLinkTimeout = setTimeout(() => {
      if (hoverCandidateLinkKey === linkKey) {
        context.setHoveredLink(hoverCandidateLink);
        context.setTooltipPosition({ x: mouseX, y: mouseY });
      }
      hoverLinkTimeout = null;
    }, HOVER_DELAY_MS);
  }

  function onMouseDown(e: MouseEvent) {
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;

    handleMouseDown(
      e,
      canvas,
      context.transform,
      context.dragState,
      context.dragDropState,
      getSimulationNodes(context.simState),
      context.getGhostNode(),
      context.isTechnicalNode,
      {
        onNodeDragStart: (nodeId) => {
          if (nodeId === "ghost") {
            const rect = canvas.getBoundingClientRect();
            openConstrainedNoteForm(
              context.noteFormState,
              rect,
              e.clientX - rect.left,
              e.clientY - rect.top
            );
            context.redraw();
          }
        },
      },
      context.readonly,
      context.simState.simLinks
    );

    context.getBlackHole().armed =
      context.dragState.dragging && !!context.dragDropState.draggedNodeId;

    clearNodeHover();
    clearLinkHover();
  }

  function onMouseMove(e: MouseEvent) {
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;

    const pos = getMouseWorldPosition(e, canvas, context.transform);
    context.dragDropState.mouseWorldPosition = pos;

    const blackHole = context.getBlackHole();
    const ghostNode = context.getGhostNode();

    if (
      activatePendingNodeDrag(
        e,
        canvas,
        context.dragState,
        context.dragDropState,
        getSimulationNodes(context.simState)
      )
    ) {
      blackHole.armed = true;
    }

    const canvasRect = canvas.getBoundingClientRect();
    const screenX = e.clientX - canvasRect.left;
    const screenY = e.clientY - canvasRect.top;
    blackHole.hovered =
      (!isLightStyle() || blackHole.armed) && isPointOverBlackHole(screenX, screenY, blackHole);

    const gdx = screenX - ghostNode.x;
    const gdy = screenY - ghostNode.y;
    ghostNode.hovered = Math.sqrt(gdx * gdx + gdy * gdy) < ghostNode.radius;

    context.setSingularityHovered(blackHole.hovered);

    if (context.dragDropState.draggedNodeId && context.dragState.dragging) {
      const node = getSimulationNodes(context.simState).find(
        (n) => n.id === context.dragDropState.draggedNodeId
      );
      if (node && node.x != null && node.y != null) {
        if (!isLightStyle())
          blackHole.hovered = isNodeOverBlackHole(node, blackHole, context.transform);

        const targetNode = findNodeAtPosition(
          pos.x,
          pos.y,
          getSimulationNodes(context.simState),
          LINK_TARGET_HIT_RADIUS,
          context.dragDropState.draggedNodeId ?? undefined
        );
        if (
          targetNode &&
          targetNode.id !== context.dragDropState.draggedNodeId &&
          !context.isTechnicalNode(targetNode.id)
        ) {
          blackHole.hovered = false;
          context.setSingularityHovered(false);
          context.dragDropState.isDraggingForLink = true;
          context.dragDropState.linkTargetNodeId = targetNode.id;
          context.dragDropState.linkPreviewTarget = {
            sourceId: context.dragDropState.draggedNodeId,
            targetId: targetNode.id,
          };
        } else {
          context.dragDropState.isDraggingForLink = false;
          context.dragDropState.linkTargetNodeId = null;
          context.dragDropState.linkPreviewTarget = null;
        }
      }
      context.redraw();
      return;
    }

    if (context.dragState.dragging) {
      markPanMoved(e, context.dragState);
      context.transform.x = e.clientX - context.dragState.dragStart.x;
      context.transform.y = e.clientY - context.dragState.dragStart.y;
      context.redraw();
      return;
    }

    let foundHoveredNode = false;
    let hoveredTechnicalNode: SimulationNode | null = null;
    const simNodes = getSimulationNodes(context.simState);
    for (const node of simNodes) {
      if (!lightClusterFilterAllowsNode(node.id)) continue;
      if (node.x && node.y) {
        const ndx = pos.x - node.x;
        const ndy = pos.y - node.y;
        if (Math.sqrt(ndx * ndx + ndy * ndy) < 30) {
          foundHoveredNode = true;
          if (node.type === "technical") {
            hoveredTechnicalNode = node;
          }
          if (context.getHoveredNodeId() !== node.id) {
            scheduleNodeHover(node.id);
          }
          break;
        }
      }
    }
    if (!foundHoveredNode) {
      clearNodeHover();
    }

    // UX-3: a node under the cursor wins over every link — including a
    // foreign link passing through it — so link lookup runs only when the
    // cursor is on empty space.
    const hovered = foundHoveredNode
      ? null
      : findLinkAtPosition(pos.x, pos.y, context.simState.simLinks, simNodes, context.transform);

    if (hoveredTechnicalNode) {
      context.hotkeysState.helpTooltipMessage = "Click to open help, or press ?";
      context.hotkeysState.helpTooltipPosition = {
        x: e.clientX,
        y: e.clientY - 10,
      };
      context.hotkeysState.showHelpTooltip = true;
    } else if (
      context.hotkeysState.showHelpTooltip &&
      context.hotkeysState.helpTooltipMessage === "Click to open help, or press ?"
    ) {
      context.hotkeysState.showHelpTooltip = false;
    }

    if (hovered) {
      const displayedHovered = canonicalParallelRepresentative(context.simState.simLinks, hovered);
      const sourceNode =
        typeof displayedHovered.source === "string"
          ? simNodes.find((n) => n.id === displayedHovered.source)
          : (displayedHovered.source as SimulationNode);
      const targetNode =
        typeof displayedHovered.target === "string"
          ? simNodes.find((n) => n.id === displayedHovered.target)
          : (displayedHovered.target as SimulationNode);

      if (sourceNode && targetNode) {
        const linkData: HoveredLinkInfo = {
          id: (displayedHovered as { id?: string }).id,
          source:
            typeof displayedHovered.source === "string"
              ? displayedHovered.source
              : (displayedHovered.source as { id: string }).id,
          target:
            typeof displayedHovered.target === "string"
              ? displayedHovered.target
              : (displayedHovered.target as { id: string }).id,
          link_type: displayedHovered.link_type || "related",
          weight: displayedHovered.weight ?? 0.5,
          source_type: (displayedHovered as { source_type?: string }).source_type || "user",
          gamma_origin: (displayedHovered as { gamma_origin?: boolean }).gamma_origin,
          last_weight_update: (displayedHovered as { last_weight_update?: string })
            .last_weight_update,
        };

        const centerX =
          ((sourceNode.x! + targetNode.x!) / 2) * context.transform.k + context.transform.x + 10;
        const centerY =
          ((sourceNode.y! + targetNode.y!) / 2) * context.transform.k + context.transform.y + 10;

        if (
          !context.getHoveredLink() ||
          getLinkKey(context.getHoveredLink()!) !== getLinkKey(linkData)
        ) {
          scheduleLinkHover(linkData, centerX, centerY);
        }
      }
    } else {
      clearLinkHover();
    }
  }

  function onMouseUp(e: MouseEvent) {
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;

    const pos = getMouseWorldPosition(e, canvas, context.transform);
    activatePendingNodeDrag(
      e,
      canvas,
      context.dragState,
      context.dragDropState,
      getSimulationNodes(context.simState)
    );
    clearPendingNodeDrag(context.dragDropState);
    const wasDraggingNode = context.dragDropState.draggedNodeId !== null;
    const wasMovedPan =
      context.dragState.dragging && !wasDraggingNode && context.dragState.panMoved === true;

    if (context.dragDropState.draggedNodeId) {
      const node = getSimulationNodes(context.simState).find(
        (n) => n.id === context.dragDropState.draggedNodeId
      );
      if (node) {
        const targetNode = findNodeAtPosition(
          pos.x,
          pos.y,
          getSimulationNodes(context.simState),
          LINK_TARGET_HIT_RADIUS,
          context.dragDropState.draggedNodeId ?? undefined
        );
        if (
          targetNode &&
          targetNode.id !== context.dragDropState.draggedNodeId &&
          !context.isTechnicalNode(targetNode.id)
        ) {
          node.fx = undefined;
          node.fy = undefined;
          openLinkForm(
            context.linkFormState,
            context.dragDropState.draggedNodeId,
            targetNode.id,
            e.clientX,
            e.clientY
          );
        } else if (context.isOverSingularity(e.clientX, e.clientY)) {
          node.x = context.dragDropState.dragStartPosition.x;
          node.y = context.dragDropState.dragStartPosition.y;
          context.onSingularityDrop?.(node.id);
        } else {
          node.fx = undefined;
          node.fy = undefined;
        }
      }
      context.dragDropState.draggedNodeId = null;
      context.dragDropState.isDraggingForLink = false;
      context.dragDropState.linkPreviewTarget = null;
    }

    context.dragState.dragging = false;
    context.dragState.panStartClient = null;
    if (wasDraggingNode || wasMovedPan) {
      suppressClickUntil = performance.now() + 350;
    }
    context.dragState.panMoved = false;
    context.getBlackHole().armed = false;
    canvas.style.cursor = "grab";
    context.getBlackHole().hovered = false;
    context.setSingularityHovered(false);

    if (!wasDraggingNode && !context.getGhostNode().hovered) {
      const clickedNode = findNodeAtPosition(pos.x, pos.y, getSimulationNodes(context.simState));
      if (!clickedNode) {
        context.setHoveredLink(null);
      }
    }

    context.redraw();
  }

  function onClick(e: MouseEvent) {
    if (performance.now() < suppressClickUntil) {
      suppressClickUntil = 0;
      return;
    }
    suppressClickUntil = 0;
    if (context.readonly) return;
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;

    const pos = getMouseWorldPosition(e, canvas, context.transform);
    context.dragDropState.mouseWorldPosition = pos;

    const clickedNode = findNodeAtPosition(pos.x, pos.y, getSimulationNodes(context.simState));
    if (clickedNode) {
      if (context.isTechnicalNode(clickedNode.id)) {
        context.openHelp();
        return;
      }
      context.setSelectedNodeId(clickedNode.id);
      context.onNodeClick?.({
        id: clickedNode.id,
        title: clickedNode.title,
        type: clickedNode.type,
      });
    } else {
      context.setSelectedNodeId(null);
      context.onBackgroundClick?.();
    }
  }

  function onDblClick(e: MouseEvent) {
    const canvas = context.getCanvas();
    if (!canvas) return;

    const rect = canvas.getBoundingClientRect();
    const mouseX = e.clientX - rect.left;
    const mouseY = e.clientY - rect.top;
    const zoomFactor = 1.8;
    const newScale = Math.min(context.transform.k * zoomFactor, 5);
    const scaleChange = newScale / context.transform.k;

    context.transform.x = mouseX - (mouseX - context.transform.x) * scaleChange;
    context.transform.y = mouseY - (mouseY - context.transform.y) * scaleChange;
    context.transform.k = newScale;

    context.redraw();
  }

  function cancelLightDrag() {
    if (!isLightStyle() || !context.getBlackHole().armed) return;
    const drag = context.dragDropState;
    const wasDraggingNode = drag.draggedNodeId !== null;
    const node = getSimulationNodes(context.simState).find((n) => n.id === drag.draggedNodeId);
    if (node) {
      node.fx = undefined;
      node.fy = undefined;
    }
    clearPendingNodeDrag(drag);
    drag.draggedNodeId = null;
    drag.isDraggingForLink = false;
    drag.linkTargetNodeId = null;
    drag.linkPreviewTarget = null;
    context.dragState.dragging = false;
    context.dragState.panStartClient = null;
    if (wasDraggingNode) {
      suppressClickUntil = performance.now() + 350;
    }
    context.dragState.panMoved = false;
    context.getBlackHole().armed = false;
    context.getBlackHole().hovered = false;
    context.setSingularityHovered(false);
    const canvas = context.getCanvas();
    if (canvas) canvas.style.cursor = "grab";
    context.redraw();
  }

  function onWindowMouseUp(e: MouseEvent) {
    if (!context.dragState.dragging && !context.dragDropState.pendingNodeId) return;
    onMouseUp(e);
  }

  function onContextMenu(e: MouseEvent) {
    if (context.readonly) return;
    const canvas = context.getCanvas();
    if (!canvas) return;

    const pos = getMouseWorldPosition(e, canvas, context.transform);
    const clickedNode = findNodeAtPosition(pos.x, pos.y, getSimulationNodes(context.simState));
    if (clickedNode) {
      e.preventDefault();
      context.onNodeContextMenu?.(
        {
          id: clickedNode.id,
          title: clickedNode.title,
          type: clickedNode.type,
        },
        e.clientX,
        e.clientY
      );
    }
  }

  function onZoom(e: WheelEvent) {
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;
    handleZoom(e, context.transform, canvas, context.redraw);
  }

  function onTouchStart(e: TouchEvent) {
    if (!context.browser) return;
    updateActivity(context.hotkeysState, () =>
      showRandomTip(context.hotkeysState, context.getKeyLines())
    );
    const canvas = context.getCanvas();
    if (!canvas) return;
    handleTouchStart(
      e,
      context.zoomPanState,
      context.transform,
      canvas,
      getSimulationNodes(context.simState),
      context.getCtx(),
      context.getWidth(),
      context.getHeight()
    );
  }

  function openConstrainedNoteForm(
    state: NoteFormState,
    rect: DOMRect,
    desiredX: number,
    desiredY: number
  ) {
    // Position the ghost form in a safe canvas area so it does not overlap
    // the top floating controls, the left graph controls, or the edges.
    const FORM_WIDTH = 360;
    const FORM_HEIGHT = 480;
    const MARGIN_LEFT = 88; // left graph-controls + padding
    const MARGIN_TOP = 80; // top floating-controls + padding
    const MARGIN_RIGHT = 24;
    const MARGIN_BOTTOM = 24;
    const BEVEL_BORDER_ALLOWANCE = 4;

    const maxX = Math.max(MARGIN_LEFT, rect.width - FORM_WIDTH - MARGIN_RIGHT);
    const maxY = Math.max(MARGIN_TOP, rect.height - FORM_HEIGHT - MARGIN_BOTTOM);
    const x = Math.max(MARGIN_LEFT, Math.min(maxX, desiredX));
    const y = Math.max(MARGIN_TOP, Math.min(maxY, desiredY));
    const maxHeight = Math.max(0, rect.height - y - MARGIN_BOTTOM - BEVEL_BORDER_ALLOWANCE);

    openNoteForm(state, x, y, maxHeight);
  }

  function handleKeyDown(e: KeyboardEvent) {
    if (e.key === "Escape" && isLightStyle() && context.getBlackHole().armed) {
      cancelLightDrag();
      return;
    }
    if (context.readonly) return;
    handleKeyDownEvent(
      e,
      context.hotkeysState,
      context.getCanvas(),
      context.transform,
      getSimulationNodes(context.simState),
      context.getGhostNode(),
      context.getSelectedNodeId(),
      context.noteFormState.showNoteForm,
      context.linkFormState.showLinkForm,
      null,
      {
        onFocusModeToggle: () => context.toggleFocus(),
        onSearchOpen: () => context.openSearch(),
        onSearchClose: () => context.closeSearch(),
        onHelpToggle: () => context.toggleHelp(),
        onNoteFormClose: () => {
          closeNoteForm(context.noteFormState);
          context.redraw();
        },
        onLinkFormClose: () => {
          closeLinkForm(context.linkFormState);
          context.redraw();
        },
        onGhostNodeCreate: () => {
          const canvas = context.getCanvas();
          if (!canvas) return;
          const rect = canvas.getBoundingClientRect();

          context.setGhostNode(
            createGhostNode(rect.width, rect.height, getSimulationNodes(context.simState))
          );
          openConstrainedNoteForm(
            context.noteFormState,
            rect,
            (rect.width - 360) / 2,
            (rect.height - 480) / 2
          );
          context.redraw();
        },
        onNodeDelete: (nodeId) => {
          context.onNoteDelete?.(nodeId);
          context.setSelectedNodeId(null);
          context.redraw();
        },
        onUndo: () => {},
      }
    );
  }

  function cleanup() {
    if (hoverNodeTimeout) {
      clearTimeout(hoverNodeTimeout);
      hoverNodeTimeout = null;
    }
    if (hoverLinkTimeout) {
      clearTimeout(hoverLinkTimeout);
      hoverLinkTimeout = null;
    }
    hoverCandidateNodeId = null;
    hoverCandidateLink = null;
    hoverCandidateLinkKey = null;
  }

  return {
    onMouseDown,
    onMouseMove,
    onMouseUp,
    onClick,
    onDblClick,
    onContextMenu,
    onWindowMouseUp,
    cancelLightDrag,
    onZoom,
    onTouchStart,
    handleKeyDown,
    cleanup,
  };
}

export function attachEvents(
  canvas: HTMLCanvasElement,
  context: GraphCanvasEventContext,
  windowImpl: Window = globalThis.window
): () => void {
  const bridge = createGraphEventBridge(context);

  canvas.addEventListener("mousedown", bridge.onMouseDown);
  canvas.addEventListener("mousemove", bridge.onMouseMove);
  canvas.addEventListener("mouseup", bridge.onMouseUp);
  canvas.addEventListener("mouseleave", bridge.cancelLightDrag);
  windowImpl.addEventListener("blur", bridge.cancelLightDrag);
  canvas.addEventListener("click", bridge.onClick);
  canvas.addEventListener("dblclick", bridge.onDblClick);
  canvas.addEventListener("contextmenu", bridge.onContextMenu, { passive: false });
  canvas.addEventListener("wheel", bridge.onZoom, { passive: false });
  canvas.addEventListener("touchstart", bridge.onTouchStart, {
    passive: false,
  });
  windowImpl.addEventListener("mouseup", bridge.onWindowMouseUp);
  windowImpl.addEventListener("keydown", bridge.handleKeyDown);

  return () => {
    canvas.removeEventListener("mousedown", bridge.onMouseDown);
    canvas.removeEventListener("mousemove", bridge.onMouseMove);
    canvas.removeEventListener("mouseup", bridge.onMouseUp);
    canvas.removeEventListener("mouseleave", bridge.cancelLightDrag);
    windowImpl.removeEventListener("blur", bridge.cancelLightDrag);
    canvas.removeEventListener("click", bridge.onClick);
    canvas.removeEventListener("dblclick", bridge.onDblClick);
    canvas.removeEventListener("contextmenu", bridge.onContextMenu);
    canvas.removeEventListener("wheel", bridge.onZoom);
    canvas.removeEventListener("touchstart", bridge.onTouchStart);
    windowImpl.removeEventListener("mouseup", bridge.onWindowMouseUp);
    windowImpl.removeEventListener("keydown", bridge.handleKeyDown);
    bridge.cleanup();
  };
}
