# Живые доказательства фронтенд-трека VERIFY-FRONTEND-1

Доказательный e2e графа на живом тест-стеке. Спек
`frontend/tests/verify/graph-evidence.spec.ts`, инварианты
`docs/verify/frontend/invariants.md`, измерения `frontend/tests/verify/measure.ts`.
Каталоги `runN/` хранят журнал, вывод проверяющего и screenshot-refs; скриншот —
приложение, вердикт стоит на измерениях в `obs`.

## Текущее состояние после run10

**run10 — текущий валидный прогон измерительной цепочки.** Он выполнен после
preflight VERIFY-ENV-1 (9/9), на чистом коммите и пересобранном образе. Все три
контроля доказаны: AC5 видит overlap ratio 1.000 именно внутри совмещённой
fixture-тройки, AC6 — упавший контраст 1.79, AC7 — вынесенный за viewport узел.
Подробный разбор — `run10/README.md`.

**run9 — отрицательный артефакт.** Он доказал экологическую слепоту старого
измерения: adaptive fog culling оставлял почти пустое множество caption probes,
поэтому контроль AC5 не мог примениться (`probes=0`). После run10 измерение
caption layout отделено от fog через пользовательский контроль `top-bar-fog`;
меньше двух probes даёт `not-checked`, а не зелёный ноль.

**run8 и раньше — история уроков, не финальное доказательство.** run8 получил
честный end-state и привязку `tests`/`build`, но измерял тестовую копию
classic-подписей вместо реальных light-style captions. run5 когда-то считался
прогоном с доказанными контролями, однако его AC5 относится к той же неверной
геометрии и больше не используется как доказательство caption-overlap.

## Воспроизведение

Тест-стенд — только изолированный `kg-test-*`; dev/personal стеки должны быть
остановлены. Перед прогоном проверяется preflight VERIFY-ENV-1. Для образов
используется канонический compose project `knowledge-graph-ai-agents`: без `-p`
сборка из worktree создаёт неиспользуемый образ `<worktree>-frontend-test`,
а живой `kg-test-frontend` остаётся старым (урок run8).

```bash
python scripts/verify/preflight.py --out <run-dir>/preflight \
  --contour synthetic --expect-skip-auth true

docker compose -p knowledge-graph-ai-agents -f docker-compose.test.yml \
  build frontend-test backend-test worker-test graph-service-test && \
docker compose -p knowledge-graph-ai-agents -f docker-compose.test.yml up -d

cd frontend
VERIFY_RUN_FILE=<run-dir>/run.jsonl BACKEND_URL=http://127.0.0.1:18083 \
  FRONTEND_URL=http://127.0.0.1:3002 \
  npx playwright test tests/verify/graph-evidence.spec.ts --project=chromium-skip-auth
python ../scripts/verify/check-run.py ../docs/verify/frontend/invariants.md \
  <run-dir>/run.jsonl --out <run-dir>/check-run.txt
```

`<run-dir>` должен быть вне репозитория до завершения прогона: иначе
`testsCommitFromGit` честно получает `+wt`, и журнал не является доказательством
закоммиченных тестов. После проверки артефакты копируются в `runN/` отдельным
коммитом.

## Что доказано run10

- **FE-1-AC5-I1 — доказано: подтверждено.** Контроль совмещает три реально
  captioned fixture-узла. Именно три, потому что light renderer законно разводит
  две подписи вправо/влево; третья обязана либо перекрыть одну из них, либо быть
  подавленной collision suppression. В run10 до мутации overlap внутри группы 0,
  после — hit `alpha+beta`, ratio 1.000.
- **FE-1-AC6-I1 — доказано: подтверждено.** DOM-мутация ключевого контрола
  уронила контраст до 1.79 при норме 4.5.
- **FE-1-AC7-I1 — доказано: подтверждено.** Намеренно вынесенный узел дал
  `fits=false`, overflow R6273.
- **AC2/AC8 — прямые refuted наблюдения.** AC8 повторно измеряет FB-53;
  AC2 показывает suppression части top-N hub captions и зарегистрировано как
  FB-55. Полный уровень всё равно переводит их в «не доказано» из-за одного
  UI-окна — это граница трека, а не отмена самих измерений.
- **A11y comparator проверен живьём.** `run10/a11y-check.json`: текущий scan
  сравнен с baseline по точным triples `(page, rule, target)` на
  `home-graph`/`auth-login`; новых serious/critical нет, missing pages 0.

## Честные границы доказательства

- `check-run.py` на полном уровне даёт прямым случаям «не доказано» структурно:
  измерения однооконные (UI), нет пары писателей «исход+журнал», канарейки и
  парного прогона в другом порядке. Композиция фронтенд-окон с вторым
  независимым наблюдением — работа RELEASE-TEST-2; здесь доказана сама
  измерительная цепочка и её чувствительность.
- Раскладка недетерминирована между прогонами (d3-force): сравнение возможно по
  вердиктам в end-state, не по точным координатам/overflow.
- Образ frontend-test — собранный билд: правки observational hooks требуют
  пересборки образа, иначе спек упрётся в отсутствие probes или таймаут
  готовности.
- Спек исполняется только в доказательном контексте (`VERIFY_RUN_FILE`) и сам
  пропускается в обычных e2e-сьютах.

## Уроки инструмента, пойманные живьём

1. **run1: измерение ушло до готовности страницы.** Скриншоты показывали
   сплэш-экран: крюк `__graphCanvas` и узлы существуют задолго до раскладки.
   Сплэш — косметический setTimeout без семантики готовности.
2. **run2: контроль контраста refuted при применённой мутации.** `querySelector`
   с запятыми выбирает первый элемент в DOM-порядке, а не первый в списке —
   мутация ушла мимо измеряемого элемента. CSS-transition на color дополнительно
   требует poll до стабильного computed ratio.
3. **run3→run4: вердикт AC1 перевернулся на неизменном коде.** Прокси-готовность
   не различает «до refit» и «после refit». Лечение — физические probes
   жизненного цикла (`isStable/isRevealing`, alpha/reveal) плюс неподвижность
   позиций; это наблюдательная добавка к существовавшему debug hook.
4. **run6/run7: данные продолжали меняться после создания фикстуры.**
   NLP/gamma/weight-update приходили delta-обновлениями и перегревали симуляцию
   после graphStable. End-state теперь начинается только после наблюдаемой тишины
   версии graph-service.
5. **run8: тестовая копия геометрии меряла не тот renderer.** Продукт рисует
   light-style captions, поэтому probes должны исходить из самого renderer'а.
6. **run9: fog — независимый culling, а не часть caption layout.** Его нельзя
   учитывать как отсутствие кандидатов: измерение выполняется при fog=off через
   пользовательский контроль.
7. **run10: двух узлов недостаточно для контроля overlap.** Light renderer имеет
   двусторонний placement; контроль совмещает тройку, а cache invalidation после
   browser-side мутации выполняется явным сдвигом transform на 1px.

## Найденное о продукте (зарегистрировано в DEFECT-BACKLOG-1)

- **FB-49** (высокая): pin-схлопывание technical-узлов в точку (60,60) — стек
  нечитаем и некликабелен.
- **FB-50** (низкая): a11y baseline — document-title serious на обеих страницах,
  nested-interactive и ещё 3 правила на home-graph; старые нарушения не гейт.
- **FB-53** (низкая): hit-target `.legend-header` 219.0×19.5 CSS px при норме
  WCAG 2.5.8 минимум 24×24; воспроизведено в run9 и run10.
- **FB-55** (низкая, с вопросом нормы): collision suppression скрывает часть
  top-N hub captions при fog=off — либо selection обязан учитывать пространственную
  плотность, либо suppression нужно явно признать допустимым в AC2.
