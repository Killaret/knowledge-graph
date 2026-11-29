// Shared board parsing for the board guards and the board summary (KG-BOARD-1).
//
// The parse used to live inside check-board-limits.mjs; board-status.mjs needs
// the same sections/rows and a second copy must not exist. Behaviour of the
// guard does not change through the extraction.
//
// Exports:
//   parseBoard(text)      -> { lines, sections, replies }
//   firstStatusWord(cell) -> status dictionary word of a status cell
//   STATUS_WORDS, AGENT_SECTIONS, OWNER_SECTION, BACKLOG_SECTION, REPLIES_SECTION

export const AGENT_SECTIONS = ["На Devin", "На Claude Code"];
export const OWNER_SECTION = "На человеке";
export const BACKLOG_SECTION = "Бэклог";
export const REPLIES_SECTION = "Обмен репликами";
export const UNTRACKED_SECTIONS = ["Обмен репликами", "Решения владельца"];

export const STATUS_WORDS = [
    "в работе",
    "на ревью",
    "отклонено",
    "принято",
    "отменено",
    "бэклог",
    "решает владелец",
];

export function firstStatusWord(statusCell) {
    const plain = statusCell
        .replace(/\*\*/g, "")
        .replace(/[`*_]/g, "")
        .trim()
        .toLowerCase();
    for (const word of STATUS_WORDS) {
        if (plain === word || plain.startsWith(word + " ") || plain.startsWith(word + " ")
            || plain.startsWith(word + "(")) {
            return word;
        }
    }
    return plain.split(/\s|—|-/)[0] ?? "";
}

// Parse the board text into sections with table rows.
// sections: name -> [{lineNo, line, parts}]  (parts = trimmed cells)
// replies:  [{lineNo, text, date}]           (dated paragraphs of "Обмен репликами")
export function parseBoard(text) {
    const lines = text.split(/\r?\n/);
    const sections = {};
    let currentSection = null;
    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        const heading = line.match(/^##\s+(.+?)\s*$/);
        if (heading) {
            currentSection = heading[1];
            continue;
        }
        if (currentSection === null) continue;
        if (UNTRACKED_SECTIONS.includes(currentSection)) continue;
        if (!line.startsWith("|")) continue;
        if (/^\|[-\s|]+\|/.test(line)) continue; // separator
        const parts = line
            .replace(/^\|+/, "")
            .replace(/\|+$/, "")
            .split("|")
            .map((s) => s.trim());
        if (parts.length < 4) continue;
        if (parts.some((p) => /^статус$/i.test(p))) continue; // header row
        (sections[currentSection] ??= []).push({ lineNo: i + 1, line, parts });
    }
    return { lines, sections, replies: extractReplies(lines) };
}

const REPLY_DATE_RE = /\d{4}-\d{2}-\d{2}/;

export function extractReplies(lines) {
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

// "Прочитано: <agent> — <date> — <hash>" markers from the board header.
export function parseReadMarkers(lines) {
    const markers = [];
    for (const line of lines) {
        const m = line.match(/^Прочитано:\s*(.+?)\s*—\s*(\d{4}-\d{2}-\d{2})\s*—\s*([0-9a-f]+)\s*$/);
        if (m) markers.push({ agent: m[1], date: m[2], hash: m[3] });
        if (/^##\s/.test(line)) break; // header block ends at the first section
    }
    return markers;
}

export function statusWordOf(row) {
    return firstStatusWord(row.parts[row.parts.length - 2] ?? "");
}

export function updatedOf(row) {
    return row.parts[row.parts.length - 1] ?? "";
}

// Row identifier: bold text up to the first colon in the "Что" cell.
export function rowId(row) {
    const cell = row.parts[0] ?? "";
    const bold = cell.match(/\*\*(.+?)\*\*/);
    const base = bold ? bold[1] : cell;
    return base.split(":")[0].trim();
}

// First tasks/…md link target in the "Где" cell, if any.
export function specFileOf(row) {
    const cell = row.parts[1] ?? "";
    const m = cell.match(/tasks\/[\w.()-]+\.md/);
    return m ? m[0] : null;
}

// Holder: the name right after the dash in the status text, skipping the
// "1.0 ·" / "после 1.0 ·" prefix when present (decision 116).
// Returns "Devin" | "Claude Code" | "владелец" | null.
export function holderOf(row) {
    const cell = (row.parts[row.parts.length - 2] ?? "").replace(/\*\*/g, "");
    const dash = cell.indexOf("—");
    if (dash === -1) return null;
    let rest = cell.slice(dash + 1).trim();
    rest = rest.replace(/^(после\s+)?1\.0\s*·\s*/, "");
    // No \b here: in JavaScript regexes it is ASCII-only and does not see a
    // boundary after a Cyrillic word — «владелец:» would never match.
    const m = rest.match(/^(Devin|Claude Code|владелец)(?=[\s:·—]|$)/u);
    return m ? m[1] : null;
}

// "срок DD.MM[.YYYY]" / "к DD.MM[.YYYY]" deadline inside the status text.
// "до" is not a deadline (it usually means a condition in this project).
export function deadlineOf(row) {
    const cell = (row.parts[row.parts.length - 2] ?? "").replace(/\*\*/g, "");
    const m = cell.match(/(?:^|\s)(?:срок|к)\s+(\d{1,2})\.(\d{2})(?:\.(\d{4}))?/);
    if (!m) return null;
    return { day: Number(m[1]), month: Number(m[2]), year: m[3] ? Number(m[3]) : null };
}
