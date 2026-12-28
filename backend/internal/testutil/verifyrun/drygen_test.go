package verifyrun

import (
	"encoding/json"
	"os"
	"testing"
)

// TestDryGen — генератор случаев сухой пары обвязки (VERIFY-HARNESS-1). Не тест продукта:
// пишет вымышленные случаи инварианта DRY-1-AC1-I1 в журнал сухого прогона через настоящий
// писатель — тем самым кодом, которым пишутся настоящие журналы. Пропускается без env:
//
//	VERIFY_DRY_DIR — каталог журнала; VERIFY_DRY_RUN — идентификатор прогона (dry-a/dry-b);
//	VERIFY_DRY_ORDER — порядок случаев прогона JSON-массивом.
//
// Драйвер — scripts/verify/dry-pair.py.
func TestDryGen(t *testing.T) {
	dir := os.Getenv("VERIFY_DRY_DIR")
	run := os.Getenv("VERIFY_DRY_RUN")
	orderJSON := os.Getenv("VERIFY_DRY_ORDER")
	testsCommit := os.Getenv("VERIFY_DRY_TESTS")
	if dir == "" || run == "" {
		t.Skip("не drygen-прогон: VERIFY_DRY_DIR/VERIFY_DRY_RUN не заданы")
	}
	if testsCommit == "" {
		t.Fatalf("VERIFY_DRY_TESTS не задан — коммит тестов вычисляет драйвер по git HEAD")
	}
	var order []string
	if orderJSON != "" {
		if err := json.Unmarshal([]byte(orderJSON), &order); err != nil {
			t.Fatalf("VERIFY_DRY_ORDER не JSON-массив: %v", err)
		}
	}
	cfg := Config{
		Run:   run,
		Tests: testsCommit + "+wt",
		Build: "dry-fixture",
		Order: order,
		Skill: "2",
		Registry: []RegistryEntry{
			{Title: "DRY-1-AC1-I1 поведение отказа (go)", ID: "DRY-1-AC1-I1", Hash: "dryh1"},
		},
		Changes: []ChangeEntry{{Title: "DRY-1-AC1-I1 поведение отказа (go)", Why: "сухая пара обвязки VERIFY-HARNESS-1, случаи go-писателя"}},
		Dry:     true,
	}
	w, err := Open(dir, run+".jsonl", cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	write := func(kind, verdict, reason string, build func(*CaseBuilder)) {
		cb := w.Case("DRY-1-AC1-I1")
		build(cb)
		if err := cb.Finish(kind, verdict, reason); err != nil {
			t.Fatalf("Finish %s: %v", kind, err)
		}
	}

	// Прямой: отказ без заголовка — записан в системном журнале. Пара «исход + журнал» + хранилище.
	write(Direct, Confirmed, "", func(c *CaseBuilder) {
		c.Obs("HTTP", "POST /notes 400 reason=title_required").
			Obs("ЛОГ", "event=note.create.rejected reason=title_required").
			Obs("БД", "SELECT count(*) notes WHERE id='dry-rej' = 0").
			Ref("ЛОГ", "docker logs kg-test-backend --since 2026-12-28T10:00:00Z --until 2026-12-28T10:05:00Z",
				"event=note.create.rejected reason=title_required", false).
			Ref("БД", "SELECT count(*) FROM notes WHERE id='dry-rej'", "0", false).
			Expect("отказ записан в журнал, строки нет").
			Canary("health backend отвечает после 1 попытки").
			Attempts(1)
	})
	// Обратный 1: валидная заметка — отказа нет, решение accepted тоже записано.
	write(Reverse, Confirmed, "", func(c *CaseBuilder) {
		c.Obs("HTTP", "POST /notes 201 id=dry-note-1").
			Obs("ЛОГ", "event=note.create.accepted").
			Obs("БД", "SELECT count(*) notes WHERE id='dry-note-1' = 1").
			Ref("ЛОГ", "docker logs kg-test-backend --since 2026-12-28T10:00:00Z --until 2026-12-28T10:05:00Z",
				"event=note.create.accepted", false).
			Expect("заметка создана, rejection отсутствует").
			Canary("метка dry-note-1 видна в журнале после 2 попыток").
			Attempts(2)
	})
	// Обратный 2: пустой контент при пустом заголовке — тот же отказ, решение записано.
	write(Reverse, Confirmed, "", func(c *CaseBuilder) {
		c.Obs("HTTP", "POST /notes 400 reason=title_required").
			Obs("ЛОГ", "event=note.create.rejected content_len=0").
			Obs("БД", "SELECT count(*) notes WHERE title='' = 0").
			Expect("отказ и при пустом контенте").
			Canary("журнал читается после 1 попытки").
			Attempts(1)
	})
	// Контроль: поломка стенда из каталога — инвариант опровергается, контроль обнаружен.
	write(Control, Confirmed, "", func(c *CaseBuilder) {
		c.Obs("HTTP", "POST /notes 201 — поломка: валидация отключена").
			Obs("ЛОГ", "event=note.create.accepted при пустом заголовке").
			Obs("СТЕНД", "контроль: инвариант опровергнут при отключённой валидации — поломка обнаружена").
			Expect("инвариант опровергается при поломке").
			Attempts(1)
	})

}
