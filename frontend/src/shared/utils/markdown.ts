// Minimal Markdown reader for note content.
//
// Notes are stored as plain text with Markdown structure markers (imported
// pages use headings, lists, tables and fenced code). This parser covers that
// subset plus common user-written markup. It never produces HTML: the output
// is a block tree rendered by MarkdownView.svelte with ordinary Svelte
// interpolation, so every character of the source is escaped by the framework
// and script/markup injection is impossible by construction.
//
// Deliberate deviations from CommonMark, matching how the notes app is used:
// - single line breaks inside a paragraph are preserved as line breaks,
//   because most existing notes are plain text where newlines are meaningful;
// - unrecognized markup degrades to the original plain text, which is never
//   worse than the pre-MarkdownView rendering (raw text as-is).

export type MarkdownInline =
  | { kind: "text"; text: string }
  | { kind: "bold"; children: MarkdownInline[] }
  | { kind: "italic"; children: MarkdownInline[] }
  | { kind: "code"; text: string }
  | { kind: "link"; text: string; href: string };

export type MarkdownBlock =
  | { kind: "heading"; level: number; inlines: MarkdownInline[] }
  | { kind: "paragraph"; inlines: MarkdownInline[] }
  | { kind: "code"; text: string; lang: string }
  | { kind: "list"; ordered: boolean; items: { inlines: MarkdownInline[]; depth: number }[] }
  | { kind: "table"; header: MarkdownInline[][]; rows: MarkdownInline[][][] }
  | { kind: "quote"; lines: MarkdownInline[][] }
  | { kind: "hr" };

const MAX_INLINE_DEPTH = 10;

function isSafeHref(href: string): boolean {
  const trimmed = href.trim().toLowerCase();
  if (trimmed.startsWith("https://") || trimmed.startsWith("http://")) return true;
  if (trimmed.startsWith("mailto:")) return true;
  if (trimmed.startsWith("/") && !trimmed.startsWith("//")) return true;
  if (trimmed.startsWith("#")) return true;
  return false;
}

// Scans inline markup without regular-expression backtracking: every opener
// is resolved by a plain index search for its closer, so hostile input like
// "******" stays linear in the source length.
export function parseInlines(src: string, depth = 0): MarkdownInline[] {
  const out: MarkdownInline[] = [];
  let text = "";
  let i = 0;

  const flush = () => {
    if (text) {
      out.push({ kind: "text", text });
      text = "";
    }
  };

  while (i < src.length) {
    if (depth < MAX_INLINE_DEPTH) {
      if (src[i] === "`") {
        const end = src.indexOf("`", i + 1);
        if (end > i + 1) {
          flush();
          out.push({ kind: "code", text: src.slice(i + 1, end) });
          i = end + 1;
          continue;
        }
      }
      if (src.startsWith("**", i)) {
        const end = src.indexOf("**", i + 2);
        if (end > i + 2) {
          flush();
          out.push({ kind: "bold", children: parseInlines(src.slice(i + 2, end), depth + 1) });
          i = end + 2;
          continue;
        }
      }
      if (src[i] === "*" && !src.startsWith("**", i)) {
        const end = src.indexOf("*", i + 1);
        if (end > i + 1) {
          flush();
          out.push({ kind: "italic", children: parseInlines(src.slice(i + 1, end), depth + 1) });
          i = end + 1;
          continue;
        }
      }
      if (src[i] === "_" && !src.startsWith("__", i)) {
        const end = src.indexOf("_", i + 1);
        if (end > i + 1) {
          flush();
          out.push({ kind: "italic", children: parseInlines(src.slice(i + 1, end), depth + 1) });
          i = end + 1;
          continue;
        }
      }
      if (src[i] === "[") {
        const closeBracket = src.indexOf("](", i + 1);
        if (closeBracket > i + 1) {
          // Balance parentheses inside the destination so a URL containing
          // "("/")" (or an adversarial "javascript:alert(1)") closes at its
          // own final paren instead of the first inner one.
          let closeParen = -1;
          let balance = 0;
          for (let j = closeBracket + 2; j < src.length; j += 1) {
            if (src[j] === "(") balance += 1;
            if (src[j] === ")") {
              if (balance === 0) {
                closeParen = j;
                break;
              }
              balance -= 1;
            }
            if (src[j] === "\n") break;
          }
          if (closeParen > closeBracket + 2) {
            const label = src.slice(i + 1, closeBracket);
            const href = src.slice(closeBracket + 2, closeParen);
            flush();
            if (isSafeHref(href)) {
              out.push({ kind: "link", text: label, href: href.trim() });
            } else {
              // Unsafe scheme (javascript:, data:, protocol-relative): keep
              // the visible label, drop the destination entirely.
              out.push({ kind: "text", text: label });
            }
            i = closeParen + 1;
            continue;
          }
        }
      }
    }
    text += src[i];
    i += 1;
  }
  flush();
  return mergeAdjacentText(out);
}

function mergeAdjacentText(inlines: MarkdownInline[]): MarkdownInline[] {
  const out: MarkdownInline[] = [];
  for (const inline of inlines) {
    const prev = out[out.length - 1];
    if (inline.kind === "text" && prev?.kind === "text") {
      prev.text += inline.text;
    } else {
      out.push(inline);
    }
  }
  return out;
}

const HEADING_RE = /^(#{1,6})\s+(.+?)\s*$/;
const FENCE_RE = /^```(\S*)\s*$/;
const HR_RE = /^\s*(-{3,}|\*{3,}|_{3,})\s*$/;
const LIST_RE = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const QUOTE_RE = /^>\s?(.*)$/;
const TABLE_DELIM_RE = /^\s*\|?[\s:|-]+\|[\s:|-]*$/;

function splitTableRow(line: string): string[] {
  let row = line.trim();
  if (row.startsWith("|")) row = row.slice(1);
  if (row.endsWith("|")) row = row.slice(0, -1);
  return row.split("|").map((cell) => cell.trim());
}

function isTableStart(lines: string[], i: number): boolean {
  return (
    i + 1 < lines.length &&
    lines[i].includes("|") &&
    TABLE_DELIM_RE.test(lines[i + 1]) &&
    lines[i + 1].includes("-")
  );
}

export function parseMarkdown(source: string): MarkdownBlock[] {
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const blocks: MarkdownBlock[] = [];
  let paragraph: string[] = [];
  let i = 0;

  const flushParagraph = () => {
    if (paragraph.length) {
      const joined = paragraph.join("\n").trimEnd();
      if (joined.trim()) {
        blocks.push({ kind: "paragraph", inlines: parseInlines(joined) });
      }
      paragraph = [];
    }
  };

  while (i < lines.length) {
    const line = lines[i];

    const fence = line.match(FENCE_RE);
    if (fence) {
      flushParagraph();
      const lang = fence[1] ?? "";
      const body: string[] = [];
      i += 1;
      while (i < lines.length && !FENCE_RE.test(lines[i])) {
        body.push(lines[i]);
        i += 1;
      }
      i += 1; // skip closing fence (or run off the end)
      blocks.push({ kind: "code", text: body.join("\n"), lang });
      continue;
    }

    if (!line.trim()) {
      flushParagraph();
      i += 1;
      continue;
    }

    const heading = line.match(HEADING_RE);
    if (heading) {
      flushParagraph();
      blocks.push({
        kind: "heading",
        level: heading[1].length,
        inlines: parseInlines(heading[2]),
      });
      i += 1;
      continue;
    }

    if (HR_RE.test(line)) {
      flushParagraph();
      blocks.push({ kind: "hr" });
      i += 1;
      continue;
    }

    if (isTableStart(lines, i)) {
      flushParagraph();
      const header = splitTableRow(lines[i]).map((cell) => parseInlines(cell));
      i += 2; // header + delimiter
      const rows: MarkdownInline[][][] = [];
      while (i < lines.length && lines[i].includes("|") && lines[i].trim()) {
        rows.push(splitTableRow(lines[i]).map((cell) => parseInlines(cell)));
        i += 1;
      }
      blocks.push({ kind: "table", header, rows });
      continue;
    }

    const listItem = line.match(LIST_RE);
    if (listItem) {
      flushParagraph();
      const ordered = /^\d/.test(listItem[2]);
      const items: { inlines: MarkdownInline[]; depth: number }[] = [];
      while (i < lines.length) {
        const item = lines[i].match(LIST_RE);
        if (!item || /^\d/.test(item[2]) !== ordered) break;
        const depth = Math.min(6, Math.floor(item[1].length / 2));
        items.push({ inlines: parseInlines(item[3]), depth });
        i += 1;
      }
      blocks.push({ kind: "list", ordered, items });
      continue;
    }

    const quote = line.match(QUOTE_RE);
    if (quote) {
      flushParagraph();
      const quoteLines: MarkdownInline[][] = [];
      while (i < lines.length) {
        const q = lines[i].match(QUOTE_RE);
        if (!q) break;
        if (q[1].trim()) quoteLines.push(parseInlines(q[1]));
        i += 1;
      }
      blocks.push({ kind: "quote", lines: quoteLines });
      continue;
    }

    paragraph.push(line);
    i += 1;
  }
  flushParagraph();
  return blocks;
}

function inlinesToText(inlines: MarkdownInline[]): string {
  return inlines
    .map((inline) => {
      switch (inline.kind) {
        case "text":
        case "code":
          return inline.text;
        case "link":
          return inline.text;
        case "bold":
        case "italic":
          return inlinesToText(inline.children);
      }
    })
    .join("");
}

// Plain-text projection for previews (cards, tooltips): structure markers are
// dropped, content words survive. Links contribute only their label.
export function markdownToPlainText(source: string): string {
  const parts: string[] = [];
  for (const block of parseMarkdown(source)) {
    switch (block.kind) {
      case "heading":
      case "paragraph":
        parts.push(inlinesToText(block.inlines));
        break;
      case "code":
        parts.push(block.text);
        break;
      case "list":
        for (const item of block.items) parts.push(inlinesToText(item.inlines));
        break;
      case "table":
        for (const row of [block.header, ...block.rows]) {
          parts.push(row.map(inlinesToText).join(" "));
        }
        break;
      case "quote":
        for (const line of block.lines) parts.push(inlinesToText(line));
        break;
      case "hr":
        break;
    }
  }
  return parts.join("\n");
}
