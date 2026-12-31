# WORKTREES-3 — отчёт исполнителя

**Исполнитель:** Devin · **Дата:** 2027-01-01 · **Постановка:**
[`WORKTREES-3-parallel-session-protocol.md`](WORKTREES-3-parallel-session-protocol.md)
(принята ревью №112) · **Сессия:** `devin-authwall2-20270101-001`, каталог
`D:\knowledge-graph-ai-agents` (канонический leaf).

## Изменённые файлы

| Файл | Что изменено |
|---|---|
| `scripts/testing/lib/board-parse.mjs` | Грамматика маркера `<агент> (<leaf>)`: `parseHolder` (валидация track/canonical leaf), `worktreeOf` (новый экспорт), `holderOf` — обратно совместим; невалидный маркер делает держателя невалидным целиком |
| `scripts/ai/session-claim.sh` | Non-mutating `check` (0 — свободно/своя, 1 — живой чужой; ничего не пишет); ownership-safe `release` (только совпадение session-id, чужой — ненулевой exit, без маркера — exit 0); убрана конвенция «DeepSeek session-id = leaf» из заголовка; пути в примерах — `scripts/ai/` |
| `scripts/ai/board-lock.sh` | Fencing nonce: acquire пишет nonce в payload тега и локальный токен git-dir; release — compare-and-delete `--force-with-lease` при совпадении nonce; «lock lost» вместо слепого снятия; путь очереди приведён к каноническому `docs/board-queue-<имя>.md`; зеркалирование тега исправлено (`+` refspec, удаление локальной копии при снятом remote) |
| `scripts/ai/check-board.py` | Python-зеркало грамматики маркера (`holder_leaf_of`, `active_holder_leaves`); `check_worktrees` — сравнение по точному leaf маркера активной строки, не по подстроке; без маркера — предупреждение-кандидат на уборку |
| `scripts/ai/test-guards.sh` | Сценарии WORKTREES-3: parser-holder, session-claim check/release, board-lock гонка и fencing Alice/Bob/Charlie, check-board worktree-маркеры, husky-контур; честный контур клонов (коммит до клонирования); pre-existing тест сверки worktree обновлён под маркерную семантику; legacy-форма release в старом тесте заменена на форму с session-id |
| `scripts/ai/tests/board-parse-holder.test.mjs` | Новый: 20 проб грамматики маркера |
| `scripts/ai/tests/fixtures/husky-fresh/` | Новый: минимальный package.json + lock (husky 9.1.7 — та же версия, что в корневом lock) для контура активации |
| `docs/agents/WORKTREES.md` | Модель «одна сессия = один каталог, ветка общая»; захват строки через board-lock с маркером; pattern-строки карты `kg-devin-<трек>`/`kg-deepseek-<трек>` и жизненный цикл; husky-процедура вместо строк про `.githooks`/`core.hooksPath .githooks`; снято требование совпадения `git worktree list` с канонической картой |
| `docs/AI_AGENT_PROTOCOL.md` | Противоречие «одна ветка — один агент / последовательно» заменено моделью WORKTREES-3 со ссылкой на карту |
| `AGENTS.md` | Пункт «Ветки»: общая ветка, захват через session-claim и маркер; правило «правящиеся файлы чужие» сохранено |
| `.devin/skills/kg-work/SKILL.md` | Исполняемое дерево решений шага 0 (каталог/грязность/check/claim/hooks) с точной фразой владельцу для грязного каталога без живой сессии; лимиты 6/10 со ссылкой на решение 154 |
| `.devin/config.yml` | `docs/agents/WORKTREES.md` добавлен в `on_start` и rules; автоматического session-claim нет |
| `docs/tasks/README.md` | Перегенерирован индекс (3 строки: дата AUTHWALL-2-FIX-1 — pre-existing drift параллельной сессии; статус/маркер WORKTREES-3 — отражение захвата) |

## Проверки по сценариям

### Грамматика маркера (board-parse.mjs + check-board.py зеркало)

`node scripts/ai/tests/board-parse-holder.test.mjs` — **20/20**: валидные track обоих агентов,
оба канонических leaf, старая форма без маркера (holder есть, leaf null); невалидные — чужой
канонический, чужой префикс, `@`/`/`-формы, произвольный текст, пустые/заглавные/незакрытые.
Python-зеркало прогнано теми же кейсами интерактивно — 8/8 совпадают.

### session-claim

Дым на живом каталоге: `check` свой — 0, чужой — 1, маркер не изменился, артефактов нет;
`release` чужим id — 1, маркер цел. В test-guards (10 проб): check не пишет (снимок файлов и
маркера до/после идентичен), release чужой/свой/без маркера — точные коды.

### board-lock fencing

Механизм `--force-with-lease` на удалении тега сначала доказан в изолированной песочнице:
lease со stale-объектом отклоняется remote (`[rejected] (delete) -> board-lock (stale info)`),
новый тег переживает. Регрессия в test-guards на временном контуре bare+3 клона — **11/11**:
ровно один претендент получает lock, второй уходит с отказом; после release следующий проходит;
Alice→TTL(=0)→Bob перехватывает→поздний release Alice — «lock lost» exit 1, lock Bob цел;
Charlie при живом Bob — отказ.

Попутно найден и исправлен дефект зеркалирования: fetch без `+` не двигал локальный тег на новый
объект и не убирал его при снятом remote — acquire читал протухшую копию и видел освобождённый
lock живым. Второй дефект контура: клоны пустого репозитория имеют нерождённый HEAD —
скрипт теперь терпит (`nohead`), контур клонирует после первого коммита.

### check-board.py worktree-маркеры

test-guards (3 пробы + обновлённая pre-existing): track-worktree с маркером в активной строке —
без предупреждения; без маркера — предупреждение; маркер в бэклог-строке не покрывает.
На живой доске: `kg-devin-agent-protocol` и `kg-devin-authwall-2` корректно названы кандидатами
на уборку (их задачи закрыты — это предусмотренный спекой сигнал, не шум; уборка —
AGENT-WORKTREE-CLEANUP-1, вне объёма).

### Ручной сценарий приёмки на временном worktree

Временный `git worktree add --detach` из `origin/ai-agents`: чистая папка — claim проходит;
вторая сессия — отказ rc=1, `check` — живой чужой rc=1; грязное дерево без маркера — check=0
(свободно), но дерево kg-work предписывает стоп и вопрос владельцу — подтверждено исполняемым
текстом; `check-agent-session-tree` — `Working tree is clean`; `check-hooks-active` красный в
свежем worktree → после `PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --ignore-scripts` +
`npm run prepare` — зелёный (`core.hooksPath=.husky/_`); `docs/board-queue-test.md` не попадает
в `git status` (gitignore подтверждён `check-ignore`). Worktree убран после сценария.

### Итоговые прогоны

- `sh scripts/ai/test-guards.sh` — **136/136 зелёные, «Все проверки прошли»**
- `node scripts/testing/check-board-limits.mjs .` — OK (Devin 1/6, на ревью 1/10)
- `node scripts/testing/check-tasks-index.mjs .` — OK 357 entries после регенерации
- `node scripts/testing/check-docs-links.mjs .` — OK
- `node scripts/testing/check-decisions.mjs .` — OK
- `node scripts/testing/check-review-numbers.mjs .` — OK (109/109)
- `python scripts/ai/check-board.py .` — OK (предупреждения pre-existing + 2 корректных
  кандидата на уборку)
- `node scripts/testing/check-commit-authorship.mjs . origin/ai-agents..HEAD` — прогон после
  коммита, диапазон — только эта работа

Продуктовый код не менялся — `check-all` и тестовые стеки по спеке не требуются.

## Документы, проверенные без изменений

- `.devin/skills/knowledge-graph/SKILL.md` и `.devin/prompts/MASTER_PROMPT.md` /
  `MASTER_PROMPT_RU.md` — формулировки «одна ветка — один агент»/«работаем последовательно»
  **не найдены** (grep по `одна ветка|последовательно|sequential` пуст); правка не выдумывается.
- `docs/agents/WORKTREES.md` — строк про `core.hooksPath .githooks` после правки не осталось;
  `.githooks/` не подключён и не удалён, упоминания в живых документах отсутствуют (только
  исторические цитаты в постановке GITHOOKS-1).
- Канонический путь очереди `docs/board-queue-<имя>.md` уже в `.gitignore`; `docs/ai/` не
  существует; комментарий board-lock.sh приведён к каноническому.
- Устаревших примеров `scripts/session-claim.sh` вне самой постановки нет — тесты уже используют
  `scripts/ai/`.

## Границы и заметки ревьюеру

- Предупреждения check-board о двух брошенных track-worktree — корректный новый сигнал;
  уборка отнесена к AGENT-WORKTREE-CLEANUP-1.
- Маркер обязателен при новом взятии; строки без маркера (grandfathered) остаются валидными
  держателями, но worktree они не покрывают — давление перехода предусмотрено спекой.
- Двухаргументная legacy-форма `session-claim.sh <agent> release` сохранена как совместимость,
  но ownership-правило делает её безопасной: она разрешит release только владельцу маркера
  `nosid` (фактически — никому при осмысленных id).
- Сетевая недоступность origin неотличима от «тега нет» в ls-remote: деградация безопасна —
  acquire упирается в non-fast-forward push чужого тега и честно сообщает «опередили».
