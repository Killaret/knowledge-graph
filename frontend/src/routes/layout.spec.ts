import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, cleanup } from "@testing-library/svelte";
import LayoutTestWrapper from "./LayoutTestWrapper.svelte";
import { page } from "$app/state";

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
