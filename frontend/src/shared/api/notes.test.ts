import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";
import { server } from "../../../vitest-setup";
import {
  getNotes,
  getNote,
  createNote,
  updateNote,
  deleteNote,
  deleteNotesBatch,
  restoreNote,
  publishNote,
  unpublishNote,
  getSuggestions,
  searchNotes,
} from "./notes";
import type { Note, Suggestion, SearchResponse } from "./notes";

describe("notes API", () => {
  const mockNote: Note = {
    id: "1",
    title: "Test Note",
    content: "Test Content",
    metadata: {},
    type: "star",
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
  };

  describe("getNotes", () => {
    it("should return array of notes", async () => {
      const mockResponse = {
        notes: [mockNote],
        total: 1,
        limit: 10,
        offset: 0,
      };

      server.use(
        http.get("http://localhost:8080/api/v1/notes", () => HttpResponse.json(mockResponse))
      );

      const result = await getNotes();

      expect(result).toEqual([mockNote]);
    });

    // NOTES-LIMIT-1: backend clamps limit to max_limit — getNotes must page
    // until total, not return the first page.
    it("should fetch all pages when total exceeds the first page", async () => {
      const page1 = { ...mockNote, id: "1" };
      const page2 = { ...mockNote, id: "2" };
      const page3 = { ...mockNote, id: "3" };
      const pages: Record<string, Note[]> = { "0": [page1, page2], "2": [page3] };

      server.use(
        http.get("http://localhost:8080/api/v1/notes", ({ request }) => {
          const offset = new URL(request.url).searchParams.get("offset") ?? "0";
          const notes = pages[offset] ?? [];
          return HttpResponse.json({ notes, total: 3, limit: 2, offset: Number(offset) });
        })
      );

      const result = await getNotes();

      expect(result.map((n) => n.id)).toEqual(["1", "2", "3"]);
    });

    it("should stop when a page comes back empty", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes", ({ request }) => {
          const offset = Number(new URL(request.url).searchParams.get("offset") ?? "0");
          const notes = offset === 0 ? [mockNote] : [];
          return HttpResponse.json({ notes, total: 5, limit: 300, offset });
        })
      );

      const result = await getNotes();

      expect(result).toHaveLength(1);
    });
  });

  describe("getNote", () => {
    it("should return a single note", async () => {
      const mockSingleNote: Note = {
        ...mockNote,
        metadata: { key: "value" },
        type: "planet",
      };

      // API returns { data: Note } structure
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1", () =>
          HttpResponse.json({ data: mockSingleNote })
        )
      );

      const result = await getNote("1");

      expect(result).toEqual(mockSingleNote);
    });
  });

  describe("createNote", () => {
    it("should create and return new note", async () => {
      const newNote = {
        title: "New Note",
        content: "New Content",
        type: "star",
      };
      const mockResponse: Note = {
        id: "2",
        ...newNote,
        metadata: {},
        created_at: "2024-01-01T00:00:00Z",
        updated_at: "2024-01-01T00:00:00Z",
      };

      // UX-6.5: the real backend wraps the note in { data, message } — the
      // pre-fix version of this test mocked a bare note, which is exactly how
      // the suite stayed green while production corrupted note state.
      server.use(
        http.post("http://localhost:8080/api/v1/notes", () =>
          HttpResponse.json({ data: mockResponse, message: "created" }, { status: 201 })
        )
      );

      const result = await createNote(newNote);

      expect(result).toEqual(mockResponse);
      expect(result.id).toBe("2");
    });
  });

  describe("updateNote", () => {
    it("should update and return note", async () => {
      const updateData = { title: "Updated Title" };
      const mockResponse: Note = {
        id: "1",
        title: "Updated Title",
        content: "Original Content",
        metadata: {},
        type: "star",
        created_at: "2024-01-01T00:00:00Z",
        updated_at: "2024-01-02T00:00:00Z",
      };

      server.use(
        http.put("http://localhost:8080/api/v1/notes/1", () =>
          HttpResponse.json({ data: mockResponse, message: "updated" })
        )
      );

      const result = await updateNote("1", updateData);

      expect(result.title).toBe("Updated Title");
      expect(result.id).toBe("1");
      expect(result.created_at).toBe("2024-01-01T00:00:00Z");
    });

    it("serializes the explicit reviewed decision", async () => {
      let capturedBody: unknown;
      server.use(
        http.put("http://localhost:8080/api/v1/notes/1", async ({ request }) => {
          capturedBody = await request.json();
          return HttpResponse.json({
            data: {
              id: "1",
              title: "Imported",
              content: "short",
              metadata: {},
              type: "star",
              content_status: null,
              is_imported: true,
              created_at: "2024-01-01T00:00:00Z",
              updated_at: "2024-01-02T00:00:00Z",
            },
          });
        })
      );

      await updateNote("1", { reviewed: true });
      expect(capturedBody).toEqual({ reviewed: true });

      await updateNote("1", { reviewed: false });
      expect(capturedBody).toEqual({ reviewed: false });
    });
  });

  describe("deleteNote", () => {
    it("should delete note", async () => {
      server.use(
        http.delete(
          "http://localhost:8080/api/v1/notes/1",
          () => new HttpResponse(null, { status: 204 })
        )
      );

      const result = await deleteNote("1");
      expect(result).toBeUndefined();
    });
  });

  describe("deleteNotesBatch", () => {
    it("should delete multiple notes", async () => {
      server.use(
        http.post(
          "http://localhost:8080/api/v1/notes/batch/delete",
          () => new HttpResponse(null, { status: 204 })
        )
      );

      const result = await deleteNotesBatch(["1", "2", "3"]);
      expect(result).toBeUndefined();
    });
  });

  describe("getSuggestions", () => {
    it("unwraps the { suggestions } envelope the API actually returns", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1/suggestions", () =>
          HttpResponse.json({
            suggestions: [{ note_id: "2", title: "Related Note", score: 0.85 }],
            generated_at: "2026-09-28T12:00:00Z",
          })
        )
      );

      const result = await getSuggestions("1", 5);

      expect(result).toEqual([{ note_id: "2", title: "Related Note", score: 0.85 }]);
    });

    it("treats a null list in the envelope as no suggestions", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1/suggestions", () =>
          HttpResponse.json({ suggestions: null })
        )
      );

      expect(await getSuggestions("1", 5)).toEqual([]);
    });

    it("should return suggestions array", async () => {
      const mockSuggestions: Suggestion[] = [
        { note_id: "2", title: "Related Note", score: 0.85 },
        { note_id: "3", title: "Another Note", score: 0.72 },
      ];

      server.use(
        http.get("http://localhost:8080/api/v1/notes/1/suggestions", () =>
          HttpResponse.json(mockSuggestions)
        )
      );

      const result = await getSuggestions("1", 5);

      expect(result).toHaveLength(2);
      expect(result[0].score).toBe(0.85);
    });
  });

  describe("searchNotes", () => {
    it("should return search results", async () => {
      const mockResponse: SearchResponse = {
        data: [
          {
            id: "1",
            title: "Search Result",
            content: "Content",
            metadata: {},
            created_at: "",
            updated_at: "",
          },
        ],
        total: 1,
        page: 1,
        size: 20,
        totalPages: 1,
      };

      server.use(
        http.get("http://localhost:8080/api/v1/notes/search*", () =>
          HttpResponse.json(mockResponse)
        )
      );

      const result = await searchNotes("search term", 1, 20);

      expect(result.data).toHaveLength(1);
      expect(result.total).toBe(1);
    });
  });

  describe("restoreNote", () => {
    it("should restore a deleted note", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes/1/restore", () =>
          HttpResponse.json({ data: { ...mockNote, deleted_at: null } })
        )
      );

      await expect(restoreNote("1")).resolves.toBeUndefined();
    });

    it("should throw on 404 when note not found", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes/999/restore", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(restoreNote("999")).rejects.toThrow();
    });
  });

  describe("publishNote", () => {
    it("should publish a note", async () => {
      const published = { ...mockNote, is_public: true };
      server.use(
        http.post("http://localhost:8080/api/v1/notes/1/publish", () =>
          HttpResponse.json({ data: published, message: "published" })
        )
      );

      const result = await publishNote("1");
      expect(result.is_public).toBe(true);
    });

    it("should throw on 404 when note not found", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes/999/publish", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(publishNote("999")).rejects.toThrow();
    });
  });

  describe("unpublishNote", () => {
    it("should unpublish a note", async () => {
      const unpublished = { ...mockNote, is_public: false };
      server.use(
        http.post("http://localhost:8080/api/v1/notes/1/unpublish", () =>
          HttpResponse.json({ data: unpublished, message: "unpublished" })
        )
      );

      const result = await unpublishNote("1");
      expect(result.is_public).toBe(false);
    });

    it("should throw on 404 when note not found", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes/999/unpublish", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(unpublishNote("999")).rejects.toThrow();
    });
  });

  describe("error handling", () => {
    it("should handle network errors for getNote", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1", () => {
          return HttpResponse.error();
        })
      );

      await expect(getNote("1")).rejects.toThrow();
    });

    it("should handle HTTP 404 errors for getNote", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/999", () =>
          HttpResponse.json({ error: "Not found" }, { status: 404 })
        )
      );

      await expect(getNote("999")).rejects.toThrow();
    });

    it("should handle HTTP 500 errors for getNote", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1", () =>
          HttpResponse.json({ error: "Server error" }, { status: 500 })
        )
      );

      await expect(getNote("1")).rejects.toThrow();
    });

    it("should handle 404 for createNote when validation fails", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes", () =>
          HttpResponse.json(
            { error: "Validation failed", details: ["Title required"] },
            { status: 400 }
          )
        )
      );

      await expect(createNote({ title: "", content: "test" })).rejects.toThrow();
    });

    it("should handle 409 conflict for createNote", async () => {
      server.use(
        http.post("http://localhost:8080/api/v1/notes", () =>
          HttpResponse.json({ error: "Note with this title already exists" }, { status: 409 })
        )
      );

      await expect(createNote({ title: "Duplicate", content: "test" })).rejects.toThrow();
    });

    it("should handle 404 for updateNote when note not found", async () => {
      server.use(
        http.put("http://localhost:8080/api/v1/notes/999", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(updateNote("999", { title: "Updated" })).rejects.toThrow();
    });

    it("should handle 500 for updateNote", async () => {
      server.use(
        http.put("http://localhost:8080/api/v1/notes/1", () =>
          HttpResponse.json({ error: "Database error" }, { status: 500 })
        )
      );

      await expect(updateNote("1", { title: "Updated" })).rejects.toThrow();
    });

    it("should handle 404 for deleteNote", async () => {
      server.use(
        http.delete("http://localhost:8080/api/v1/notes/999", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(deleteNote("999")).rejects.toThrow();
    });

    it("should handle network errors for deleteNote", async () => {
      server.use(
        http.delete("http://localhost:8080/api/v1/notes/1", () => {
          return HttpResponse.json({ error: "Network Error" }, { status: 503 });
        })
      );

      await expect(deleteNote("1")).rejects.toThrow();
    });

    it("should handle 404 for getSuggestions when note not found", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/999/suggestions", () =>
          HttpResponse.json({ error: "Note not found" }, { status: 404 })
        )
      );

      await expect(getSuggestions("999")).rejects.toThrow();
    });

    it("should handle 500 for getSuggestions", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/1/suggestions", () =>
          HttpResponse.json({ error: "Recommendation service error" }, { status: 500 })
        )
      );

      await expect(getSuggestions("1")).rejects.toThrow();
    });

    it("should handle 400 for searchNotes with invalid query", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/search*", () =>
          HttpResponse.json({ error: "Invalid search query" }, { status: 400 })
        )
      );

      await expect(searchNotes("")).rejects.toThrow();
    });

    it("should handle network errors for searchNotes", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes/search*", () => HttpResponse.error())
      );

      await expect(searchNotes("test")).rejects.toThrow();
    });

    it("should handle 500 for getNotes", async () => {
      server.use(
        http.get("http://localhost:8080/api/v1/notes", () =>
          HttpResponse.json({ error: "Database error" }, { status: 500 })
        )
      );

      await expect(getNotes()).rejects.toThrow();
    });
  });
});
