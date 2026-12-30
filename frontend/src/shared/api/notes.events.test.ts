import { describe, it, expect, afterEach } from "vitest";
import { http, HttpResponse } from "msw";
import { server } from "../../../vitest-setup";
import {
  createNote,
  updateNote,
  deleteNote,
  deleteNotesBatch,
  restoreNote,
  type Note,
} from "./notes";
import { onNotesChanged } from "$shared/services/note-events";

const mockNote: Note = {
  id: "note-1",
  title: "Task",
  content: "",
  metadata: {},
  type: "comet",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

describe("notes API mutation notifications", () => {
  let unsubscribe: (() => void) | undefined;

  afterEach(() => {
    unsubscribe?.();
    unsubscribe = undefined;
  });

  it("notifies after successful create, update, delete, batch delete and restore", async () => {
    let notifications = 0;
    unsubscribe = onNotesChanged(() => {
      notifications += 1;
    });

    server.use(
      http.post("http://localhost:8080/api/v1/notes", () =>
        HttpResponse.json({ data: mockNote }, { status: 201 })
      ),
      http.put("http://localhost:8080/api/v1/notes/note-1", () =>
        HttpResponse.json({ data: mockNote })
      ),
      http.delete(
        "http://localhost:8080/api/v1/notes/note-1",
        () => new HttpResponse(null, { status: 204 })
      ),
      http.post(
        "http://localhost:8080/api/v1/notes/batch/delete",
        () => new HttpResponse(null, { status: 204 })
      ),
      http.post(
        "http://localhost:8080/api/v1/notes/note-1/restore",
        () => new HttpResponse(null, { status: 204 })
      )
    );

    await createNote({ title: "Task", content: "", type: "comet" });
    await updateNote("note-1", { title: "Task updated" });
    await deleteNote("note-1");
    await deleteNotesBatch(["note-1"]);
    await restoreNote("note-1");

    expect(notifications).toBe(5);
  });

  it("does not notify when the mutation failed", async () => {
    let notifications = 0;
    unsubscribe = onNotesChanged(() => {
      notifications += 1;
    });

    server.use(
      http.post("http://localhost:8080/api/v1/notes", () =>
        HttpResponse.json({ error: "bad request" }, { status: 400 })
      )
    );

    await expect(createNote({ title: "", content: "" })).rejects.toThrow();
    expect(notifications).toBe(0);
  });
});
