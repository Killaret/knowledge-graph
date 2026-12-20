import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import NoteCard from "./NoteCard.svelte";
import type { Note } from "$shared/api/notes";
import tippy from "tippy.js";

vi.mock("$app/navigation", () => ({
  goto: vi.fn(),
}));

vi.mock("tippy.js", () => ({
  default: vi.fn(() => ({
    show: vi.fn(),
    hide: vi.fn(),
    destroy: vi.fn(),
  })),
}));

function createNote(overrides: Partial<Note> = {}): Note {
  return {
    id: "123e4567-e89b-12d3-a456-426614174000",
    title: "Test Note Title",
    content: "Test note content",
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
    metadata: { type: "star" },
    type: "star",
    ...overrides,
  };
}

beforeEach(() => {
  vi.mocked(tippy).mockClear();
});

describe("NoteCard", () => {
  it("renders note title and content", () => {
    render(NoteCard, { props: { note: createNote() } });

    expect(screen.getByText("Test Note Title")).toBeInTheDocument();
    expect(screen.getByText("Test note content")).toBeInTheDocument();
  });

  it("displays formatted date", () => {
    render(NoteCard, { props: { note: createNote() } });

    const dateElement = screen.getByTestId("note-date");
    expect(dateElement).toBeInTheDocument();
    // UI-QUICK-1: the label is "Created", not the cryptic "Star lit".
    expect(dateElement.textContent).toMatch(/Created:/);
    expect(dateElement.textContent).not.toMatch(/Star lit/);
  });

  it("shows a hover tooltip on the new/updated indicator dot", () => {
    const fresh = new Date();
    render(NoteCard, {
      props: {
        note: createNote({ created_at: fresh.toISOString(), updated_at: fresh.toISOString() }),
      },
    });

    const dot = document.querySelector(".note-card__indicator");
    expect(dot).toBeTruthy();
    // A sighted user must see the meaning on hover — aria-label alone is invisible.
    expect(dot?.getAttribute("title")).toBeTruthy();
    expect(dot?.getAttribute("title")).toBe(dot?.getAttribute("aria-label"));
  });

  it("renders different note types with correct styling", () => {
    const starNote = createNote({ type: "star" });
    const { container } = render(NoteCard, { props: { note: starNote } });

    const card = container.querySelector('[data-note-type="star"]');
    expect(card).toBeInTheDocument();
  });

  it("handles click events", async () => {
    const onClick = vi.fn();
    render(NoteCard, { props: { note: createNote(), onClick } });

    const card = document.querySelector(".note-card");
    expect(card).toBeTruthy();
    expect(onClick).not.toHaveBeenCalled();

    await fireEvent.click(card!);
    expect(onClick).toHaveBeenCalledWith(expect.objectContaining({ title: "Test Note Title" }));
  });

  it("renders with minimal note data", () => {
    const minimalNote = createNote({
      title: "Minimal",
      content: "",
      type: undefined,
    });

    render(NoteCard, { props: { note: minimalNote } });
    expect(screen.getByText("Minimal")).toBeInTheDocument();
  });

  it("shows new indicator for notes created within the last 24 hours", () => {
    const newNote = createNote({ created_at: new Date().toISOString() });
    const { container } = render(NoteCard, { props: { note: newNote } });

    const indicator = container.querySelector(".note-card__indicator--new");
    expect(indicator).toBeInTheDocument();
  });

  it("does not show new indicator for notes older than 24 hours", () => {
    const oldDate = new Date(Date.now() - 25 * 60 * 60 * 1000).toISOString();
    const oldNote = createNote({ created_at: oldDate, updated_at: oldDate });
    const { container } = render(NoteCard, { props: { note: oldNote } });

    const indicator = container.querySelector(".note-card__indicator--new");
    expect(indicator).not.toBeInTheDocument();
  });

  it("shows updated indicator for notes updated within the last hour", () => {
    const now = new Date().toISOString();
    const past = new Date(Date.now() - 25 * 60 * 60 * 1000).toISOString();
    const updatedNote = createNote({ created_at: past, updated_at: now });
    const { container } = render(NoteCard, { props: { note: updatedNote } });

    const indicator = container.querySelector(".note-card__indicator--updated");
    expect(indicator).toBeInTheDocument();
    expect(screen.getByTestId("note-updated-date")).toBeInTheDocument();
  });

  it("does not show updated indicator when created_at equals updated_at", () => {
    const now = new Date().toISOString();
    const note = createNote({ created_at: now, updated_at: now });
    const { container } = render(NoteCard, { props: { note } });

    const indicator = container.querySelector(".note-card__indicator--updated");
    expect(indicator).not.toBeInTheDocument();
  });

  it("hides created date when created_at is missing (UX-3)", () => {
    const note = createNote({
      created_at: undefined as unknown as string,
      updated_at: undefined as unknown as string,
    });
    render(NoteCard, { props: { note } });

    expect(screen.queryByTestId("note-date")).not.toBeInTheDocument();
    expect(screen.queryByText(/Created:/)).not.toBeInTheDocument();
  });

  it("renders dust style for quick-capture notes", () => {
    const dustNote = createNote({ type: "dust" });
    const { container } = render(NoteCard, { props: { note: dustNote } });

    const card = container.querySelector(".note-card.dust");
    expect(card).toBeInTheDocument();
  });

  it("renders selection checkbox and calls onSelect when toggled", async () => {
    const onSelect = vi.fn();
    render(NoteCard, {
      props: { note: createNote(), selectMode: true, onSelect },
    });

    const checkbox = screen.getByRole("checkbox") as HTMLInputElement;
    expect(checkbox).toBeInTheDocument();
    expect(checkbox.checked).toBe(false);

    await fireEvent.click(checkbox);
    expect(onSelect).toHaveBeenCalledWith(
      expect.objectContaining({ title: "Test Note Title" }),
      true
    );
  });

  it("renders selected state when selected prop is true", () => {
    const { container } = render(NoteCard, {
      props: { note: createNote(), selected: true },
    });

    const card = container.querySelector(".note-card.selected");
    expect(card).toBeInTheDocument();
  });

  it("renders view, edit and delete actions in the tooltip by default", async () => {
    render(NoteCard, { props: { note: createNote() } });

    await waitFor(() => expect(tippy).toHaveBeenCalled());

    const [, options] = vi.mocked(tippy).mock.calls[0] as [unknown, { content: string }];
    expect(options.content).toContain('data-action="view"');
    expect(options.content).toContain('data-action="edit"');
    expect(options.content).toContain('data-action="delete"');
  });

  it("hides edit and delete actions in the tooltip when readonly", async () => {
    render(NoteCard, { props: { note: createNote(), readonly: true } });

    await waitFor(() => expect(tippy).toHaveBeenCalled());

    const [, options] = vi.mocked(tippy).mock.calls[0] as [unknown, { content: string }];
    expect(options.content).toContain('data-action="view"');
    expect(options.content).not.toContain('data-action="edit"');
    expect(options.content).not.toContain('data-action="delete"');
  });

  it("calls onEdit and onDelete from tooltip buttons", async () => {
    const onEdit = vi.fn();
    const onDelete = vi.fn();
    render(NoteCard, {
      props: {
        note: createNote(),
        onEdit,
        onDelete,
        keywords: ["alpha", "beta"],
        linkCount: 7,
      },
    });

    await waitFor(() => expect(tippy).toHaveBeenCalled());

    const [, options] = vi.mocked(tippy).mock.calls[0] as [
      unknown,
      { onShown: (i: { popper: HTMLElement }) => void },
    ];
    const popper = document.createElement("div");
    popper.innerHTML = `
      <button data-action="view">view</button>
      <button data-action="edit">edit</button>
      <button data-action="delete">delete</button>
    `;
    options.onShown({ popper });

    const editBtn = popper.querySelector('[data-action="edit"]') as HTMLElement;
    const deleteBtn = popper.querySelector('[data-action="delete"]') as HTMLElement;

    await fireEvent.click(editBtn);
    expect(onEdit).toHaveBeenCalledWith(expect.objectContaining({ title: "Test Note Title" }));

    await fireEvent.click(deleteBtn);
    expect(onDelete).toHaveBeenCalledWith(expect.objectContaining({ title: "Test Note Title" }));
  });

  it("navigates to note on click when no onClick provided", async () => {
    const { goto } = await import("$app/navigation");
    render(NoteCard, { props: { note: createNote() } });

    const card = document.querySelector(".note-card");
    await fireEvent.click(card!);

    expect(goto).toHaveBeenCalledWith("/notes/123e4567-e89b-12d3-a456-426614174000");
  });

  it("handles Enter and Space keys", async () => {
    const onClick = vi.fn();
    render(NoteCard, { props: { note: createNote(), onClick } });

    const card = document.querySelector(".note-card") as HTMLElement;
    await fireEvent.keyDown(card, { key: "Enter" });
    expect(onClick).toHaveBeenCalled();

    onClick.mockClear();
    await fireEvent.keyDown(card, { key: " " });
    expect(onClick).toHaveBeenCalled();
  });

  it("highlights query in title and content", () => {
    const note = createNote({ title: "Highlighted title", content: "Highlighted content" });
    render(NoteCard, { props: { note, highlightQuery: "highlight" } });

    const title = screen.getByTestId("note-title");
    const content = screen.getByTestId("note-content");

    expect(title.innerHTML).toContain("<mark>");
    expect(content.innerHTML).toContain("<mark>");
  });

  it("shows public and keyword indicators", async () => {
    const note = createNote({ is_public: true, type: "comet" });
    const { container } = render(NoteCard, {
      props: { note, keywords: ["tag1", "tag2"], linkCount: 3 },
    });

    expect(container.querySelector(".note-card__public")).toBeInTheDocument();

    await waitFor(() => expect(tippy).toHaveBeenCalled());

    const [, options] = vi.mocked(tippy).mock.calls[0] as [unknown, { content: string }];
    expect(options.content).toContain("tag1");
    expect(options.content).toContain('data-action="view"');
  });

  it("strips Markdown structure markers from the body preview", () => {
    const note = createNote({ content: "## Заголовок\n\n**Важный** текст\n\n- пункт списка" });
    render(NoteCard, { props: { note } });

    const body = screen.getByTestId("note-content");
    expect(body.textContent).toContain("Заголовок");
    expect(body.textContent).toContain("Важный текст");
    expect(body.textContent).not.toContain("##");
    expect(body.textContent).not.toContain("**");
    expect(body.textContent).not.toContain("- пункт");
  });

  it("never renders markup from note content or title in the card", () => {
    const note = createNote({
      title: '<img src=x onerror="alert(1)">',
      content: "<script>alert(2)</script> обычный текст",
    });
    const { container } = render(NoteCard, { props: { note } });

    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
    expect(screen.getByTestId("note-content").textContent).toContain("обычный текст");
  });

  it("does not inject markup through the search highlight path", () => {
    const note = createNote({ content: '<img src=x onerror="alert(1)"> needle here' });
    const { container } = render(NoteCard, { props: { note, highlightQuery: "needle" } });

    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByTestId("note-content").innerHTML).toContain("<mark>needle</mark>");
  });

  it("escapes note title and content inside the tooltip HTML", async () => {
    const note = createNote({
      title: '<img src=x onerror="alert(1)">',
      content: "<script>alert(2)</script>",
    });
    render(NoteCard, { props: { note } });

    await waitFor(() => expect(tippy).toHaveBeenCalled());

    const [, options] = vi.mocked(tippy).mock.calls[0] as [unknown, { content: string }];
    expect(options.content).not.toContain("<img src=x");
    expect(options.content).not.toContain("<script>alert(2)</script>");
    expect(options.content).toContain("&lt;img src=x");
  });
});
