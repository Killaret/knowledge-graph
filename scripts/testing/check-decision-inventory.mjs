// Decision inventory guard — VERIFY-INVENTORY-1.
//
// Validates the machine-readable inventory table in docs/verify/decision-inventory.md
// and scans production Go/Python code for system-event names. During the first
// migration an inventory row without an emitter is a warning, while an emitted
// event missing from the inventory is an error.

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";

const args = process.argv.slice(2);
let repoRoot = ".";
let inventoryPath = null;
let strictUnused = false;
const scanRoots = [];

for (const arg of args) {
    if (arg.startsWith("--inventory=")) {
        inventoryPath = arg.slice("--inventory=".length);
    } else if (arg.startsWith("--scan-root=")) {
        scanRoots.push(arg.slice("--scan-root=".length));
    } else if (arg === "--strict-unused") {
        strictUnused = true;
    } else if (!arg.startsWith("--")) {
        repoRoot = arg;
    } else {
        console.error(`Decision inventory guard: unknown argument ${arg}`);
        process.exit(2);
    }
}

repoRoot = resolve(repoRoot);
inventoryPath = resolve(
    inventoryPath ?? join(repoRoot, "docs", "verify", "decision-inventory.md"),
);
const roots = scanRoots.length
    ? scanRoots.map((root) => resolve(root))
    : ["backend", "services/graph-service", "nlp-service"].map((dir) =>
          join(repoRoot, dir),
      );

const EXPECTED_HEADERS = [
    "ID",
    "service",
    "layer",
    "file/function/route",
    "entry condition",
    "outcomes",
    "event",
    "level",
    "durable",
    "areas",
    "data policy",
];
const SERVICES = new Set([
    "backend",
    "worker",
    "nlp",
    "graph-service",
    "frontend",
    "operations",
]);
const LAYERS = new Set([
    "interfaces",
    "application",
    "domain",
    "infrastructure",
    "worker",
    "nlp",
    "graph",
    "frontend",
    "operations",
]);
const LEVELS = new Set(["debug", "info", "warn", "error"]);
const ID_RE = /^DP-\d{3}$/;
const EVENT_RE = /^[a-z][a-z0-9]*(?:\.[a-z0-9_]+){2,}$/;
const AREAS_RE = /^(operations|O(?:[1-9]|1[0-2])(?:,O(?:[1-9]|1[0-2]))*)$/;

const errors = [];
const warnings = [];

function lineNumber(text, index) {
    return text.slice(0, index).split("\n").length;
}

function uncode(value) {
    return value.trim().replace(/^`+|`+$/g, "").trim();
}

function parseInventory(path) {
    if (!existsSync(path)) {
        errors.push(`inventory file not found: ${path}`);
        return [];
    }
    const text = readFileSync(path, "utf8");
    const lines = text.split(/\r?\n/);
    const headerIndex = lines.findIndex((line) =>
        line.trim().startsWith("| ID |"),
    );
    if (headerIndex === -1) {
        errors.push("inventory table header not found");
        return [];
    }

    const splitRow = (line) =>
        line
            .trim()
            .replace(/^\|/, "")
            .replace(/\|$/, "")
            .split("|")
            .map((cell) => cell.trim());

    const headers = splitRow(lines[headerIndex]);
    if (headers.join("|") !== EXPECTED_HEADERS.join("|")) {
        errors.push(
            `inventory headers mismatch at line ${headerIndex + 1}: expected ${EXPECTED_HEADERS.join(" | ")}`,
        );
    }
    const separator = lines[headerIndex + 1] ?? "";
    if (!/^\|(?:\s*-+\s*\|)+$/.test(separator.trim())) {
        errors.push(
            `inventory table separator missing or malformed at line ${headerIndex + 2}`,
        );
    }

    const rows = [];
    const ids = new Map();
    const events = new Map();
    for (let i = headerIndex + 2; i < lines.length; i++) {
        const raw = lines[i];
        if (!raw.trim().startsWith("|")) break;
        if (!raw.trim()) continue;
        const cells = splitRow(raw);
        if (cells.length !== EXPECTED_HEADERS.length) {
            errors.push(
                `inventory row ${i + 1} has ${cells.length} cells, expected ${EXPECTED_HEADERS.length}`,
            );
            continue;
        }
        const row = Object.fromEntries(
            EXPECTED_HEADERS.map((header, index) => [header, cells[index]]),
        );
        row.line = i + 1;
        row.eventName = uncode(row.event);
        rows.push(row);

        if (!ID_RE.test(row.ID)) {
            errors.push(`line ${row.line}: invalid ID '${row.ID}', expected DP-NNN`);
        }
        if (ids.has(row.ID)) {
            errors.push(`line ${row.line}: duplicate ID ${row.ID}, first at line ${ids.get(row.ID)}`);
        }
        ids.set(row.ID, row.line);

        if (!SERVICES.has(row.service)) {
            errors.push(`line ${row.line}: invalid service '${row.service}'`);
        }
        if (!LAYERS.has(row.layer)) {
            errors.push(`line ${row.line}: invalid layer '${row.layer}'`);
        }
        if (!LEVELS.has(row.level)) {
            errors.push(`line ${row.line}: invalid level '${row.level}'`);
        }
        if (!["yes", "no"].includes(row.durable)) {
            errors.push(`line ${row.line}: durable must be yes or no`);
        }
        if (!AREAS_RE.test(row.areas)) {
            errors.push(`line ${row.line}: invalid areas '${row.areas}'`);
        }
        for (const required of [
            "file/function/route",
            "entry condition",
            "outcomes",
            "data policy",
        ]) {
            if (!row[required]) {
                errors.push(`line ${row.line}: empty required cell '${required}'`);
            }
        }
        if (!EVENT_RE.test(row.eventName)) {
            errors.push(`line ${row.line}: invalid event name '${row.eventName}'`);
        }
        if (events.has(row.eventName)) {
            errors.push(
                `line ${row.line}: duplicate event ${row.eventName}, first at line ${events.get(row.eventName)}`,
            );
        }
        events.set(row.eventName, row.line);
    }
    if (!rows.length) errors.push("inventory table has no rows");
    return rows;
}

function shouldSkipFile(path) {
    const normalized = path.split("\\").join("/");
    const base = normalized.split("/").pop();
    return (
        base.endsWith("_test.go") ||
        base.startsWith("test_") ||
        normalized.includes("/tests/") ||
        normalized.includes("/testdata/")
    );
}

function walk(dir, out) {
    if (!existsSync(dir)) return;
    for (const entry of readdirSync(dir)) {
        const path = join(dir, entry);
        const stat = statSync(path);
        if (stat.isDirectory()) {
            walk(path, out);
        } else if (
            stat.isFile() &&
            (path.endsWith(".go") || path.endsWith(".py")) &&
            !shouldSkipFile(path)
        ) {
            out.push(path);
        }
    }
}

const EVENT_LITERAL_RE = /["'`]([a-z][a-z0-9]*(?:\.[a-z0-9_]+){2,})["'`]/g;

function scanFile(path, root, found) {
    const text = readFileSync(path, "utf8");
    const lines = text.split(/\r?\n/);
    lines.forEach((rawLine, index) => {
        // Comments and prose are not emitters. The contract requires the
        // event token to sit on an event/systemlog-bearing production line.
        const hash = rawLine.indexOf("#");
        const slash = rawLine.indexOf("//");
        let line = rawLine;
        if (slash !== -1) line = line.slice(0, slash);
        if (hash !== -1) line = line.slice(0, hash);
        if (!/event|systemlog/i.test(line)) return;
        for (const match of line.matchAll(EVENT_LITERAL_RE)) {
            found.push({
                event: match[1],
                file: relative(root, path).split("\\").join("/") || path,
                line: index + 1,
                root,
            });
        }
    });
}

const inventoryRows = parseInventory(inventoryPath);
const inventoryEvents = new Set(inventoryRows.map((row) => row.eventName));

for (const root of roots) {
    if (!existsSync(root)) {
        errors.push(`scan root not found: ${root}`);
    }
}

const foundEvents = [];
const files = [];
for (const root of roots) walk(root, files);
for (const file of files) {
    const ownerRoot = roots.find((root) => file.startsWith(root));
    scanFile(file, ownerRoot ?? repoRoot, foundEvents);
}

const emitted = new Map();
for (const item of foundEvents) {
    if (!emitted.has(item.event)) emitted.set(item.event, []);
    emitted.get(item.event).push(item);
    if (!inventoryEvents.has(item.event)) {
        errors.push(
            `event outside inventory: ${item.event} at ${item.file}:${item.line}`,
        );
    }
}

for (const row of inventoryRows) {
    if (!emitted.has(row.eventName)) {
        const message = `inventory event has no production emitter yet: ${row.eventName} (${row.ID}, line ${row.line})`;
        if (strictUnused) errors.push(message);
        else warnings.push(message);
    }
}

if (errors.length) {
    console.error("Decision inventory guard: FAIL");
    for (const error of errors) console.error(`  - ${error}`);
    if (warnings.length) {
        console.error("  warnings:");
        for (const warning of warnings) console.error(`  - ${warning}`);
    }
    process.exit(1);
}

console.log(
    `Decision inventory guard OK: ${inventoryRows.length} rows, ${emitted.size} distinct emitted events, ${files.length} production files scanned.`,
);
if (warnings.length) {
    console.log(`warnings during migration: ${warnings.length}`);
    for (const warning of warnings) console.log(`  - ${warning}`);
}
