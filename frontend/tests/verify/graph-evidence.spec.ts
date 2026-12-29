/**
 * Доказательный e2e фронтенд-трека VERIFY-FRONTEND-1: измеримые инварианты графа
 * на живом тест-стеке. Исполняется только в доказательном контексте — при
 * установленном VERIFY_RUN_FILE; в обычных e2e-сьютах пропускается сам, не требуя
 * исключений в конфиге.
 *
 * Дисциплина по ревью №84:
 *  - измерение в obs, скриншот/трейс — приложение в ref; ни одно «подтверждено»
 *    не стоит на одном изображении;
 *  - ожидание только через pollUntil/pollTrue — попытки видны в журнале,
 *    таймерных пауз нет;
 *  - контрольные поломки — мутации живого состояния рендера (симуляция, DOM),
 *    а не правки production-кода; крюк window.__graphCanvas существовал до задачи.
 *
 * Прогон:
 *   cd frontend && VERIFY_RUN_FILE=<run-dir>/run.jsonl BACKEND_URL=http://127.0.0.1:18083 \
 *     FRONTEND_URL=http://127.0.0.1:3002 npx playwright test tests/verify/graph-evidence.spec.ts \
 *     --project=chromium-skip-auth
 */
import { test, type APIRequestContext } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { RunLog, CaseBuilder, testsCommitFromGit } from "./runlog";
import { pollUntil } from "./poll";
import {
  assessLabelOverlap,
  assessViewportFit,
  canvasPixelStats,
  collectLabelBoxes,
  collectNodeScreenPositions,
  findNonOverlappingCaptionSet,
  measureElementContrast,
  measureHitTargets,
  scanUndefinedTexts,
} from "./measure";
import { createNote, createLink, deleteNote, getBackendUrl } from "../helpers/testData";
import { setupSkipAuth } from "../helpers/testUtils";

/** BASE_NODE_RADIUS из graph-constants — радиус типичного тела 1.0×16; типы 0.9/1.5
 *  меняют font size в пределах cap 14, порог перекрытия 0.25 поглощает разницу. */
const BASE_RADIUS_SIM = 16;

interface Fixture {
  noteIds: string[];
  count: number;
}

function sha256(s: string): string {
  return crypto.createHash("sha256").update(s, "utf8").digest("hex").slice(0, 16);
}

/** Реестр инвариантов из канонического файла — hash связывает журнал с текстом нормы. */
function loadRegistry(): { title: string; id: string; hash: string }[] {
  const here = path.dirname(fileURLToPath(import.meta.url));
  const file = path.resolve(here, "../../../docs/verify/frontend/invariants.md");
  const text = fs.readFileSync(file, "utf-8");
  const entries: { title: string; id: string; hash: string }[] = [];
  for (const line of text.split("\n")) {
    const m = line.match(/^-\s+\*\*(FE-1-AC\d+-I\d+)\.\*\*\s+(.*)$/);
    if (m) entries.push({ id: m[1], title: m[2].slice(0, 80), hash: sha256(line.trim()) });
  }
  if (entries.length === 0) throw new Error(`инварианты не найдены в ${file} — реестр пуст`);
  return entries;
}

function repoRoot(): string {
  const here = path.dirname(fileURLToPath(import.meta.url));
  return path.resolve(here, "../../..");
}

/** Сборка, которая реально отвечает на 3002: content-addressed image id контейнера. */
function frontendBuildId(): string {
  if (process.env.BUILD_ID) return process.env.BUILD_ID;
  try {
    const image = execFileSync(
      "docker",
      ["inspect", "kg-test-frontend", "--format", "{{.Image}}"],
      {
        encoding: "utf8",
      }
    ).trim();
    if (!image) throw new Error("empty image id");
    return `kg-test-frontend@${image}`;
  } catch (e) {
    throw new Error(
      `BUILD_ID не задан, а image kg-test-frontend не читается — воспроизводимая сборка неизвестна: ${(e as Error).message}`,
      { cause: e }
    );
  }
}

function runDir(): string {
  const f = process.env.VERIFY_RUN_FILE;
  if (!f)
    throw new Error("VERIFY_RUN_FILE не задан — спек исполняется только в доказательном контексте");
  return path.dirname(f);
}

async function shot(page: import("@playwright/test").Page, name: string): Promise<string> {
  const file = path.join(runDir(), name);
  await page.screenshot({ path: file, fullPage: false });
  return path.basename(file);
}

function graphServiceUrl(): string {
  return process.env.GRAPH_SERVICE_URL || "http://127.0.0.1:29091";
}

/** Версия данных графа из graph-service. nocache=1 обязателен: ожидание мерит
 * источник в PostgreSQL, а не прогретый layout-cache. Hash включает id/заголовки/
 * типы узлов и id/концы/тип/вес/provenance связей — те самые поля, которые фоновые
 * gamma/weight-update задачи меняют после создания фикстуры. */
async function graphDataKey(request: APIRequestContext): Promise<string> {
  const response = await request.get(`${graphServiceUrl()}/api/v1/graph/full?nocache=1`, {
    timeout: 10_000,
  });
  if (!response.ok()) {
    throw new Error(`graph-service full graph для ожидания данных: HTTP ${response.status()}`);
  }
  const body = await response.json();
  const hash = body?.meta?.hash;
  const nodes = body?.data?.nodes;
  const links = body?.data?.links;
  if (!hash || !Array.isArray(nodes) || !Array.isArray(links)) {
    throw new Error("graph-service full graph без meta.hash/data — ожидание данных не измерено");
  }
  return `${hash}:${nodes.length}:${links.length}`;
}

/** Конец фоновых изменений фикстуры — наблюдаемая тишина версии данных, а не
 * фиксированная пауза. Окно 5с закрывает межзадачные интервалы gamma/weight-update,
 * увиденные на живом worker'е; если запись придёт хотя бы раз, окно начинается заново. */
async function waitGraphDataQuiescent(request: APIRequestContext) {
  let lastKey = "";
  let unchangedSince = 0;
  const quietMs = 5_000;
  const quiet = await pollUntil(
    async () => {
      const key = await graphDataKey(request);
      const now = Date.now();
      if (key !== lastKey) {
        lastKey = key;
        unchangedSince = now;
        return null;
      }
      return now - unchangedSince >= quietMs ? key : null;
    },
    { timeoutMs: 90_000, intervalMs: 500 }
  );
  if (!quiet.ok) {
    throw new Error("данные графа не замерли на 5с за 90с — end-state измерение не начато");
  }
  return quiet;
}

test.describe("VERIFY-FRONTEND-1 graph evidence", () => {
  test.skip(!process.env.VERIFY_RUN_FILE, "доказательный контекст: нужен VERIFY_RUN_FILE");
  test.describe.configure({ mode: "serial" });

  let log: RunLog;
  const fixture: Fixture = { noteIds: [], count: 0 };
  let fixtureDataKey = "";
  let setupAttempts = 0;

  test.beforeAll(async ({ request }) => {
    const registry = loadRegistry();
    log = RunLog.openFromEnv({
      run: "verify-frontend-1",
      tests: testsCommitFromGit(repoRoot()),
      build: frontendBuildId(),
      order: registry.map((r) => r.id),
      registry,
      skill: "2",
      changes: [
        {
          title: "VERIFY-FRONTEND-1 review93",
          why: "hit-target инвариант, a11y comparator и воспроизводимые tests/build после ревью №93",
        },
        {
          title: "VERIFY-FRONTEND-1 readiness",
          why: "тишина версии данных и физическое состояние d3 после негативных run6/run7",
        },
        {
          title: "VERIFY-FRONTEND-1 caption-probes",
          why: "run8 показал, что копия classic-геометрии меряет не те подписи; контроль AC5 обязан видеть именно совмещённую пару",
        },
        {
          title: "VERIFY-FRONTEND-1 fog-independent captions",
          why: "run9 доказал 0 probes при включённом fog и 6 после пользовательского отключения; измерение caption layout отделяется от независимого culling",
        },
        {
          title: "VERIFY-FRONTEND-1 ac5-triple-control",
          why: "двусторонний placement light renderer'а делает пару недостаточной: живой diagnostic показал right/left/skipped и overlap hit=1 только для совмещённой тройки",
        },
        {
          title: "VERIFY-FRONTEND-1 fog-before-count",
          why: "run10 обязан показывать не только post-toggle состояние, но и был ли pre-toggle кадр слепым, чтобы run9 сопоставлялся с новым журналом без ручной догадки",
        },
      ],
      extra: {
        contour: "synthetic",
        frontend_url: process.env.FRONTEND_URL || "http://127.0.0.1:3002",
        backend_url: getBackendUrl(),
      },
    });

    // Контролируемая фикстура: 8 узлов с разной длиной заголовков и связями.
    // После добавления фикстуры тест-граф больше SMALL_GRAPH_ALL_LABELS=20,
    // поэтому selective labels не обязан подписывать все fixture-узлы. Если они
    // остаются вне top-N, контроль AC5 честно уходит на любые реально captioned
    // candidates, а не делает вид, что fixture-подписи существуют.
    const titles = [
      "verify-fe1-alpha",
      "verify-fe1-beta-long-title-truncated",
      "verify-fe1-gamma",
      "verify-fe1-delta-medium-len",
      "verify-fe1-epsilon",
      "verify-fe1-zeta",
      "verify-fe1-eta",
      "verify-fe1-theta-longer-one",
    ];
    for (const title of titles) {
      const r = await createNote(request, { title, content: `content of ${title}`, type: "star" });
      const id = r.data.id;
      fixture.noteIds.push(id);
      await request.post(`${getBackendUrl()}/api/v1/notes/${id}/publish`);
    }
    for (let i = 1; i < fixture.noteIds.length; i++) {
      await createLink(request, fixture.noteIds[0], fixture.noteIds[i], 0.5, "related");
    }
    fixture.count = titles.length;

    // Создание заметок запускает NLP/gamma/weight-update цепочку worker'а. Она
    // приходит в живую страницу delta-обновлениями и перегревает симуляцию уже после
    // graphStable — run6 показал, что позиции в таком состоянии движутся десятки
    // секунд, хотя lifecycle-сигнал уже true. Поэтому end-state начинается с
    // наблюдаемой тишины версии данных, а браузер открывается только после неё.
    const quiet = await waitGraphDataQuiescent(request);
    fixtureDataKey = quiet.value ?? "";
    setupAttempts = quiet.attempts;
  });

  test.afterAll(async ({ request }) => {
    try {
      if (log) log.close();
    } finally {
      for (const id of fixture.noteIds) {
        try {
          await deleteNote(request, id);
        } catch {
          // очистка лучшим усилием — журнал уже закрыт, находки в нём
        }
      }
    }
  });

  async function openGraph(
    page: import("@playwright/test").Page,
    request: APIRequestContext
  ): Promise<{ attempts: number; fog: string }> {
    await setupSkipAuth(page);
    await page.goto("/");
    // готовность — не таймер сплэша и не наличие узлов: сначала фикстура должна
    // появиться в живом canvas, затем жизненный цикл раскладки обязан завершиться.
    const present = await pollUntil(
      async () => {
        return page.evaluate((min: number) => {
          const hook = (
            window as unknown as {
              __graphCanvas?: { getSimulationNodes: () => { title?: string }[] };
            }
          ).__graphCanvas;
          if (!hook) return null;
          const ours = (hook.getSimulationNodes() || []).filter((n) =>
            (n.title || "").startsWith("verify-fe1-")
          ).length;
          return ours >= min ? ours : null;
        }, fixture.count);
      },
      { timeoutMs: 30_000, intervalMs: 400 }
    );
    if (!present.ok)
      throw new Error(`фикстура не появилась в графе: ${fixture.count} узлов за 30с`);

    // Готовность — физическое состояние раскладки, а не один внутренний callback.
    // graphStable выставляется только fade-анимацией; run7 показал, что опираться на
    // него как на единственный gate нельзя. Измерению нужно другое: d3-таймер либо
    // остановлен, либо остыл до alphaMin, reveal завершён, сплэш ушёл. После этого
    // ниже ещё проверяются сами позиции и transform.
    const probes = await page.evaluate(() => {
      const hook = (
        window as unknown as {
          __graphCanvas?: {
            isRevealing?: () => boolean;
            isSimulationRunning?: () => boolean;
            simulationAlpha?: () => number;
          };
        }
      ).__graphCanvas;
      return {
        hook: !!hook,
        revealing: !!hook?.isRevealing,
        running: !!hook?.isSimulationRunning,
        alpha: !!hook?.simulationAlpha,
      };
    });
    if (!probes.hook || !probes.revealing || !probes.running || !probes.alpha) {
      throw new Error(
        "собранный frontend не содержит physical readiness probes — пересоберите kg-test-frontend"
      );
    }
    const physics = await pollUntil(
      async () => {
        return page.evaluate(() => {
          if (document.querySelector(".splash-screen")) return null;
          const hook = (
            window as unknown as {
              __graphCanvas?: {
                isRevealing?: () => boolean;
                isSimulationRunning?: () => boolean;
                simulationAlpha?: () => number;
              };
            }
          ).__graphCanvas;
          if (!hook || !hook.isRevealing || !hook.isSimulationRunning || !hook.simulationAlpha) {
            return null;
          }
          // d3 не обнуляет isRunning на естественном событии end, поэтому условие
          // раздельное: ручная/начальная остановка — isRunning=false, естественная —
          // alpha не выше alphaMin (0.001 у d3-force по умолчанию).
          const cooled = hook.simulationAlpha() <= 0.0015;
          return !hook.isRevealing() && (!hook.isSimulationRunning() || cooled) ? true : null;
        });
      },
      { timeoutMs: 60_000, intervalMs: 400 }
    );
    if (!physics.ok)
      throw new Error("симуляция не остановилась и не остыла за 60с — end-state не наступил");

    // Пояс поверх сигнала: позиции и transform не меняются непрерывно 1.6с —
    // страховка от гонки «stable выставлен в том же кадре, что и последний refit».
    // Округление до целых px соответствует точности самих DOM/pixel-измерений.
    let prevKey = "";
    let unchangedSince = 0;
    const settled = await pollUntil(
      async () => {
        const snap = await page.evaluate(() => {
          const hook = (
            window as unknown as {
              __graphCanvas?: {
                getSimulationNodes: () => { x?: number; y?: number }[];
                transform: { x: number; y: number; k: number };
              };
            }
          ).__graphCanvas;
          if (!hook) return null;
          const nodes = hook.getSimulationNodes() || [];
          if (nodes.length === 0) return null;
          const pos = nodes.map((n) => `${Math.round(n.x ?? 0)},${Math.round(n.y ?? 0)}`).join("|");
          const tr = hook.transform;
          return `${pos}#${tr.x.toFixed(1)},${tr.y.toFixed(1)},${tr.k.toFixed(3)}`;
        });
        if (!snap) {
          prevKey = "";
          unchangedSince = 0;
          return null;
        }
        const now = Date.now();
        if (snap !== prevKey) {
          prevKey = snap;
          unchangedSince = now;
          return null;
        }
        return now - unchangedSince >= 1_600 ? true : null;
      },
      { timeoutMs: 20_000, intervalMs: 400 }
    );
    if (!settled.ok)
      throw new Error("позиции графа не замерли после graphStable — состояние гонки");

    // Fog — независимый механизм visibility culling, а не часть caption layout.
    // run9 показал на живом стенде: при включённом fog renderer отдаёт 0 probes,
    // после отключения пользовательским контролом — probes всех шести узлов
    // диагностической страницы. Поэтому caption-измерение проводится при fog=off;
    // само отключение делается только пользовательским top-bar control, не hook'ом.
    let fogNote = "control-missing";
    let fogAttempts = 0;
    const fogButton = page.getByTestId("top-bar-fog");
    if ((await fogButton.count()) > 0) {
      const pressed = await fogButton.getAttribute("aria-pressed");
      const beforeCaptionCount = (await collectLabelBoxes(page))?.length ?? -1;
      if (pressed === "true") {
        await fogButton.click();
        fogNote = `off-by-control(before=${beforeCaptionCount})`;
      } else {
        fogNote =
          pressed === "false"
            ? `already-off(before=${beforeCaptionCount})`
            : `aria-pressed=${pressed}(before=${beforeCaptionCount})`;
      }
      // Один только count>=2 был бы гонкой: первый poll может прочитать probes
      // кадра до применения fog toggle. Требуем два одинаковых чтения подряд:
      // при idle_fps=10 это минимум один полный кадр после redraw, а если fog
      // не менял видимость, неизменная геометрия сама по себе валидна.
      let lastCaptionSignature = "";
      let stableCaptionReads = 0;
      const captionsReady = await pollUntil(
        async () => {
          const captionBoxes = await collectLabelBoxes(page);
          if (!captionBoxes || captionBoxes.length < 2) {
            lastCaptionSignature = "";
            stableCaptionReads = 0;
            return null;
          }
          const signature = captionBoxes
            .map(
              (b) =>
                `${b.id}:${b.placement}:${b.rect.x.toFixed(1)},${b.rect.y.toFixed(1)},${b.rect.w.toFixed(1)},${b.rect.h.toFixed(1)}`
            )
            .join("|");
          if (signature !== lastCaptionSignature) {
            lastCaptionSignature = signature;
            stableCaptionReads = 0;
            return null;
          }
          stableCaptionReads += 1;
          return stableCaptionReads >= 1 ? captionBoxes.length : null;
        },
        { timeoutMs: 5_000, intervalMs: 200 }
      );
      fogAttempts = captionsReady.attempts;
      fogNote += captionsReady.ok ? ` probes>=2(${captionsReady.value})` : " probes<2(timeout)";
    }

    // Последняя проверка снимка данных: тишина перед открытием не должна была быть
    // случайным межзадачным зазором. Если версия ушла после неё, измерять нельзя.
    // Она стоит после fog-настройки, чтобы учитывать и это окно времени.
    const afterKey = await graphDataKey(request);
    if (afterKey !== fixtureDataKey) {
      throw new Error(
        `данные графа изменились после quiescence: ${fixtureDataKey} -> ${afterKey}; end-state не доказан`
      );
    }
    return {
      attempts:
        setupAttempts + present.attempts + physics.attempts + settled.attempts + fogAttempts,
      fog: fogNote,
    };
  }

  test("FE-1-AC1-I1 viewport fit + FE-1-AC2-I1 overlap + FE-1-AC3-I1 contrast + FE-1-AC4-I1 рендер", async ({
    page,
    request,
  }) => {
    const opened = await openGraph(page, request);
    const attempts = opened.attempts;
    const fogSetup = opened.fog;

    // --- AC1: вписывание в viewport
    const fit = await collectNodeScreenPositions(page, BASE_RADIUS_SIM);
    const c1 = new CaseBuilder(log, "FE-1-AC1-I1");
    if (!fit) {
      c1.obs("UI", "крюк измерения недоступен — вписывание не измерено")
        .expect("fits=true")
        .attempts(attempts)
        .finish(
          "прямой",
          "not-checked",
          "window.__graphCanvas отсутствует — страница не в состоянии измерения"
        );
    } else {
      const a = assessViewportFit(fit.nodes, fit.viewport.w, fit.viewport.h);
      const kNow = fit.nodes.length ? fit.nodes[0].r / BASE_RADIUS_SIM : 0;
      const shotFile = await shot(page, "fe1-ac1-fit.png");
      c1.obs(
        "UI",
        `fits=${a.fits} узлов=${a.nodeCount} k=${kNow.toFixed(3)} viewport=${Math.round(fit.viewport.w)}x${Math.round(fit.viewport.h)} ` +
          `overflow L${a.overflowPx.left.toFixed(0)} R${a.overflowPx.right.toFixed(0)} T${a.overflowPx.top.toFixed(0)} B${a.overflowPx.bottom.toFixed(0)}`
      )
        .expect("fits=true")
        .ref("screenshot", "", shotFile)
        .attempts(attempts)
        .finish("прямой", a.fits ? "confirmed" : "refuted");
    }

    // --- AC2: перекрытие подписей
    // Геометрия — probes самого light renderer'а. В overlap идёт effective box:
    // final у нарисованной подписи, preferred у подавленной. Иначе collision
    // suppression делало бы контроль совмещения узлов слепым по построению.
    const boxes = await collectLabelBoxes(page);
    const c2 = new CaseBuilder(log, "FE-1-AC2-I1");
    if (!boxes) {
      c2.obs("UI", "caption probes недоступны — перекрытие не измерено")
        .expect("нет пар с ratio>0.25")
        .attempts(attempts)
        .finish("прямой", "not-checked", "window.__graphCanvas.getCaptionProbes отсутствует");
    } else if (boxes.length < 2) {
      c2.obs(
        "UI",
        `caption probes недостаточно для overlap: подписей=${boxes.length} fog=${fogSetup} — пустое/вакуумное измерение не принимается`
      )
        .expect("нет пар с ratio>0.25")
        .attempts(attempts)
        .finish("прямой", "not-checked", "меньше двух caption probes — overlap не измерим");
    } else {
      const overlap = assessLabelOverlap(boxes);
      const shotFile = await shot(page, "fe1-ac2-labels.png");
      const skipped = boxes.filter((b) => b.placement === "skipped").length;
      const drawn = boxes.filter((b) => b.finalRect).length;
      c2.obs(
        "UI",
        `fog=${fogSetup} подписей=${boxes.length} нарисовано=${drawn} подавлено=${skipped} пар_перекрытий=${overlap.pairs.length} worst=${overlap.worst.toFixed(3)}` +
          (overlap.pairs.length
            ? ` пары=${overlap.pairs.map((p) => `${p.a}+${p.b}:${p.ratio.toFixed(2)}`).join(",")}`
            : "")
      )
        .expect("нет пар с ratio>0.25")
        .ref("screenshot", "", shotFile)
        .ref(
          "measurements",
          "",
          JSON.stringify(
            boxes.map((b) => ({
              id: b.id,
              text: b.title,
              placement: b.placement,
              preferred: {
                x: +b.preferredRect.x.toFixed(1),
                y: +b.preferredRect.y.toFixed(1),
                w: +b.preferredRect.w.toFixed(1),
                h: +b.preferredRect.h.toFixed(1),
              },
              effective: {
                x: +b.rect.x.toFixed(1),
                y: +b.rect.y.toFixed(1),
                w: +b.rect.w.toFixed(1),
                h: +b.rect.h.toFixed(1),
              },
              drawn: !!b.finalRect,
            }))
          )
        )
        .attempts(attempts)
        .finish("прямой", overlap.pairs.length === 0 ? "confirmed" : "refuted");
    }

    // --- AC3: контраст ключевых элементов
    const targets: string[] = [];
    for (const sel of ['[data-testid="auto-links-toggle"]', ".legend-header", ".legend-title"]) {
      const present = await page.evaluate((s) => !!document.querySelector(s), sel);
      if (present) targets.push(sel);
    }
    const c3 = new CaseBuilder(log, "FE-1-AC3-I1");
    if (targets.length === 0) {
      c3.obs("UI", "ни один ключевой элемент не найден на странице — контраст не измерен")
        .expect("ratio>=4.5")
        .attempts(attempts)
        .finish("прямой", "not-checked", "ключевые селекторы отсутствуют — разметка изменилась");
    } else {
      const measurements = [];
      for (const sel of targets) {
        const m = await measureElementContrast(page, sel);
        if (m) measurements.push(m);
      }
      const worst = measurements.reduce(
        (acc, m) => (m.ratio < acc.ratio ? m : acc),
        measurements[0]
      );
      const pass = measurements.every((m) => m.ratio >= 4.5);
      c3.obs(
        "UI",
        `элементов=${measurements.length} worst=${worst.selector}:${worst.ratio.toFixed(2)} ` +
          measurements.map((m) => `${m.selector}=${m.ratio.toFixed(2)}`).join(" ")
      )
        .expect("ratio>=4.5")
        .ref(
          "measurements",
          "",
          JSON.stringify(measurements.map((m) => ({ s: m.selector, r: +m.ratio.toFixed(2) })))
        )
        .attempts(attempts)
        .finish("прямой", pass ? "confirmed" : "refuted");
    }

    // --- AC4: canvas не пуст + нет undefined-текстов
    const pixels = await canvasPixelStats(page);
    const undef = await scanUndefinedTexts(page);
    const c4 = new CaseBuilder(log, "FE-1-AC4-I1");
    const pixelsOk = pixels !== null && pixels.nonBlank > 0 && pixels.distinctColors > 1;
    const undefOk = undef.length === 0;
    c4.obs(
      "UI",
      `canvas nonBlank=${pixels?.nonBlank ?? -1}/${pixels?.sampled ?? -1} цветов=${pixels?.distinctColors ?? -1} ` +
        `undefined_текстов=${undef.length}${undef.length ? " первый=" + undef[0].text.slice(0, 40) : ""}`
    )
      .expect("canvas непустой, undefined-текстов нет")
      .ref("screenshot", "", await shot(page, "fe1-ac4-render.png"))
      .attempts(attempts)
      .finish("прямой", pixelsOk && undefOk ? "confirmed" : "refuted");

    // --- AC8: hit-target ключевых контролов по WCAG 2.5.8
    const hitSelectors = ['[data-testid="auto-links-toggle"]', ".legend-header"];
    const hits = [];
    for (const sel of hitSelectors) {
      const present = await page.evaluate((s) => !!document.querySelector(s), sel);
      if (present) hits.push(...(await measureHitTargets(page, sel)));
    }
    const badHits = hits.filter((h) => !h.ok);
    const c8 = new CaseBuilder(log, "FE-1-AC8-I1");
    if (hits.length === 0) {
      c8.obs("UI", "ключевые контролы не найдены — hit-target не измерен")
        .expect("каждый ключевой контрол >=24x24 CSS px")
        .attempts(attempts)
        .finish(
          "прямой",
          "not-checked",
          "селекторы ключевых контролов отсутствуют — разметка изменилась"
        );
    } else {
      c8.obs(
        "UI",
        `контролов=${hits.length} ниже24=${badHits.length} ` +
          hits.map((h) => `${h.selector}:${h.width.toFixed(1)}x${h.height.toFixed(1)}`).join(" ")
      )
        .expect("каждый ключевой контрол >=24x24 CSS px")
        .ref(
          "measurements",
          "",
          JSON.stringify(
            hits.map((h) => ({
              s: h.selector,
              w: +h.width.toFixed(2),
              h: +h.height.toFixed(2),
              ok: h.ok,
            }))
          )
        )
        .ref("screenshot", "", await shot(page, "fe1-ac8-hit-targets.png"))
        .attempts(attempts)
        .finish("прямой", badHits.length === 0 ? "confirmed" : "refuted");
    }
  });

  test("FE-1-AC5/6/7 контрольные поломки: инструмент обязан краснеть", async ({
    page,
    request,
  }) => {
    const opened = await openGraph(page, request);
    const attempts = opened.attempts;
    const fogSetup = opened.fog;

    // припарковать симуляцию — иначе силы разведут совмещённые узлы до измерения;
    // крюк stopSimulation существовал для тестов до этой задачи (SYNC-1)
    await page.evaluate(() => {
      const hook = (window as unknown as { __graphCanvas?: { stopSimulation?: () => void } })
        .__graphCanvas;
      hook?.stopSimulation?.();
    });

    // --- AC5 контроль: совмещение трёх реально подписанных узлов.
    // Нельзя принимать любое перекрытие после мутации: FB-49 уже даёт фоновые
    // перекрытия technical-узлов, поэтому контроль обязан доказать появление
    // перекрытия внутри выбранной группы. Группа берётся из caption probes — это
    // узлы, которые renderer действительно подписывает, — и до мутации их boxes
    // попарно не пересекаются. Именно три, не два: light renderer законно
    // разводит две подписи вправо/влево, а у третьей обе стороны уже заняты.
    const preControlBoxes = await collectLabelBoxes(page);
    // Предпочтительна fixture-группа, но контроль не должен быть слепым, если
    // selective labels подписали только уже существующие hub-узлы: мутация любых
    // трёх реально captioned candidates доказывает чувствительность инструмента.
    // Мутация происходит только в browser-side simulation текущей страницы и не
    // затрагивает данные backend.
    const fixtureGroup = preControlBoxes
      ? findNonOverlappingCaptionSet(
          preControlBoxes.filter((b) => b.title.startsWith("verify-fe1-")),
          3
        )
      : null;
    const anyCaptionGroup = preControlBoxes
      ? findNonOverlappingCaptionSet(preControlBoxes, 3)
      : null;
    const captionGroup = fixtureGroup ?? anyCaptionGroup;
    const captionGroupScope = fixtureGroup
      ? "fixture"
      : anyCaptionGroup
        ? "любые-captioned"
        : "нет";
    const captionGroupIds = captionGroup ? new Set(captionGroup) : null;
    const preGroupOverlapCount =
      preControlBoxes && captionGroupIds
        ? assessLabelOverlap(preControlBoxes).pairs.filter(
            (p) => captionGroupIds.has(p.a) && captionGroupIds.has(p.b)
          ).length
        : -1;
    const group = captionGroup
      ? await page.evaluate((wanted) => {
          const hook = (
            window as unknown as {
              __graphCanvas?: {
                getSimulationNodes: () => {
                  id: string;
                  x?: number;
                  y?: number;
                  vx?: number;
                  vy?: number;
                }[];
                transform: { x: number; y: number; k: number };
              };
            }
          ).__graphCanvas;
          if (!hook) return null;
          const nodes = hook.getSimulationNodes() || [];
          const first = nodes.find((n) => n.id === wanted[0]);
          if (!first || first.x == null || first.y == null) return null;
          const moved: {
            id: string;
            x?: number;
            y?: number;
            vx?: number;
            vy?: number;
          }[] = [];
          for (const id of wanted.slice(1)) {
            const node = nodes.find((n) => n.id === id);
            if (!node) return null;
            moved.push(node);
          }
          for (const node of moved) {
            node.x = first.x;
            node.y = first.y;
            node.vx = 0;
            node.vy = 0;
          }
          first.vx = 0;
          first.vy = 0;
          // Offscreen cache key намеренно не содержит позиции stable-симуляции:
          // в продукте они не меняются после stable. Тестовая мутация координат —
          // внешнее изменение, поэтому камера сдвигается на 1px пользовательски
          // наблюдаемым состоянием и заставляет следующий idle frame выполнить
          // полный draw вместо cache hit. Сдвиг общий для всех boxes и не влияет
          // на их попарное overlap ratio.
          hook.transform.x += 1;
          return [first.id, ...moved.map((node) => node.id)];
        }, captionGroup)
      : null;
    // caption probes — геометрия последнего отрисованного кадра. После мутации
    // координат ждём именно перерисовки/пересчёта probes, а не делаем вид, что
    // чтение симуляции и чтение canvas происходят в одно мгновение.
    let overlapMut: ReturnType<typeof assessLabelOverlap> = { pairs: [], worst: 0 };
    let probesSeen = 0;
    let chosenPairRatio = 0;
    let chosenPairLabel = "нет";
    const overlapControl = await pollUntil(
      async () => {
        if (!group) return null;
        const boxesMut = await collectLabelBoxes(page);
        if (!boxesMut) return null;
        probesSeen = boxesMut.length;
        overlapMut = assessLabelOverlap(boxesMut);
        const hit = overlapMut.pairs.find(
          (p) => captionGroupIds?.has(p.a) && captionGroupIds?.has(p.b)
        );
        chosenPairRatio = hit?.ratio ?? 0;
        chosenPairLabel = hit ? `${hit.a}+${hit.b}` : "нет";
        return hit ? true : null;
      },
      { timeoutMs: 5_000, intervalMs: 150 }
    );
    new CaseBuilder(log, "FE-1-AC5-I1")
      .obs(
        "UI",
        `контроль совмещения узлов ${group ? `применён к ${group.join("+")}` : "не применён"} (группа=${captionGroupScope}, fog=${fogSetup}): overlap_внутри_до=${preGroupOverlapCount} probes=${probesSeen} всех_пар=${overlapMut.pairs.length} hit=${chosenPairLabel} ratio_внутри_группы=${chosenPairRatio.toFixed(3)} за ${overlapControl.attempts} попыток`
      )
      .expect("перекрытие обнаружено внутри совмещённой тройки")
      .ref("screenshot", "", await shot(page, "fe1-ac5-control-overlap.png"))
      .attempts(attempts + overlapControl.attempts)
      .finish("контроль", group && overlapControl.ok ? "confirmed" : "refuted");

    // --- AC6 контроль: контраст ключевого элемента убит DOM-мутацией
    // мутация ровно того элемента, который измеряется: querySelector с запятыми
    // выбирает первый в DOM-порядке, а не первый в списке — мутация мимо цели
    // была поймана первым прогоном (refuted-контроль), урок записан в доказательствах
    const mutated = await page.evaluate(() => {
      const el = document.querySelector<HTMLElement>('[data-testid="auto-links-toggle"]');
      if (!el) return null;
      el.style.color = "rgb(20, 20, 28)";
      return el.tagName;
    });
    const sel = '[data-testid="auto-links-toggle"]';
    // transition на color у toggle: computed style отдаёт интерполированное значение
    // вдоль анимации — измерение мгновенного снимка читает переход, а не результат.
    // Ждём падения ratio через poll — попытки видны в журнале, пауза только в poll.
    const lowContrast = await pollUntil(
      async () => {
        const cur = await measureElementContrast(page, sel);
        return cur && cur.ratio < 4.5 ? cur : null;
      },
      { timeoutMs: 5_000, intervalMs: 150 }
    );
    const m = lowContrast.value ?? (await measureElementContrast(page, sel));
    new CaseBuilder(log, "FE-1-AC6-I1")
      .obs(
        "UI",
        `контроль контраста: мутация ${mutated ? "применена" : "не применена"}, ratio после=${m ? m.ratio.toFixed(2) : "не измерен"} за ${lowContrast.attempts} попыток`
      )
      .expect("контраст после мутации < 4.5 — измерение красное")
      .ref("screenshot", "", await shot(page, "fe1-ac6-control-contrast.png"))
      .attempts(attempts + lowContrast.attempts)
      .finish("контроль", mutated && lowContrast.ok ? "confirmed" : "refuted");
    // вернуть честный цвет — иначе скриншоты остальных случаев лгут
    await page.evaluate(() => {
      const el = document.querySelector<HTMLElement>('[data-testid="auto-links-toggle"]');
      if (el) el.style.color = "";
    });

    // --- AC7 контроль: узел вынесен за viewport
    const exiled = await page.evaluate(() => {
      const hook = (
        window as unknown as {
          __graphCanvas?: {
            getSimulationNodes: () => { id: string; x?: number; y?: number; title?: string }[];
          };
        }
      ).__graphCanvas;
      const node = (hook?.getSimulationNodes() || []).find((n) =>
        (n.title || "").startsWith("verify-fe1-")
      );
      if (!node) return null;
      node.x = (node.x ?? 0) + 6000;
      return node.id;
    });
    const fitMut = await collectNodeScreenPositions(page, BASE_RADIUS_SIM);
    const aMut = fitMut
      ? assessViewportFit(fitMut.nodes, fitMut.viewport.w, fitMut.viewport.h)
      : null;
    new CaseBuilder(log, "FE-1-AC7-I1")
      .obs(
        "UI",
        `контроль вписывания: узел ${exiled ? "вынесен" : "не найден"}, fits=${aMut?.fits ?? "?"} overflow R${aMut?.overflowPx.right.toFixed(0) ?? "?"}`
      )
      .expect("fits=false — измерение красное")
      .ref("screenshot", "", await shot(page, "fe1-ac7-control-fit.png"))
      .attempts(attempts)
      .finish("контроль", exiled && aMut && !aMut.fits ? "confirmed" : "refuted");
  });
});
