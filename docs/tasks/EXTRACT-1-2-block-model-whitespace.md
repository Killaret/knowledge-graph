# EXTRACT-1.2. Блок-модель извлечения и границы пробелов (FB-43)

**Автор:** DeepSeek
**Исполнитель:** Devin
**Ревьюер:** DeepSeek — результат
**Дата:** 2026-12-28
**Основание:** решение владельца 147 (EXTRACT-1.2 — до 1.0); дизайн
[`EXTRACT-1-1-mechanism-design.md`](EXTRACT-1-1-mechanism-design.md), §5 (M1);
ревью №80 [`EXTRACT-1-review-findings.md`](EXTRACT-1-review-findings.md).
**Связи:** FB-43 в [`DEFECT-BACKLOG-1-found-defects-and-risks.md`](DEFECT-BACKLOG-1-found-defects-and-risks.md);
[`URL-HEADING-1-heading-extraction.md`](URL-HEADING-1-heading-extraction.md);
EXTRACT-1.3–1.5 — после 1.0.

## Проблема

Конвертер HTML→Markdown на этапе A теряет границы между inline-элементами и
превращает inline-содержимое в отдельные блоки:

- на курсовой странице Coursera (`8325a1cc`, текущая страница воспроизводит оба
  случая) `extractPage` даёт `9 videos8 readings1 assignment2 peer reviews` —
  склейку соседних span-элементов;
- тот же виджет даёт `Instructor ratings`, `(`, `230 ratings`, `)` отдельными
  блоками (shredding), хотя визуально это одна карточка;
- ранее в корпусе встречались `ДяченкоАвтор` / `Юлия ГавриленкоРедактор` (englex)
  и `tolook` / `inManning's` (manning, каталог волны 1, №33).

Причина в коде: `buildSections` (`backend/internal/infrastructure/web/page_extract.go:291-368`)
вызывает `pushBlock` на каждый `TextNode` при обходе generic-контейнеров, а
`renderInline` (`:378-410`) конкатенирует текст соседних inline-узлов без
разделителя. `extractText` в `import_fetcher.go:271-280` делает то же самое для
заголовков и кода.

Без блочной модели детекторы M2–M4 из EXTRACT-1.3 не могут считать признаки
per-блок: виджет рассыпан на строки-осколки, а «текстовые блоки» сейчас — это
каждый текстовый узел. Поэтому 1.2 идёт до 1.3 (дизайн §5–7).

## Цель

Ввести блочную модель рендера этапа A (M1) и починить оба поддефекта FB-43:
границы пробелов между inline-элементами и сборку inline-последовательностей в
цельные блоки. Шумовые решений в этой задаче не меняются: это чистый формат
сохраняемого контента.

## Границы

В работе:

- `backend/internal/infrastructure/web/page_extract.go` — модель блоков и
  inline-рендер; при необходимости — `import_fetcher.go` (общие текстовые
  хелперы);
- тесты `backend/internal/infrastructure/web/page_extract_test.go` и новые
  HTML-фикстуры в `testdata/`;
- документация извлечения и запись FB-43.

Вне работы (не делать):

- M2–M5 и любые правила шумовой классификации/вычитания (EXTRACT-1.3+):
  детекторы chrome, доменная статистика, время-зависимый хром, дубль-H1 как
  правило M2;
- перезабор корпуса и пересчёт производных (EXTRACT-1.4), операции с Personal;
- A1 (выбор контейнера), A2 (`dropNoise`), A4 (бюджет 20 000), A5 (заголовок);
- `BuildContent`, шапка `## [title](url)` и `source_url` (FB-44);
- NLP, embeddings, keywords, gamma, фронтенд.

## Требования

### R1. Блочная модель

- Обход контейнера формирует последовательность блоков, а не вызывает `pushBlock`
  на каждый текстовый узел. Единица рендера — блок: paragraph, heading, list,
  code, table, blockquote и inline-кластер (widget-cluster) для inline-only
  содержимого.
- Если у блочного элемента нет блочных потомков (только текст и inline-элементы
  вроде `span`, `a`, `strong`, `em`, `code`), весь его inline-контент собирается
  в один блок. Generic-обёртки (`div`, `section`, `span` без шумовых классов) с
  inline-only содержимым — тот же путь.
- Соседние inline-only фрагменты внутри одной generic-обёртки (например
  `div` с двумя `div`/`span`, в которых только inline-содержимое) собираются в
  один widget-кластер. Через настоящие блочные элементы (`p`, `ul`/`ol`, `pre`,
  `table`, `blockquote`, `h1`–`h6`) склейка не идёт: они остаются отдельными
  блоками.
- Семантика существующих элементов сохраняется: списки, code fences, таблицы
  (≤6 колонок и fallback >6), blockquote, заголовки и outline рендерятся как
  раньше. Заголовки/подзаголовки не попадают в текстовый inline-кластер.
- Пустые блоки не создаются; порядок текста сохраняется. Widget-кластер в 1.2 —
  только структура; «это шум» решает M2–M4 в 1.3, здесь ничего не удаляется по
  смыслу.

### R2. Границы пробелов

- На границе соседних inline-фрагментов без пробела в исходнике вставляется ровно
  один U+0020, если иначе склеились бы слова/числа или если следующий фрагмент
  открывает пунктуационную группу после слова. Примеры обязательны в тестах:
  - `<p><span>9 videos</span><span>8 readings</span><span>1 assignment</span><span>2 peer reviews</span></p>`
    → `9 videos 8 readings 1 assignment 2 peer reviews`;
  - `<p><span>Ирина Дяченко</span><span>Автор</span></p>` →
    `Ирина Дяченко Автор`;
  - `<p><span>Instructor ratings</span><span>(</span><span>230 ratings</span><span>)</span></p>`
    → `Instructor ratings (230 ratings)` (без склейки и без пробелов внутри
    скобок);
  - `Instructor ratings` и `(230 ratings)` из блока курсовой карточки после
    `dropNoise` → один блок `Instructor ratings (230 ratings)`.
- Пробел не вставляется перед закрывающей пунктуацией (`, . ) ]`) и после
  открывающей (`( [`), не дублируется существующий пробел, не меняет
  `pre`/`code` (ни в блоках кода, ни в inline-коде), не разрывает слово вокруг
  форматирующего тега (`un<strong>believ</strong>able` → `un**believ**able`).
  Правило проверяется матрицей границ: слова, числа, пунктуация, вложенные
  `span`/`strong`/`em`/`a`/`code`, существующие пробелы и переводы строк.
- `cleanText`/`cleanMarkdown` по-прежнему схлопывают пробелы; результат блока не
  содержит двойных пробелов и пустых строк внутри блока.

### R3. Сохранение содержимого и поведения

- На 18 не-404 golden-снимках (`testdata/urlheading`, `TestGoldenURLHeading`)
  `Title`, `Outline`, `TitleCandidates`, `NoiseDropped` и `SectionsDropped`
  остаются прежними, а последовательность не-пробельных рун в `Text` — той же,
  что до изменения. Меняются только пробелы и границы блоков; ни один знак
  содержания не теряется и не добавляется.
- Существующие unit-тесты этапа A остаются зелёными без изменения ожиданий; если
  тест закреплял старую склейку/осколки, это явно отмечается в отчёте с
  обоснованием.
- Массовой перезабор/перезаписи заметок нет: изменение вступает в силу только на
  новых извлечениях (и на следующем перезаборе по EXTRACT-1.4).

## Тесты и доказательства

1. Unit-тесты границ пробелов (R2) и блочной сборки (R1), включая оба инстанса
   Coursera, englex/manning-примеры и контрпримеры «не разрывать слово».
2. HTML-фикстуры под `backend/internal/infrastructure/web/testdata/` минимум для
   двух сценариев FB-43: inline-склейка и shredded-widget-кластер. Фикстура
   может быть минимальным репрезентативным фрагментом реальной разметки с
   комментарием-происхождением; полные страницы не нужны.
3. Сохранить `TestGoldenURLHeading`; добавить проверку инварианта R3 (после
   изменения — тот же не-пробельный текст/заголовки/outline/счётчики на golden).
4. Мутации на реальном пути (записать результаты и восстановить файл):
   - отключить вставку разделителя на inline-границе → тест склейки красный;
   - отключить сборку inline-only блока/кластера → тест shredding красный;
   - вернуть оба — тест зелёный.
5. Команды: `go test ./internal/infrastructure/web/... ./internal/application/import/...`
   и полный `go test ./...` в `backend`; `go vet` затронутых пакетов; `gofmt`
   без diff. Полный `check-all` — только по запросу (решение 121).
6. Отчёт в конце постановки: состав фикстур, результаты тестов, мутации, diff
   golden-инварианта; список изменённых файлов. Если diff показал изменение
   не-пробельных рун — это блокер, а не допустимая правка ожиданий.

## Документация

- Обновить описание конвертации этапа A в
  [`URL-HEADING-1-heading-extraction.md`](URL-HEADING-1-heading-extraction.md)
  (правила inline-границ и widget-кластера) — без дублирования общей нормы.
- В [`DEFECT-BACKLOG-1-found-defects-and-risks.md`](DEFECT-BACKLOG-1-found-defects-and-risks.md)
  перевести FB-43 в состояние по итогу (закрыто/частично, ссылка на постановку и
  отчёт), отметить, что M2–M4 остаются в EXTRACT-1.3.
- Если изменилась договорённость о слоях/контракте — обновить
  `docs/architecture/ARCHITECTURE_SUMMARY.md`; иначе не трогать.

## Приёмка

- [ ] R1: inline-only контейнеры дают один блок, widget-кластер собирается,
      блочные элементы не склеиваются, порядок и семантика сохранены.
- [ ] R2: известные склейки исправлены, пунктуация/код/слова не сломаны, матрица
      границ покрыта тестами.
- [ ] R3: golden-инвариант выполнен (не-пробельные руны, title, outline,
      NoiseDropped, SectionsDropped), существующие тесты зелёные.
- [ ] Добавлены фикстуры и тесты; мутации красные, восстановление зелёное.
- [ ] Отчёт и документация обновлены; код готов к ревью DeepSeek.

## Итог (заполняет исполнитель)

**Статус:** реализовано Devin 2026-12-28 и подготовлено к ревью DeepSeek. Шумовые правила A2,
выбор контейнера A1, заголовочное правило A5, `BuildContent` и поведение существующих заметок
не менялись; новая модель действует только на новых извлечениях и будущем перезаборе EXTRACT-1.4.

### Что реализовано

- **R1.** `buildSections` больше не делает блок из каждого `TextNode`: введены типы блоков
  `paragraph`, `list`, `code`, `table`, `quote`, `widget-cluster`. Inline-only поток накапливается
  во фрагментах и сбрасывается одним widget-cluster перед заголовком или настоящим блочным
  элементом. Generic-обёртка без блочных потомков рендерится как один inline-кластер; если внутри
  есть `p`, список, `pre`, таблица, `blockquote` или заголовок на любой глубине, обход раскрывает
  обёртку и не склеивает текст через такую границу.
- **R2.** Inline-рендер собирает фрагменты с метаданными первого/последнего видимого символа,
  whitespace на краях и вида фрагмента (текст/прозрачная обёртка/форматирование/code). На границе
  вставляется ровно один U+0020 только по матрице: слово/число ↔ слово/число, слово перед `(`/`[`,
  после `,`/`.`/`)`/`]` перед словом. Не вставляется перед закрывающей и после открывающей
  пунктуацией, при существующем whitespace, внутри слова, разорванного `strong`/`em`/inline `code`.
  Отдельно найден и закрыт числовой край: `1` + `.`/`,` + `5` остаётся `1.5`/`1,5`, а не `1. 5`.
- **Код и whitespace.** Содержимое inline `code` берётся через `extractText` без нормализации;
  code-aware cleaner не схлопывает пробелы/переводы строк между обратными кавычками. Blockquote
  сохраняет внутренние переводы строк и получает `> ` на каждой строке.
- **R3/A4.** Для golden-инварианта сохранена pre-M1 цена обрезки: каждый блок несёт
  `legacyUnits`, а widget-cluster тарифицируется по тем атомарным текстовым единицам, которые
  существовали до M1. Если кластер входит в бюджет целиком, эмитится собранный текст; если частично —
  только pre-M1 хвост, поэтому 20k-бюджет не получает и не теряет content runes от изменения
  фрагментации разметки.

### Фикстуры и тестовое покрытие

- `testdata/fb43/inline-glue.html` — минимальный репрезентативный фрагмент Coursera:
  `9 videos`/`8 readings`/`1 assignment`/`2 peer reviews` в соседних span.
- `testdata/fb43/widget-cluster.html` — минимальный instructor-card Coursera:
  `Instructor ratings`, `(`, `230 ratings`, `)` вложены в sibling-обёртки.
- `TestInlineWhitespaceBoundaries` — 16 кейсов: оба инстанса Coursera, englex, оба manning,
  punctuation matrix, существующий перевод строки, вложенные `span/a/strong/em/code`, слово вокруг
  форматирования, inline-code, числа и десятичные разделители.
- Блочная сборка: один и соседние widget-cluster, запрет склейки через direct/nested real blocks,
  запрет поглощения заголовка, границы внутри list/table/blockquote.
- Бюджет: `TestBudgetCutKeepsFittingWidgetClusterAssembled` и существующий
  `TestCodeFenceParityOnBudgetCut`.

### Golden-инвариант R3

`testdata/urlheading/extraction_invariant.json` снят с pre-M1 реализации в отдельном detached
worktree (код состояния `0afb5d7`; стартовый board-коммит `e069200` код не менял). Для 18 non-404
снимков зафиксированы `Title`, `TitleCandidates`, `Outline`, `NoiseDropped`, `SectionsDropped`,
число и SHA-256 последовательности не-пробельных рун `Text`.

`TestGoldenExtractionInvariant` зелёный на всех 18/18: diff не-пробельного содержимого нулевой,
метаданные не изменились. Ожидания существующих unit-тестов этапа A не правились.

### Мутации на реальном пути

| Мутация | Результат |
|---|---|
| Отключить вставку разделителя (`needsInlineSpace` всегда `false`) | **RED**: `TestInlineWhitespaceBoundaries`, обе FB-43 фикстуры |
| Наивно отключить сборку, эмитя каждый накопленный `inlinePart` отдельно | **GREEN, мутация не засчитана**: outer generic-обёртка уже была собрана глубже, поэтому сломан не реальный уровень сборки |
| Отключить сборку детей widget-кластера в `renderWidgetInlineChildren` | **RED**: `TestInlineOnlyWidgetFormsOneCluster`, обе FB-43 фикстуры |
| Всегда вставлять пробел на inline-границе | **RED**: punctuation/code/formatting/decimal-кейсы |
| Убрать проверку закрывающей пунктуации из первого условия | **GREEN**; разбор ниже — это была мёртвая ветка, она удалена из кода |
| Нормализовать whitespace внутри inline `code` | **RED**: inline-code matrix и blockquote-code |
| Убрать decimal-context правило | **RED**: `1.5` и `1,5` превращаются в `1. 5`/`1, 5` |
| Игнорировать nested flow-block при классификации generic-обёртки | **RED**: `TestWidgetClusterDoesNotCrossNestedRealBlocks` |
| Отключить legacy budget units | **RED**: `TestGoldenExtractionInvariant` |
| Не сбрасывать inline-накопитель перед `p` | **RED**: `TestWidgetClusterDoesNotCrossRealBlocks` |

После каждой мутации файл восстанавливался; финальный контрольный прогон затронутых тестов зелёный.

### Что нашла adversarial-фаза

1. **Дефект:** десятичное число, разорванное на три inline-фрагмента, получало пробел после
   разделителя (`1. 5`). Исправлено контекстом предпоследнего видимого символа; мутация удаления
   правила красная.
2. **Дефект совместимости бюджета:** крупный widget-cluster мог целиком не войти в A4 там, где
   pre-M1 входил частично, либо частичный хвост shredding'ом возвращался в вывод. Исправлено
   `legacyUnits`; мутация их отключения красная на golden.
3. **Дефект:** форматирующий тег внутри widget-cluster мог разорвать слово вставкой пробела.
   Исправлено типами фрагментов; матрица `un<strong>believ</strong>able` зелёная.
4. **Дефект:** whitespace внутри inline `code` в blockquote схлопывался, а многострочная цитата
   теряла префиксы `> `. Исправлено code-aware cleaner с режимом строк; мутация нормализации
   красная.
5. **Мёртвый код:** зелёная мутация показала, что отдельная проверка закрывающей пунктуации
   текущего фрагмента не влияет на результат — такая пунктуация никогда не проходит позитивные
   ветви вставки. Проверка удалена; поведение осталось закреплено punctuation matrix.
6. **Граница спецификации:** попытка переклассифицировать direct generic `<code>` из legacy
   block-path в inline-path изменила non-whitespace markdown-руны golden 05 (5202→5196) и 10
   (10937→10859). По R3 это блокер, поэтому legacy-классификация сохранена.

### Границы, которые важно проверить ревьюером

- `headingText`/`extractText` для заголовков сознательно не изменён: R3 требует byte-for-byte тот же
  `Outline`, а golden 03/19 уже содержат составные заголовки. Любая вставка пробела там изменит
  outline и нарушит R3. Если whitespace внутри заголовков тоже нужно чинить, постановке нужно
  явное исключение из R3 или отдельное решение.
- `<code>` внутри семантических `p`/list/table/blockquote теперь участвует в inline-границах и
  сохраняет внутренний whitespace. Direct generic `<code>` остаётся legacy block-code, потому что
  иная трактовка ломает строгий R3 (см. выше). Это столкновение родительского упоминания `code` в
  R1 с инвариантом R3; выбран R3 как явный блокер постановки.

### Проверки

В `backend`:

- `go test ./internal/infrastructure/web/... ./internal/application/import/...` — PASS;
- `go test ./...` — PASS, exit 0;
- `go vet ./internal/infrastructure/web/... ./internal/application/import/...` — PASS;
- `gofmt -l internal/infrastructure/web/page_extract.go internal/infrastructure/web/page_extract_test.go` — пусто.

Полный `check-all` не запускался: постановка разрешает его только по запросу (решение 121).

### Изменённые файлы

- `backend/internal/infrastructure/web/page_extract.go`
- `backend/internal/infrastructure/web/page_extract_test.go`
- `backend/internal/infrastructure/web/testdata/fb43/inline-glue.html`
- `backend/internal/infrastructure/web/testdata/fb43/widget-cluster.html`
- `backend/internal/infrastructure/web/testdata/urlheading/extraction_invariant.json`
- `docs/tasks/URL-HEADING-1-heading-extraction.md`
- `docs/tasks/DEFECT-BACKLOG-1-found-defects-and-risks.md`
- `docs/tasks/EXTRACT-1-2-block-model-whitespace.md`
