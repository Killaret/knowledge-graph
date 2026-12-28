// Board limits guard for BOARD-2.
//
// The board answers one question — "what is being done right now and whose
// turn it is". It cannot answer it when an agent's section holds dozens of
// rows, so active work is limited and everything else lives in the backlog.
//
// THE LIMITS ARE OWNER DECISIONS, NOT TUNABLES. BOARD-2 forbids changing them
// to make a run pass; only the owner may change them, and only on the record.
// 2026-09-21: "пять задач в работе, остальные должны быть в бэклоге",
// "на Devin — три". See decision 48 in docs/DECISIONS.md and the spec at
// docs/tasks/BOARD-2-board-size-and-backlog-policy.md. An agent moving these
// numbers on its own authority is loosening a guard on itself - do not.
//
// Rules (spec table):
//   1. The first bold word of a row's status must come from the status
//      dictionary, in agent sections, "На человеке", and the backlog.
//   2. `в работе` + `отклонено` per agent section <= 6 (temporary until 1.0,
//      owner decision 154; standing limit 3); since KG-BOARD-1 the
//      same statuses are an error in "Бэклог" and "На человеке" - the row
//      belongs in the holder's section (decision 112, spec п. 5).
//   3. `на ревью` across the whole board <= 10 (temporary until 1.0, decision
//      154; standing limit 5). Exact one-off owner exceptions
//      may be listed in board-review-exceptions.txt with a decision number;
//      they do not change the standing limit.
//   4. `бэклог` and `решает владелец` statuses are forbidden inside agent
//      sections - they belong in "Бэклог" / "На человеке".
//   5. A backlog row is at most 500 bytes.
//   6. "На человеке" holding more than 7 rows is a warning, not an error.
//   7. Reply retention (BOARD-3, owner decision 68): a reply in
//      "Обмен репликами" is at most 600 characters and at most three days
//      old by the date in its heading. Tests pin "today" via --today=YYYY-MM-DD.
//   8. Staleness (KG-BOARD-1, decision 112) — warnings only, never errors:
//      rows without movement past their status deadline and "Прочитано"
//      markers older than 3 days. Movement is the later of the "Обновлено"
//      column and the last commit of the spec file at HEAD.
//
// Terminal-row retention is not duplicated here; check-decisions.mjs owns it.
// The archive itself is a directory - docs/archive/board/ - not a section.

import { readFileSync, existsSync } from "node:fs";
import { resolve, join } from "node:path";
import { execFileSync } from "node:child_process";
import {
    parseBoard,
    firstStatusWord,
    specFileOf,
    updatedOf,
    parseReadMarkers,
    rowId,
    STATUS_WORDS,
    AGENT_SECTIONS,
    OWNER_SECTION,
    BACKLOG_SECTION,
    REPLIES_SECTION,
} from "./lib/board-parse.mjs";

const args = process.argv.slice(2);
let repoRoot = ".";
let boardPath = null;
let reviewExceptionsPath = null;
let today = null;
for (const arg of args) {
    if (arg.startsWith("--board=")) {
        boardPath = resolve(arg.slice("--board=".length));
    } else if (arg.startsWith("--review-exceptions=")) {
        reviewExceptionsPath = resolve(arg.slice("--review-exceptions=".length));
    } else if (arg.startsWith("--today=")) {
        today = arg.slice("--today=".length);
    } else {
        repoRoot = arg;
    }
}
repoRoot = resolve(repoRoot);
if (!boardPath) boardPath = join(repoRoot, "docs", "AI_HANDOFF.md");
if (!reviewExceptionsPath) {
    reviewExceptionsPath = join(repoRoot, "scripts", "testing", "board-review-exceptions.txt");
}

function loadReviewExceptions() {
    if (!existsSync(reviewExceptionsPath)) return new Map();
    const exceptions = new Map();
    for (const raw of readFileSync(reviewExceptionsPath, "utf8").split(/\r?\n/)) {
        const line = raw.trim();
        if (!line || line.startsWith("#")) continue;
        const [task, decision, ...note] = line.split("|").map((part) => part.trim());
        if (task) exceptions.set(task, { decision, note: note.join("|") });
    }
    return exceptions;
}

const BACKLOG_ONLY_STATUSES = ["бэклог", "решает владелец"];

const MAX_ACTIVE_PER_AGENT = 6;
const MAX_ON_REVIEW_TOTAL = 10;
const MAX_BACKLOG_ROW_BYTES = 500;
const OWNER_SECTION_SOFT_LIMIT = 7;
const MAX_REPLY_CHARS = 600;
const MAX_REPLY_AGE_DAYS = 3;
const REPLY_DATE_RE = /\d{4}-\d{2}-\d{2}/;

// Days without movement per status before a row is overdue (decision 112).
const STALE_DAYS = { "в работе": 2, отклонено: 2, "на ревью": 1, "решает владелец": 3 };
const READ_MARKER_STALE_DAYS = 3;

const errors = [];
const warnings = [];

// ---------------------------------------------------------------------------
// Parse the board into sections (shared parser, KG-BOARD-1)
// ---------------------------------------------------------------------------

const text = readFileSync(boardPath, "utf8");
const { lines, sections } = parseBoard(text);

function statusWord(row) {
    return firstStatusWord(row.parts[row.parts.length - 2] ?? "");
}

function shortRow(row) {
    const firstCell = row.parts[0].replace(/\*\*/g, "");
    return `line ${row.lineNo} (${firstCell.slice(0, 60)})`;
}

// ---------------------------------------------------------------------------
// Rule 1: status dictionary
// ---------------------------------------------------------------------------

for (const [section, rows] of Object.entries(sections)) {
    for (const row of rows) {
        const word = statusWord(row);
        if (!STATUS_WORDS.includes(word)) {
            errors.push(
                `${section}: ${shortRow(row)}: status outside the dictionary ` +
                    `(got "${word}", allowed: ${STATUS_WORDS.join(", ")})`,
            );
        }
    }
}

// ---------------------------------------------------------------------------
// Rule 2: active work per agent <= MAX_ACTIVE_PER_AGENT; active statuses in
// Бэклог / На человеке are an error (KG-BOARD-1, п. 5)
// ---------------------------------------------------------------------------

for (const section of AGENT_SECTIONS) {
    const rows = sections[section] ?? [];
    const active = rows.filter((r) => ["в работе", "отклонено"].includes(statusWord(r)));
    if (active.length > MAX_ACTIVE_PER_AGENT) {
        errors.push(
            `${section}: ${active.length} rows in "в работе"/"отклонено", ` +
                `limit is ${MAX_ACTIVE_PER_AGENT}: ` +
                active.map(shortRow).join("; "),
        );
    }
}

for (const section of [BACKLOG_SECTION, OWNER_SECTION]) {
    for (const row of sections[section] ?? []) {
        const word = statusWord(row);
        if (["в работе", "отклонено"].includes(word)) {
            errors.push(
                `${section}: ${shortRow(row)}: status "${word}" is not for this ` +
                    `section - move the row to the holder's section`,
            );
        }
    }
}

// ---------------------------------------------------------------------------
// Rule 3: rows under review across the board <= MAX_ON_REVIEW_TOTAL
// ---------------------------------------------------------------------------

const reviewRows = [];
for (const [section, rows] of Object.entries(sections)) {
    for (const row of rows) {
        if (statusWord(row) === "на ревью") reviewRows.push({ section, row });
    }
}
const reviewExceptions = loadReviewExceptions();
const exceptedReviewRows = reviewRows.filter((r) => reviewExceptions.has(rowId(r.row)));
const countedReviewRows = reviewRows.filter((r) => !reviewExceptions.has(rowId(r.row)));
if (countedReviewRows.length > MAX_ON_REVIEW_TOTAL) {
    errors.push(
        `${countedReviewRows.length} rows in "на ревью" across the board, ` +
            `limit is ${MAX_ON_REVIEW_TOTAL}: ` +
            countedReviewRows.map((r) => `${r.section} ${shortRow(r.row)}`).join("; "),
    );
}

// ---------------------------------------------------------------------------
// Rule 4: backlog-only statuses forbidden inside agent sections
// ---------------------------------------------------------------------------

for (const section of AGENT_SECTIONS) {
    for (const row of sections[section] ?? []) {
        const word = statusWord(row);
        if (BACKLOG_ONLY_STATUSES.includes(word)) {
            errors.push(
                `${section}: ${shortRow(row)}: status "${word}" does not belong ` +
                    `in an agent section - move the row to ` +
                    `"${word === "бэклог" ? "Бэклог" : "На человеке"}"`,
            );
        }
    }
}

// ---------------------------------------------------------------------------
// Rule 5: backlog row size <= MAX_BACKLOG_ROW_BYTES
// ---------------------------------------------------------------------------

for (const row of sections[BACKLOG_SECTION] ?? []) {
    const bytes = Buffer.byteLength(row.line, "utf8");
    if (bytes > MAX_BACKLOG_ROW_BYTES) {
        errors.push(
            `${BACKLOG_SECTION}: ${shortRow(row)}: row is ${bytes} bytes, ` +
                `limit is ${MAX_BACKLOG_ROW_BYTES} - details belong in the spec file`,
        );
    }
}

// ---------------------------------------------------------------------------
// Rule 6: owner section soft limit (warning only)
// ---------------------------------------------------------------------------

const ownerRows = sections[OWNER_SECTION] ?? [];
if (ownerRows.length > OWNER_SECTION_SOFT_LIMIT) {
    warnings.push(
        `${OWNER_SECTION}: ${ownerRows.length} rows, soft limit is ` +
            `${OWNER_SECTION_SOFT_LIMIT} - the owner should see the overload`,
    );
}

// ---------------------------------------------------------------------------
// Rule 7: reply watcher - replies are short pointers, at most three days old
// ---------------------------------------------------------------------------

const repliesThreshold = today ? new Date(today) : new Date();
repliesThreshold.setHours(0, 0, 0, 0);
repliesThreshold.setDate(repliesThreshold.getDate() - MAX_REPLY_AGE_DAYS);

function extractRepliesLocal() {
    const start = lines.findIndex((l) => /^##\s+Обмен репликами/.test(l));
    if (start === -1) return [];
    const replies = [];
    let paragraph = [];
    let startLine = 0;
    const flush = () => {
        const text = paragraph.join("\n").trim();
        paragraph = [];
        if (!text.startsWith("**")) return;
        const heading = text.split("**", 2)[1] ?? "";
        const m = heading.match(REPLY_DATE_RE) ?? text.match(REPLY_DATE_RE);
        if (!m) return; // section prose, not a reply
        replies.push({ lineNo: startLine, text, date: m[0] });
    };
    for (let i = start + 1; i < lines.length; i++) {
        const line = lines[i];
        if (/^##\s+/.test(line)) break;
        if (line.trim() === "") {
            flush();
        } else {
            if (paragraph.length === 0) startLine = i + 1;
            paragraph.push(line);
        }
    }
    flush();
    return replies;
}

for (const reply of extractRepliesLocal()) {
    const label = `line ${reply.lineNo} (${reply.date})`;
    if ([...reply.text].length > MAX_REPLY_CHARS) {
        errors.push(
            `${REPLIES_SECTION}: ${label}: reply is ${[...reply.text].length} ` +
                `characters, limit is ${MAX_REPLY_CHARS} - a reply is a pointer, ` +
                `not a retelling`,
        );
    }
    if (new Date(reply.date) < repliesThreshold) {
        errors.push(
            `${REPLIES_SECTION}: ${label}: reply is older than ` +
                `${MAX_REPLY_AGE_DAYS} days - its trace stays in AI_LOG.md and git`,
        );
    }
}

// ---------------------------------------------------------------------------
// Rule 8: staleness warnings (KG-BOARD-1, decision 112) - never errors
// ---------------------------------------------------------------------------

const now = today ? new Date(today + "T00:00:00") : new Date();
now.setHours(0, 0, 0, 0);
const DAY = 86400000;

function gitDateOfSpec(spec) {
    try {
        const out = execFileSync(
            "git",
            ["-C", repoRoot, "log", "-1", "--format=%cs", "HEAD", "--", `docs/${spec}`],
            { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] },
        ).trim();
        return out || null;
    } catch {
        return null;
    }
}

for (const [section, rows] of Object.entries(sections)) {
    for (const row of rows) {
        const word = statusWord(row);
        if (STALE_DAYS[word] === undefined) continue;
        const updated = updatedOf(row);
        let best = /^\d{4}-\d{2}-\d{2}$/.test(updated) ? updated : null;
        const spec = specFileOf(row);
        if (spec) {
            const cs = gitDateOfSpec(spec);
            if (cs && (!best || cs > best)) best = cs;
        }
        if (!best) continue;
        const age = Math.floor((now - new Date(best + "T00:00:00")) / DAY);
        if (age > STALE_DAYS[word]) {
            warnings.push(
                `${section}: ${shortRow(row)}: no movement for ${age} days, ` +
                    `"${word}" allows ${STALE_DAYS[word]} - overdue by ${age - STALE_DAYS[word]}`,
            );
        }
    }
}

for (const m of parseReadMarkers(lines)) {
    const age = Math.floor((now - new Date(m.date + "T00:00:00")) / DAY);
    if (age > READ_MARKER_STALE_DAYS) {
        warnings.push(
            `Прочитано: ${m.agent} — ${m.date}: ${age} days without reading the board`,
        );
    }
}

// ---------------------------------------------------------------------------
// Output
// ---------------------------------------------------------------------------

if (errors.length) {
    console.error("Board limits guard failed:");
    for (const err of errors) console.error(`  ${err}`);
    process.exit(1);
}

for (const warn of warnings) console.warn(`Board limits warning: ${warn}`);

const devinActive = (sections["На Devin"] ?? []).filter((r) =>
    ["в работе", "отклонено"].includes(statusWord(r)),
).length;
const backlogCount = (sections[BACKLOG_SECTION] ?? []).length;
console.log(
    `Board limits OK: Devin ${devinActive}/${MAX_ACTIVE_PER_AGENT} в работе, ` +
        `на ревью ${countedReviewRows.length}/${MAX_ON_REVIEW_TOTAL}` +
        `${exceptedReviewRows.length ? ` (+${exceptedReviewRows.length} owner exception${exceptedReviewRows.length === 1 ? "" : "s"})` : ""}, ` +
        `бэклог ${backlogCount} строк.`,
);
