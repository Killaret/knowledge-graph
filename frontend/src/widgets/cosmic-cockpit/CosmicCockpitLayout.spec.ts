import { describe, it, expect, afterEach, vi } from "vitest";
import { render, cleanup, fireEvent, screen } from "@testing-library/svelte";
import CosmicCockpitLayout from "./CosmicCockpitLayout.svelte";
import {
  COCKPIT_CLOSE_DELAY,
  COCKPIT_EDGE_SIZE,
  COCKPIT_PANEL_GAP,
  cockpitStore,
} from "$features/cosmic-cockpit";

describe("CosmicCockpitLayout — UI-PANELS-1 defaults", () => {
  it("pins the top panel open by default", () => {
    expect(cockpitStore.panels.top.pinned).toBe(true);
    expect(cockpitStore.panels.top.open).toBe(true);
  });
});

describe("CosmicCockpitLayout — UI-PANELS-1 insets", () => {
  afterEach(() => {
    cockpitStore.setPanel("right", { open: false, pinned: false, hovering: false });
    cleanup();
  });

  it("keeps the frame inset at handle size on bare hover — hovering never opens space", () => {
    const { container } = render(CosmicCockpitLayout, { props: { isAuthenticated: false } });

    cockpitStore.hoverPanel("right", true);

    const shell = container.querySelector(".cosmic-cockpit") as HTMLElement;
    expect(shell.getAttribute("style") ?? "").toContain(
      `--inset-right: ${COCKPIT_EDGE_SIZE + COCKPIT_PANEL_GAP}px`
    );
  });
});

describe("CosmicCockpitLayout — first-person Escape hotkey", () => {
  afterEach(() => {
    cockpitStore.setFirstPerson(false);
    cockpitStore.closePanel("left");
    cockpitStore.closePanel("right");
    cleanup();
  });

  it("exits first-person mode when Escape is pressed", () => {
    render(CosmicCockpitLayout, { props: { isAuthenticated: false } });

    cockpitStore.setFirstPerson(true);
    expect(cockpitStore.firstPerson).toBe(true);

    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));

    expect(cockpitStore.firstPerson).toBe(false);
  });

  it("does nothing on Escape when first-person mode is already off", () => {
    render(CosmicCockpitLayout, { props: { isAuthenticated: false } });

    cockpitStore.setFirstPerson(false);

    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));

    expect(cockpitStore.firstPerson).toBe(false);
  });

  it("ignores other keys", () => {
    render(CosmicCockpitLayout, { props: { isAuthenticated: false } });

    cockpitStore.setFirstPerson(true);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));

    expect(cockpitStore.firstPerson).toBe(true);
  });

  it("Escape closes open unpinned panels but keeps pinned ones", () => {
    render(CosmicCockpitLayout, { props: { isAuthenticated: false } });

    cockpitStore.openPanel("left");
    cockpitStore.openPanel("right");
    expect(cockpitStore.panels.left.open).toBe(true);
    expect(cockpitStore.panels.right.open).toBe(true);

    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));

    expect(cockpitStore.panels.left.open).toBe(false);
    expect(cockpitStore.panels.right.open).toBe(false);
    expect(cockpitStore.panels.top.open).toBe(true);
  });

  it("Escape does not steal the key from a focused input", () => {
    render(CosmicCockpitLayout, { props: { isAuthenticated: false } });
    cockpitStore.openPanel("left");

    const input = document.createElement("input");
    document.body.appendChild(input);
    input.focus();
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    document.body.removeChild(input);

    expect(cockpitStore.panels.left.open).toBe(true);
  });
});

describe("CosmicCockpitLayout — selectedNodeId does not auto-open the right panel", () => {
  afterEach(() => {
    cockpitStore.setFirstPerson(false);
    cockpitStore.closePanel("right");
    cockpitStore.setPanel("right", { pinned: false });
    cleanup();
  });

  it("keeps the right panel closed when selectedNodeId becomes non-null", () => {
    const { rerender } = render(CosmicCockpitLayout, {
      props: { isAuthenticated: false, selectedNodeId: null },
    });

    expect(cockpitStore.panels.right.open).toBe(false);

    rerender({ isAuthenticated: false, selectedNodeId: "note-1" });

    expect(cockpitStore.panels.right.open).toBe(false);
  });

  it("does not close a manually opened right panel when the selection changes between nodes", () => {
    const { rerender } = render(CosmicCockpitLayout, {
      props: { isAuthenticated: false, selectedNodeId: "note-1" },
    });

    cockpitStore.openPanel("right");
    expect(cockpitStore.panels.right.open).toBe(true);

    rerender({ isAuthenticated: false, selectedNodeId: "note-2" });

    expect(cockpitStore.panels.right.open).toBe(true);
  });

  it("still closes unpinned panels when the selection is explicitly cleared", () => {
    const { rerender } = render(CosmicCockpitLayout, {
      props: { isAuthenticated: false, selectedNodeId: "note-1" },
    });

    cockpitStore.openPanel("right");
    expect(cockpitStore.panels.right.open).toBe(true);

    rerender({ isAuthenticated: false, selectedNodeId: null });

    expect(cockpitStore.panels.right.open).toBe(false);
  });

  it("keeps a manually opened right panel open past the dwell delay while a node is selected (UX-6.4)", async () => {
    render(CosmicCockpitLayout, {
      props: { isAuthenticated: false, selectedNodeId: "note-1" },
    });

    expect(cockpitStore.panels.right.open).toBe(false);
    cockpitStore.openPanel("right");

    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const panel = screen.getByTestId("cockpit-panel-right");
      await fireEvent.mouseEnter(panel);
      await fireEvent.mouseLeave(panel);
      vi.advanceTimersByTime(COCKPIT_CLOSE_DELAY + 2000);
      expect(cockpitStore.panels.right.open).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("opens the right panel when the user explicitly picks a note in the left tree", async () => {
    render(CosmicCockpitLayout, {
      props: {
        isAuthenticated: true,
        selectedNodeId: null,
        notes: [{ id: "note-1", title: "Explicit note", type: "star" }],
      },
    });

    expect(cockpitStore.panels.right.open).toBe(false);
    await fireEvent.click(screen.getByText("Explicit note"));

    expect(cockpitStore.panels.right.open).toBe(true);
  });

  it("exits first-person mode on selection without opening the right panel", () => {
    const { rerender } = render(CosmicCockpitLayout, {
      props: { isAuthenticated: false, selectedNodeId: null },
    });

    cockpitStore.setFirstPerson(true);
    expect(cockpitStore.firstPerson).toBe(true);

    rerender({ isAuthenticated: false, selectedNodeId: "note-1" });

    expect(cockpitStore.firstPerson).toBe(false);
    expect(cockpitStore.panels.right.open).toBe(false);
  });
});

describe("CosmicCockpitLayout — localized panel titles (UX-5.5)", () => {
  afterEach(() => {
    localStorage.removeItem("locale");
    cleanup();
  });

  it("passes Russian Operations and System View titles instead of hardcoded English literals", () => {
    localStorage.setItem("locale", "ru");

    const { container } = render(CosmicCockpitLayout, { props: { isAuthenticated: true } });

    const leftPanel = container.querySelector('[data-testid="cockpit-panel-left"]');
    const bottomPanel = container.querySelector('[data-testid="cockpit-panel-bottom"]');

    expect(leftPanel?.getAttribute("aria-label")).toContain("Операции");
    expect(leftPanel?.getAttribute("aria-label")).not.toContain("Operations");
    expect(bottomPanel?.getAttribute("aria-label")).toContain("Системный обзор");
    expect(bottomPanel?.getAttribute("aria-label")).not.toContain("System View");
  });
});
