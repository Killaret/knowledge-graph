import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/svelte";
import Page from "./+page.svelte";
import { getNotes } from "$shared/api/notes";
import type { Note } from "$shared/api/notes";

vi.mock("$shared/api/notes", () => ({
  getNotes: vi.fn(),
}));

function note(overrides: Partial<Note>): Note {
  return {
    id: "note-1",
    title: "Note",
    content: "Content",
    metadata: {},
    type: "star",
    created_at: "2026-01-01T10:00:00Z",
    updated_at: "2026-01-02T10:00:00Z",
    ...overrides,
  };
}

describe("Notes index page", () => {
  beforeEach(() => {
    vi.mocked(getNotes).mockReset();
  });

  it("shows a loading state while notes are being fetched", async () => {
    vi.mocked(getNotes).mockReturnValue(new Promise(() => {}));

    render(Page);

    expect(screen.getByTestId("notes-list-loading")).toBeInTheDocument();
    await waitFor(() => expect(vi.mocked(getNotes)).toHaveBeenCalledTimes(1));
  });

  it("renders note title, type, dates and a short content fragment with links to details", async () => {
    vi.mocked(getNotes).mockResolvedValue([
      note({
        id: "alpha-id",
        title: "Alpha research",
        type: "star",
        content: "# Alpha\nFirst useful fragment",
      }),
      note({
        id: "comet-id",
        title: "Call dentist",
        type: "comet",
        content: "Ask about the appointment",
        created_at: "2026-01-03T10:00:00Z",
        updated_at: "2026-01-04T10:00:00Z",
      }),
    ]);

    render(Page);

    const alpha = await screen.findByTestId("notes-list-item-alpha-id");
    expect(alpha).toHaveTextContent("Alpha research");
    expect(alpha).toHaveTextContent("Star");
    expect(alpha).toHaveTextContent("First useful fragment");
    expect(screen.getByTestId("notes-list-item-comet-id")).toHaveTextContent("Comet");

    const alphaLink = screen.getByTestId("notes-list-link-alpha-id");
    expect(alphaLink).toHaveAttribute("href", "/notes/alpha-id");
    expect(screen.getByTestId("notes-list-created-alpha-id").textContent).not.toBe("");
    expect(screen.getByTestId("notes-list-updated-alpha-id").textContent).not.toBe("");
    expect(screen.getByTestId("notes-list-create")).toHaveAttribute("href", "/notes/new");
  });

  it("renders a note with an unknown type through the fallback instead of breaking the list", async () => {
    vi.mocked(getNotes).mockResolvedValue([
      note({ id: "unknown-id", title: "Legacy note", type: "legacy-type" }),
    ]);

    render(Page);

    const item = await screen.findByTestId("notes-list-item-unknown-id");
    expect(item).toHaveTextContent("Legacy note");
    expect(item).toHaveTextContent("Unknown");
  });

  it("shows an empty state with a create-note CTA", async () => {
    vi.mocked(getNotes).mockResolvedValue([]);

    render(Page);

    expect(await screen.findByTestId("notes-list-empty")).toBeInTheDocument();
    expect(screen.getByTestId("notes-list-empty-create")).toHaveAttribute("href", "/notes/new");
  });

  it("shows an error state and retries loading", async () => {
    vi.mocked(getNotes)
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce([note({ id: "after-retry", title: "Recovered note" })]);

    render(Page);

    expect(await screen.findByTestId("notes-list-error")).toBeInTheDocument();

    await fireEvent.click(screen.getByTestId("notes-list-retry"));

    expect(await screen.findByText("Recovered note")).toBeInTheDocument();
    expect(vi.mocked(getNotes)).toHaveBeenCalledTimes(2);
  });
});
