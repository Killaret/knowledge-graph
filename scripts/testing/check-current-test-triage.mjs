// Current test triage guard — VERIFY-TESTS-1.
//
// Validates docs/verify/current-test-triage.md and checks that every executable
// test artifact in the explicit scanner roots is covered by exactly one row.
// The scanner is deliberately filesystem-based: paths mentioned in markdown
// examples are not tests unless a real file exists under one of the roots.

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve, sep } from "node:path";

const args = process.argv.slice(2);
let repoRoot = ".";
let registryPath = null;
const scanRootArgs = [];

for (const arg of args) {
    if (arg.startsWith("--registry=")) {
        registryPath = arg.slice("--registry=".length);
    } else if (arg.startsWith("--scan-root=")) {
        scanRootArgs.push(arg.slice("--scan-root=".length));
    } else if (!arg.startsWith("--")) {
        repoRoot = arg;
    } else {
        console.error(`Current test triage guard: unknown argument ${arg}`);
        process.exit(2);
    }
}

repoRoot = resolve(repoRoot);
registryPath = resolve(
    registryPath ?? join(repoRoot, "docs", "verify", "current-test-triage.md"),
);

const DEFAULT_SCAN_ROOTS = [
    "backend",
    "services/graph-service",
    "nlp-service/tests",
    "frontend/src",
    "frontend/tests",
    "tests",
    "scripts",
    "harness",
];
const scanRoots = (scanRootArgs.length ? scanRootArgs : DEFAULT_SCAN_ROOTS).map(
    (root) => resolve(repoRoot, root),
);

const EXPECTED_HEADERS = [
    "test path",
    "layer",
    "areas",
    "release relevance",
    "verdict",
    "evidence basis",
    "action",
    "replacement coverage",
    "notes",
];
const LAYERS = new Set([
    "backend unit",
    "backend integration",
    "frontend unit",
    "e2e",
    "BDD",
    "visual",
    "NLP",
    "graph-service",
    "scripts",
    "guard",
]);
const RELEASE_RELEVANCE = new Set([
    "direct",
    "supporting",
    "non-release",
    "unknown",
]);
const VERDICTS = new Set([
    "evidence-compatible",
    "useful regression",
    "traffic-light/mock-only",
    "duplicate",
    "obsolete/harmful",
    "delete candidate",
    "needs deep review",
]);
const ACTIONS = new Set([
    "keep",
    "adapt",
    "keep-as-regression",
    "merge",
    "delete-after-replacement",
    "defer-to-TEST-AUDIT-1",
]);
const AREAS_RE = /^(operations|O(?:[1-9]|1[0-2])(?:,O(?:[1-9]|1[0-2]))*)$/;
// Greedy interior: SvelteKit dynamic-route test paths legitimately contain
// brackets (`notes/[id]/page.spec.ts`); the terminator is the final `]`.
const GROUP_RE = /^group:([A-Za-z0-9_.-]+)\s*\[([^]+)\]$/;

const errors = [];
const warnings = [];

function posix(path) {
    return path.split(sep).join("/").split("\\").join("/");
}

function uncode(value) {
    return value
        .trim()
        .replace(/^`+|`+$/g, "")
        .trim();
}

function splitRow(line) {
    return line
        .trim()
        .replace(/^\|/, "")
        .replace(/\|$/, "")
        .split("|")
        .map((cell) => cell.trim());
}

function parseRegistry(path) {
    if (!existsSync(path)) {
        errors.push(`registry file not found: ${path}`);
        return [];
    }
    const lines = readFileSync(path, "utf8").split(/\r?\n/);
    const headerIndex = lines.findIndex((line) =>
        line.trim().startsWith("| test path |"),
    );
    if (headerIndex === -1) {
        errors.push("registry table header not found");
        return [];
    }
    const headers = splitRow(lines[headerIndex]);
    if (headers.join("|") !== EXPECTED_HEADERS.join("|")) {
        errors.push(
            `registry headers mismatch at line ${headerIndex + 1}: expected ${EXPECTED_HEADERS.join(" | ")}`,
        );
    }
    const separator = lines[headerIndex + 1] ?? "";
    if (!/^\|(?:\s*-+\s*\|)+$/.test(separator.trim())) {
        errors.push(
            `registry table separator missing or malformed at line ${headerIndex + 2}`,
        );
    }

    const rows = [];
    for (let i = headerIndex + 2; i < lines.length; i++) {
        const raw = lines[i];
        if (!raw.trim().startsWith("|")) break;
        if (!raw.trim()) continue;
        const cells = splitRow(raw);
        if (cells.length !== EXPECTED_HEADERS.length) {
            errors.push(
                `registry row ${i + 1} has ${cells.length} cells, expected ${EXPECTED_HEADERS.length}`,
            );
            continue;
        }
        const row = Object.fromEntries(
            EXPECTED_HEADERS.map((header, index) => [header, cells[index]]),
        );
        row.line = i + 1;
        row.testPath = uncode(row["test path"]);
        row.evidenceBasis = uncode(row["evidence basis"]);
        row.replacementCoverage = uncode(row["replacement coverage"]);
        rows.push(row);
    }
    if (!rows.length) errors.push("registry table has no rows");
    return rows;
}

// Two exclusion levels (review 85, Б4): heavy dirs are never descended into —
// nobody puts genuine tests inside node_modules or build output. Light dirs
// (test-support subtrees) are descended into only to *warn* about artifact-looking
// files, because the walker otherwise cannot see them at all: the earlier promise
// "the guard will show a real test there red" was false — the walk never entered.
const HEAVY_SKIP = new Set([
    "node_modules",
    ".svelte-kit",
    "dist",
    "build",
    "coverage",
    "playwright-report",
    "test-results",
    "__pycache__",
]);
const LIGHT_SKIP = new Set(["temp", "fixtures", "helpers", "setup", "support"]);

function skipKind(path) {
    const parts = posix(path).split("/");
    if (parts.some((part) => HEAVY_SKIP.has(part))) return "heavy";
    if (parts.some((part) => LIGHT_SKIP.has(part))) return "light";
    return null;
}

function isTestArtifact(path) {
    const normalized = posix(path);
    const name = normalized.split("/").pop();
    const parts = normalized.split("/");

    if (
        normalized.startsWith("backend/") ||
        normalized.startsWith("services/graph-service/")
    ) {
        return name.endsWith("_test.go");
    }
    if (normalized.startsWith("nlp-service/tests/")) {
        return name.startsWith("test_") && name.endsWith(".py");
    }
    if (normalized.startsWith("frontend/src/")) {
        return /\.(test|spec)\.(ts|js)$/.test(name);
    }
    if (normalized.startsWith("frontend/tests/")) {
        return (
            name.endsWith(".spec.ts") ||
            name.endsWith(".feature") ||
            // *.test.ts — контрактные node-тесты verify-харнесса (tsx --test в CI),
            // не playwright-сценарии; пропуск такого файла стоил ревью №85 (Б1)
            name.endsWith(".test.ts") ||
            (parts.includes("step_definitions") && name.endsWith(".ts"))
        );
    }
    if (normalized.startsWith("tests/")) {
        return (
            name.endsWith(".spec.ts") ||
            name.endsWith(".feature") ||
            (parts.includes("step_definitions") && name.endsWith(".ts")) ||
            (parts[parts.length - 2] === "steps" && name.endsWith(".steps.ts"))
        );
    }
    if (normalized.startsWith("harness/")) {
        // плагины harness: node:test-сьюты в test/*.test.mjs (ревью №85, Б2 —
        // guard-core.test.mjs годами падал молча вне триажа)
        return name.endsWith(".test.mjs");
    }
    if (normalized.startsWith("scripts/")) {
        return (
            name.endsWith(".test.mjs") ||
            (name.startsWith("test_") && name.endsWith(".py")) ||
            (name.startsWith("test-") &&
                (name.endsWith(".ps1") || name.endsWith(".sh"))) ||
            name === "test-guards.sh" ||
            name === "test-event-schema.mjs"
        );
    }
    return false;
}

function inferLayer(path, repoRootPath) {
    const normalized = posix(path);
    const name = normalized.split("/").pop();
    if (normalized.startsWith("backend/")) {
        let integration =
            normalized.includes("/internal/tests/integration/") ||
            name.includes("integration");
        if (!integration) {
            try {
                const head = readFileSync(
                    join(repoRootPath, normalized),
                    "utf8",
                ).slice(0, 500);
                const buildLine = head.match(/\/\/go:build([^\n]*)/);
                if (buildLine) {
                    // Positive `integration` term makes the file integration-only;
                    // `//go:build !integration` marks a unit test and must not match.
                    integration = /(^|[^!\w])integration\b/.test(buildLine[1]);
                }
            } catch {
                // existence is validated separately
            }
        }
        return integration ? "backend integration" : "backend unit";
    }
    if (normalized.startsWith("services/graph-service/"))
        return "graph-service";
    if (normalized.startsWith("nlp-service/tests/")) return "NLP";
    if (normalized.startsWith("frontend/src/")) return "frontend unit";
    if (normalized.startsWith("frontend/tests/visual/")) return "visual";
    if (normalized.startsWith("frontend/tests/features/")) return "BDD";
    if (normalized.startsWith("frontend/tests/") && name.endsWith(".test.ts"))
        return "guard";
    if (normalized.startsWith("frontend/tests/")) return "e2e";
    if (normalized.startsWith("tests/features/")) return "BDD";
    if (normalized.startsWith("tests/steps/")) return "BDD";
    if (normalized.startsWith("tests/")) return "e2e";
    if (normalized.startsWith("harness/")) return "guard";
    if (normalized.startsWith("scripts/")) {
        if (
            name === "test-guards.sh" ||
            name === "test-event-schema.mjs" ||
            name === "test_guard_personal_data.py" ||
            name === "test_check_run.py" ||
            name === "test_reread.py" ||
            name === "test_harvest.py" ||
            name === "test_preflight.py" ||
            name === "test_copy_contour.py" ||
            name === "board-status.test.mjs" ||
            name === "generate-config-registry.test.mjs" ||
            (name.startsWith("check-") && name.endsWith(".test.mjs"))
        ) {
            return "guard";
        }
        return "scripts";
    }
    return null;
}

function walk(dir, out, strays = []) {
    if (!existsSync(dir)) return strays;
    for (const entry of readdirSync(dir)) {
        const path = join(dir, entry);
        const stat = statSync(path);
        const skip = skipKind(path);
        if (stat.isDirectory()) {
            if (skip !== "heavy") walk(path, out, strays);
        } else if (stat.isFile()) {
            const rel = posix(relative(repoRoot, path));
            if (!isTestArtifact(rel)) continue;
            if (skip === "light") strays.push(rel);
            else if (!skip) out.push(rel);
        }
    }
    return strays;
}

function validRelativePath(path) {
    return (
        typeof path === "string" &&
        path.length > 0 &&
        !path.startsWith("/") &&
        !/^[A-Za-z]:/.test(path) &&
        !path.includes("\\") &&
        !path.split("/").includes("..")
    );
}

for (const root of scanRoots) {
    if (!existsSync(root) && !scanRootArgs.length) {
        errors.push(
            `scan root not found: ${posix(relative(repoRoot, root)) || root}`,
        );
    }
}

const scanned = new Set();
const strays = [];
for (const root of scanRoots) {
    const files = [];
    walk(root, files, strays);
    for (const file of files) scanned.add(file);
}
for (const stray of strays.sort()) {
    warnings.push(
        `artifact-looking file inside an excluded support directory (scanner never covers these): ${stray}`,
    );
}

const rows = parseRegistry(registryPath);
const covered = new Map();

function coverFile(row, file) {
    if (!validRelativePath(file)) {
        errors.push(`line ${row.line}: invalid relative test path '${file}'`);
        return;
    }
    const expectedLayer = inferLayer(file, repoRoot);
    if (!expectedLayer) {
        errors.push(
            `line ${row.line}: '${file}' is outside the explicit scanner roots or is not a test artifact`,
        );
        return;
    }
    if (!existsSync(join(repoRoot, file))) {
        errors.push(
            `line ${row.line}: registered test file does not exist: ${file}`,
        );
    }
    if (row.layer !== expectedLayer) {
        errors.push(
            `line ${row.line}: layer '${row.layer}' does not match scanner layer '${expectedLayer}' for ${file}`,
        );
    }
    if (covered.has(file)) {
        errors.push(
            `line ${row.line}: duplicate coverage of ${file}, first row ${covered.get(file)}`,
        );
    }
    covered.set(file, row.line);
}

for (const row of rows) {
    const rawPath = row.testPath;
    const group = rawPath.match(GROUP_RE);
    if (group) {
        const files = group[2]
            .split(",")
            .map((file) => file.trim())
            .filter(Boolean);
        if (!files.length) {
            errors.push(`line ${row.line}: group '${group[1]}' has no files`);
        }
        const unique = new Set(files);
        if (unique.size !== files.length) {
            errors.push(`line ${row.line}: group '${group[1]}' repeats a file`);
        }
        for (const file of files) coverFile(row, file);
    } else {
        coverFile(row, rawPath);
    }

    if (!LAYERS.has(row.layer))
        errors.push(`line ${row.line}: invalid layer '${row.layer}'`);
    if (!AREAS_RE.test(row.areas))
        errors.push(`line ${row.line}: invalid areas '${row.areas}'`);
    if (!RELEASE_RELEVANCE.has(row["release relevance"])) {
        errors.push(
            `line ${row.line}: invalid release relevance '${row["release relevance"]}'`,
        );
    }
    if (!VERDICTS.has(row.verdict))
        errors.push(`line ${row.line}: invalid verdict '${row.verdict}'`);
    if (!ACTIONS.has(row.action))
        errors.push(`line ${row.line}: invalid action '${row.action}'`);

    const evidence = row.evidenceBasis;
    if (!evidence) {
        errors.push(`line ${row.line}: empty evidence basis`);
    }
    if (
        (row["release relevance"] === "direct" ||
            row["release relevance"] === "supporting") &&
        evidence === "not checked"
    ) {
        errors.push(
            `line ${row.line}: release-relevant row has evidence basis 'not checked'`,
        );
    }
    if (row.verdict === "evidence-compatible") {
        const proofLike =
            /mutation|live|executed|run|fixture|прогон|мутац|жив/i.test(
                evidence,
            );
        if (!evidence || evidence === "not checked" || !proofLike) {
            errors.push(
                `line ${row.line}: evidence-compatible requires execution/mutation evidence, got '${evidence || "(empty)"}'`,
            );
        }
    }
    const needsReplacement =
        row.verdict === "delete candidate" ||
        row.action === "delete-after-replacement" ||
        row.action === "merge";
    if (
        needsReplacement &&
        (!row.replacementCoverage || row.replacementCoverage === "n/a")
    ) {
        errors.push(
            `line ${row.line}: delete/merge row lacks replacement coverage`,
        );
    }
    if (
        row.verdict === "duplicate" &&
        !/duplicate of|дублирует|дублёр|дублируется/i.test(row.notes)
    ) {
        errors.push(
            `line ${row.line}: duplicate verdict must name the duplicate in notes`,
        );
    }
    if (!uncode(row.notes)) errors.push(`line ${row.line}: empty notes`);
}

const missing = [...scanned].filter((file) => !covered.has(file)).sort();
if (missing.length) {
    errors.push(
        `test files missing from registry (${missing.length}): ${missing.slice(0, 30).join(", ")}${missing.length > 30 ? " …" : ""}`,
    );
}

if (errors.length) {
    console.error("Current test triage guard failed:");
    for (const error of errors) console.error(`  - ${error}`);
    if (warnings.length) {
        console.error("Warnings:");
        for (const warning of warnings) console.error(`  - ${warning}`);
    }
    process.exit(1);
}

console.log(
    `Current test triage guard OK: ${rows.length} rows cover ${covered.size} scanned test artifact(s); scanner roots: ${scanRootArgs.length ? scanRootArgs.join(",") : DEFAULT_SCAN_ROOTS.join(",")}.`,
);
if (warnings.length) {
    console.log("Warnings:");
    for (const warning of warnings) console.log(`  - ${warning}`);
}
