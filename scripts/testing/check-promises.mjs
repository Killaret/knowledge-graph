// Promises guard for PROMISES-1.
//
// docs/product/USER_PROMISES.md is the contract with the user: every promise
// must be held by a real, named, live test. A promise without a test — or with
// a test parked behind skip/fixme — is a promise nobody is keeping.
//
// Catalog row format (markdown table):
//   | P-01 | <promise> | <condition> | <deadline> | `file.spec.ts` · `test name fragment` |
//
// Test cell rules:
//   - `promises.spec.ts` rows: the spec must contain a live test whose name
//     includes the promise id (e.g. `P-01`).
//   - other `*.spec.ts` rows: the file must exist and contain a live test
//     whose name contains the quoted test name fragment.
//   - test.skip/test.fixme on the test itself, a runtime test.skip/test.fixme
//     in its body, or skip/fixme on an enclosing test.describe all mean the
//     promise is not covered.
//   - a promise deliberately outside PR-CI must say so: the cell contains
//     "вне PR-CI" or "регрессионный цикл" — silence is not an exemption.
//
// The scanner below is intentionally small and dependency-free. It is not a
// JavaScript parser, but it understands strings/comments well enough for the
// spec files in this repository and for the mutations this guard exists to catch.
//
// Usage: node scripts/testing/check-promises.mjs [--catalog=<path>] [--root=<dir>]

import { readFileSync, existsSync } from "node:fs";
import { resolve, join } from "node:path";

const args = process.argv.slice(2);
let repoRoot = ".";
let catalogPath = null;
for (const arg of args) {
    if (arg.startsWith("--catalog=")) {
        catalogPath = resolve(arg.slice("--catalog=".length));
    } else if (arg.startsWith("--root=")) {
        repoRoot = arg.slice("--root=".length);
    } else {
        repoRoot = arg;
    }
}
repoRoot = resolve(repoRoot);
if (!catalogPath) catalogPath = join(repoRoot, "docs", "product", "USER_PROMISES.md");

const PROMISE_ROW = /^\|\s*(P-\d{2})\s*\|/;
const EXEMPTION = /вне PR-CI|регрессионный цикл|ручной прогон/;
const BACKTICK = /`([^`]+)`/g;
const RUNTIME_SKIP = /\btest\.(?:skip|fixme)\s*\(/;

function isQuote(ch) {
    return ch === '"' || ch === "'" || ch === "`";
}

function skipString(source, start) {
    const quote = source[start];
    let i = start + 1;
    while (i < source.length) {
        if (source[i] === "\\") {
            i += 2;
            continue;
        }
        if (source[i] === quote) return i + 1;
        i++;
    }
    return source.length;
}

function stripComments(source) {
    let out = "";
    let i = 0;
    while (i < source.length) {
        const ch = source[i];
        if (isQuote(ch)) {
            const end = skipString(source, i);
            out += source.slice(i, end);
            i = end;
            continue;
        }
        if (ch === "/" && source[i + 1] === "/") {
            i += 2;
            while (i < source.length && source[i] !== "\n") i++;
            continue;
        }
        if (ch === "/" && source[i + 1] === "*") {
            i += 2;
            while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
                if (source[i] === "\n") out += "\n";
                i++;
            }
            i = Math.min(i + 2, source.length);
            continue;
        }
        out += ch;
        i++;
    }
    return out;
}

function readStringLiteral(source, quoteIndex) {
    const quote = source[quoteIndex];
    let value = "";
    let i = quoteIndex + 1;
    while (i < source.length) {
        if (source[i] === "\\") {
            if (i + 1 < source.length) value += source[i + 1];
            i += 2;
            continue;
        }
        if (source[i] === quote) return { value, end: i + 1 };
        value += source[i];
        i++;
    }
    return { value, end: source.length };
}

function findNextBrace(source, start) {
    let i = start;
    while (i < source.length) {
        if (isQuote(source[i])) {
            i = skipString(source, i);
            continue;
        }
        if (source[i] === "{") return i;
        i++;
    }
    return -1;
}

function findMatchingBrace(source, openIndex) {
    let depth = 0;
    let i = openIndex;
    while (i < source.length) {
        if (isQuote(source[i])) {
            i = skipString(source, i);
            continue;
        }
        if (source[i] === "{") depth++;
        if (source[i] === "}") {
            depth--;
            if (depth === 0) return i;
        }
        i++;
    }
    return -1;
}

function findCallbackBrace(source, start) {
    // In `async ({ request }) => {` the first brace is object destructuring,
    // not the callback body. The arrow is always near the title in Playwright
    // declarations, so prefer the first brace after it.
    const arrow = source.indexOf("=>", start);
    if (arrow !== -1 && arrow < start + 300) {
        const brace = findNextBrace(source, arrow + 2);
        if (brace !== -1) return brace;
    }
    return findNextBrace(source, start);
}

function scanTests(source) {
    const tests = [];
    const re = /\btest(?:\.(skip|fixme))?\s*\(\s*(["'`])/g;
    let match;
    while ((match = re.exec(source)) !== null) {
        const quoteIndex = match.index + match[0].length - 1;
        const literal = readStringLiteral(source, quoteIndex);
        const brace = findCallbackBrace(source, literal.end);
        if (brace === -1) continue;
        const end = findMatchingBrace(source, brace);
        if (end === -1) continue;
        tests.push({
            title: literal.value,
            modifier: match[1] ?? null,
            start: match.index,
            end,
            body: source.slice(brace + 1, end),
        });
    }
    return tests;
}

function scanDescribes(source) {
    const describes = [];
    const re = /\btest\.describe((?:\.(?:serial|parallel|only|skip|fixme))*)\s*\(\s*(["'`])/g;
    let match;
    while ((match = re.exec(source)) !== null) {
        const quoteIndex = match.index + match[0].length - 1;
        const literal = readStringLiteral(source, quoteIndex);
        const brace = findCallbackBrace(source, literal.end);
        if (brace === -1) continue;
        const end = findMatchingBrace(source, brace);
        if (end === -1) continue;
        const modifiers = (match[1] ?? "").split(".").filter(Boolean);
        describes.push({
            title: literal.value,
            modifiers,
            start: match.index,
            end,
        });
    }
    return describes;
}

function analyzeSpec(source) {
    const clean = stripComments(source);
    const tests = scanTests(clean);
    const describes = scanDescribes(clean);

    for (const testCase of tests) {
        const reasons = [];
        if (testCase.modifier) reasons.push(`test.${testCase.modifier}`);
        const runtime = testCase.body.match(RUNTIME_SKIP);
        if (runtime) reasons.push(runtime[0].replace(/\s*\($/, "(…)"));
        for (const describe of describes) {
            if (describe.start < testCase.start && testCase.end < describe.end) {
                const parked = describe.modifiers.find((m) => m === "skip" || m === "fixme");
                if (parked) reasons.push(`test.describe.${parked}("${describe.title}")`);
            }
        }
        testCase.skipReasons = reasons;
    }
    return tests;
}

function liveCoverage(specSource, fragment) {
    const matching = analyzeSpec(specSource).filter((t) => t.title.includes(fragment));
    return {
        matching,
        live: matching.filter((t) => t.skipReasons.length === 0),
        skipped: matching.filter((t) => t.skipReasons.length > 0),
    };
}

const errors = [];

if (!existsSync(catalogPath)) {
    console.error(`Promises guard failed: catalog not found at ${catalogPath}`);
    process.exit(1);
}

const rows = readFileSync(catalogPath, "utf8").split("\n");
const seen = new Set();

for (const [i, line] of rows.entries()) {
    const m = line.match(PROMISE_ROW);
    if (!m) continue;
    const id = m[1];
    if (seen.has(id)) {
        errors.push(`USER_PROMISES.md:${i + 1}: duplicate promise id ${id}`);
        continue;
    }
    seen.add(id);

    const cells = line.split("|").map((c) => c.trim());
    const testCell = cells[5] ?? "";
    const label = `${id} (USER_PROMISES.md:${i + 1})`;

    if (EXEMPTION.test(testCell) && !testCell.includes(".spec.ts")) continue;

    const refs = [...testCell.matchAll(BACKTICK)].map((g) => g[1]);
    if (refs.length === 0) {
        errors.push(`${label}: no test reference — name a spec file and test, or mark the cell "вне PR-CI"`);
        continue;
    }

    const specFile = refs.find((r) => r.endsWith(".spec.ts"));
    if (!specFile) {
        errors.push(`${label}: test cell has no *.spec.ts reference`);
        continue;
    }
    const specPath = join(repoRoot, "frontend", "tests", specFile);
    if (!existsSync(specPath)) {
        errors.push(`${label}: spec file not found: frontend/tests/${specFile}`);
        continue;
    }
    const spec = readFileSync(specPath, "utf8");

    if (specFile === "promises.spec.ts") {
        // The promise spec keys tests by id — the test name must carry it.
        const coverage = liveCoverage(spec, id);
        if (coverage.matching.length === 0) {
            errors.push(`${label}: no test in ${specFile} names ${id}`);
        } else if (coverage.live.length === 0) {
            const why = coverage.skipped[0].skipReasons.join(", ");
            errors.push(`${label}: test in ${specFile} naming ${id} is skipped or fixed (${why})`);
        }
        continue;
    }

    const fragment = refs.find((r) => r !== specFile);
    if (!fragment) {
        errors.push(`${label}: name the test inside ${specFile} (second backticked fragment)`);
        continue;
    }
    const coverage = liveCoverage(spec, fragment);
    if (coverage.matching.length === 0) {
        errors.push(`${label}: ${specFile} no longer contains a test named "${fragment}"`);
    } else if (coverage.live.length === 0) {
        const why = coverage.skipped[0].skipReasons.join(", ");
        errors.push(`${label}: test "${fragment}" in ${specFile} is skipped or fixed (${why})`);
    }
}

if (seen.size === 0) {
    errors.push("USER_PROMISES.md: no P-xx rows found — the catalog is empty or misformatted");
}

if (errors.length) {
    console.error("Promises guard failed:");
    for (const err of errors) console.error(`  ${err}`);
    process.exit(1);
}

console.log(`Promises OK: ${seen.size} promises catalogued, every testable one names a live test.`);
