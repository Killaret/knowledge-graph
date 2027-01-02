import type {
  TransformState,
  DragState,
  SimulationNode,
  SimulationLink,
} from "$entities/graph-canvas/lib/types";
import { findLinkAtPosition } from "$entities/graph-canvas/lib/interactions";
import { BASE_NODE_RADIUS } from "$entities/graph-canvas/lib/graph-constants";
import { lightClusterFilterAllowsNode } from "$entities/graph-canvas/lib/light/style";
import type { GhostNodeState } from "$entities/graph-canvas/lib";

export const NODE_DRAG_ACTIVATION_DISTANCE_PX = 8;
export const NODE_DRAG_HIT_RADIUS = BASE_NODE_RADIUS;
export const LINK_TARGET_HIT_RADIUS = BASE_NODE_RADIUS + 4;

export interface DragDropState {
  draggedNodeId: string | null;
  pendingNodeId: string | null;
  pendingDragStartClient: { x: number; y: number } | null;
  dragStartPosition: { x: number; y: number };
  isDraggingForLink: boolean;
  linkSourceNodeId: string | null;
  linkTargetNodeId: string | null;
  mouseWorldPosition: { x: number; y: number };
  linkPreviewTarget: { sourceId: string; targetId: string } | null;
}

export interface DragDropCallbacks {
  onNodeDragStart?: (nodeId: string) => void;
  onNodeDragEnd?: (nodeId: string) => void;
  onLinkPreview?: (sourceId: string, targetId: string) => void;
  onSingularityDrop?: (nodeId: string) => void;
}

export function createDragDropState(): DragDropState {
  return {
    draggedNodeId: null,
    pendingNodeId: null,
    pendingDragStartClient: null,
    dragStartPosition: { x: 0, y: 0 },
    isDraggingForLink: false,
    linkSourceNodeId: null,
    linkTargetNodeId: null,
    mouseWorldPosition: { x: 0, y: 0 },
    linkPreviewTarget: null,
  };
}

export function getMouseWorldPosition(
  e: MouseEvent,
  canvas: HTMLCanvasElement,
  transform: TransformState
): { x: number; y: number } {
  const rect = canvas.getBoundingClientRect();
  return {
    x: (e.clientX - rect.left - transform.x) / transform.k,
    y: (e.clientY - rect.top - transform.y) / transform.k,
  };
}

export function findNodeAtPosition(
  x: number,
  y: number,
  simNodes: SimulationNode[],
  radius = 30,
  excludeId?: string
): SimulationNode | undefined {
  for (const node of simNodes) {
    if (node.id === excludeId) continue;
    if (!lightClusterFilterAllowsNode(node.id)) continue;
    if (node.x == null || node.y == null) continue;
    const dx = node.x - x;
    const dy = node.y - y;
    if (Math.sqrt(dx * dx + dy * dy) < radius) {
      return node;
    }
  }
  return undefined;
}

export function activatePendingNodeDrag(
  e: MouseEvent,
  canvas: HTMLCanvasElement,
  dragState: DragState,
  dragDropState: DragDropState,
  simNodes: SimulationNode[]
): SimulationNode | null {
  if (!dragDropState.pendingNodeId || !dragDropState.pendingDragStartClient) return null;

  const dx = e.clientX - dragDropState.pendingDragStartClient.x;
  const dy = e.clientY - dragDropState.pendingDragStartClient.y;
  if (Math.sqrt(dx * dx + dy * dy) < NODE_DRAG_ACTIVATION_DISTANCE_PX) return null;

  const node = simNodes.find((n) => n.id === dragDropState.pendingNodeId);
  dragDropState.pendingNodeId = null;
  dragDropState.pendingDragStartClient = null;
  if (!node || node.x == null || node.y == null) return null;

  dragDropState.draggedNodeId = node.id;
  dragDropState.dragStartPosition = { x: node.x, y: node.y };
  node.fx = node.x;
  node.fy = node.y;
  dragState.dragging = true;
  canvas.style.cursor = "grabbing";
  return node;
}

export function clearPendingNodeDrag(dragDropState: DragDropState): void {
  dragDropState.pendingNodeId = null;
  dragDropState.pendingDragStartClient = null;
}

export function markPanMoved(e: MouseEvent, dragState: DragState, thresholdPx = 4): void {
  if (!dragState.panStartClient) return;
  const dx = e.clientX - dragState.panStartClient.x;
  const dy = e.clientY - dragState.panStartClient.y;
  if (Math.sqrt(dx * dx + dy * dy) >= thresholdPx) {
    dragState.panMoved = true;
  }
}

export function handleMouseDown(
  e: MouseEvent,
  canvas: HTMLCanvasElement,
  transform: TransformState,
  dragState: DragState,
  dragDropState: DragDropState,
  simNodes: SimulationNode[],
  ghostNode: GhostNodeState,
  isTechnicalNode: (nodeId: string) => boolean,
  callbacks: DragDropCallbacks,
  readonly = false,
  simLinks: SimulationLink[] = []
): void {
  const pos = getMouseWorldPosition(e, canvas, transform);
  dragDropState.mouseWorldPosition = pos;

  // In readonly mode the user can pan and zoom, but cannot interact with nodes
  // or create notes. Skip ghost and node drag logic and start panning immediately.
  if (readonly) {
    dragState.dragStart = {
      x: e.clientX - transform.x,
      y: e.clientY - transform.y,
    };
    dragState.panStartClient = { x: e.clientX, y: e.clientY };
    dragState.panMoved = false;
    dragState.dragging = true;
    canvas.style.cursor = "grabbing";
    e.preventDefault();
    return;
  }

  // Ghost node is drawn in screen coords — check in screen space
  const ghostScreenX = canvas.getBoundingClientRect().left + ghostNode.x;
  const ghostScreenY = canvas.getBoundingClientRect().top + ghostNode.y;
  const gdx = e.clientX - ghostScreenX;
  const gdy = e.clientY - ghostScreenY;
  if (Math.sqrt(gdx * gdx + gdy * gdy) < ghostNode.radius) {
    callbacks.onNodeDragStart?.("ghost");
    return;
  }

  // Only the visible node core starts a link/drop gesture. The wider hover
  // ring stays clickable, but a press there is allowed to become a canvas pan;
  // that separation is what keeps edge panning from accidentally creating links.
  const node = findNodeAtPosition(pos.x, pos.y, simNodes, NODE_DRAG_HIT_RADIUS);
  if (node) {
    if (isTechnicalNode(node.id)) {
      // Technical nodes are not draggable
      e.preventDefault();
      return;
    }
    dragDropState.pendingNodeId = node.id;
    dragDropState.pendingDragStartClient = { x: e.clientX, y: e.clientY };
    canvas.style.cursor = "grab";
    e.preventDefault();
    return;
  }

  // A link is an interactive graph object, not empty canvas. Panning starts
  // only when the press is genuinely outside nodes and links.
  if (findLinkAtPosition(pos.x, pos.y, simLinks, simNodes, transform, 8, NODE_DRAG_HIT_RADIUS)) {
    e.preventDefault();
    return;
  }

  // Empty space (including the outer hover ring) -> pan
  dragState.dragStart = {
    x: e.clientX - transform.x,
    y: e.clientY - transform.y,
  };
  dragState.panStartClient = { x: e.clientX, y: e.clientY };
  dragState.panMoved = false;
  dragState.dragging = true;
  canvas.style.cursor = "grabbing";
}
