#!/usr/bin/env node
/**
 * REVIEW-NUM-1 guard: docs/agents/REVIEW_INDEX.md is the single global
 * review-number registry. Event headings in docs/tasks/*-review-findings.md
 * must match the registry one-to-one; pre-registry task-local collisions are
 * allowed only when listed in review-number-legacy-exceptions.txt.
 *
 * Usage: node scripts/testing/check-review-numbers.mjs [repoRoot]
 */
import { readdirSync, readFileSync, existsSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(process.argv[2] ?? ".");
const indexPath = join(root, "docs", "agents", "REVIEW_INDEX.md");
const exceptionsPath = join(root, "scripts", "testing", "review-number-legacy-exceptions.txt");
const tasksDir = join(root, "docs", "tasks");
const errors = [];

function fail(message) {
  errors.push(message);
}

function parseRegistry() {
  if (!existsSync(indexPath)) {
    fail("missing docs/agents/REVIEW_INDEX.md");
    return new Map();
  }
  const rows = new Map();
  const text = readFileSync(indexPath, "utf8");
  for (const [lineNo, line] of text.split("\n").entries()) {
    const m = line.match(/^\|\s*(\d+)\s*\|\s*([^|]+?)\s*\|\s*([^|]+?)\s*\|\s*([^|]+?)\s*\|/);
    if (!m) continue;
    const num = Number(m[1]);
    const task = m[2].trim();
    if (rows.has(num)) {
      fail(`registry duplicate: review №${num} is assigned to both ${rows.get(num).task} and ${task}`);
      continue;
    }
    const link = line.match(/\]\(\.\.\/tasks\/([^)]+-review-findings\.md)\)/);
    if (!link) {
      fail(`registry row №${num} ${task} has no ../tasks/*-review-findings.md link`);
      continue;
    }
    rows.set(num, {
      num,
      task,
      date: m[3].trim(),
      author: m[4].trim(),
      file: link[1],
      lineNo: lineNo + 1,
    });
  }
  if (rows.size === 0) fail("registry contains no review rows");
  return rows;
}

function parseExceptions() {
  const rows = new Map();
  if (!existsSync(exceptionsPath)) return rows;
  for (const [lineNo, raw] of readFileSync(exceptionsPath, "utf8").split("\n").entries()) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const parts = line.split("|");
    if (parts.length < 4) {
      fail(`exceptions line ${lineNo + 1} must use number|task|review-file|reason`);
      continue;
    }
    const [numText, task, file] = parts;
    const num = Number(numText);
    if (!Number.isInteger(num) || num <= 0) {
      fail(`exceptions line ${lineNo + 1} has invalid review number '${numText}'`);
      continue;
    }
    rows.set(`${num}|${task}|${file}`, { num, task, file, lineNo: lineNo + 1 });
  }
  return rows;
}

function eventNumber(line) {
  const parenthetical = [...line.matchAll(/\(ревью\s+№(\d+)\)/gi)];
  if (parenthetical.length) return Number(parenthetical.at(-1)[1]);

  const directIndex = line.match(/разбор\s+ревью\s+№(\d+)/i);
  if (directIndex) return Number(directIndex[1]);

  const anyNumbers = [...line.matchAll(/ревью\s+№(\d+)/gi)];
  if (/разбор\s+ревью/i.test(line) && anyNumbers.length) return Number(anyNumbers[0][1]);

  const direct = line.match(/^#{1,4}\s*(?:[A-ZА-Я0-9-]+\s+—\s*)?ревью\s+№(\d+)/i);
  if (direct) return Number(direct[1]);

  const afterDash = line.match(/—\s*ревью\s+№(\d+)/i);
  if (afterDash) return Number(afterDash[1]);
  return null;
}

function scanEvents() {
  const events = [];
  const files = readdirSync(tasksDir)
    .filter((f) => f.endsWith("-review-findings.md"))
    .sort();
  for (const file of files) {
    const task = file.replace(/-review-findings\.md$/, "");
    const lines = readFileSync(join(tasksDir, file), "utf8").split("\n");
    for (const [index, line] of lines.entries()) {
      if (!/^#{1,4}\s/.test(line)) continue;
      const num = eventNumber(line);
      if (num == null) continue;
      events.push({ num, task, file, line: index + 1, text: line.trim() });
    }
  }
  return events;
}

const registry = parseRegistry();
const exceptions = parseExceptions();
const events = scanEvents();
const exceptionEvents = new Set();
const canonicalEvents = [];

for (const [key, row] of exceptions) {
  const matches = events.filter((e) => e.num === row.num && e.task === row.task && e.file === row.file);
  if (!matches.length) {
    fail(`stale exception ${key} at review-number-legacy-exceptions.txt:${row.lineNo}`);
    continue;
  }
  if (matches.length > 1) {
    fail(`overbroad exception ${key}: matches ${matches.length} headings at review-number-legacy-exceptions.txt:${row.lineNo}`);
    continue;
  }
  exceptionEvents.add(matches[0]);
}

for (const event of events) {
  if (exceptionEvents.has(event)) continue;
  canonicalEvents.push(event);
  const row = registry.get(event.num);
  if (!row) {
    fail(`heading without registry row: review №${event.num} at docs/tasks/${event.file}:${event.line} (${event.text})`);
  } else if (row.task !== event.task) {
    fail(`review №${event.num} task mismatch: registry says ${row.task}, heading is in ${event.task} (docs/tasks/${event.file}:${event.line})`);
  }
}

const byNumber = new Map();
for (const event of canonicalEvents) {
  if (!byNumber.has(event.num)) byNumber.set(event.num, []);
  byNumber.get(event.num).push(event);
}
for (const [num, rows] of [...byNumber.entries()].sort((a, b) => a[0] - b[0])) {
  if (rows.length <= 1) continue;
  const places = rows.map((e) => `${e.task} docs/tasks/${e.file}:${e.line}`).join("; ");
  fail(`duplicate review №${num} in current review headings: ${places}`);
}

for (const row of registry.values()) {
  const found = canonicalEvents.some((e) => e.num === row.num && e.task === row.task);
  if (!found) {
    fail(`registry row without matching review heading: №${row.num} ${row.task} (REVIEW_INDEX.md:${row.lineNo})`);
  }
  if (!existsSync(join(tasksDir, row.file))) {
    fail(`registry row №${row.num} points at missing docs/tasks/${row.file}`);
  }
}

if (errors.length) {
  console.error("Review number registry check failed:");
  for (const error of errors) console.error(`  - ${error}`);
  process.exit(1);
}

console.log(
  `Review number registry OK: ${registry.size} registry rows, ${canonicalEvents.length} canonical headings, ${exceptionEvents.size} legacy exception headings.`,
);
