/**
 * A11y gate VERIFY-FRONTEND-1: текущий axe-scan против зафиксированного baseline.
 * Зелёный только когда нет новых serious/critical на согласованных страницах.
 * Прогон на поднятом kg-test:
 *   node tests/verify/axe-check.mjs --out <result.json>
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { compareA11yBaseline, DEFAULT_GATE_IMPACTS } from "./a11y-compare.mjs";
import { A11Y_GATE_PAGES, scanA11yPages } from "./a11y-scan.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));

/** @param {string} name @param {string} fallback */
function arg(name, fallback) {
  const i = process.argv.indexOf(name);
  return i >= 0 && process.argv[i + 1] ? process.argv[i + 1] : fallback;
}

const frontendUrl = arg("--frontend-url", process.env.FRONTEND_URL || "http://127.0.0.1:3002");
const baselinePath = path.resolve(
  arg("--baseline", path.resolve(here, "../../../docs/verify/a11y-baseline.json"))
);
const outPath = path.resolve(
  arg("--out", path.resolve(here, "../../test-results/a11y-check.json"))
);

let baseline = null;
let scan = null;
let error = "";
try {
  baseline = JSON.parse(fs.readFileSync(baselinePath, "utf8"));
} catch (e) {
  error = `baseline unreadable: ${e instanceof Error ? e.message : String(e)}`;
}
if (!error) {
  try {
    scan = await scanA11yPages(frontendUrl);
  } catch (e) {
    error = `scan failed: ${e instanceof Error ? e.message : String(e)}`;
  }
}

let result;
if (error || !baseline || !scan) {
  result = {
    generated: new Date().toISOString(),
    frontendUrl,
    ok: false,
    error: error || "baseline or scan missing",
    gate: { pages: A11Y_GATE_PAGES.map((p) => p.id), impacts: [...DEFAULT_GATE_IMPACTS] },
  };
} else {
  result = {
    generated: new Date().toISOString(),
    frontendUrl,
    ...compareA11yBaseline(baseline, scan),
    scan: {
      axe: scan.axe,
      pages: scan.pages.map((p) => ({ id: p.id, violations: p.violations.length })),
    },
  };
}

fs.mkdirSync(path.dirname(outPath), { recursive: true });
fs.writeFileSync(outPath, JSON.stringify(result, null, 2));
console.log(
  `a11y gate: ${result.ok ? "OK" : "FAIL"}; new=${result.counts?.newViolations ?? "?"} ` +
    `missing=${result.counts?.missingPages ?? "?"}; result=${outPath}`
);
if (!result.ok) {
  if ("error" in result && result.error) console.error(result.error);
  for (const v of result.newViolations || []) {
    console.error(`new ${v.impact}: ${v.page} ${v.rule} @ ${v.target}`);
  }
  for (const p of result.missingPages || []) console.error(`missing page scan: ${p}`);
  process.exitCode = 1;
}
