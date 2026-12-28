/**
 * Сборщик a11y baseline VERIFY-FRONTEND-1 (ревью №84: baseline — зафиксированный
 * артефакт ДО гейта; старые нарушения не валят прогон, новые — находки).
 * Прогон на поднятом kg-test: node tests/verify/axe-baseline.mjs
 * Пишет docs/verify/a11y-baseline.json.
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { scanA11yPages } from "./a11y-scan.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.resolve(here, "../../../docs/verify/a11y-baseline.json");
const scan = await scanA11yPages("http://127.0.0.1:3002");
const report = {
  generated: new Date().toISOString(),
  stack: "kg-test 3002",
  axe: scan.axe,
  pages: scan.pages,
};
for (const p of scan.pages) {
  console.log(
    `${p.id}: ${p.violations.length} violation rules, by impact:`,
    JSON.stringify(
      p.violations.reduce(
        (acc, v) => ({ ...acc, [v.impact]: (acc[v.impact] || 0) + 1 }),
        /** @type {Record<string, number>} */ ({})
      )
    )
  );
}
fs.mkdirSync(path.dirname(out), { recursive: true });
fs.writeFileSync(out, JSON.stringify(report, null, 2));
console.log("written:", out);
