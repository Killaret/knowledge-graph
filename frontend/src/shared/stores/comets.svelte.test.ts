import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { waitFor } from "@testing-library/svelte";
import { cometsStore } from "./comets.svelte";
import { listComets } from "$shared/api/notes";
import { notifyNotesChanged } from "$shared/services/note-events";
import type { Note } from "$shared/api/notes";

vi.mock("$shared/api/notes", () => ({
  listComets: vi.fn(),
}));

function comet(id: string, title: string, due_at: string | null = "2099-01-01T10:00:00Z"): Note {
  return {
    id,
    title,
    content: "",
    metadata: {},
    type: "comet",
    due_at,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  };
}

const emptyGroups = { overdue: [], upcoming: [], undated: [] };

describe("comets store", () => {
  let stop: (() => void) | undefined;

  beforeEach(() => {
    vi.mocked(listComets).mockReset();
  });

  afterEach(() => {
    stop?.();
    stop = undefined;
  });

  it("loads comet groups when synchronization starts", async () => {
    vi.mocked(listComets).mockResolvedValue({
      ...emptyGroups,
      upcoming: [comet("c1", "Dentist")],
    });

    stop = cometsStore.start();

    await waitFor(() => expect(cometsStore.status).toBe("ready"));
    expect(cometsStore.groups?.upcoming.map((n) => n.title)).toEqual(["Dentist"]);
    expect(vi.mocked(listComets)).toHaveBeenCalledTimes(1);
  });

  it("refreshes groups after a note mutation notification", async () => {
    vi.mocked(listComets)
      .mockResolvedValueOnce(emptyGroups)
      .mockResolvedValueOnce({ ...emptyGroups, upcoming: [comet("c1", "New task")] });

    stop = cometsStore.start();
    await waitFor(() => expect(cometsStore.status).toBe("ready"));
    expect(cometsStore.groups?.upcoming).toEqual([]);

    vi.mocked(listComets).mockResolvedValueOnce({
      ...emptyGroups,
      upcoming: [comet("c1", "New task")],
    });
    notifyNotesChanged();

    await waitFor(() =>
      expect(cometsStore.groups?.upcoming.map((n) => n.title)).toEqual(["New task"])
    );
  });

  it("refreshes groups when window focus returns", async () => {
    vi.mocked(listComets).mockResolvedValue(emptyGroups);

    stop = cometsStore.start();
    await waitFor(() => expect(cometsStore.status).toBe("ready"));
    const callsBeforeFocus = vi.mocked(listComets).mock.calls.length;

    window.dispatchEvent(new Event("focus"));

    await waitFor(() => expect(vi.mocked(listComets)).toHaveBeenCalledTimes(callsBeforeFocus + 1));
  });

  it("serializes overlapping refreshes so a mutation during an in-flight load is not lost", async () => {
    let resolveFirst: ((value: typeof emptyGroups) => void) | undefined;
    vi.mocked(listComets)
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveFirst = resolve;
          })
      )
      .mockResolvedValue({ ...emptyGroups, upcoming: [comet("c1", "Latest task")] });

    stop = cometsStore.start();
    await waitFor(() => expect(vi.mocked(listComets)).toHaveBeenCalledTimes(1));

    notifyNotesChanged();
    notifyNotesChanged();
    resolveFirst?.(emptyGroups);

    await waitFor(() => expect(vi.mocked(listComets).mock.calls.length).toBeGreaterThanOrEqual(2));
    await waitFor(() =>
      expect(cometsStore.groups?.upcoming.map((n) => n.title)).toEqual(["Latest task"])
    );
  });

  it("keeps an error distinct from an empty list and retries after another mutation", async () => {
    vi.mocked(listComets).mockRejectedValueOnce(new Error("backend down"));

    stop = cometsStore.start();
    await waitFor(() => expect(cometsStore.status).toBe("error"));
    expect(cometsStore.groups).toBeNull();

    vi.mocked(listComets).mockResolvedValueOnce({
      ...emptyGroups,
      upcoming: [comet("c1", "Recovered task")],
    });
    notifyNotesChanged();

    await waitFor(() => expect(cometsStore.status).toBe("ready"));
    expect(cometsStore.groups?.upcoming.map((n) => n.title)).toEqual(["Recovered task"]);
  });
});
