import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/svelte";
import { goto } from "$app/navigation";
import { page } from "$app/state";
import { isAuthenticated, initAuth } from "$shared/stores/auth.svelte";
import { createBookmarkletNote } from "$shared/api/import";

vi.mock("$shared/api/import", () => ({
  createBookmarkletNote: vi.fn(),
}));

vi.mock("$shared/stores/auth.svelte", async () => {
  const actual = await vi.importActual<typeof import("$shared/stores/auth.svelte")>(
    "$shared/stores/auth.svelte"
  );
  return {
    ...actual,
    isAuthenticated: vi.fn(() => true),
    initAuth: vi.fn(),
  };
});

vi.mock("$app/state", async () => {
  const { createStateMock } = await import("$shared/mocks/app/state.svelte.js");
  return createStateMock();
});

function setPageUrl(urlString: string) {
  Object.assign(page, {
    url: new URL(urlString),
    params: {},
    route: { id: null },
    status: 200,
    error: null,
    data: {},
    form: undefined,
  });
}

describe("Import page", () => {
  beforeEach(() => {
    vi.mocked(goto).mockClear();
    vi.mocked(isAuthenticated).mockReturnValue(true);
    vi.mocked(initAuth).mockClear();
    vi.mocked(createBookmarkletNote).mockReset();
    setPageUrl("http://localhost/import");
  });

  it("redirects when not authenticated", async () => {
    vi.mocked(isAuthenticated).mockReturnValue(false);
    const Page = (await import("./+page.svelte")).default;
    render(Page);
    await waitFor(() => {
      expect(screen.getByText("Authorization required.")).toBeInTheDocument();
    });
    expect(goto).toHaveBeenCalledWith(expect.stringMatching(/\/auth\/login\?redirect=/));
  });

  it("shows error when title or url are missing", async () => {
    const Page = (await import("./+page.svelte")).default;
    render(Page);
    await waitFor(() => {
      expect(screen.getByText("No page data provided.")).toBeInTheDocument();
    });
  });

  it("creates a note and shows success", async () => {
    setPageUrl("http://localhost/import?title=Test&url=http://example.com&text=hello");
    vi.mocked(createBookmarkletNote).mockResolvedValue({
      note_id: "note-1",
      title: "Test",
      type: "star",
      is_imported: true,
    });
    const Page = (await import("./+page.svelte")).default;
    render(Page);
    await waitFor(() => {
      expect(screen.getByText(/Note "Test" created successfully/)).toBeInTheDocument();
    });
    expect(createBookmarkletNote).toHaveBeenCalledWith({
      title: "Test",
      url: "http://example.com",
      text: "hello",
    });
  });

  it("shows error when import fails", async () => {
    setPageUrl("http://localhost/import?title=Test&url=http://example.com");
    vi.mocked(createBookmarkletNote).mockRejectedValue(new Error("fail"));
    const Page = (await import("./+page.svelte")).default;
    render(Page);
    await waitFor(() => {
      expect(screen.getByText("Failed to create note from page.")).toBeInTheDocument();
    });
  });

  it("navigates to the created note", async () => {
    setPageUrl("http://localhost/import?title=Test&url=http://example.com");
    vi.mocked(createBookmarkletNote).mockResolvedValue({
      note_id: "note-1",
      title: "Test",
      type: "star",
      is_imported: true,
    });
    const Page = (await import("./+page.svelte")).default;
    render(Page);
    const noteButton = await waitFor(() => screen.getByTestId("import-open-note"));
    await fireEvent.click(noteButton);
    expect(goto).toHaveBeenCalledWith("/notes/note-1");
  });
  it("offers review now or later when the bookmarklet capture is short", async () => {
    setPageUrl("http://localhost/import?title=Test&url=http://example.com&text=short");
    vi.mocked(createBookmarkletNote).mockResolvedValue({
      note_id: "note-short",
      title: "Test",
      type: "star",
      is_imported: true,
      content_status: "needs_review",
    });
    const Page = (await import("./+page.svelte")).default;
    render(Page);

    await waitFor(() =>
      expect(screen.getByTestId("bookmarklet-review-notice")).toBeInTheDocument()
    );
    await fireEvent.click(screen.getByTestId("bookmarklet-review-now"));

    expect(screen.getByTestId("import-review-panel")).toBeInTheDocument();
    expect(screen.getByTestId("import-review-check-note-short")).toBeInTheDocument();
  });
});
