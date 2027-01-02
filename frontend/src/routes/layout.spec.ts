import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, cleanup } from "@testing-library/svelte";
import LayoutTestWrapper from "./LayoutTestWrapper.svelte";
import { page } from "$app/state";
import { goto } from "$app/navigation";
import {
  announceExclusiveOverlay,
  EXCLUSIVE_OVERLAY_EVENT,
  overlayEventId,
} from "$shared/utils/exclusive-overlay";
import { startPreload } from "$shared/services/PreloadService";

vi.mock("$shared/stores/auth.svelte.js", () => ({
  initAuth: vi.fn(),
  isAuthenticated: vi.fn(() => false),
  isInitialized: vi.fn(() => true),
  isLoading: vi.fn(() => false),
  skipAuthMode: vi.fn(() => false),
}));

vi.mock("$shared/services/PreloadService", () => ({
  startPreload: vi.fn(),
}));

vi.mock("$entities/achievement/model/store.svelte.js", () => ({
  state: { new: [] },
  startPolling: vi.fn(),
  stopPolling: vi.fn(),
  dismiss: vi.fn(),
}));

vi.mock("$shared/stores/lexicon-settings", () => ({
  mode: {
    subscribe(run: (value: string) => void) {
      run("standard");
      return () => {};
    },
  },
  getMessage: vi.fn(async (_scope: string, _key: string, title: string) => title),
}));

vi.mock("$widgets/notification/in-app-notifications.svelte", () => ({
  setInAppNotificationsArrivalHandler: vi.fn(),
  startInAppNotificationsPolling: vi.fn(),
  stopInAppNotificationsPolling: vi.fn(),
}));

function dispatchCtrlF(target: EventTarget = window): KeyboardEvent {
  const event = new KeyboardEvent("keydown", {
    key: "f",
    ctrlKey: true,
    bubbles: true,
    cancelable: true,
  });
  target.dispatchEvent(event);
  return event;
}

describe("root layout global search shortcut", () => {
  beforeEach(() => {
    Object.assign(page, { url: new URL("http://localhost/graph") });
    vi.mocked(goto).mockClear();
  });

  afterEach(() => {
    cleanup();
    document.body.innerHTML = "";
  });

  it("Ctrl+F outside editable content opens the global search overlay and focuses its input", async () => {
    render(LayoutTestWrapper);

    const event = dispatchCtrlF();

    expect(event.defaultPrevented).toBe(true);
    expect(await screen.findByTestId("global-search-overlay")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("search-input")).toHaveFocus());
  });

  it("Escape closes the overlay and returns focus to the element that opened it", async () => {
    render(LayoutTestWrapper);
    const button = document.createElement("button");
    button.textContent = "Canvas control";
    document.body.appendChild(button);
    button.focus();

    dispatchCtrlF();
    expect(await screen.findByTestId("global-search-overlay")).toBeInTheDocument();

    await fireEvent.keyDown(window, { key: "Escape" });

    await waitFor(() =>
      expect(screen.queryByTestId("global-search-overlay")).not.toBeInTheDocument()
    );
    expect(button).toHaveFocus();
  });

  it("participates in the exclusive overlay model in both directions", async () => {
    const seen: string[] = [];
    const listener = (event: Event) => {
      const id = overlayEventId(event);
      if (id) seen.push(id);
    };
    window.addEventListener(EXCLUSIVE_OVERLAY_EVENT, listener);

    render(LayoutTestWrapper);
    dispatchCtrlF();

    expect(await screen.findByTestId("global-search-overlay")).toBeInTheDocument();
    expect(seen).toContain("global-search");

    announceExclusiveOverlay("notifications");

    await waitFor(() =>
      expect(screen.queryByTestId("global-search-overlay")).not.toBeInTheDocument()
    );
    window.removeEventListener(EXCLUSIVE_OVERLAY_EVENT, listener);
  });

  it("keeps Escape in another editable field but lets the overlay search input close its own dialog", async () => {
    render(LayoutTestWrapper);
    dispatchCtrlF();
    expect(await screen.findByTestId("global-search-overlay")).toBeInTheDocument();

    const external = document.createElement("input");
    document.body.appendChild(external);
    external.focus();
    await fireEvent.keyDown(external, { key: "Escape" });
    expect(screen.getByTestId("global-search-overlay")).toBeInTheDocument();

    const ownInput = screen.getByTestId("search-input");
    ownInput.focus();
    await fireEvent.keyDown(ownInput, { key: "Escape" });

    await waitFor(() =>
      expect(screen.queryByTestId("global-search-overlay")).not.toBeInTheDocument()
    );
    external.remove();
  });

  it("does not intercept Ctrl+F inside an editable field", async () => {
    render(LayoutTestWrapper);
    const input = document.createElement("input");
    document.body.appendChild(input);
    input.focus();

    const event = dispatchCtrlF(input);

    expect(event.defaultPrevented).toBe(false);
    expect(screen.queryByTestId("global-search-overlay")).not.toBeInTheDocument();
  });

  it("focuses the existing search input instead of opening a duplicate overlay on /search", async () => {
    Object.assign(page, { url: new URL("http://localhost/search") });
    render(LayoutTestWrapper);
    const existing = document.createElement("input");
    existing.type = "search";
    existing.setAttribute("data-testid", "search-input");
    document.body.appendChild(existing);

    dispatchCtrlF();

    await waitFor(() => expect(existing).toHaveFocus());
    expect(screen.queryByTestId("global-search-overlay")).not.toBeInTheDocument();
  });
});

describe("root layout route protection", () => {
  beforeEach(() => {
    vi.mocked(goto).mockClear();
    vi.mocked(startPreload).mockClear();
  });

  afterEach(() => {
    cleanup();
    document.body.innerHTML = "";
  });

  it("redirects an anonymous user away from note creation", async () => {
    Object.assign(page, { url: new URL("http://localhost/notes/new") });
    render(LayoutTestWrapper);

    await waitFor(() => {
      expect(goto).toHaveBeenCalledWith("/auth/login?redirect=%2Fnotes%2Fnew");
    });
  });

  it("redirects an anonymous user away from note editing", async () => {
    Object.assign(page, { url: new URL("http://localhost/notes/note-1/edit") });
    render(LayoutTestWrapper);

    await waitFor(() => {
      expect(goto).toHaveBeenCalledWith("/auth/login?redirect=%2Fnotes%2Fnote-1%2Fedit");
    });
  });

  it("does not redirect an anonymous user away from note detail", async () => {
    Object.assign(page, { url: new URL("http://localhost/notes/note-1") });
    render(LayoutTestWrapper);

    await waitFor(() => expect(startPreload).toHaveBeenCalled());
    expect(goto).not.toHaveBeenCalled();
  });
});
