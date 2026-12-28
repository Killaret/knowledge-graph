/**
 * Сборщик a11y baseline VERIFY-FRONTEND-1 (ревью №84: baseline — зафиксированный
 * артефакт ДО гейта; старые нарушения не валят прогон, новые — находки).
 * Прогон: node tests/verify/axe-baseline.mjs — пишет docs/verify/a11y-baseline.json
 */
import { chromium } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import axeCore from "axe-core";

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.resolve(here, "../../../docs/verify/a11y-baseline.json");

const browser = await chromium.launch();
// bypassCSP как в playwright.config для Argos: CSP стенда с nonce не пускает
// инъекцию axe, а baseline обязан мерить страницу, а не обходиться без измерения
const context = await browser.newContext({ bypassCSP: true });
const page = await context.newPage();
await page.addInitScript(() => {
  window.__SKIP_AUTH__ = true;
  try {
    localStorage.setItem("__SKIP_AUTH__", "true");
  } catch {
    // localStorage может быть недоступен в редких контекстах — флаг на window уже стоит
  }
});

const targets = [
  { id: "home-graph", url: "http://127.0.0.1:3002/", settle: ".splash-screen" },
  { id: "auth-login", url: "http://127.0.0.1:3002/auth/login", settle: null },
];

const report = {
  generated: new Date().toISOString(),
  stack: "kg-test 3002",
  axe: axeCore.version,
  pages: [],
};
for (const t of targets) {
  await page.goto(t.url, { waitUntil: "domcontentloaded" });
  // ждём затухания сплэша опросом, не таймером
  if (t.settle) {
    await page
      .waitForFunction((sel) => !document.querySelector(sel), t.settle, { timeout: 15000 })
      .catch(() => null);
  }
  // контентная готовность опросом: ключевой элемент страницы виден — не фиксированная пауза
  await page
    .waitForFunction(
      () =>
        document.querySelector('[data-testid="graph-canvas"], form, input[type="password"]') !==
        null,
      null,
      { timeout: 15000 }
    )
    .catch(() => null);
  // честная инъекция: addScriptTag, не eval — CSP и отладка по-настоящему
  await page.addScriptTag({ content: axeCore.source });
  const results = await page.evaluate(() => {
    return new Promise((resolve) => {
      // eslint-disable-next-line no-undef
      axe.run(document, { resultTypes: ["violations"] }, (err, res) =>
        resolve(err ? { error: String(err) } : res)
      );
    });
  });
  const violations = (results.violations || []).map((v) => ({
    id: v.id,
    impact: v.impact,
    description: (v.description || "").slice(0, 120),
    nodes: v.nodes.length,
    firstTarget: v.nodes[0]?.target?.[0] ?? "",
  }));
  report.pages.push({ id: t.id, url: t.url, violations });
  console.log(
    `${t.id}: ${violations.length} violation rules, by impact:`,
    JSON.stringify(
      violations.reduce((acc, v) => ({ ...acc, [v.impact]: (acc[v.impact] || 0) + 1 }), {})
    )
  );
}
await browser.close();
fs.mkdirSync(path.dirname(out), { recursive: true });
fs.writeFileSync(out, JSON.stringify(report, null, 2));
console.log("written:", out);
