/**
 * Живой axe-scan ключевых страниц тест-стенда. Общий для сборщика baseline и
 * гейта новых нарушений, чтобы baseline и проверка измеряли одно и то же состояние.
 */
import { chromium } from "@playwright/test";
import axeCore from "axe-core";

/** Согласованный список страниц гейта: меняется только через ревью DeepSeek. */
export const A11Y_GATE_PAGES = Object.freeze([
  { id: "home-graph", path: "/", settle: ".splash-screen" },
  { id: "auth-login", path: "/auth/login", settle: null },
]);

/**
 * @typedef {object} A11yScanTarget
 * @property {string} id
 * @property {string} path
 * @property {string | null} [settle]
 */

/**
 * @typedef {object} AxeLike
 * @property {(root: Document, options: object, cb: (err: unknown, res: any) => void) => void} run
 */

/** @param {unknown} target */
function targetKey(target) {
  if (!target) return "";
  if (typeof target === "string") return target;
  if (Array.isArray(target)) {
    if (target.length === 1 && typeof target[0] === "string") return target[0];
    return JSON.stringify(target);
  }
  return String(target);
}

/**
 * Сканировать согласованные страницы axe-core. Таймерных пауз нет: готовность —
 * waitForFunction по исчезновению сплэша и появлению содержательного элемента; таймаут — ошибка скана, не молчаливый частичный результат.
 */
/**
 * @param {string} frontendUrl
 * @param {readonly A11yScanTarget[]} [pages]
 */
export async function scanA11yPages(frontendUrl, pages = A11Y_GATE_PAGES) {
  const browser = await chromium.launch();
  try {
    // bypassCSP как в playwright.config для Argos: CSP стенда с nonce не пускает
    // инъекцию axe, а измерение обязано работать на реальной странице.
    const context = await browser.newContext({ bypassCSP: true });
    const page = await context.newPage();
    await page.addInitScript(() => {
      window.__SKIP_AUTH__ = true;
      try {
        localStorage.setItem("__SKIP_AUTH__", "true");
      } catch {
        // флаг на window уже стоит
      }
    });

    const scanned = [];
    for (const t of pages) {
      const url = new URL(t.path, frontendUrl).toString();
      await page.goto(url, { waitUntil: "domcontentloaded" });
      if (t.settle) {
        await page.waitForFunction((sel) => !document.querySelector(sel), t.settle, {
          timeout: 15000,
        });
      }
      // skip-auth-badge рендерится только после гидрации layout ({#if isSkipAuth}),
      // поэтому контентная готовность без него — гонка: axe может измерить страницу
      // до появления бейджа, и тройка region→.skip-auth-badge флакает между сканами
      // (доказано живьём: один из трёх последовательных сканов видел её новой).
      // Скан всегда инъектит __SKIP_AUTH__ — бейдж обязан появиться, иначе это дефект.
      await page.waitForFunction(
        () =>
          document.querySelector('[data-testid="graph-canvas"], form, input[type="password"]') !==
            null && document.querySelector('.skip-auth-badge') !== null,
        null,
        { timeout: 15000 }
      );
      await page.addScriptTag({ content: axeCore.source });
      const results = await page.evaluate(() => {
        return new Promise((resolve) => {
          const axeGlobal = /** @type {AxeLike | undefined} */ (Reflect.get(window, "axe"));
          if (!axeGlobal) {
            resolve({ error: "axe global missing after addScriptTag" });
            return;
          }
          axeGlobal.run(document, { resultTypes: ["violations"] }, (err, res) =>
            resolve(err ? { error: String(err) } : res)
          );
        });
      });
      if (results.error) throw new Error(`axe scan ${t.id}: ${results.error}`);
      const violations = /** @type {any[]} */ (results.violations || []).map((v) => {
        const targets = [
          ...new Set(
            /** @type {any[]} */ (v.nodes || []).map((n) => targetKey(n.target)).filter(Boolean)
          ),
        ];
        return {
          id: v.id,
          impact: v.impact,
          description: (v.description || "").slice(0, 120),
          nodes: (v.nodes || []).length,
          firstTarget: targets[0] || "",
          targets,
        };
      });
      scanned.push({ id: t.id, url, violations });
    }
    return { axe: axeCore.version, pages: scanned };
  } finally {
    await browser.close();
  }
}
