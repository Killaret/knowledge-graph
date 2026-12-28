package verifyrun

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testConfig() Config {
	return Config{
		Run:   "test-run-1",
		Tests: "abc1234",
		Build: "test-build",
		Order: []string{"X-1-AC1-I1", "X-1-AC2-I1"},
		Skill: "2",
		Registry: []RegistryEntry{
			{Title: "X-1-AC1-I1 прямой", ID: "X-1-AC1-I1", Hash: "h1"},
		},
		Changes: []ChangeEntry{{Title: "X-1-AC1-I1 прямой", Why: "постановка VERIFY-HARNESS-1"}},
		Dry:     true,
	}
}

func readRecords(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("открытие журнала: %v", err)
	}
	defer func() { _ = f.Close() }()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("строка журнала не JSON: %v: %s", err, line[:min(len(line), 80)])
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("чтение журнала: %v", err)
	}
	return out
}

func openTemp(t *testing.T, cfg Config) (*Writer, string) {
	t.Helper()
	dir := t.TempDir()
	w, err := Open(dir, "run-test.jsonl", cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return w, filepath.Join(dir, "run-test.jsonl")
}

func TestStartRecordWritten(t *testing.T) {
	w, path := openTemp(t, testConfig())
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	recs := readRecords(t, path)
	if len(recs) != 1 {
		t.Fatalf("записей %d, ожидалась одна start", len(recs))
	}
	s := recs[0]
	for _, k := range []string{"type", "run", "tests", "build", "order", "registry", "changes", "ts", "skill", "dry"} {
		if _, ok := s[k]; !ok {
			t.Errorf("в start нет поля %q", k)
		}
	}
	if s["type"] != "start" || s["run"] != "test-run-1" || s["tests"] != "abc1234" {
		t.Errorf("start не тот: %v %v %v", s["type"], s["run"], s["tests"])
	}
	if s["dry"] != true {
		t.Errorf("dry не записан")
	}
	ts, _ := s["ts"].(string)
	if !strings.HasSuffix(ts, "Z") || !strings.Contains(ts, "T") {
		t.Errorf("ts не ISO с поясом: %q", ts)
	}
}

func TestCaseRecordContract(t *testing.T) {
	w, path := openTemp(t, testConfig())
	err := w.Case("X-1-AC1-I1").
		Obs("ВХОД", "POST /notes 201").
		Obs("ЖУРНАЛ", "event=note.create.ok").
		Ref("ЖУРНАЛ", "docker logs kg-test-backend --since X", "event=note.create.ok", false).
		Expect("заметка создана").
		Canary("метка видна после 2 попыток").
		Attempts(2).
		Finish(Direct, Confirmed, "")
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	recs := readRecords(t, path)
	if len(recs) != 2 {
		t.Fatalf("записей %d, ожидалось 2", len(recs))
	}
	c := recs[1]
	for _, k := range []string{"type", "run", "tests", "id", "case", "expected", "actual", "obs", "ref", "verdict", "ts", "n", "canary", "attempts"} {
		if _, ok := c[k]; !ok {
			t.Errorf("в записи случая нет поля %q", k)
		}
	}
	if c["case"] != "прямой" || c["verdict"] != "confirmed" || c["id"] != "X-1-AC1-I1" {
		t.Errorf("случай не тот: %v %v %v", c["case"], c["verdict"], c["id"])
	}
	if c["n"].(float64) != 1 {
		t.Errorf("n = %v, ожидалось 1", c["n"])
	}
}

func TestActualDerivedFromObs(t *testing.T) {
	w, path := openTemp(t, testConfig())
	if err := w.Case("X-1-AC1-I1").
		Obs("ВХОД", "deny").
		Obs("ЖУРНАЛ", "chain=1").
		Obs("API", "p1").
		Expect("отказ").Finish(Direct, Confirmed, ""); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	_ = w.Close()
	c := readRecords(t, path)[1]
	want := "deny; chain=1; p1"
	if c["actual"] != want {
		t.Errorf("actual = %q, ожидалось выведенное из obs %q — подмена невозможна, параметра нет в API", c["actual"], want)
	}
	obs := c["obs"].([]any)
	for i, prefix := range []string{"ВХОД: ", "ЖУРНАЛ: ", "API: "} {
		if !strings.HasPrefix(obs[i].(string), prefix) {
			t.Errorf("obs[%d] без метки окна: %q", i, obs[i])
		}
	}
}

func TestPathOutsideResultDirRejected(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"../evil.jsonl", `..\evil.jsonl`, "a/b.jsonl", `a\b.jsonl`, "/abs.jsonl", "", ".."} {
		if _, err := Open(dir, bad, testConfig()); err == nil {
			t.Errorf("имя %q принято — записи вне каталога результата запрещены", bad)
		}
	}
	if _, err := Open("", "run.jsonl", testConfig()); err == nil {
		t.Error("пустой каталог принят — путь только из env/config прогона")
	}
}

func TestPlusWtRejectedUnlessDry(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig()
	cfg.Dry = false
	cfg.Tests = "abc1234+wt"
	if _, err := Open(dir, "run.jsonl", cfg); err == nil {
		t.Error("не-dry прогон с +wt принят — тесты обязаны быть закоммичены до прогона")
	}
	cfg.Dry = true
	w, err := Open(dir, "run.jsonl", cfg)
	if err != nil {
		t.Errorf("dry прогон с +wt отклонён: %v — сухая обвязка до коммита допустима (infra-30)", err)
	} else {
		_ = w.Close()
	}
}

func TestFinishValidation(t *testing.T) {
	w, _ := openTemp(t, testConfig())
	defer func() { _ = w.Close() }()

	if err := w.Case("X-1-AC1-I1").Obs("ВХОД", "x").Finish(Direct, Confirmed, ""); err == nil {
		t.Error("случай без expected записан")
	}
	if err := w.Case("X-1-AC1-I1").Expect("e").Finish(Direct, Confirmed, ""); err == nil {
		t.Error("случай без наблюдений записан — пустые obs не доказательство")
	}
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").Finish(Failure, Confirmed, ""); err == nil {
		t.Error("«сбой» с verdict != not-checked записан")
	}
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").Finish(Direct, NotChecked, ""); err == nil {
		t.Error("not-checked без причины записан")
	}
	cb := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x")
	if err := cb.Finish(Direct, Confirmed, ""); err != nil {
		t.Fatalf("нормальный Finish: %v", err)
	}
	if err := cb.Finish(Direct, Confirmed, ""); err == nil {
		t.Error("второй Finish того же случая записан — запись случая одна")
	}
}

func TestFailureCaseAllowsEmptyObs(t *testing.T) {
	w, path := openTemp(t, testConfig())
	if err := w.Case("X-1-AC1-I1").Finish(Failure, NotChecked, "обвязка упала до наблюдений"); err != nil {
		t.Fatalf("сбой без obs должен писаться — это не наблюдение: %v", err)
	}
	_ = w.Close()
	recs := readRecords(t, path)
	if len(recs) != 2 || recs[1]["case"] != "сбой" || recs[1]["verdict"] != "not-checked" {
		t.Errorf("запись сбоя не та: %v", recs)
	}
}

func TestParallelWritesConsistent(t *testing.T) {
	w, path := openTemp(t, testConfig())
	const writers = 32
	const perWriter = 10
	var wg sync.WaitGroup
	errs := make([]error, writers*perWriter)
	for g := 0; g < writers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				errs[g*perWriter+i] = w.Case("X-1-AC1-I1").
					Expect("e").Obsf("ВХОД", "g%d-i%d", g, i).
					Finish(Direct, Confirmed, "")
			}
		}(g)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Finish %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	recs := readRecords(t, path) // каждая строка — валидный JSON: записи не рвут друг друга
	if len(recs) != 1+writers*perWriter {
		t.Fatalf("записей %d, ожидалось %d", len(recs), 1+writers*perWriter)
	}
	ns := map[float64]bool{}
	for _, r := range recs[1:] {
		n := r["n"].(float64)
		if ns[n] {
			t.Errorf("n=%v встретилось дважды — счётчик случаев не атомарен", n)
		}
		ns[n] = true
	}
	if len(ns) != writers*perWriter {
		t.Errorf("унальных n %d, ожидалось %d", len(ns), writers*perWriter)
	}
}

func TestWriteErrorIsSticky(t *testing.T) {
	w, _ := openTemp(t, testConfig())
	// same-package тест: закрываем файл снаружи — следующая запись обязана стать ошибкой прогона
	_ = w.f.Close()
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").Finish(Direct, Confirmed, ""); err == nil {
		t.Fatal("запись в закрытый журнал не замечена — молчаливая потеря доказательства")
	}
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "y").Finish(Direct, Confirmed, ""); err == nil {
		t.Error("вторая запись после сбоя не наследует ошибку — липкость потеряна")
	}
	if w.Err() == nil {
		t.Error("Err() не сообщает об ошибке записи")
	}
	if err := w.Close(); err == nil {
		t.Error("Close после ошибки записи вернул nil")
	}
}

func TestOpenFromEnv(t *testing.T) {
	t.Setenv("VERIFY_RUN_FILE", "")
	if _, err := OpenFromEnv(testConfig()); err == nil {
		t.Error("OpenFromEnv без VERIFY_RUN_FILE принят — путь только из env/config")
	}
	dir := t.TempDir()
	t.Setenv("VERIFY_RUN_FILE", filepath.Join(dir, "env-run.jsonl"))
	w, err := OpenFromEnv(testConfig())
	if err != nil {
		t.Fatalf("OpenFromEnv: %v", err)
	}
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").Finish(Direct, Confirmed, ""); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	_ = w.Close()
	if len(readRecords(t, filepath.Join(dir, "env-run.jsonl"))) != 2 {
		t.Error("журнал по env-пути не записан")
	}
}

func TestObsWhitespaceNormalized(t *testing.T) {
	w, path := openTemp(t, testConfig())
	if err := w.Case("X-1-AC1-I1").Expect("e").
		Obs("ВХОД", "много\n  строк\tи пробелов").
		Finish(Direct, Confirmed, ""); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	_ = w.Close()
	c := readRecords(t, path)[1]
	if c["actual"] != "много строк и пробелов" {
		t.Errorf("пробелы не нормализованы: %q", c["actual"])
	}
}

func TestAppendsNotTruncates(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig()
	w1, err := Open(dir, "run.jsonl", cfg)
	if err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	_ = w1.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").Finish(Direct, Confirmed, "")
	_ = w1.Close()
	w2, err := Open(dir, "run.jsonl", cfg)
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	_ = w2.Close()
	if got := len(readRecords(t, filepath.Join(dir, "run.jsonl"))); got != 3 {
		t.Errorf("записей %d, ожидалось 3 — повторное открытие обязано дополнять, а не перезаписывать", got)
	}
}
func TestRefHookEnrichesRefs(t *testing.T) {
	w, path := openTemp(t, testConfig())
	w.SetRefHook(func(src, req, value string) map[string]any {
		if src == "API" {
			return map[string]any{"contract": "ok"}
		}
		return nil
	})
	if err := w.Case("X-1-AC1-I1").Expect("e").Obs("ВХОД", "x").
		Ref("API", "GET /notes/1", "title=T", false).
		Ref("ЛОГ", "docker logs …", "event=x", false).
		Finish(Direct, Confirmed, ""); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	_ = w.Close()
	c := readRecords(t, path)[1]
	refs := c["ref"].([]any)
	if refs[0].(map[string]any)["contract"] != "ok" {
		t.Errorf("хук не обогатил ссылку API: %v", refs[0])
	}
	if _, ok := refs[1].(map[string]any)["contract"]; ok {
		t.Errorf("хук применён к окну вне своего условия: %v", refs[1])
	}
}
