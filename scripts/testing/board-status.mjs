// Board summary (KG-BOARD-1): who must act, what is overdue, what is due soon.
//
// Reads the board from origin — not the working copy: the working copy may
// lag behind, and a stale board read at session start is how a 27-day absence
// went unnoticed (RULES-IMPORT-1). Spec: docs/tasks/KG-BOARD-1-board-summary-and-staleness.md
//
//   node scripts/testing/board-status.mjs [repoRoot]
//       [--board=<file>] [--today=YYYY-MM-DD] [--no-fetch] [--archive <слова>]
//
// Exit 0 always; non-zero only when the board cannot be read at all.
//
// BRANCH is the integration branch agents push to. OVERLAY-1 target model moves
// pushes to main; the constant flips at the cutover.

import { readFileSync, readdirSync } from "node:fs";
import { resolve, join } from "node:path";
import { execFileSync } from "node:child_process";
import {
    parseBoard,
    parseReadMarkers,
    statusWordOf,
    updatedOf,
    rowId,
    specFileOf,
    holderOf,
    deadlineOf,
} from "./lib/board-parse.mjs";

const BRANCH = "ai-agents";
const BOARD_PATH = "docs/AI_HANDOFF.md";

// Days without movement per status before a row is overdue (decision 112).
const STALE_DAYS = { "в работе": 2, отклонено: 2, "на ревью": 1, "решает владелец": 3 };
const READ_MARKER_STALE_DAYS = 3;
const HOLDERS = ["Devin", "Claude Code", "владелец"];
const SECTION_ORDER = ["На Devin", "На Claude Code", "На человеке"];

const args = process.argv.slice(2);
let repoRoot = ".";
let boardFile = null;
let todayArg = null;
let noFetch = false;
let archiveWords = null;
for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg.startsWith("--board=")) boardFile = resolve(arg.slice("--board=".length));
    else if (arg.startsWith("--today=")) todayArg = arg.slice("--today=".length);
    else if (arg === "--no-fetch") noFetch = true;
    else if (arg === "--archive") {
        archiveWords = args.slice(i + 1);
        break;
    } else repoRoot = arg;
}
repoRoot = resolve(repoRoot);

function execFileSyncSafe(cmd, cargs) {
    try {
        execFileSync(cmd, cargs, { stdio: "ignore" });
        return true;
    } catch {
        return false;
    }
}

function git(...gargs) {
    try {
        return execFileSync("git", ["-C", repoRoot, ...gargs], {
            encoding: "utf8",
            stdio: ["ignore", "pipe", "ignore"],
        }).trim();
    } catch {
        return "";
    }
}

const today = todayArg ? new Date(todayArg + "T00:00:00") : new Date();
today.setHours(0, 0, 0, 0);
const DAY = 86400000;

function ageDays(dateStr) {
    const d = new Date(dateStr + "T00:00:00");
    if (Number.isNaN(d.getTime())) return null;
    return Math.floor((today - d) / DAY);
}

// ---------------------------------------------------------------------------
// Archive search: rows of docs/archive/board/*.md containing all words.
// ---------------------------------------------------------------------------
if (archiveWords) {
    const words = archiveWords.map((w) => w.toLowerCase());
    const dir = join(repoRoot, "docs", "archive", "board");
    let files = [];
    try {
        files = readdirSync(dir).filter((f) => f.endsWith(".md")).sort().reverse();
    } catch {
        console.error(`board-status: архив не читается: ${dir}`);
        process.exit(1);
    }
    let found = 0;
    for (const file of files) {
        const month = file.replace(/\.md$/, "");
        const text = readFileSync(join(dir, file), "utf8");
        for (const line of text.split(/\r?\n/)) {
            if (!line.startsWith("|") || /^\|[-\s|]+\|/.test(line)) continue;
            const low = line.toLowerCase();
            if (!words.every((w) => low.includes(w))) continue;
            const parts = line.replace(/^\|+/, "").replace(/\|+$/, "").split("|").map((s) => s.trim());
            if (parts.length < 4 || parts.some((p) => /^статус$/i.test(p))) continue;
            const status = parts[parts.length - 2].replace(/\*\*/g, "").slice(0, 200);
            console.log(`${month} | ${parts[0].replace(/\*\*/g, "")} | ${status}`);
            found++;
        }
    }
    if (!found) console.log("board-status: в архиве ничего не найдено");
    process.exit(0);
}

// ---------------------------------------------------------------------------
// Read the board: origin first, working copy only via --board.
// ---------------------------------------------------------------------------
let text;
let revision = null;
let fetchWarning = null;
if (boardFile) {
    try {
        text = readFileSync(boardFile, "utf8");
    } catch {
        console.error(`board-status: доска не читается: ${boardFile}`);
        process.exit(1);
    }
    revision = "HEAD";
} else {
    if (!noFetch) {
        const before = git("rev-parse", `origin/${BRANCH}`);
        const ok = execFileSyncSafe("git", ["-C", repoRoot, "fetch", "origin", BRANCH]);
        const after = git("rev-parse", `origin/${BRANCH}`);
        if (!after) {
            console.error(`board-status: origin/${BRANCH} не существует — сводку построить не из чего`);
            process.exit(1);
        }
        if (!ok && !before) fetchWarning = `fetch не удался, доска на ${after.slice(0, 7)}`;
    }
    revision = git("rev-parse", `origin/${BRANCH}`);
    if (!revision) {
        console.error(`board-status: origin/${BRANCH} не найден (нет сети? клон неполный?) — используй --board или --no-fetch`);
        process.exit(1);
    }
    text = git("show", `origin/${BRANCH}:${BOARD_PATH}`);
    if (!text) {
        console.error(`board-status: ${BOARD_PATH} не читается из origin/${BRANCH}`);
        process.exit(1);
    }
}

const shortHash = revision ? revision.slice(0, 7) : "?";
const { lines, sections, replies } = parseBoard(text);
const markers = parseReadMarkers(lines);

// Movement of a row: the later of the "Обновлено" column and the last commit
// of the spec file at the board's revision.
function movementOf(row) {
    const updated = updatedOf(row);
    let best = /^\d{4}-\d{2}-\d{2}$/.test(updated) ? updated : null;
    const spec = specFileOf(row);
    if (spec && revision) {
        const cs = git("log", "-1", "--format=%cs", revision, "--", `docs/${spec}`);
        if (cs && (!best || cs > best)) best = cs;
    }
    return best;
}

function rowLine(row) {
    const id = rowId(row);
    const word = statusWordOf(row);
    const marks = [];
    const movement = movementOf(row);
    let age = null;
    if (movement) age = ageDays(movement);
    if (age !== null && STALE_DAYS[word] !== undefined && age > STALE_DAYS[word]) {
        marks.push(`просрочено ${age - STALE_DAYS[word]} дн.`);
    }
    const dl = deadlineOf(row);
    if (dl) {
        const year = dl.year ?? today.getFullYear();
        const due = new Date(year, dl.month - 1, dl.day);
        const diff = Math.floor((due - today) / DAY);
        if (diff === 0) marks.push("срок сегодня");
        else if (diff === 1) marks.push("срок завтра");
        else if (diff < 0) marks.push("срок прошёл");
    }
    const spec = specFileOf(row);
    const ageText = age !== null ? `${age} дн.` : "дата неизвестна";
    const markText = marks.length ? ` · ${marks.join(" · ")}` : "";
    const specText = spec ? ` · ${spec}` : "";
    return `  ${id} — ${word}, ${ageText}${markText}${specText}`;
}

// ---------------------------------------------------------------------------
// Output
// ---------------------------------------------------------------------------
const out = [];
if (fetchWarning) out.push(`board-status: ${fetchWarning}`);
out.push(`board-status: доска из origin/${BRANCH} @ ${shortHash}`);
out.push("");

for (const m of markers) {
    const age = ageDays(m.date);
    const stale = age !== null && age > READ_MARKER_STALE_DAYS ? " — давно не читал" : "";
    out.push(`Прочитано: ${m.agent} — ${m.date} (${age ?? "?"} дн.)${stale}`);
}
out.push("");

for (const section of SECTION_ORDER) {
    const rows = sections[section] ?? [];
    out.push(`${section} (${rows.length}):`);
    for (const row of rows) out.push(rowLine(row));
    out.push("");
}

// Backlog queues by holder (decision 116): holder is the name after the dash
// in the status text. Rows without a holder only count. Backlog rows are
// parked work: age and staleness marks are noise there, so the queue shows
// bare ids - the spec file is one jump away from the board itself.
const backlog = sections["Бэклог"] ?? [];
out.push(`Бэклог (${backlog.length}):`);
for (const holder of HOLDERS) {
    const mine = backlog.filter((r) => holderOf(r) === holder);
    if (!mine.length) continue;
    out.push(`  очередь ${holder} (${mine.length}): ${mine.map((r) => rowId(r)).join(", ")}`);
}
const holderless = backlog.filter((r) => holderOf(r) === null).length;
if (holderless) out.push(`  без держателя: ${holderless}`);
out.push("");

if (replies.length) {
    out.push("Реплики:");
    for (const r of replies) {
        const heading = r.text.split("**", 2)[1] ?? r.text.slice(0, 80);
        out.push(`  ${heading}`);
    }
}

console.log(out.join("\n").replace(/\n{3,}/g, "\n\n").trimEnd());
process.exit(0);
