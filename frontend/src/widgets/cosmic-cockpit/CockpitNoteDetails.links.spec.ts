// UX-6.1: the links list must name the counterparty and show direction —
// an anonymous chip row does not tell the owner what the note is linked to.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, cleanup, waitFor, fireEvent } from "@testing-library/svelte";
import CockpitNoteDetails from "./CockpitNoteDetails.svelte";
import * as notesApi from "$shared/api/notes";
import * as linksApi from "$shared/api/links";

vi.mock("$shared/api/notes", () => ({ getNote: vi.fn(), updateNote: vi.fn() }));
vi.mock("$shared/api/links", () => ({
  getNoteLinks: vi.fn(),
  deleteAllNoteLinks: vi.fn(),
  updateLink: vi.fn(),
  deleteLink: vi.fn(),
}));
vi.mock("$shared/api/quality", () => ({
  getNoteQuality: vi.fn().mockResolvedValue({ enabled: false, quality: null }),
  assessNoteQuality: vi.fn(),
  refetchPreview: vi.fn(),
  refetchApply: vi.fn(),
  refetchRestore: vi.fn(),
}));
vi.mock("$app/navigation", () => ({ goto: vi.fn() }));

const mockNote = {
  id: "n1",
  title: "Current Note",
  content: "body",
  metadata: {},
  type: "star",
  created_at: "2024-01-01T00:00:00Z",
  updated_at: "2024-06-01T00:00:00Z",
};

// n1 → n2 outgoing, n3 → n1 incoming: the owner's real pair of directions.
const mockLinks = [
  {
    id: "l-out",
    source_note_id: "n1",
    target_note_id: "n2",
    link_type: "related",
    weight: 0.6,
    source_type: "manual",
  },
  {
    id: "l-in",
    source_note_id: "n3",
    target_note_id: "n1",
    link_type: "parent",
    weight: 0.9,
    source_type: "manual",
  },
];

const mockNotes = [
  { id: "n1", title: "Current Note", type: "star" },
  { id: "n2", title: "Target Planet", type: "planet" },
  { id: "n3", title: "Source Moon", type: "moon" },
];

function setDefaultMocks() {
  vi.mocked(notesApi.getNote).mockResolvedValue(mockNote as never);
  vi.mocked(linksApi.getNoteLinks).mockResolvedValue(mockLinks as never);
  vi.mocked(linksApi.deleteAllNoteLinks).mockResolvedValue(undefined as never);
  vi.mocked(linksApi.updateLink).mockResolvedValue(undefined as never);
  vi.mocked(linksApi.deleteLink).mockResolvedValue(undefined as never);
}

describe("CockpitNoteDetails links list (UX-6.1)", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    setDefaultMocks();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it("shows the counterparty title for an outgoing link", async () => {
    const { container } = render(CockpitNoteDetails, {
      props: { nodeId: "n1", notes: mockNotes },
    });
    await waitFor(() => {
      const peers = container.querySelectorAll("[data-testid='link-peer']");
      expect(peers.length).toBe(2);
    });
    const peers = [...container.querySelectorAll("[data-testid='link-peer']")];
    expect(peers.some((el) => el.textContent?.includes("Target Planet"))).toBe(true);
  });

  it("shows the counterparty title for an incoming link", async () => {
    const { container } = render(CockpitNoteDetails, {
      props: { nodeId: "n1", notes: mockNotes },
    });
    await waitFor(() => {
      expect(container.querySelectorAll("[data-testid='link-peer']").length).toBe(2);
    });
    const peers = [...container.querySelectorAll("[data-testid='link-peer']")];
    expect(peers.some((el) => el.textContent?.includes("Source Moon"))).toBe(true);
  });

  it("marks outgoing and incoming rows with distinguishable directions", async () => {
    const { container } = render(CockpitNoteDetails, {
      props: { nodeId: "n1", notes: mockNotes },
    });
    await waitFor(() => {
      expect(container.querySelectorAll("[data-testid='link-peer']").length).toBe(2);
    });
    const outRow = container.querySelector(
      "[data-testid='link-row-l-out'] [data-testid='link-direction']"
    );
    const inRow = container.querySelector(
      "[data-testid='link-row-l-in'] [data-testid='link-direction']"
    );
    expect(outRow).not.toBeNull();
    expect(inRow).not.toBeNull();
    expect(outRow!.textContent).not.toBe(inRow!.textContent);
  });

  it("clicking the counterparty of an outgoing link selects the target note", async () => {
    const onNodeSelect = vi.fn();
    const { container } = render(CockpitNoteDetails, {
      props: { nodeId: "n1", notes: mockNotes, onNodeSelect },
    });
    await waitFor(() => {
      expect(container.querySelectorAll("[data-testid='link-peer']").length).toBe(2);
    });
    const peer = container.querySelector(
      "[data-testid='link-row-l-out'] [data-testid='link-peer']"
    );
    expect(peer).not.toBeNull();
    await fireEvent.click(peer as Element);
    expect(onNodeSelect).toHaveBeenCalledWith("n2");
  });

  it("clicking the counterparty of an incoming link selects the source note", async () => {
    const onNodeSelect = vi.fn();
    const { container } = render(CockpitNoteDetails, {
      props: { nodeId: "n1", notes: mockNotes, onNodeSelect },
    });
    await waitFor(() => {
      expect(container.querySelectorAll("[data-testid='link-peer']").length).toBe(2);
    });
    const peer = container.querySelector("[data-testid='link-row-l-in'] [data-testid='link-peer']");
    expect(peer).not.toBeNull();
    await fireEvent.click(peer as Element);
    expect(onNodeSelect).toHaveBeenCalledWith("n3");
  });
});
