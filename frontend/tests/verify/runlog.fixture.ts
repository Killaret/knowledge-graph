/**
 * Фикстура журнала прогона verify-by-spec для Playwright.
 *
 * Даёт тесту writer общего журнала прогона (VERIFY_RUN_FILE из env) и помощников
 * UI-наблюдений. Наблюдение UI обязано включать технические измерения или состояние
 * DOM — «вижу страницу» не наблюдение; скриншот — дополнительный ref/attachment,
 * а не доказательство сам по себе. Скриншоты и traces лежат в каталоге прогона
 * и связываются из журнала воспроизводимыми относительными путями.
 *
 * Конфигурация прогона — env: VERIFY_RUN_FILE (путь журнала), VERIFY_RUN_DIR
 * (каталог скриншотов; по умолчанию — каталог журнала). Остальное (run, tests,
 * build, order, registry, changes) передаёт драйвер прогона через VERIFY_RUN_CONFIG —
 * JSON объекта RunConfig: доступ к стенду и пути только из env/config, не из кода.
 */
import { test as base } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import { RunLog, RunLogError, type RunConfig, type CaseBuilder } from "./runlog";
import type { Page } from "@playwright/test";

function configFromEnv(): RunConfig {
  const raw = process.env.VERIFY_RUN_CONFIG;
  if (!raw) {
    throw new RunLogError(
      "VERIFY_RUN_CONFIG не задан — параметры прогона приходят только из env/config"
    );
  }
  return JSON.parse(raw) as RunConfig;
}

export function runDirFromEnv(): string {
  const file = process.env.VERIFY_RUN_FILE;
  if (!file) throw new RunLogError("VERIFY_RUN_FILE не задан");
  return process.env.VERIFY_RUN_DIR || path.dirname(file);
}

type RunlogFixtures = { runlog: RunLog };

export const test = base.extend<object, RunlogFixtures>({
  runlog: [
    async (_fixtures: object, use: (log: RunLog) => Promise<void>) => {
      const log = RunLog.openFromEnv(configFromEnv());
      await use(log);
      log.close();
    },
    { scope: "worker" },
  ],
});

export { expect } from "@playwright/test";

let shotSeq = 0;

/**
 * Скриншот в каталог прогона + запись в журнал: obs UI с техническими измерениями
 * состояния страницы (url, title, число видимых элементов key-селекторов) и ref
 * с относительным путём — воспроизводимым из каталога результата.
 * Возвращает относительный путь снимка.
 */
export async function shotObs(
  cb: CaseBuilder,
  page: Page,
  label: string,
  selectors: string[] = []
): Promise<string> {
  const dir = path.join(runDirFromEnv(), "shots");
  fs.mkdirSync(dir, { recursive: true });
  shotSeq += 1;
  const name = `${label.replace(/[^\wа-яё-]+/gi, "_")}-${shotSeq}.png`;
  await page.screenshot({ path: path.join(dir, name), fullPage: false });
  const measures: string[] = [`url=${page.url().replace(/^https?:\/\/[^/]+/, "")}`];
  for (const sel of selectors) {
    const loc = page.locator(sel).first();
    const visible = await loc.isVisible().catch(() => false);
    let box = "none";
    if (visible) {
      const b = await loc.boundingBox().catch(() => null);
      if (b)
        box = `${Math.round(b.width)}x${Math.round(b.height)}@${Math.round(b.x)},${Math.round(b.y)}`;
    }
    measures.push(`${sel}=${visible ? `visible ${box}` : "hidden"}`);
  }
  cb.obs("UI", `${measures.join(" ")} shot=shots/${name}`);
  cb.ref("UI", `скриншот в каталоге прогона`, `shots/${name}`);
  return `shots/${name}`;
}

/**
 * Технические измерения DOM без скриншота: видимость, геометрия, длины текстов —
 * наблюдение UI по состоянию DOM, а не по впечатлению.
 */
export async function domObs(
  cb: CaseBuilder,
  page: Page,
  selectors: Record<string, string>
): Promise<void> {
  const parts: string[] = [];
  for (const [name, sel] of Object.entries(selectors)) {
    const loc = page.locator(sel).first();
    const visible = await loc.isVisible().catch(() => false);
    if (!visible) {
      parts.push(`${name}=hidden`);
      continue;
    }
    const b = await loc.boundingBox().catch(() => null);
    const textLen = await loc.evaluate((el) => (el.textContent || "").trim().length).catch(() => 0);
    parts.push(
      `${name}=visible${b ? ` ${Math.round(b.width)}x${Math.round(b.height)}` : ""} text_len=${textLen}`
    );
  }
  cb.obs("UI", parts.join(" "));
}
let traceSeq = 0;
const tracingStarted = new WeakSet<object>();

/**
 * Начать захват trace для контекста заранее (ревью №87, Б2): tracing пишет действия
 * с момента старта, поэтому priming обязан предшествовать действиям случая — ленивый
 * старт внутри traceObs дал бы пустой чанк (урок живого доказательства: первый вызов
 * захватил 562 байта пустоты, пока priming не вынесен явно).
 * Идемпотентно по контексту. В доказательном контексте конфиг-trace раннера держать
 * выключенным: stopChunk закрывает текущий чанк сессии, и если сессия внешняя,
 * её чанк уйдёт в файл фикстуры.
 */
export async function startTraceObs(page: Page): Promise<void> {
  const ctx = page.context();
  if (tracingStarted.has(ctx)) return;
  const tracing = ctx.tracing;
  try {
    await tracing.start({ screenshots: true, snapshots: true });
  } catch (e) {
    // сессия уже открыта извне — работаем её чанками
    if (!/already|started/i.test(String(e))) throw e;
  }
  tracingStarted.add(ctx);
  await tracing.startChunk().catch(() => undefined);
}

/**
 * Trace в каталог прогона + запись в журнал: закрывает чанк, накопленный с прошлой
 * границы (startTraceObs или предыдущего traceObs), в traces/<label>-N.zip и связывает
 * воспроизводимым относительным путём. Без startTraceObs захватит пустой чанк —
 * это честно видно по размеру архива.
 */
export async function traceObs(cb: CaseBuilder, page: Page, label: string): Promise<string> {
  const dir = path.join(runDirFromEnv(), "traces");
  fs.mkdirSync(dir, { recursive: true });
  await startTraceObs(page);
  traceSeq += 1;
  const name = `${label.replace(/[^\wа-яё-]+/gi, "_")}-${traceSeq}.zip`;
  await page.context().tracing.stopChunk({ path: path.join(dir, name) });
  cb.obs("UI", `trace сохранён в каталог прогона: traces/${name}`);
  cb.ref("UI", "trace в каталоге прогона", `traces/${name}`);
  // следующий чанк — чтобы повторные traceObs того же контекста имели содержимое
  await page
    .context()
    .tracing.startChunk()
    .catch(() => undefined);
  return `traces/${name}`;
}
