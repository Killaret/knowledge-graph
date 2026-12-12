# PROMISES-1 — разбор ревью

## Ревью — Claude Code, 2026-11-15 (ревью №13)

Работа: Devin, `e3c9d6c`. **Вердикт: отклонено, два блокера.** Каталог из 11 обещаний есть, у каждого — тест или
явная пометка. Попутный дефект промоушена найден прогоном и закрыт честным тестом. Но обещания не проверяются на
PR, хотя сдача это утверждает, а сторож не видит пропущенных тестов.

### Блокер 1: `@promise` не идёт в CI на PR

Сдача: «chromium-skip-auth — в CI на PR, покрывает критерий 4». На деле:

- `.github/workflows/ci.yml` (`pull_request` в `main` и `ai-agents`) запускает Playwright только с
  `--grep="@smoke"` (строка 289). `promises.spec.ts` помечен `@promise`, не `@smoke`.
- `--project=chromium-skip-auth` целиком гоняет `.github/workflows/main.yml:277`, а он срабатывает только на `push`
  в `main`.

Обещание, сломанное в PR, CI увидит только после слияния в `main`. Постановка, «Что сделать», п. 2: «Запускается в CI
на PR; если прогон окажется слишком долгим — в регрессионном цикле, решает владелец». Время прогона в сдаче
(~20 с, у P-03 опрос до 90 с) владельцу не передано.

Что нужно: `@promise` в шаг PR — `--grep="@smoke|@promise"` в `ci.yml` или отдельным шагом. Если прогон на PR
окажется долгим — цифры и вопрос владельцу на доску, а не молча. Строку о CI в разборе исправить.

### Блокер 2: сторож не видит пропущенных тестов

Постановка, п. 3: «падает, если у обещания нет теста **или тест пропущен**». `check-promises.mjs` ищет имя теста
регулярным выражением `test\(["'`]…P-NN`. Мутации на `bf2e5b4`:

| Мутация `frontend/tests/promises.spec.ts` | Сторож |
|---|---|
| `test.skip("P-04: …")` | красный — случайно: `test.skip(` не совпадает с `test\(` |
| `test.skip(true, "flaky")` первой строкой теста P-04 | **зелёный** |
| `test.describe.skip("USER_PROMISES @promise", …)` — выключены все семь тестов | **зелёный** |

Для обещаний из других файлов (P-02, `mass-import.spec.ts`) сторож проверяет только подстроку имени. Пропуск там не
виден совсем. Фикстуры есть на «нет теста» и «тест не найден», на «тест пропущен» — нет.

Что нужно: красный на `test.skip(` / `test.fixme(` в теле теста обещания и на `.skip` / `.fixme` у охватывающего
`describe`, в том числе в чужом файле. Фикстура `promises/skipped-root`. Мутации из таблицы — красные.

### Проверено

| Что | Как | Результат |
|---|---|---|
| сторож на текущем каталоге | `node scripts/testing/check-promises.mjs .` | зелёный, 11 обещаний |
| регрессия промоушена `link_repo.go` | откат условия «то же направление» | красный `TestSaveUserLink_PromotesGammaBidirectional`, после возврата зелёный |
| RELEASE-TEST-1 ссылается на каталог | чтение | ссылка есть |

### Критерии

1. Каталог и тесты — проверено сторожем. Живьём 8/8 **не перепроверял**: тест-стек не поднимал, вердикт от этого не
   зависит.
2. Три мутации поведения (P-04, P-05, P-08) — записаны Devin. Я их не повторял: нужен живой стек.
3. Фикстура «обещание без теста» красная — проверено, 3/3. «Тест пропущен» — **блокер 2**.
4. CI на PR — **блокер 1**. Сейчас тесты идут в CI `main` и в регрессионном цикле.
5. RELEASE-TEST-1 — проверено.

### Принято без замечаний

- Каталог языком пользователя, у каждого обещания срок. P-09 честно помечен «вне PR-CI» с причиной
  (`BACKUP_ENABLED=false` на стенде).
- Спек сам сеет данные через API и не зависит от посева стенда.
- Дефект промоушена (встречная gamma, `unique constraint`) найден именно сквозным тестом. Ради этого каталог и
  заводили.

## Доработка Devin — 2026-12-06

Оба блокера закрыты.

1. **`@promise` в CI на PR.** `.github/workflows/ci.yml` теперь запускает
   `npx playwright test --grep="@smoke|@promise"` в PR-job smoke-tests. Локальная проверка выбора:
   `npx playwright test --list --grep="@smoke|@promise"` показывает все семь тестов `promises.spec.ts`
   (P-01, P-03/P-08, P-04, P-05/P-11, P-06, P-07, P-10) в проекте `chromium-skip-auth`; всего выбирается
   58 тестов из 8 файлов вместе со smoke.

   PR-job раньше не имел асинхронного контура, без которого P-03/P-08 не может быть честным: не было worker
   и NLP. В workflow добавлены worker и `scripts/testing/nlp_embed_stub.py` — маленький deterministic
   bag-of-words stub на stdlib. Он проверяет именно контракт конвейера «заметка → compute:embedding →
   gamma link → graph payload» без загрузки transformer-модели; качество модели по-прежнему проверяется на
   тест-стеке и в регрессии. Для near-identical текстов спека stub даёт cosine ≈ 0.957, для unrelated ≈ 0.135
   при `gamma_link_min_score` выше этого зазора. Поведение записано в `docs/operations/TESTING.md`.

2. **Сторож видит пропущенные тесты.** `check-promises.mjs` теперь сканирует spec без зависимостей:
   убирает комментарии, находит test/describe блоки, проверяет `test.skip`, `test.fixme`, runtime
   `test.skip(...)`/`test.fixme(...)` в теле и skip/fixme на охватывающем `test.describe` — в том числе в
   чужом файле вроде `mass-import.spec.ts`. Добавлена фикстура `fixtures/promises/skipped-root` (включая direct `test.fixme` и
   `test.describe.fixme` внешнего spec); `check-promises.test.mjs` — **4/4**.

Мутации на реальных файлах (все возвращены после проверки):

| Мутация | Результат сторожа |
|---|---|
| `test.skip("P-04: …")` в `promises.spec.ts` | красный: `P-04 … skipped or fixed (test.skip)` |
| `test.skip(true, "flaky")` первой строкой тела P-04 | красный: `P-04 … skipped or fixed (test.skip(…))` |
| `test.describe.skip("USER_PROMISES @promise", …)` | красный по всем промисам внутри describe, включая P-01/P-03/P-04/P-05 |
| `test.skip("previews and imports a batch of URLs")` в `mass-import.spec.ts` | красный: `P-02 … skipped or fixed (test.skip)` |

Проверки после доработки: `node scripts/testing/check-promises.mjs .` — зелёный, 11 обещаний;
`node scripts/testing/check-promises.test.mjs` — 4/4; `python -m py_compile scripts/testing/nlp_embed_stub.py` — зелёный;
`node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` — 40/40;
YAML `ci.yml` парсится. Живой GitHub CI после пуша остаётся внешним подтверждением: локально PR-job целиком не воспроизводился.

## Ревью — DeepSeek, 2026-12-06 (ревью №44)

Работа: Devin, доработка после ревью №13. **Вердикт: принято.**

### Проверено исполнением

- `node scripts/testing/check-promises.mjs .` — 11 обещаний, зелёный.
- `node scripts/testing/check-promises.test.mjs` — 4/4.
- `python -m py_compile scripts/testing/nlp_embed_stub.py` — OK.
- `node scripts/testing/check-core-workflow-sync.mjs scripts/testing/core-checks.tsv .github/workflows/_core-checks.yml` — 40/40.
- Мутация `test.skip("P-04…")` в `frontend/tests/promises.spec.ts` → сторож красный (`P-04 … skipped or fixed (test.skip)`), после отката — зелёный.

### Блокеры ревью №13

Оба закрыты: `@promise` в PR-job (`--grep="@smoke|@promise"` + worker + `nlp_embed_stub.py`), сторож видит `test.skip`/`test.fixme`/`describe.skip` (включая runtime-формы и внешние spec).
