// verify-env — раннер окружения доказательного прогона (VERIFY-ENV-1).
//
// Первый наблюдаемый объект прогона — сам стенд, поэтому раннер неотделим от preflight:
// шаг 0 — python scripts/verify/preflight.py в каталог прогона; стенд не готов — прогон
// не начинается, и это не «опровергнуто о системе». Дальше — канарейка: контрольная
// заметка через API, ожидание эффекта NLP/embedding/autosync через poll без таймерных
// пауз, доказательство минимум двумя независимыми окнами профиля (ОЧЕРЕДЬ + БД/MG),
// измерение таймингов (P-03 = 60 секунд до связей — жёсткое требование, решение 135).
//
//	verify-env --out <run-dir> [--backend http://127.0.0.1:18083] [--contour synthetic]
//	           [--invariants docs/verify/env/invariants.md] [--timeout 120s] [--repo .]
//
// Код выхода: 0 — канарейка подтверждена; 1 — стенд или система не доказаны; 2 — ошибка раннера.
//
// Дисциплина хеша tests: журнал пишется только с чистого дерева — tests = git HEAD,
// а «+wt» писатель отклоняет для не-dry сам. Поэтому --out разумно располагать вне
// репозитория или в gitignored-каталоге: артефакты прогона попадают в репозиторий
// отдельным коммитом после прогона, не портя хеш самого прогона.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"knowledge-graph/internal/testutil/verifyrun"
)

const (
	// p03BudgetSeconds — жёсткое требование владельца (решение 135): связи после
	// autosync появляются не позже 60 секунд. 120 секунд — только технический
	// предел опроса, а не бизнес-дедлайн.
	p03BudgetSeconds = 60
	pollInterval     = 500 * time.Millisecond
)

// ---------------------------------------------------------------------------
// probes: стенд наблюдается через docker/HTTP/SQL — доступ только по env/флагам.
// ---------------------------------------------------------------------------

func dockerOut(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %v: %s", strings.Join(args, " "), err, errb.String())
	}
	return out.String(), nil
}

func pgQuery(sql string) (string, error) {
	return dockerOut("exec", "kg-test-postgres", "psql",
		"-U", envOr("VERIFY_PG_USER", "kb_user"),
		"-d", envOr("VERIFY_PG_DB", "knowledge_test"),
		"-At", "-c", sql)
}

func mongoEval(js string) (string, error) {
	return dockerOut("exec", "kg-test-mongo", "mongosh",
		envOr("VERIFY_MONGO_DB", "knowledge_test"), "--quiet", "--eval", js)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// ---------------------------------------------------------------------------
// чистая логика наблюдений — тестируется без живого стека (canary_test.go).
// ---------------------------------------------------------------------------

// eventLine — строка системного журнала VERIFY-LOG-1 в выводе docker logs.
type eventLine struct {
	Event string         `json:"event"`
	Data  map[string]any `json:"data"`
}

// scanEvent ищет в выводе docker logs событие name для заметки noteID.
// Возвращает первую подходящую строку-сырец — она уходит в журнал как цитата.
// Не-JSON строки и события других заметок — не доказательство.
func scanEvent(logs, name, noteID string) (string, bool) {
	for _, line := range strings.Split(logs, "\n") {
		s := strings.TrimSpace(line)
		if !strings.HasPrefix(s, "{") || !strings.Contains(s, name) {
			continue
		}
		var ev eventLine
		if json.Unmarshal([]byte(s), &ev) != nil || ev.Event != name {
			continue
		}
		if id, _ := ev.Data["note_id"].(string); id == noteID {
			return s, true
		}
	}
	return "", false
}

// autosyncCreated извлекает число созданных связей из события worker.autosync.completed.
func autosyncCreated(eventJSON string) int {
	var ev eventLine
	if json.Unmarshal([]byte(eventJSON), &ev) != nil {
		return 0
	}
	switch v := ev.Data["created"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// verdictInputs — что должно сойтись для подтверждения канарейки: два независимых
// окна профиля. ОЧЕРЕДЬ (worker видел embedding) и MG/БД (артефакт пережил прогон)
// независимы: одно читается из потока логов, другое — из хранилища.
type verdictInputs struct {
	LogEmbedding  bool // ОЧЕРЕДЬ: worker.embedding.completed для заметки
	MongoCurrent  bool // MG: nlp_artifacts status=current для заметки
	PgEmbedding   bool // БД: строка note_embeddings для заметки
	EffectVisible bool // хотя бы одно окно вообще увидело эффект в timeout
}

// evaluateCanary — чистое правило исхода канарейки (постановка §2, профиль «Канарейка»):
// окно журнала (ОЧЕРЕДЬ) плюс хотя бы одно хранилище (MG или БД).
func evaluateCanary(v verdictInputs) (confirmed bool, reason string) {
	if !v.EffectVisible {
		return false, "эффект не проявился ни в одном окне в техническом timeout — стенд сломан или канарейка неверна"
	}
	if !v.LogEmbedding {
		return false, "в ОЧЕРЕДЬ нет worker.embedding.completed для контрольной заметки — конвейер не дошёл"
	}
	if !v.MongoCurrent && !v.PgEmbedding {
		return false, "ни MG, ни БД не содержат артефакта — наблюдение очереди не подтверждено хранилищем"
	}
	return true, "конвейер сохранение → очередь → NLP → вектор жив целиком"
}

// evaluateP03 — измерение P-03: порог утверждён владельцем заранее, поэтому это не
// «записать как наблюдение», а проверка инварианта, когда связь вообще создалась.
func evaluateP03(linkCreated bool, seconds float64) string {
	if !linkCreated {
		return "связь не создана — P-03 не измерим на этом прогоне (находка, не зелень)"
	}
	if seconds > p03BudgetSeconds {
		return fmt.Sprintf("P-03 нарушен: связь появилась за %.1fс > %dс", seconds, p03BudgetSeconds)
	}
	return fmt.Sprintf("P-03 подтверждён: связь за %.1fс при бюджете %dс", seconds, p03BudgetSeconds)
}

// ---------------------------------------------------------------------------
// API стенда.
// ---------------------------------------------------------------------------

type noteCreated struct {
	ID string `json:"id"`
}

// createResponse — конверт API бэкенда: заметка в поле data, не в корне ответа
// (проверено живым POST 2026-12-28 — разбор по памяти «id в корне» неверен).
type createResponse struct {
	Data noteCreated `json:"data"`
}

// noteListItem — строка ответа GET /notes для пред-очистки канарейки.
type noteListItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type noteListResponse struct {
	Notes []noteListItem `json:"notes"`
}

// canaryResidualIDs — чистый отбор остатков канарейки: заголовки verify-canary-*
// создавались только этим раннером, чужие заметки тест-пользователя неприкосновенны.
func canaryResidualIDs(items []noteListItem) []string {
	var ids []string
	for _, n := range items {
		if n.ID != "" && strings.HasPrefix(n.Title, "verify-canary-") {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// cleanupCanaryResiduals удаляет остатки прошлых прогонов через API перед входом
// канарейки. Без этого копии с идентичным содержимым делят векторное пространство
// в ничьи, autosync выбирает старые копии вместо якоря прогона, и измеренная пара
// не образуется при живом конвейере — инструмент флаки по построению (поймано
// живьём 2026-12-28: control получил 5 связей, все к прошлым control, ни одной к
// якорю). Удаление — через тот же API, что и создание; число записывается в obs.
func cleanupCanaryResiduals(backend string) (int, error) {
	resp, err := http.Get(backend + "/api/v1/notes?limit=500")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GET /notes → %d", resp.StatusCode)
	}
	var list noteListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		return 0, fmt.Errorf("GET /notes не читается: %w", err)
	}
	removed := 0
	for _, id := range canaryResidualIDs(list.Notes) {
		req, _ := http.NewRequest(http.MethodDelete, backend+"/api/v1/notes/"+id, nil)
		dresp, derr := http.DefaultClient.Do(req)
		if derr == nil && dresp.StatusCode < 300 {
			removed++
		}
		if derr == nil {
			dresp.Body.Close()
		}
	}
	return removed, nil
}

func createNote(backend, title, content, noteType string) (string, int, error) {
	body, _ := json.Marshal(map[string]any{
		"title": title, "content": content, "type": noteType,
	})
	resp, err := http.Post(backend+"/api/v1/notes", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode, fmt.Errorf("POST /notes → %d: %s", resp.StatusCode, string(raw[:min(len(raw), 300)]))
	}
	var cr createResponse
	if err := json.Unmarshal(raw, &cr); err != nil || !uuidRe.MatchString(cr.Data.ID) {
		return "", resp.StatusCode, fmt.Errorf("POST /notes → %d без читаемого id: %s", resp.StatusCode, string(raw[:min(len(raw), 300)]))
	}
	return cr.Data.ID, resp.StatusCode, nil
}

// uuidBase64 — base64 байтов UUID для запросов Mongo: воркер пишет note_id как
// Binary subtype 0, а mongosh UUID() создаёт subtype 4 — сравнение подтипов никогда
// не совпадает (поймано живым прогоном: артефакт был, окно было слепым).
func uuidBase64(id string) (string, error) {
	hex := strings.ReplaceAll(id, "-", "")
	if len(hex) != 32 {
		return "", fmt.Errorf("не UUID: %q", id)
	}
	b := make([]byte, 16)
	for i := 0; i < 16; i++ {
		v, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
		if err != nil {
			return "", fmt.Errorf("не UUID: %q", id)
		}
		b[i] = byte(v)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// truncate ограничивает цитату в ref: журнал остаётся читаемым, а находка проверяемой.
func truncate(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[:n] + "…"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// preflight как шаг 0 прогона.
// ---------------------------------------------------------------------------

type preflightCheck struct {
	ID       string          `json:"id"`
	OK       bool            `json:"ok"`
	Detail   string          `json:"detail"`
	Evidence json.RawMessage `json:"evidence"`
}

type preflightDoc struct {
	OK      bool             `json:"ok"`
	Contour string           `json:"contour"`
	Failed  []string         `json:"failed"`
	TS      string           `json:"ts"`
	Checks  []preflightCheck `json:"checks"`
}

func (pf *preflightDoc) check(id string) *preflightCheck {
	for i := range pf.Checks {
		if pf.Checks[i].ID == id {
			return &pf.Checks[i]
		}
	}
	return nil
}

// startModeExtra собирает режим стенда в start журнала (ревью №89, Б1): владелец
// обязан восстановить contour/compose/skip_auth/seed/инварианты без доступа к машине
// исполнителя. Значения берутся из свидетельств preflight, а preflight-ref —
// относительный путь внутри каталога прогона, никогда не абсолютный Temp.
func startModeExtra(pf *preflightDoc, preflightRel, invPath, invHash string) map[string]any {
	extra := map[string]any{
		"preflight":  preflightRel,
		"invariants": map[string]string{"path": invPath, "hash": invHash},
	}
	if c := pf.check("skip-auth"); c != nil && len(c.Evidence) > 0 {
		var ev map[string]string
		if json.Unmarshal(c.Evidence, &ev) == nil {
			extra["skip_auth"] = ev
		}
	}
	if c := pf.check("seed-version"); c != nil && len(c.Evidence) > 0 {
		var ev map[string]string
		if json.Unmarshal(c.Evidence, &ev) == nil {
			extra["seed_version"] = ev
		}
	}
	return extra
}

// finalVerdict — итоговая раскладка канарейки (ревью №89, Б2): отсутствие связи
// в пределах окна — отрицательный исход, а не отсутствие нарушения. Якорь канарейки
// намеренно близок контрольной заметке, поэтому здоровый autosync обязан создать
// связь; нет связи — мертва очередь связей, и это красное даже при живом embedding.
func finalVerdict(confirmed bool, reason string, linkCreated bool, linkSeconds float64) (bool, string) {
	if !confirmed {
		return false, reason
	}
	if !linkCreated {
		return false, reason + "; но связь anchor↔control не появилась в пределах окна — autosync/очередь связей не доказана (находка, не зелень)"
	}
	if linkSeconds > p03BudgetSeconds {
		return false, reason + "; но P-03 нарушен"
	}
	return true, reason
}

func runPreflight(repoRoot, outDir, contour string) (string, error) {
	pfDir := filepath.Join(outDir, "preflight")
	if err := os.MkdirAll(pfDir, 0o755); err != nil {
		return "", err
	}
	script := filepath.Join(repoRoot, "scripts", "verify", "preflight.py")
	args := []string{script, "--out", pfDir, "--contour", contour}
	if contour == "synthetic" {
		args = append(args, "--expect-skip-auth", "true")
	}
	cmd := exec.Command("python", args...)
	cmd.Dir = repoRoot
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	fmt.Print(out.String())
	if err != nil {
		return "", fmt.Errorf("preflight не пройден — прогон не начинается: %v", err)
	}
	return filepath.Join(pfDir, "preflight.json"), nil
}

func readPreflight(path string) (*preflightDoc, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc preflightDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("preflight.json битый: %w", err)
	}
	return &doc, nil
}

// ---------------------------------------------------------------------------
// раннер.
// ---------------------------------------------------------------------------

func gitHead(repoRoot string) (sha string, dirty bool) {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "unknown", true
	}
	sha = strings.TrimSpace(string(out))
	cmd = exec.Command("git", "status", "--porcelain")
	cmd.Dir = repoRoot
	out, err = cmd.Output()
	if err != nil {
		return sha, true
	}
	return sha, len(strings.TrimSpace(string(out))) > 0
}

func main() {
	var (
		outDir     = flag.String("out", "", "каталог прогона (журнал, preflight, окна)")
		backend    = flag.String("backend", "http://127.0.0.1:18083", "API тестового бэкенда (127.0.0.1 — ловушка ::1)")
		contour    = flag.String("contour", "synthetic", "контур данных: synthetic|copy")
		invariants = flag.String("invariants", filepath.Join("docs", "verify", "env", "invariants.md"), "файл инвариантов прогона")
		timeout    = flag.Duration("timeout", 120*time.Second, "технический timeout ожидания канарейки (не бизнес-дедлайн)")
		repoRoot   = flag.String("repo", ".", "корень репозитория")
	)
	flag.Parse()
	if *outDir == "" {
		fmt.Fprintln(os.Stderr, "verify-env: --out обязателен")
		os.Exit(2)
	}
	// repoRoot в абсолютный путь до любого chdir дочерних команд: относительный
	// путь вида «..» после cmd.Dir=repoRoot указывает уже не туда (поймано первым
	// живым прогоном — preflight искался в D:\scripts).
	absRepo, err := filepath.Abs(*repoRoot)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify-env: --repo не разрешается:", err)
		os.Exit(2)
	}
	*repoRoot = absRepo
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "verify-env:", err)
		os.Exit(2)
	}

	// Шаг 0: preflight — первый наблюдаемый объект прогона. Стенд не готов — прогон
	// не начинается; журнал при этом даже не открывается: случаи против чужого стенда
	// ничего не доказывают о системе.
	preflightPath, err := runPreflight(*repoRoot, *outDir, *contour)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify-env:", err)
		os.Exit(1)
	}
	pf, err := readPreflight(preflightPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify-env:", err)
		os.Exit(2)
	}
	if !pf.OK {
		fmt.Fprintf(os.Stderr, "verify-env: preflight красный (%s) — прогон не начинается\n", strings.Join(pf.Failed, ", "))
		os.Exit(1)
	}

	// Дисциплина хеша tests: чистое дерево — честный хеш; грязное — только dry,
	// а эта канарейка — боевой прогон, поэтому грязное дерево здесь отказ.
	sha, dirty := gitHead(*repoRoot)
	if dirty {
		fmt.Fprintln(os.Stderr, "verify-env: рабочее дерево не чистое — боевой прогон пишется только с закоммиченных тестов (tests+wt для не-dry запрещён)")
		os.Exit(2)
	}

	invHash := hashFileShort(filepath.Join(*repoRoot, *invariants))
	// preflight живёт внутри каталога прогона — ref обязан быть воспроизводимым
	// относительным путём: архив журнала переносится без машины исполнителя,
	// абсолютный Temp-путь ничего не доказывает ревьюеру (ревью №89, Б1).
	preflightRel, relErr := filepath.Rel(*outDir, preflightPath)
	if relErr != nil || strings.HasPrefix(preflightRel, "..") {
		fmt.Fprintln(os.Stderr, "verify-env: preflight вне каталога прогона — ref не воспроизводим")
		os.Exit(2)
	}
	preflightRel = filepath.ToSlash(preflightRel)
	runID := "env-canary-" + time.Now().UTC().Format("20060102-150405")
	w, err := verifyrun.Open(*outDir, "run.jsonl", verifyrun.Config{
		Run:   runID,
		Tests: sha,
		Build: "docker-compose.test.yml @ " + sha[:12],
		Order: []string{"ENV-1-AC1-I1"},
		Skill: "2",
		Registry: []verifyrun.RegistryEntry{
			{Title: "ENV-1-AC1-I1 конвейер обогащения жив (канарейка)", ID: "ENV-1-AC1-I1", Hash: invHash},
		},
		Changes: []verifyrun.ChangeEntry{
			{Title: "ENV-1-AC1-I1 конвейер обогащения жив (канарейка)", Why: "к стенду изменений не применялось — прогон читает систему как есть"},
		},
		Extra: withStandMeta(startModeExtra(pf, preflightRel, filepath.ToSlash(*invariants), invHash), map[string]any{
			"contour":    *contour,
			"compose":    "docker-compose.test.yml",
			"containers": []string{"kg-test-postgres", "kg-test-redis", "kg-test-mongo", "kg-test-nlp", "kg-test-backend", "kg-test-graph-service", "kg-test-frontend", "kg-test-worker", "kg-test-nginx"},
			"backend":    *backend,
		}),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify-env: журнал не открывается:", err)
		os.Exit(2)
	}
	defer w.Close()

	exitCode := runCanary(w, *backend, preflightRel, *timeout)
	fmt.Printf("verify-env: журнал %s\n", filepath.Join(*outDir, "run.jsonl"))
	os.Exit(exitCode)
}

func withStandMeta(mode, meta map[string]any) map[string]any {
	for k, v := range meta {
		mode[k] = v
	}
	return mode
}

func hashFileShort(path string) string {
	cmd := exec.Command("git", "hash-object", path)
	out, err := cmd.Output()
	if err != nil {
		return "uncommitted"
	}
	h := strings.TrimSpace(string(out))
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// runCanary — сам случай канарейки. Отделён от main для читаемости пайплайна.
func runCanary(w *verifyrun.Writer, backend, preflightRel string, timeout time.Duration) int {
	cb := w.Case("ENV-1-AC1-I1")
	cb.Expect("контрольная заметка получает embedding и current-артефакт; эффект виден минимум в двух независимых окнах (ОЧЕРЕДЬ + БД/MG) в техническом timeout; время до связи измерено против P-03=60с")
	cb.Canary("стенд изменений не получал — канарейка доказывает сам конвейер: контрольная заметка через POST API, вступление эффекта замеряется poll-ожиданием с attempts")

	// Пред-очистка остатков прошлых прогонов: изоляция измерения от контаминации
	// векторного пространства. Отказ очистки — красный вход: мерить в загрязнённом
	// пространстве нельзя, а молчаливая флаки-зелень хуже честного отказа.
	removed, err := cleanupCanaryResiduals(backend)
	if err != nil {
		cb.Obsf("HTTP", "пред-очистка остатков канарейки не состоялась: %v", err)
		finishRefuted(cb, "вход канарейки не состоялся: остатки прошлых прогонов не удалены — векторное пространство загрязнено")
		return 1
	}
	cb.Obsf("HTTP", "пред-очистка канарейки: удалено остатков прошлых прогонов %d", removed)

	// Вход: якорная заметка — кандидат для autosync; контрольная — объект канарейки.
	// Тексты намеренно близкие, но не идентичные: полное совпадение дало бы cache hit
	// и не доказывало вычисление вектора.
	// Токен прогона в обоих текстах: повторные прогоны копят копии канарейки в
	// хранилище, и идентичные прошлые контрольные заметки выигрывают similarity-гонку
	// у настоящего якоря — измеренная пара anchor↔control не образуется, хотя конвейер
	// жив (поймано живьём на 14 накопленных копиях: control получил 4 связи — все к
	// прошлым control). Токен делает пару этого прогона ближайшими соседями друг друга.
	token := time.Now().UTC().Format("20060102-150405")
	anchorText := "Канарейка доказательного стенда " + token + ": заметка о графе знаний, связях и embedding-конвейере проверки."
	controlText := "Канарейка доказательного стенда " + token + ": заметка о графе знаний, связях и embedding-конвейере — контрольная."

	anchorID, code, err := createNote(backend, "verify-canary-anchor", anchorText, "technical")
	if err != nil {
		cb.Obsf("HTTP", "POST /api/v1/notes (anchor) → %d: %v — вход не состоялся", code, err)
		finishRefuted(cb, "вход канарейки не состоялся: якорная заметка не создана — конвейер не начинается уже на POST")
		return 1
	}
	cb.Obsf("HTTP", "POST /api/v1/notes (anchor) → %d id=%s", code, anchorID)

	controlID, code, err := createNote(backend, "verify-canary-control", controlText, "technical")
	if err != nil {
		cb.Obsf("HTTP", "POST /api/v1/notes (control) → %d: %v — вход не состоялся", code, err)
		finishRefuted(cb, "вход канарейки не состоялся: контрольная заметка не создана")
		return 1
	}
	t0 := time.Now()
	cb.Obsf("HTTP", "POST /api/v1/notes (control) → %d id=%s — t0 отсчёта таймингов", code, controlID)
	cb.Ref("СТЕНД", "scripts/verify/preflight.py --out <run>/preflight", preflightRel, false)

	// Запросы окон объявлены до горутин: они — часть доказательства (ref), а не
	// только механизма опроса. note_id в Mongo — Binary subtype 0: worker так пишет,
	// а mongosh UUID() создаёт subtype 4, и сравнение подтипов никогда не совпадает.
	uuidB64, err := uuidBase64(controlID)
	if err != nil {
		cb.Obs("MG", "control id не UUID — mongo-окно неприменимо: "+err.Error())
		uuidB64 = ""
	}
	mongoReq := fmt.Sprintf(`db.nlp_artifacts.findOne({note_id: Binary.createFromBase64("%s", 0), status: "current"})`, uuidB64)
	pgReq := fmt.Sprintf("SELECT count(*) FROM note_embeddings WHERE note_id = '%s'", controlID)
	linkReq := fmt.Sprintf(
		"SELECT count(*) FROM links WHERE (source_note_id = '%s' AND target_note_id = '%s') OR (source_note_id = '%s' AND target_note_id = '%s')",
		controlID, anchorID, anchorID, controlID)

	// Три окна измеряются ПАРАЛЛЕЛЬНО и каждое от t0 с полным техническим timeout.
	// Последовательный опрос с потреблением остатка бюджета инвалидирует измерение:
	// первый же живой прогон «нашёл» связь за 120.8с не потому, что она появилась
	// поздно, а потому что опрос ссылок стартовал после исчерпания бюджета хранилищами
	// — инструмент был сломан, а не объект (правило «ноль — измерение»).
	type windowResults struct {
		logLine, logErr           string
		okLog                     bool
		embedSeconds              float64
		attemptsLog               int
		mongoCurrent, pgEmbedding bool
		mongoDoc, pgCount         string
		attemptsStore             int
		linkCreated               bool
		linkSeconds               float64
		linkCount                 string
		attemptsLink              int
	}
	var res windowResults
	var wg sync.WaitGroup

	// Окно ОЧЕРЕДЬ: worker дошёл до embedding контрольной заметки. Опрос docker logs —
	// без таймерных пауз, только poll с attempts.
	wg.Add(1)
	go func() {
		defer wg.Done()
		attempts, ok, err := verifyrun.PollUntil(func() (bool, error) {
			logs, err := dockerOut("logs", "--since", t0.Add(-time.Minute).UTC().Format(time.RFC3339), "kg-test-worker")
			if err != nil {
				return false, err
			}
			line, found := scanEvent(logs, "worker.embedding.completed", controlID)
			if found {
				res.logLine = line
				res.embedSeconds = time.Since(t0).Seconds()
			}
			return found, nil
		}, pollInterval, timeout)
		res.attemptsLog, res.okLog = attempts, ok
		if err != nil {
			res.logErr = err.Error()
		}
	}()

	// Окна хранилищ: MG nlp_artifacts status=current и БД note_embeddings — независимы
	// от лога: их пишет не читатель логов, а сам конвейер. note_id в Mongo — Binary
	// subtype 0 (не UUID() — подтип 4 никогда не совпадёт), status — строка.
	wg.Add(1)
	go func() {
		defer wg.Done()
		attempts, _, _ := verifyrun.PollUntil(func() (bool, error) {
			if !res.mongoCurrent && uuidB64 != "" {
				out, err := mongoEval("print(JSON.stringify(" + mongoReq + "))")
				if err == nil && strings.Contains(out, "current") {
					res.mongoCurrent = true
					res.mongoDoc = strings.TrimSpace(out)
				}
			}
			if !res.pgEmbedding {
				out, err := pgQuery(pgReq)
				if err == nil {
					v := strings.TrimSpace(out)
					if v != "" && v != "0" {
						res.pgEmbedding = true
						res.pgCount = v
					}
				}
			}
			return res.mongoCurrent && res.pgEmbedding, nil
		}, pollInterval, timeout)
		res.attemptsStore = attempts
	}()

	// Окно БД для P-03: связи после autosync. links.source_note_id/target_note_id
	// (проверено по миграции 002 — ловушка «source_id по памяти» отклонена до прогона).
	wg.Add(1)
	go func() {
		defer wg.Done()
		attempts, _, _ := verifyrun.PollUntil(func() (bool, error) {
			out, err := pgQuery(linkReq)
			if err == nil {
				v := strings.TrimSpace(out)
				if v != "" && v != "0" {
					res.linkCreated = true
					res.linkSeconds = time.Since(t0).Seconds()
					res.linkCount = v
				}
			}
			return res.linkCreated, nil
		}, pollInterval, timeout)
		res.attemptsLink = attempts
	}()

	wg.Wait()
	totalAttempts := res.attemptsLog + res.attemptsStore + res.attemptsLink

	// Наблюдения пишутся в журнал последовательно после сбора — CaseBuilder не
	// потокобезопасен, а порядок obs в журнале должен быть каноническим.
	if res.logErr != "" {
		cb.Obs("ОЧЕРЕДЬ", "docker logs kg-test-worker недоступен: "+res.logErr)
	} else if res.okLog {
		cb.Obsf("ОЧЕРЕДЬ", "worker.embedding.completed note_id=%s за %.1fс от t0 (attempts=%d)", controlID, res.embedSeconds, res.attemptsLog)
		cb.Ref("ОЧЕРЕДЬ", "docker logs kg-test-worker --since t0", res.logLine, false)
	} else {
		cb.Obsf("ОЧЕРЕДЬ", "worker.embedding.completed для %s не появилось за %v (attempts=%d)", controlID, timeout, res.attemptsLog)
	}

	if res.mongoCurrent {
		cb.Obsf("MG", "nlp_artifacts status=current для %s — артефакт пережил прогон (attempts=%d)", controlID, res.attemptsStore)
		cb.Ref("MG", mongoReq, truncate(res.mongoDoc, 400), false)
	} else {
		cb.Obsf("MG", "nlp_artifacts status=current для %s не появился (attempts=%d)", controlID, res.attemptsStore)
	}
	if res.pgEmbedding {
		cb.Obsf("БД", "note_embeddings содержит вектор %s (count=%s)", controlID, res.pgCount)
		cb.Ref("БД", pgReq, res.pgCount, false)
	} else {
		cb.Obsf("БД", "note_embeddings не содержит вектора %s", controlID)
	}

	cb.Obs("БД", "P-03: "+evaluateP03(res.linkCreated, res.linkSeconds))
	if res.linkCreated {
		cb.Ref("БД", linkReq, fmt.Sprintf("count=%s за %.1fс от t0", res.linkCount, res.linkSeconds), false)
	}

	// Итог: чистое правило канарейки по фактам окон; нарушение P-03 краснит случай,
	// даже когда конвейер жив — порог утверждён владельцем заранее (решение 135).
	confirmed, reason := evaluateCanary(verdictInputs{
		LogEmbedding:  res.okLog,
		MongoCurrent:  res.mongoCurrent,
		PgEmbedding:   res.pgEmbedding,
		EffectVisible: res.okLog || res.mongoCurrent || res.pgEmbedding,
	})
	cb.Attempts(totalAttempts)
	finalOK, finalReason := finalVerdict(confirmed, reason, res.linkCreated, res.linkSeconds)
	if finalOK {
		if err := cb.Finish(verifyrun.Direct, verifyrun.Confirmed, finalReason); err != nil {
			fmt.Fprintln(os.Stderr, "verify-env: finish:", err)
			return 2
		}
		fmt.Println("verify-env: канарейка ПОДТВЕРЖДЕНА —", finalReason)
		return 0
	}
	finishRefuted(cb, finalReason)
	fmt.Println("verify-env: канарейка НЕ подтверждена —", finalReason)
	return 1
}

func finishRefuted(cb *verifyrun.CaseBuilder, reason string) {
	if err := cb.Finish(verifyrun.Direct, verifyrun.Refuted, reason); err != nil {
		fmt.Fprintln(os.Stderr, "verify-env: finish:", err)
	}
}
