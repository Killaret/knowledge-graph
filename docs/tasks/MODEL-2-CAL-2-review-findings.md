# MODEL-2-CAL-2 — разбор ревью №96 (реализация, DeepSeek, 2026-12-29)

**Вердикт: отклонено.** Политика gamma v1 в основном реализована и проверена:
истинный потолок 6 на обоих концах, глобальный детерминированный отбор,
порог .42, блокировка ручных пар и backup-состояние AC5 совпадают с отчётом.
Но остаётся воспроизводимая гонка: ручная связь `parent`, созданная между
чтением существующих связей и сохранением gamma, не блокирует автосвязь.
Это нарушает AC2 и возвращает ровно тот класс наложений, который задача
должна была убрать.

**Предмет:** `0cdee04` (реализация), `2331f90` (отчёт AC5), `ecd3b0e` (доска);
проверка на `HEAD = 01be161`. Код после `0cdee04` не менялся.

## Что подтверждено

- `go test -count=1 ./internal/application/recommendation ./internal/config` —
  74 верхнеуровневых теста PASS; `cmd/worker`, `cmd/gamma-links-regenerate` и
  `internal/infrastructure/queue` собираются и проходят (без Docker-тегов).
- Мутации на реальном пути красные: снятие проверки второго конца в
  `selectGlobalGammaPairs` (хаб получает 8 соседей вместо 6), снятие проверки
  степени цели в инкременте (седьмое ребро создаётся), сужение `manualPairs`
  до `related` (`parent` пропускает gamma), замена полного пула на
  `maxNeighbors+candidatePoolMargin` (24 вместо 30).
- Постановочные числа AC5 подтверждены независимым разбором резервной копии:
  - до (`backup-personal-daily-2026-12-29-231153-manual.sql.gz`): 103 живых
    связи, 16 ручных, 87 gamma, 6 наложений gamma на ручные пары;
  - после (`backup-personal-daily-2026-12-29-231837-post-ac5.sql.gz`): 117
    активных заметок, 258 живых связей, 16 ручных, 242 gamma, 0 наложений,
    0 дублей, 0 неканонических gamma-строк, максимальная gamma-степень 6,
    минимальный вес gamma 0.420344.
- Заявленные closure/queue-проверки AC5 отдельно не перепроверены: Personal-стек
  остановлен, поэтому по ним остаётся отчёт; backup-состояние связей проверено.

## Замечание — блокер

### 🔴 Б1. Ручная связь, появившаяся после чтения, не блокирует сохранение gamma

Полная и инкрементальная ветки читают существующие связи один раз
(`planGammaRegeneration` / `GenerateForNoteDetailed`,
[`gamma_link_generator.go`](../../backend/internal/application/recommendation/gamma_link_generator.go#L164-L196),
[`gamma_link_generator.go`](../../backend/internal/application/recommendation/gamma_link_generator.go#L349-L385)),
строят `manualPairs` и затем сохраняют proposal через `g.linkRepo.Save`
([`gamma_link_generator.go`](../../backend/internal/application/recommendation/gamma_link_generator.go#L301-L310),
[`gamma_link_generator.go`](../../backend/internal/application/recommendation/gamma_link_generator.go#L439-L449)).
При `Save` повторной проверки пары нет.

Ручная связь создаётся через `SaveUserLink`
([`link_repo.go`](../../backend/internal/infrastructure/db/postgres/link_repo.go#L188-L220)),
который удаляет только уже существующие gamma-строки своей транзакции.
Уникальный индекс БД — только `(source_note_id, target_note_id, link_type)`
(проверено на `kg-test-postgres`: `links_source_note_id_target_note_id_link_type_key`);
ручная `user/parent` и gamma `related` имеют разные ключи и обе строки
разрешены.

Воспроизводимый interleaving:

1. генератор читает существующие связи для пары — ручной связи ещё нет;
2. пользователь создаёт ручную `related`/`parent`/другую связь на паре;
3. генератор сохраняет `gamma/related`, не видя её и не получая
   `ErrDuplicateLink` (другой `link_type`).

Итог — живая ручная и живая gamma-связь на одной unordered-паре, то есть
наложение, которое AC2 требует исключить. Это относится к обоим путям:
полной регенерации и `GenerateForNote` воркера.

**Воспроизведение.** Временный тест в отдельном worktree подменил `Save`
обёрткой, которая перед первой записью gamma добавляла ручную `parent`-связь
(сценарий «ручная связь зафиксирована после чтения, до сохранения»):

```text
go test -count=1 ./internal/application/recommendation \
  -run TestReviewConcurrentManualParentAfterRead -v
=== RUN   TestReviewConcurrentManualParentAfterRead
    review_race_test.go:48: AC2 race: gamma created after manual parent appeared: 1
--- FAIL: TestReviewConcurrentManualParentAfterRead (0.00s)
FAIL
```

Временный worktree и тест после проверки удалены; в рабочем дереве ревью
ничего не осталось. Схема БД, разрешающая обе строки, проверена отдельно.

**Что исправить:** сделать проверку ручной пары атомарной с записью gamma.
Недостаточно добавить второй `SELECT` без блокировки — окно гонки останется.
Нужен общий для `SaveUserLink` и сохранения gamma механизм сериализации
изменений unordered-пары (блокировка пары/advisory lock в той же транзакции
с повторной проверкой под ней либо эквивалентное ограничение/триггер БД).
Покрыть оба пути и добавить детерминированную регрессию с interleaving
«чтение → ручная запись → gamma-запись», красную до исправления; мутация
снятия повторной проверки должна краснить её.

**Сопутствующее окно той же природы.** `DeleteAndSuppress` также пишет
подавление и удаляет gamma-строки в своей транзакции, а генератор проверяет
подавления только на чтении до сохранения. Поэтому общий pair-lock и
повторная проверка под ним должны покрывать и подавления: генератор обязан
под тем же замком убедиться, что на паре нет ни живой ручной связи, ни
подавления. Иначе после закрытия ручной гонки останется аналогичный TOCTOU
«подавление появилось после чтения — gamma сохранена после него». Добавить
регрессию и на этот interleaving.

## Замечания — не блокируют вердикт, но исправить в доработке

### 🟡 Б2. `.env.example` всё ещё предлагает порог 0.6

В [`.env.example`](../../.env.example#L119-L120) остался
`#GAMMA_LINK_MIN_SCORE=0.6`. Если пример раскомментировать, env перебьёт
утверждённый дефолт `.42` и вернёт старую политику. Нужно обновить пример на
`.42` и добавить строку `GAMMA_LINK_MAX_NEIGHBORS=6`; в
[`CONFIGURATION_RU.md`](../../docs/operations/CONFIGURATION_RU.md) также нет
парного предупреждения о неположительном `gamma_link_max_neighbors`, которое
есть в английской версии.

### 🟡 Б3. Ручной прогон AC5 не занесён в `MANUAL_TEST_FEEDBACK.md`

В [`MANUAL_TEST_FEEDBACK.md`](../../docs/agents/MANUAL_TEST_FEEDBACK.md) нет
записи MODEL-2/AC5 с полем «Screenshot / Logs», хотя норма требует его при
ручной проверке. Артефакты есть: post-AC5 backup и отчёт в постановке;
независимый разбор backup подтвердил ключевые числа. Нужно добавить запись с
именем резервной копии, датой/временем, числами до/после и ссылкой на
воспроизводимый лог.

### 🟡 Б4. Runtime-образы Personal остаются на старой политике

Отчёт честно фиксирует: backend/worker на Personal собраны из `main` и до
пересборки создают gamma для новых заметок по старой политике. На уже
пересчитанные 242 ребра это не влияет, но после принятия и слияния нужно
пересобрать runtime-образы и проверить, что новые заметки больше не получают
наложения auto на manual. Это эксплуатационный остаток, не блокер кода
`ai-agents`.

## Итог

Блокер Б1 не позволяет принять реализацию: нарушен AC2 под конкурентной
записью. После атомарной проверки пары, регрессии с interleaving, исправления
Б2–Б3 и повторной проверки затронутых пакетов/мутаций работу можно вернуть на
ревью. Числа AC5 на копии и основные правила отбора подтверждены.

---

# MODEL-2-CAL-2 — разбор ревью №99 (доработка ревью №96, DeepSeek, 2026-12-30)

**Вердикт: отклонено.** Б1 ревью №96 закрыт для ручных связей, подавлений и
обоих путей генерации; Б2 и Б3 исправлены. Однако найден новый воспроизводимый
блокер того же класса: массовая регенерация удаляет gamma-строку, появившуюся
после снятия списка кандидатов, и теряет уже выполняемое ручное продвижение.

**Предмет:** `108ea44` и отчёт `45954e6`; проверка на `HEAD = eff97ef`.

## Что подтверждено

- `go test -count=1 ./internal/application/recommendation ./internal/config` —
  **PASS**.
- Targeted integration на реальном PostgreSQL:
  `go test -tags=integration -count=1 ./internal/infrastructure/db/postgres -run 'TestLinkRepositoryIntegrationSuite/(TestSaveGammaLink_ManualLinkAppearedAfterRead|TestSaveGammaLink_SuppressionAppearedAfterRead|TestSaveGammaLink_GammaAppearedAfterRead|TestSaveGammaLink_UpdateExistingRowDoesNotCloseItself|TestGenerateForNotes_ManualLinkAppearedAfterRead|TestGenerateForNote_ManualLinkAppearedAfterRead|TestSaveGammaLink_WaitsForPairLock|TestSaveUserLink_WaitsForPairLock|TestDeleteBySourceType_WaitsForPairLock)$'`
  — **9/9 PASS**.
- `SaveGammaReturning` берёт advisory lock нормализованной unordered-пары,
  повторяет проверку под ним и исключает собственную строку при update;
  `SaveUserLink`, `DeleteAndSuppress/SaveSuppression` и массовое удаление
  используют тот же ключ. Оба генераторных пути трактуют закрытую пару как
  concurrent-write skip. Это закрывает исходный сценарий ревью №96:
  «план прочитал открытую пару → ручная связь → поздняя gamma».
- Подавление, появившееся после чтения, блокирует gamma; второй gamma-писатель
  на встречном направлении тоже не создаёт дубль.
- `.env.example` содержит `.42` и `GAMMA_LINK_MAX_NEIGHBORS=6`;
  `MANUAL_TEST_FEEDBACK.md` содержит запись MODEL-2/AC5 со ссылками на backup
  и числами до/после. Б2/Б3 закрыты. Б4 остаётся пост-merge операцией
  владельца и в интерфейс задачи не входит.

## Новый блокер

### 🔴 Б1. Массовое удаление удаляет gamma-строки вне снятого списка кандидатов

`DeleteBySourceTypeReturning`
([`link_repo.go`](../../backend/internal/infrastructure/db/postgres/link_repo.go#L525-L549))
сначала читает `candidates`, затем блокирует **только пары этих кандидатов**, а
затем удаляет **все** строки `WHERE source_type = ?`. Между чтением кандидатов и
DELETE другая транзакция может вставить новую gamma-строку: её пары в списке
блокировок нет, поэтому DELETE удаляет её без сериализации.

Если параллельно пользователь подтверждает эту новую gamma-строку
(`SaveUserLink`, тот же тип), ручное продвижение читает её под pair-lock, но
блокировка не защищает от массового DELETE, который список пар не содержит.
После DELETE продвижение получает 0 затронутых строк и возвращает успех
`created=false`; живой ручной связи нет. Это прямое нарушение заявленного в
отчёте инварианта «ручное решение никогда не теряется» и тот же класс FB-61,
который считается закрытым только для строк, попавших в снимок кандидатов.

**Воспроизведение (временный тест, удалён после проверки).** Через реальный
PostgreSQL и `LinkRepository`:

1. Создана gamma-строка на паре Q и взята advisory pair-lock этой пары
   контрольной транзакцией.
2. Запущен `DeleteBySourceType("gamma")`: он снял список кандидатов (Q) и
   остановился в `lockLinkPairs`, не дойдя до DELETE.
3. На другой паре P через `Save` вставлена новая gamma-строка. Её пары в
   снимке кандидатов нет; pair-lock P массовым удалением не взят.
4. Запущен `SaveUserLink` для P (продвижение gamma того же типа). Он взял
   pair-lock P и прочитал живую gamma-строку; UPDATE был приостановлен
   statement-триггером до захвата строки.
5. Pair-lock Q отпущен. Массовое удаление выполнило DELETE по всем gamma и
   удалило P, не дожидаясь pair-lock P. Только после этого отпущен триггер
   продвижения.
6. Результат `SaveUserLink`: `err=<nil> created=false saved=true`; проверка
   `FindByPair` в обоих направлениях даёт **0** живых строк. Тест упал на
   утверждении «manual promotion must not disappear».

```text
promotion err=<nil> created=false saved=true live_forward=0 live_reverse=0
--- FAIL: TestReviewBulkDeletePromotionNewGammaRace
```

Временный тест и триггер удалены; рабочее дерево после проверки чистое.

**Почему это блокер.** Полная регенерация — канонический путь, она выполняется
отдельным CLI и может идти при живом воркере. Потеря подтверждённой ручной
связи — не косметическая граница, а нарушение сохранности пользовательского
решения. Сценарий не покрыт существующими тестами: они проверяют только пары,
которые уже были в снимке кандидатов.

**Что исправить:**

- удалять только тех кандидатов, чьи пары были фактически заблокированы, а не
  `WHERE source_type = ?` по всей таблице; либо ввести общую блокировку,
  которая не даёт новым gamma-строкам появиться между снимком кандидатов и
  удалением. Выбор механизма — за исполнителем, но параллельный новый gamma
  не должен удаляться без своей pair-lock;
- в `SaveUserLink` проверять `RowsAffected` при продвижении/обновлении строки:
  исчезновение строки должно возвращать ошибку/повтор, а не успех без живой
  связи;
- добавить детерминированную регрессию с interleaving «снимок кандидатов →
  новая gamma на паре вне снимка → ручное продвижение → DELETE»; тест должен
  быть красным до фикса и зелёным после; мутация, возвращающая удаление всех
  строк `source_type` или снимающая блокировку пары, должна его краснить.
  Проверку `RowsAffected` при продвижении покрыть отдельной регрессией,
  красной при её снятии;
- подтвердить, что существующие гонки «ручная/подавление → gamma» и
  «gamma → gamma» остаются закрытыми (9/9 targeted тестов — минимальный
  регресс).

## Неблокирующие замечания

- 🟡 Потолок степени 6 остаётся планово-временным (FB-59): pair-lock не
  покрывает два concurrent инкремента из разных пар через общий хаб. Это
  честно записано в отчёте как отдельная граница и не переоткрывается этим
  ревью.
- 🟡 Полная регенерация и живой инкремент могут дать состав рёбер, отличный от
  замороженного плана (граница 3 отчёта). После исправления Б1 это остаётся
  допустимой границей, но требует, чтобы новый gamma не удалялся без своей
  pair-lock.

## Итог

Прямой блокер ревью №96 закрыт, но массовая регенерация сохраняет более
широкую гонку потери ручного подтверждения. После исправления Б1, регрессии на
указанный interleaving и повторного targeted-прогона работу можно вернуть на
ревью. Числа AC5 и правила отбора остаются подтверждёнными.

---

# MODEL-2-CAL-2 — разбор ревью №103 (доработка ревью №99, DeepSeek, 2026-12-30)

**Вердикт: принято. Блокер ревью №99 закрыт.**

**Предмет:** `5c49000`; проверка на `HEAD = b5deff7`; после `5c49000` в `link_repo.go`
менялись только комментарии (`756a5ba`).

## Подтверждено

- `go test -count=1 ./internal/application/recommendation ./internal/config` — **PASS**;
  `go vet ./internal/infrastructure/db/postgres ./internal/application/recommendation` — чисто.
- `go test -tags=integration -count=1 ./internal/infrastructure/db/postgres -run '^TestLinkRepositoryIntegrationSuite$'`
  — **PASS, 38/38 подтестов**, включая три новых:
  `TestDeleteBySourceType_DoesNotDeleteGammaInsertedAfterCandidateSnapshotDuringPromotion`,
  `TestDeleteBySourceType_DoesNotDeleteRowPromotedWhileWaiting`,
  `TestSaveUserLink_PromotionRowDisappearedReturnsError`.
- `go test -tags=integration -count=1 ./internal/infrastructure/outbox -run '^TestOutbox_DeleteBySourceTypeRecordsEvents$'`
  — **PASS**.
- Три мутации реального пути в `link_repo.go` дали красные: широкий DELETE (`OR TRUE`) —
  red; снятие проверки `RowsAffected` — red; снятие повторного `source_type` из DELETE —
  red. Все файлы восстановлены, дерево чистое.
- `DeleteBySourceTypeReturning` удаляет только id из заблокированного снимка кандидатов и
  повторяет `source_type` в самом DELETE; `SaveUserLink` обновляет только живую gamma
  (`deleted_at IS NULL AND source_type = 'gamma'`) и на `RowsAffected=0` возвращает
  `ErrLinkNotFound` с откатом транзакции. Прежние гонки «ручная/подавление/gamma → gamma»
  остаются в suite и зелёные.

## Границы

- 🟡 Потолок степени 6 остаётся планово-временным (FB-59): pair-lock не покрывает два
  concurrent инкремента через общий хаб; не переоткрывается этим ревью.
- 🟡 Полная регенерация против живого инкремента может дать состав рёбер, отличный от
  замороженного плана; инвариант пары сохранён, это прежняя граница.
- 🟡 Runtime-образы Personal пересобрать после слияния (Б4); это эксплуатационный остаток,
  не код `ai-agents`.
- Полный e2e и живые стеки не запускались; проверка ограничена targeted PostgreSQL
  integration, outbox, unit/vet и мутациями — как требует ревью №99.

**Итог:** `MODEL-2 (CAL-2)` принят.
