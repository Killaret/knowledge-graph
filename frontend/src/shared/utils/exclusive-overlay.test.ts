import { describe, expect, it, vi } from "vitest";
import {
  announceExclusiveOverlay,
  EXCLUSIVE_OVERLAY_EVENT,
  overlayEventId,
  shouldCloseExclusiveOverlay,
} from "./exclusive-overlay";

describe("exclusive-overlay coordination", () => {
  it("announces the opened overlay through a window event", () => {
    const listener = vi.fn();
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, listener);

    announceExclusiveOverlay("graph-search");

    expect(listener).toHaveBeenCalledTimes(1);
    expect(overlayEventId(listener.mock.calls[0][0])).toBe("graph-search");
    window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, listener);
  });

  it("closes a listener only for a different overlay", () => {
    const event = new CustomEvent(EXCLUSIVE_OVERLAY_EVENT, {
      detail: { id: "node-context-menu" },
    });

    expect(shouldCloseExclusiveOverlay("graph-search", event)).toBe(true);
    expect(shouldCloseExclusiveOverlay("node-context-menu", event)).toBe(false);
  });
});
