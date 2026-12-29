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
