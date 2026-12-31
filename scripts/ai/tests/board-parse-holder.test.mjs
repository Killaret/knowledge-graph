// WORKTREES-3: грамматика маркера владения «<агент> (<leaf>)» в board-parse.mjs.
// Прогоняется из scripts/ai/test-guards.sh; код выхода 1 — хотя бы одна проба упала.
import { holderOf, worktreeOf } from "../../testing/lib/board-parse.mjs";

const mk = (cell) => ({ parts: ["x", "y", cell, "d"] });

// [текст статусной ячейки, ожидаемый holderOf, ожидаемый worktreeOf]
const cases = [
    // валидные track-маркеры обоих агентов
    ["**в работе** — 1.0 · Devin (kg-devin-x): t", "Devin", "kg-devin-x"],
    ["**в работе** — DeepSeek (kg-deepseek-x): t", "DeepSeek", "kg-deepseek-x"],
    ["**в работе** — после 1.0 · DeepSeek (kg-deepseek-a): t", "DeepSeek", "kg-deepseek-a"],
    // валидные канонические leaf-ы
    ["**в работе** — Devin (knowledge-graph-ai-agents): t", "Devin", "knowledge-graph-ai-agents"],
    ["**в работе** — DeepSeek (knowledge-graph-review): t", "DeepSeek", "knowledge-graph-review"],
    // старая форма без маркера — обратная совместимость
    ["**в работе** — Devin: старая строка", "Devin", null],
    ["**в работе** — DeepSeek: старая строка", "DeepSeek", null],
    ["**в работе** — владелец: t", "владелец", null],
    // чужой канонический leaf — невалидно
    ["**в работе** — Devin (knowledge-graph-review): t", null, null],
    ["**в работе** — DeepSeek (knowledge-graph-ai-agents): t", null, null],
    // чужой track-префикс — невалидно
    ["**в работе** — Devin (kg-deepseek-x): t", null, null],
    ["**в работе** — DeepSeek (kg-devin-x): t", null, null],
    // произвольный текст в скобках — невалидно
    ["**в работе** — Devin (random-text): t", null, null],
    ["**в работе** — Devin (): t", null, null],
    // формы без скобок-маркера: @ и / — не маркер, holder не признаётся
    ["**в работе** — Devin@kg-devin-x: t", null, null],
    ["**в работе** — Devin/kg-devin-x: t", null, null],
    // track грамматика: заглавные и пустой хвост невалидны
    ["**в работе** — Devin (kg-devin-X): t", null, null],
    ["**в работе** — Devin (kg-devin-): t", null, null],
    // незакрытая скобка — не маркер
    ["**в работе** — Devin (kg-devin-x", null, null],
    // текст после маркера не мешает
    ["**в работе** — Devin (kg-devin-x) extra: y", "Devin", "kg-devin-x"],
];

let fails = 0;
for (const [cell, wantH, wantW] of cases) {
    const h = holderOf(mk(cell));
    const w = worktreeOf(mk(cell));
    const ok = h === wantH && w === wantW;
    if (!ok) {
        fails += 1;
        console.log(`FAIL ${JSON.stringify(cell)} => holder=${h} leaf=${w}, ожидали ${wantH}/${wantW}`);
    }
}
if (fails === 0) {
    console.log(`board-parse-holder: проверено ${cases.length} случаев, упало 0`);
} else {
    console.log(`board-parse-holder: упало ${fails} из ${cases.length}`);
}
process.exit(fails ? 1 : 0);
