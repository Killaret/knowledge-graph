package notehandler

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"knowledge-graph/internal/application/common"
	"knowledge-graph/internal/domain/note"
)

// SetSystemEventLogger installs the VERIFY-LOG-1 decision-event port.
func (h *Handler) SetSystemEventLogger(logger common.SystemEventLogger) {
	h.systemEventLogger = logger
}

func (h *Handler) emitSystemEvent(ctx context.Context, event common.SystemEvent) {
	common.EmitSystemEvent(ctx, h.systemEventLogger, event)
}

func noteContentLength(value string) int {
	return utf8.RuneCountInString(value)
}

func noteValidationFields(errText string) []string {
	fields := make([]string, 0, 2)
	seen := map[string]bool{}
	for key := range NoteValidationErrors {
		if strings.Contains(errText, key) {
			field := strings.Split(key, ".")[0]
			if !seen[field] {
				seen[field] = true
				fields = append(fields, field)
			}
		}
	}
	if len(fields) == 0 {
		fields = append(fields, "request")
	}
	sort.Strings(fields)
	return fields
}

func (h *Handler) emitNoteCreateAccepted(ctx context.Context, n *note.Note, userID string) {
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.create.accepted", Msg: "note created", Layer: "interfaces",
		Data: map[string]any{
			"note_id": n.ID().String(), "user_id": userID, "type": n.Type(),
			"content_length": noteContentLength(n.Content().String()), "has_due_at": n.DueAt() != nil,
		},
	})
}

func (h *Handler) emitNoteCreateRejected(ctx context.Context, reasonClass string, fieldNames []string, contentLength int) {
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.create.rejected", Msg: "note create rejected", Layer: "interfaces",
		Data: map[string]any{"reason_class": reasonClass, "field_names": fieldNames, "content_length": contentLength},
	})
}

func (h *Handler) emitNoteUpdateAccepted(ctx context.Context, n *note.Note, userID string, changedFields []string, textChanged bool) {
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.update.accepted", Msg: "note updated", Layer: "interfaces",
		Data: map[string]any{
			"note_id": n.ID().String(), "user_id": userID, "changed_fields": changedFields,
			"text_changed": textChanged, "content_length": noteContentLength(n.Content().String()),
		},
	})
}

func (h *Handler) emitNoteUpdateRejected(ctx context.Context, noteID, reasonClass string, fieldNames []string) {
	data := map[string]any{"reason_class": reasonClass, "field_names": fieldNames}
	if noteID != "" {
		data["note_id"] = noteID
	}
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.update.rejected", Msg: "note update rejected", Layer: "interfaces", Data: data,
	})
}

func (h *Handler) emitNoteDeleteAccepted(ctx context.Context, noteID, userID string) {
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.delete.accepted", Msg: "note deleted", Layer: "interfaces",
		Data: map[string]any{"note_id": noteID, "user_id": userID},
	})
}

func (h *Handler) emitNoteDeleteRejected(ctx context.Context, noteID, reasonClass string) {
	data := map[string]any{"reason_class": reasonClass}
	if noteID != "" {
		data["note_id"] = noteID
	}
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.delete.rejected", Msg: "note delete rejected", Layer: "interfaces", Data: data,
	})
}

func (h *Handler) emitNoteRestoreAccepted(ctx context.Context, noteID, userID string) {
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "info", Service: "backend", Event: "note.restore.accepted", Msg: "note restored", Layer: "interfaces",
		Data: map[string]any{"note_id": noteID, "user_id": userID},
	})
}

func (h *Handler) emitNoteRestoreRejected(ctx context.Context, noteID, reasonClass string) {
	data := map[string]any{"reason_class": reasonClass}
	if noteID != "" {
		data["note_id"] = noteID
	}
	h.emitSystemEvent(ctx, common.SystemEvent{
		Level: "warn", Service: "backend", Event: "note.restore.rejected", Msg: "note restore rejected", Layer: "interfaces", Data: data,
	})
}
