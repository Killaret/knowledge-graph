import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/svelte";
import { goto } from "$app/navigation";
import { isAuthenticated } from "$shared/stores/auth.svelte";

vi.mock("$shared/api/notes", () => ({
  getNote: vi.fn(),
  getSuggestions: vi.fn(),
  deleteNote: vi.fn(),
  createNote: vi.fn(),
  getNotes: vi.fn(),
  updateNote: vi.fn(),
  deleteNotesBatch: vi.fn(),
  restoreNote: vi.fn(),
  publishNote: vi.fn(),
  unpublishNote: vi.fn(),
  searchNotes: vi.fn(),
}));

vi.mock("$shared/api/graph", () => ({
  getGraphData: vi.fn(),
}));

vi.mock("$shared/stores/auth.svelte", async () => {
  const actual = await vi.importActual<typeof import("$shared/stores/auth.svelte")>(
    "$shared/stores/auth.svelte"
  );
  return {
    ...actual,
    isAuthenticated: vi.fn(() => true),
    initAuth: vi.fn(),
    currentUser: vi.fn(() => null),
    isInitialized: vi.fn(() => true),
  };
});

vi.mock("$app/state", async () => {
  const { createStateMock } = await import("$shared/mocks/app/state.svelte.js");
  return createStateMock({
    url: new URL("http://localhost/notes/note-1"),
    params: { id: "note-1" },
  });
});

import { getNote, getSuggestions } from "$shared/api/notes";
import type { Note } from "$shared/api/notes";
import { getGraphData } from "$shared/api/graph";

function setNoteResponse(value: Note) {
  vi.mocked(getNote).mockResolvedValue(value);
}

describe("Note detail page", () => {
  beforeEach(() => {
    vi.mocked(isAuthenticated).mockReturnValue(true);
    vi.mocked(goto).mockClear();
    vi.mocked(getNote).mockReset();
    vi.mocked(getSuggestions).mockReset().mockResolvedValue([]);
    vi.mocked(getGraphData).mockReset().mockResolvedValue({ nodes: [], links: [] });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders a loaded note with links and suggestions", async () => {
    setNoteResponse({
      id: "note-1",
      title: "Test note",
      content: "Note body",
      type: "star",
      is_public: true,
      created_at: "2025-01-01T00:00:00Z",
      updated_at: "2025-01-02T00:00:00Z",
      metadata: { tags: ["tag1"], keywords: ["kw1"] },
    });
    vi.mocked(getGraphData).mockResolvedValue({
      nodes: [
        { id: "note-1", title: "Test note", type: "star" },
        { id: "note-2", title: "Other note", type: "planet" },
      ],
      links: [
        { id: "l1", source: "note-1", target: "note-2", link_type: "relates_to", weight: 0.8 },
      ],
    });
    vi.mocked(getSuggestions).mockResolvedValue([
      { note_id: "note-2", title: "Other note", score: 0.95 },
    ]);

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    await waitFor(() => {
      expect(screen.getByTestId("note-detail-title")).toHaveTextContent("Test note");
    });
    expect(screen.getByText(/#tag1/)).toBeInTheDocument();
    expect(screen.getAllByText(/Other note/).length).toBeGreaterThanOrEqual(1);

    // UI-GRAPH-1: the weight strip explains itself via its title.
    const strip = document.querySelector(".link-weight");
    expect(strip).toBeTruthy();
    expect(strip!.getAttribute("title")).toContain("Link strength: 0.80");
    expect(strip!.getAttribute("title")).toContain("connected");
  });

  it("hides edit, delete, and create-child actions from an anonymous reader of a public note", async () => {
    vi.mocked(isAuthenticated).mockReturnValue(false);
    setNoteResponse({
      id: "note-1",
      title: "Public note",
      content: "Public body",
      type: "star",
      is_public: true,
      created_at: "2025-01-01T00:00:00Z",
      updated_at: "2025-01-02T00:00:00Z",
      metadata: {},
    });

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    await waitFor(() => {
      expect(screen.getByTestId("note-detail-title")).toHaveTextContent("Public note");
    });
    expect(screen.queryByTestId("edit-note-btn")).not.toBeInTheDocument();
    expect(screen.queryByTestId("delete-note-btn")).not.toBeInTheDocument();
    expect(screen.queryByTestId("create-child-note-btn")).not.toBeInTheDocument();
  });

  it("shows a 404 error with explicit actions and does not navigate away automatically", async () => {
    const error = Object.assign(new Error("Not found"), {
      response: { status: 404 },
    });
    vi.mocked(isAuthenticated).mockReturnValue(false);
    vi.mocked(getNote).mockRejectedValue(error);
    vi.useFakeTimers();

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByText(/not found/i)).toBeInTheDocument();
    expect(screen.getByTestId("note-login-button")).toBeInTheDocument();
    expect(screen.getByTestId("note-home-button")).toBeInTheDocument();

    await vi.advanceTimersByTimeAsync(3500);
    expect(goto).not.toHaveBeenCalled();
  });

  it("sends an anonymous reader from the 404 state to login with the note URL as redirect", async () => {
    const error = Object.assign(new Error("Not found"), {
      response: { status: 404 },
    });
    vi.mocked(isAuthenticated).mockReturnValue(false);
    vi.mocked(getNote).mockRejectedValue(error);

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    const loginButton = await screen.findByTestId("note-login-button");
    await fireEvent.click(loginButton);

    expect(goto).toHaveBeenCalledWith("/auth/login?redirect=%2Fnotes%2Fnote-1");
  });

  // UI-QUICK-1: Delete must not sit flush next to Edit — it is moved to the
  // end of the actions row and rendered as an unobtrusive ghost button.
  it("keeps the delete button away from edit at the end of the actions row", async () => {
    setNoteResponse({
      id: "note-1",
      title: "Test note",
      content: "Note body",
      type: "star",
      created_at: "2025-01-01T00:00:00Z",
      updated_at: "2025-01-02T00:00:00Z",
      metadata: {},
    });

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    const editBtn = await screen.findByTestId("edit-note-btn");
    const deleteBtn = await screen.findByTestId("delete-note-btn");
    const actions = editBtn.closest(".actions") as HTMLElement;
    expect(actions).toBeTruthy();

    const buttons = Array.from(actions.querySelectorAll("button"));
    const editIdx = buttons.indexOf(editBtn as HTMLButtonElement);
    const deleteIdx = buttons.indexOf(deleteBtn as HTMLButtonElement);
    expect(editIdx).toBeGreaterThanOrEqual(0);
    expect(deleteIdx).toBeGreaterThanOrEqual(0);
    expect(deleteIdx).toBe(buttons.length - 1);
    expect(deleteIdx - editIdx).toBeGreaterThan(1);
    expect(deleteBtn.className).toContain("ghost");
    expect(deleteBtn.className).not.toContain("danger");
  });

  it("renders Markdown note content as readable markup on the detail page", async () => {
    setNoteResponse({
      id: "note-1",
      title: "Imported note",
      content: "## Консоль JavaScript\n\n**Инспектор** и `код`\n\n- первый пункт",
      type: "star",
      created_at: "2025-01-01T00:00:00Z",
      updated_at: "2025-01-02T00:00:00Z",
      metadata: {},
    });

    const Page = (await import("./+page.svelte")).default;
    render(Page);

    await waitFor(() => {
      expect(screen.getByTestId("note-detail-title")).toHaveTextContent("Imported note");
    });

    const content = screen.getByTestId("note-detail-content");
    const heading = content.querySelector("h2");
    expect(heading?.textContent).toBe("Консоль JavaScript");
    expect(content.querySelector("strong")?.textContent).toBe("Инспектор");
    expect(content.querySelector("code")?.textContent).toBe("код");
    expect(content.querySelectorAll("ul li")).toHaveLength(1);
    expect(content.textContent).not.toContain("##");
    expect(content.textContent).not.toContain("**Инспектор**");
  });
});
