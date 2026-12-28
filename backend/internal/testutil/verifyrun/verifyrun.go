// Package verifyrun — писатель журнала прогона доказательного тестирования
// (скилл verify-by-spec, контракт scripts/verify/run-schema.json).
//
// Журнал — JSON Lines: первая запись прогона «start», дальше — записи случаев.
// Писатель спроектирован так, чтобы неправильное использование было трудным:
//
//   - actual не принимается извне: он выводится из записанных наблюдений (obs),
//     поэтому подменить исход, не трогая наблюдения, нельзя — в API такого параметра нет;
//   - путь к файлу задаётся только парой «каталог результата + имя файла»: записать
//     журнал вне каталога результата через этот писатель невозможно;
//   - ошибка записи — липкая: первый сбой делает ошибкой все последующие Finish и Close,
//     молчаливая потеря доказательства исключена;
//   - запись случая происходит в Finish — до assert теста, падение проверки не теряет наблюдения;
//   - для «сбой» verdict обязан быть not-checked, для not-checked обязательна причина —
//     проверяется в Finish до записи;
//   - не-dry прогон с tests, оканчивающимся на «+wt», отклоняется в Open: тесты
//     закоммичены до прогона, исключение — сухой прогон обвязки (infra-30).
//
// Параллельная безопасность: один Writer на прогон, записи сериализуются мьютексом,
// каждая запись — одним вызовом Write. CaseBuilder не потокобезопасен сам по себе:
// на goroutine — свой builder, Finish вызывается один раз.
package verifyrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Виды случаев по контракту журнала.
const (
	Direct  = "прямой"
	Reverse = "обратный"
	Control = "контроль"
	Static  = "статика"
	Failure = "сбой"
)

// Вердикты случая по контракту журнала.
const (
	Confirmed  = "confirmed"
	Refuted    = "refuted"
	NotChecked = "not-checked"
	Question   = "question"
)

// RegistryEntry — строка реестра тестов записи start.
type RegistryEntry struct {
	Title string `json:"title"`
	ID    string `json:"id"`
	Hash  string `json:"hash"`
}

// ChangeEntry — изменение теста записи start: по каждому — своя причина why.
type ChangeEntry struct {
	Title string `json:"title"`
	Why   string `json:"why"`
}

// Config — параметры прогона записи start. Tests — хеш коммита тестов;
// Order — порядок случаев прогона (приёмка полного уровня — пара в разных порядках);
// Skill — версия скилла verify-by-spec, по которой писались тесты; Dry — сухой прогон обвязки.
type Config struct {
	Run      string
	Tests    string
	Build    string
	Order    any
	Skill    string
	Registry []RegistryEntry
	Changes  []ChangeEntry
	Dry      bool
	// Extra — дополнительные поля записи start сверх контракта run-schema.json:
	// схема допускает поля сверх обязательных, а режим стенда обязан читаться из start
	// без доступа к машине исполнителя (VERIFY-ENV-1 §4): contour, compose stack,
	// контейнеры, SKIP_AUTH, версии seed/тестов, ref на preflight. Ключи, совпадающие
	// с контрактными (run/tests/build/order/registry/changes/ts/skill/dry), не пишутся —
	// контрактные поля задаются только типизированными полями Config.
	Extra map[string]any
}

// Writer — писатель журнала прогона. Создаётся Open или OpenFromEnv.
type Writer struct {
	mu      sync.Mutex
	f       *os.File
	cfg     Config
	n       int
	err     error
	open    bool
	refHook func(src, req, value string) map[string]any
}

// Open открывает журнал dir/file и пишет запись start. file — голое имя файла без
// разделителей пути и «..»: журнал не может оказаться вне каталога результата.
// Каталог создаётся при необходимости; файл дополняется, а не перезаписывается.
func Open(dir, file string, cfg Config) (*Writer, error) {
	if dir == "" {
		return nil, errors.New("verifyrun: каталог результата не задан — путь только из env/config прогона")
	}
	if file == "" || file != filepath.Base(file) || strings.Contains(file, "..") ||
		strings.ContainsAny(file, `/\`) {
		return nil, fmt.Errorf("verifyrun: имя файла журнала %q — не голое имя, записи вне каталога результата запрещены", file)
	}
	if cfg.Run == "" {
		return nil, errors.New("verifyrun: пустой идентификатор прогона run")
	}
	if cfg.Tests == "" {
		return nil, errors.New("verifyrun: пустой tests — нужен хеш коммита тестов")
	}
	if !cfg.Dry && strings.HasSuffix(cfg.Tests, "+wt") {
		return nil, fmt.Errorf("verifyrun: tests=%q — не-dry прогон с незакоммиченными тестами (+wt) запрещён; сухой прогон — с Dry: true", cfg.Tests)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("verifyrun: каталог результата: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, file), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("verifyrun: открытие журнала: %w", err)
	}
	w := &Writer{f: f, cfg: cfg, open: true}
	start := map[string]any{
		"type":     "start",
		"run":      cfg.Run,
		"tests":    cfg.Tests,
		"build":    cfg.Build,
		"order":    cfg.Order,
		"registry": cfg.Registry,
		"changes":  cfg.Changes,
		"ts":       nowISO(),
	}
	if cfg.Skill != "" {
		start["skill"] = cfg.Skill
	}
	if cfg.Dry {
		start["dry"] = true
	}
	for k, v := range cfg.Extra {
		if _, taken := start[k]; taken {
			continue
		}
		start[k] = v
	}
	if err := w.write(start); err != nil {
		_ = f.Close()
		return nil, err
	}
	return w, nil
}

// OpenFromEnv — журнал по переменным окружения прогона: VERIFY_RUN_FILE — полный путь
// (каталог результата + имя). Доступ к стенду и пути — только из env/config, не из кода.
func OpenFromEnv(cfg Config) (*Writer, error) {
	p := os.Getenv("VERIFY_RUN_FILE")
	if p == "" {
		return nil, errors.New("verifyrun: VERIFY_RUN_FILE не задан — путь к журналу приходит только из env/config прогона")
	}
	return Open(filepath.Dir(p), filepath.Base(p), cfg)
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func (w *Writer) write(rec map[string]any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(rec)
}

func (w *Writer) writeLocked(rec map[string]any) error {
	if w.err != nil {
		return w.err
	}
	data, err := json.Marshal(rec)
	if err != nil {
		w.err = fmt.Errorf("verifyrun: сериализация записи: %w", err)
		return w.err
	}
	data = append(data, '\n')
	if _, err := w.f.Write(data); err != nil {
		w.err = fmt.Errorf("verifyrun: запись журнала — ошибка прогона, доказательство потеряно: %w", err)
		return w.err
	}
	return nil
}

// Err — липкая ошибка писателя: первая ошибка записи делает прогон ошибочным.
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// SetRefHook — точка расширения контракт-валидации (постановка §6): после актуализации
// OpenAPI сюда подключается проверка ответов, и она обогащает каждую ссылку ref полями
// результата (например, "contract": "ok" / "violation: …"). Хук вызывается в Finish для
// каждой ссылки случая; nil — без обогащения. Сама обязательная проверка ответов в эту
// реализацию не входит — она включается отдельно в RELEASE-TEST-2 или смежном треке.
func (w *Writer) SetRefHook(hook func(src, req, value string) map[string]any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refHook = hook
}

// Close закрывает журнал; ошибка сброса буферов/закрытия — та же липкая ошибка прогона.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.open {
		return w.err
	}
	w.open = false
	if err := w.f.Sync(); err != nil && w.err == nil {
		w.err = fmt.Errorf("verifyrun: сброс журнала на диск: %w", err)
	}
	if err := w.f.Close(); err != nil && w.err == nil {
		w.err = fmt.Errorf("verifyrun: закрытие журнала: %w", err)
	}
	return w.err
}

// Case начинает запись случая инварианта id (формат `<история>-AC<n>-I<k>`).
func (w *Writer) Case(id string) *CaseBuilder {
	return &CaseBuilder{w: w, id: id}
}

// CaseBuilder — строитель записи случая. Не потокобезопасен: одна goroutine — один builder.
type CaseBuilder struct {
	w        *Writer
	id       string
	obs      []string
	values   []string
	refs     []map[string]any
	expected any
	hasExp   bool
	canary   any
	attempts *int
	done     bool
}

// Obs добавляет сырое наблюдение окна: в журнал уходит строка «ОКНО: текст», метка —
// код окна из строки «Писатели:» файла инвариантов. Значение наблюдения участвует в выводе actual.
func (c *CaseBuilder) Obs(window, text string) *CaseBuilder {
	text = strings.Join(strings.Fields(text), " ")
	c.obs = append(c.obs, window+": "+text)
	c.values = append(c.values, text)
	return c
}

// Obsf — Obs с форматированием.
func (c *CaseBuilder) Obsf(window, format string, args ...any) *CaseBuilder {
	return c.Obs(window, fmt.Sprintf(format, args...))
}

// Ref — воспроизводимая ссылка на первичные данные: src — код окна, req — запрос, которым
// значение находится снова, value — зафиксированное значение; temp — объект удаляется после
// прогона, аудит такую ссылку не перечитывает (M4).
func (c *CaseBuilder) Ref(src, req, value string, temp bool) *CaseBuilder {
	r := map[string]any{"src": src}
	if req != "" {
		r["req"] = req
	}
	if value != "" {
		r["value"] = value
	}
	if temp {
		r["temp"] = true
	}
	c.refs = append(c.refs, r)
	return c
}

// Expect — ожидаемый исход по инварианту (не выводится из наблюдений: его задаёт спецификация).
func (c *CaseBuilder) Expect(expected any) *CaseBuilder {
	c.expected, c.hasExp = expected, true
	return c
}

// Canary — чем подтверждено, что изменение вступило в силу: запрос, исход, попытки.
func (c *CaseBuilder) Canary(note string) *CaseBuilder {
	c.canary = note
	return c
}

// Attempts — число попыток ожидания результата через помощник опроса poll.
func (c *CaseBuilder) Attempts(n int) *CaseBuilder {
	c.attempts = &n
	return c
}

// actual выводится из наблюдений: компактное значение исхода без меток окон —
// его можно найти в obs, подмена невозможна, потому что параметра actual в API нет.
func deriveActual(values []string) string {
	return strings.Join(values, "; ")
}

// Finish завершает случай и пишет запись в журнал — до assert теста.
// kind — вид случая (Direct/Reverse/Control/Static/Failure), verdict — итог случая,
// reason — причина для всего, кроме confirmed. actual вычисляется из наблюдений.
func (c *CaseBuilder) Finish(kind, verdict, reason string) error {
	if c.done {
		return errors.New("verifyrun: Finish случая уже вызван — запись случая одна")
	}
	c.done = true
	if c.id == "" {
		return errors.New("verifyrun: пустой id инварианта")
	}
	if !c.hasExp && kind != Failure {
		return fmt.Errorf("verifyrun: %s: не задан expected — ожидание из спецификации обязательно", c.id)
	}
	if len(c.obs) == 0 && kind != Failure {
		return fmt.Errorf("verifyrun: %s: нет наблюдений — случай без obs не доказательство", c.id)
	}
	if kind == Failure && verdict != NotChecked {
		return fmt.Errorf("verifyrun: %s: случай «сбой» — только verdict not-checked, получено %q", c.id, verdict)
	}
	if verdict == NotChecked && strings.TrimSpace(reason) == "" {
		return fmt.Errorf("verifyrun: %s: «не проверено» без причины — reason обязателен", c.id)
	}
	w := c.w
	w.mu.Lock()
	defer w.mu.Unlock()
	// nil-срез сериализуется в null, а контракт требует массив: пустые окна/ссылки — [].
	if c.obs == nil {
		c.obs = []string{}
	}
	if c.refs == nil {
		c.refs = []map[string]any{}
	}
	w.n++
	rec := map[string]any{
		"type":     "case",
		"run":      w.cfg.Run,
		"tests":    w.cfg.Tests,
		"id":       c.id,
		"case":     kind,
		"expected": c.expected,
		"actual":   deriveActual(c.values),
		"obs":      c.obs,
		"ref":      c.refs,
		"verdict":  verdict,
		"ts":       nowISO(),
		"n":        w.n,
	}
	if c.canary != nil {
		rec["canary"] = c.canary
	}
	if c.attempts != nil {
		rec["attempts"] = *c.attempts
	}
	if w.refHook != nil {
		for i, r := range c.refs {
			src, _ := r["src"].(string)
			req, _ := r["req"].(string)
			value, _ := r["value"].(string)
			for k, v := range w.refHook(src, req, value) {
				r[k] = v
			}
			c.refs[i] = r
		}
		rec["ref"] = c.refs
	}
	if reason != "" {
		rec["reason"] = reason
	}
	return w.writeLocked(rec)
}
