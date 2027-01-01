export type ExclusiveOverlayId =
  | "global-search"
  | "graph-search"
  | "node-context-menu"
  | "link-types-dropdown"
  | "link-type-legend"
  | "cluster-legend"
  | "model-suggestions"
  | "notifications"
  | "type-filter-dropdown";

export const EXCLUSIVE_OVERLAY_EVENT = "kg:exclusive-overlay-opened";

export function announceExclusiveOverlay(id: ExclusiveOverlayId): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent(EXCLUSIVE_OVERLAY_EVENT, { detail: { id } }));
}

export function overlayEventId(event: Event): ExclusiveOverlayId | null {
  const detail = (event as CustomEvent<{ id?: unknown }>).detail;
  return typeof detail?.id === "string" ? (detail.id as ExclusiveOverlayId) : null;
}

export function shouldCloseExclusiveOverlay(self: ExclusiveOverlayId, event: Event): boolean {
  const opened = overlayEventId(event);
  return opened !== null && opened !== self;
}
