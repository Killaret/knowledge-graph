import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import ImportReviewPanel from "./ImportReviewPanel.svelte";

const mockUpdateNote = vi.fn();

vi.mock("$shared/api/notes", () => ({
  updateNote: (...args: any[]) => mockUpdateNote(...args),
}));

const notes = [
  {
    id: "n1",
    title: "Short one",
    is_imported: true,
    content_status: "needs_review" as const,
    reason: "thin-body",
  },
  {
    id: "n2",
    title: "Short two",
    is_imported: true,
    content_status: "needs_review" as const,
    reason: "thin-body",
  },
  {
    id: "n3",
    title: "Full",
    is_imported: true,
    content_status: null,
  },
];

describe("ImportReviewPanel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("lists only needs_review notes with the reason and checkbox control", () => {
    render(ImportReviewPanel, { props: { notes } });

    expect(screen.getByTestId("import-review-panel")).toBeInTheDocument();
    expect(screen.getByTestId("import-review-item-n1")).toBeInTheDocument();
    expect(screen.getByTestId("import-review-item-n2")).toBeInTheDocument();
    expect(screen.queryByTestId("import-review-item-n3")).not.toBeInTheDocument();
    expect(screen.getAllByText("short imported text")).toHaveLength(2);
    expect(screen.getAllByText("reviewed")).toHaveLength(2);
    expect(screen.getByTestId("import-review-open-n1")).toHaveAttribute("href", "/notes/n1/edit");
  });

  it("confirms selected notes with reviewed=true", async () => {
    mockUpdateNote.mockResolvedValue({ id: "n1", content_status: null });
    const onReviewed = vi.fn();
    render(ImportReviewPanel, { props: { notes, onReviewed } });

    await fireEvent.click(screen.getByTestId("import-review-check-n1"));
    await fireEvent.click(screen.getByTestId("import-review-confirm"));

    await waitFor(() => {
      expect(mockUpdateNote).toHaveBeenCalledWith("n1", { reviewed: true });
    });
    expect(onReviewed).toHaveBeenCalled();
    await waitFor(() => {
      expect(screen.queryByTestId("import-review-item-n1")).not.toBeInTheDocument();
      expect(screen.getByTestId("import-review-item-n2")).toBeInTheDocument();
    });
  });

  it("rejects selected notes with reviewed=false", async () => {
    mockUpdateNote.mockResolvedValue({ id: "n2", content_status: "unavailable" });
    render(ImportReviewPanel, { props: { notes } });

    await fireEvent.click(screen.getByTestId("import-review-check-n2"));
    await fireEvent.click(screen.getByTestId("import-review-reject"));

    await waitFor(() => {
      expect(mockUpdateNote).toHaveBeenCalledWith("n2", { reviewed: false });
    });
  });

  it("confirms every initially selected note even as completed rows leave the list", async () => {
    mockUpdateNote.mockImplementation(async (id: string) => ({ id, content_status: null }));
    render(ImportReviewPanel, { props: { notes } });

    await fireEvent.click(screen.getByTestId("import-review-check-n1"));
    await fireEvent.click(screen.getByTestId("import-review-check-n2"));
    await fireEvent.click(screen.getByTestId("import-review-confirm"));

    await waitFor(() => {
      expect(mockUpdateNote).toHaveBeenCalledTimes(2);
    });
    expect(mockUpdateNote).toHaveBeenCalledWith("n1", { reviewed: true });
    expect(mockUpdateNote).toHaveBeenCalledWith("n2", { reviewed: true });
    await waitFor(() => {
      expect(screen.queryByTestId("import-review-item-n1")).not.toBeInTheDocument();
      expect(screen.queryByTestId("import-review-item-n2")).not.toBeInTheDocument();
    });
  });


  it("keeps the failed row reviewable while preserving earlier successes", async () => {
    mockUpdateNote.mockImplementation(async (id: string) => {
      if (id === "n2") throw new Error("network failed");
      return { id, content_status: null };
    });
    render(ImportReviewPanel, { props: { notes } });

    await fireEvent.click(screen.getByTestId("import-review-check-n1"));
    await fireEvent.click(screen.getByTestId("import-review-check-n2"));
    await fireEvent.click(screen.getByTestId("import-review-confirm"));

    await waitFor(() => {
      expect(screen.getByTestId("import-review-error")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("import-review-item-n1")).not.toBeInTheDocument();
    expect(screen.getByTestId("import-review-item-n2")).toBeInTheDocument();
  });

  it("keeps unchecked notes untouched", async () => {
    mockUpdateNote.mockResolvedValue({ id: "n1", content_status: null });
    render(ImportReviewPanel, { props: { notes } });

    await fireEvent.click(screen.getByTestId("import-review-check-n1"));
    await fireEvent.click(screen.getByTestId("import-review-confirm"));

    await waitFor(() => {
      expect(mockUpdateNote).toHaveBeenCalledTimes(1);
    });
    expect(mockUpdateNote).not.toHaveBeenCalledWith("n2", expect.anything());
  });
});
