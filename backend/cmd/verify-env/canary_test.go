package main

import (
	"strings"
	"testing"
)

const sampleNoteID = "11111111-2222-3333-4444-555555555555"

func workerLog(lines ...string) string {
	return strings.Join(lines, "\n")
}

func embeddingLine(noteID string) string {
	return `{"ts":"2026-12-28T10:00:01Z","level":"info","service":"worker","event":"worker.embedding.completed","msg":"embedding computed","layer":"infrastructure","request_id":"r1","data":{"note_id":"` + noteID + `","dimensions":384,"cache_hit":false,"duration_ms":812}}`
}

func TestScanEventFindsMatchingNote(t *testing.T) {
	logs := workerLog(
		"worker starting up",
		embeddingLine("99999999-9999-9999-9999-999999999999"), // чужая заметка
		embeddingLine(sampleNoteID),
	)
	line, found := scanEvent(logs, "worker.embedding.completed", sampleNoteID)
	if !found {
		t.Fatal("событие контрольной заметки не найдено")
	}
	if !strings.Contains(line, sampleNoteID) {
		t.Errorf("цитата не содержит note_id: %s", line)
	}
}

func TestScanEventIgnoresForeignNotes(t *testing.T) {
	logs := workerLog(embeddingLine("99999999-9999-9999-9999-999999999999"))
	if _, found := scanEvent(logs, "worker.embedding.completed", sampleNoteID); found {
		t.Error("событие чужой заметки принято за доказательство — канарейка была бы слепа")
	}
}

func TestScanEventIgnoresUnstructuredAndBroken(t *testing.T) {
	logs := workerLog(
		"plain text mentioning worker.embedding.completed",
		`{"event":"worker.embedding.completed","data":{"note_id":"`+sampleNoteID+`"}`, // битый JSON
		`{"event":"worker.embedding.failed","data":{"note_id":"`+sampleNoteID+`"}}`,   // другое событие
	)
	if _, found := scanEvent(logs, "worker.embedding.completed", sampleNoteID); found {
		t.Error("неструктурированные/битые/чужие строки приняты за доказательство")
	}
}

func TestAutosyncCreatedParsing(t *testing.T) {
	line := `{"event":"worker.autosync.completed","data":{"note_id":"x","created":3,"candidates":5}}`
	if got := autosyncCreated(line); got != 3 {
		t.Errorf("created: got %d, want 3", got)
	}
	if got := autosyncCreated("не json"); got != 0 {
		t.Errorf("битая строка: got %d, want 0", got)
	}
	if got := autosyncCreated(`{"event":"x","data":{}}`); got != 0 {
		t.Errorf("без created: got %d, want 0", got)
	}
}

func TestEvaluateCanary(t *testing.T) {
	cases := []struct {
		name string
		in   verdictInputs
		want bool
	}{
		{"полное доказательство", verdictInputs{LogEmbedding: true, MongoCurrent: true, PgEmbedding: true, EffectVisible: true}, true},
		{"лог + mongo достаточно", verdictInputs{LogEmbedding: true, MongoCurrent: true, EffectVisible: true}, true},
		{"лог + pg достаточно", verdictInputs{LogEmbedding: true, PgEmbedding: true, EffectVisible: true}, true},
		{"только лог — независимости нет", verdictInputs{LogEmbedding: true, EffectVisible: true}, false},
		{"только хранилище без лога", verdictInputs{MongoCurrent: true, PgEmbedding: true, EffectVisible: true}, false},
		{"ничего не проявилось", verdictInputs{}, false},
	}
	for _, tc := range cases {
		got, reason := evaluateCanary(tc.in)
		if got != tc.want {
			t.Errorf("%s: got %v, want %v (%s)", tc.name, got, tc.want, reason)
		}
		if reason == "" {
			t.Errorf("%s: причина пуста — журнал не читаем", tc.name)
		}
	}
}

func TestEvaluateP03(t *testing.T) {
	if s := evaluateP03(true, 30); !strings.Contains(s, "подтверждён") {
		t.Errorf("30с при бюджете 60с — подтверждён: %s", s)
	}
	if s := evaluateP03(true, 61.5); !strings.Contains(s, "нарушен") {
		t.Errorf("61.5с — нарушение порога: %s", s)
	}
	if s := evaluateP03(false, 0); !strings.Contains(s, "не измерим") {
		t.Errorf("без связи — не измерим, а не зелень: %s", s)
	}
}

func TestUUIDRegex(t *testing.T) {
	if !uuidRe.MatchString(sampleNoteID) {
		t.Error("валидный uuid не распознан — createNote отверг бы настоящий ответ")
	}
	if uuidRe.MatchString("not-a-uuid") {
		t.Error("не-uuid распознан как uuid")
	}
}

// uuidBase64 — ловушка подтипов Binary в Mongo: worker пишет subtype 0, mongosh
// UUID() создаёт subtype 4, и findOne по UUID() не находит существующий документ
// (доказано живьём 2026-12-28: artifact control-заметки был FOUND по binary-0 и
// absent по UUID()). Тест краснеет, если помощник перестанет давать базу64 байтов.
func TestUuidBase64(t *testing.T) {
	// d6b3b2d3-bb18-4e07-b480-f75026e9bb6d — реальный id первого живого прогона;
	// база64 его байтов вычислена независимо (python uuid/base64).
	got, err := uuidBase64("d6b3b2d3-bb18-4e07-b480-f75026e9bb6d")
	if err != nil {
		t.Fatalf("uuidBase64 вернул ошибку на валидном UUID: %v", err)
	}
	if want := "1rOy07sYTge0gPdQJum7bQ=="; got != want {
		t.Errorf("uuidBase64 = %q, ожидалось %q — окно Mongo слепнет к subtype 0", got, want)
	}
	// регистр и дефисы не значимы
	got2, _ := uuidBase64("D6B3B2D3-BB18-4E07-B480-F75026E9BB6D")
	if got2 != got {
		t.Errorf("регистр изменил результат: %q vs %q", got2, got)
	}
	if _, err := uuidBase64("not-a-uuid"); err == nil {
		t.Error("мусорная строка обязана давать ошибку — иначе запрос уйдёт с пустой базой")
	}
	if _, err := uuidBase64("d6b3b2d3bb184e07b480f75026e9bb"); err == nil {
		t.Error("31 hex-символ — не UUID, ошибка обязательна")
	}
}
