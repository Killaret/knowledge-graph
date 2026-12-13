import { describe, expect, it } from "vitest";
import { parseMarkdown, parseInlines, markdownToPlainText } from "./markdown";

describe("parseMarkdown blocks", () => {
  it("parses headings with their level", () => {
    const blocks = parseMarkdown("## Консоль JavaScript\n\ntext");
    expect(blocks[0]).toMatchObject({ kind: "heading", level: 2 });
    expect(blocks[0]).toMatchObject({
      inlines: [{ kind: "text", text: "Консоль JavaScript" }],
    });
  });

  it("does not treat a hash without a space as a heading", () => {
    const blocks = parseMarkdown("#1 priority\n");
    expect(blocks[0].kind).toBe("paragraph");
  });

  it("keeps single line breaks inside a paragraph", () => {
    const blocks = parseMarkdown("первая строка\nвторая строка");
    expect(blocks).toHaveLength(1);
    expect(blocks[0]).toMatchObject({
      kind: "paragraph",
      inlines: [{ kind: "text", text: "первая строка\nвторая строка" }],
    });
  });

  it("splits paragraphs on blank lines", () => {
    const blocks = parseMarkdown("one\n\ntwo");
    expect(blocks).toHaveLength(2);
  });

  it("keeps fenced code literal, including stars and markup", () => {
    const blocks = parseMarkdown("```\na * b **not bold** <script>\n```");
    expect(blocks[0]).toMatchObject({ kind: "code", text: "a * b **not bold** <script>" });
  });

  it("keeps an unclosed fence as code to the end of input", () => {
    const blocks = parseMarkdown("```js\nlet x = 1;");
    expect(blocks[0]).toMatchObject({ kind: "code", lang: "js", text: "let x = 1;" });
  });

  it("parses unordered and ordered lists", () => {
    const blocks = parseMarkdown("- alpha\n- beta\n\n1. one\n2. two");
    expect(blocks[0]).toMatchObject({ kind: "list", ordered: false });
    expect(blocks[1]).toMatchObject({ kind: "list", ordered: true });
    if (blocks[0].kind === "list") expect(blocks[0].items).toHaveLength(2);
  });

  it("parses pipe tables and skips the delimiter row", () => {
    const blocks = parseMarkdown("| Время | Пример |\n|---|---|\n| Future | will |");
    expect(blocks[0].kind).toBe("table");
    if (blocks[0].kind === "table") {
      expect(blocks[0].header).toHaveLength(2);
      expect(blocks[0].rows).toHaveLength(1);
    }
  });

  it("leaves pipes without a delimiter row as a plain paragraph", () => {
    const blocks = parseMarkdown("| a | b |\nno table here");
    expect(blocks[0].kind).toBe("paragraph");
  });

  it("parses blockquotes without nesting markup", () => {
    const blocks = parseMarkdown("> first\n> second");
    expect(blocks[0].kind).toBe("quote");
    if (blocks[0].kind === "quote") expect(blocks[0].lines).toHaveLength(2);
  });

  it("normalizes CRLF line endings", () => {
    const blocks = parseMarkdown("## Title\r\n\r\nbody");
    expect(blocks[0].kind).toBe("heading");
    expect(blocks[1].kind).toBe("paragraph");
  });

  it("handles the imported-note first line ## [title](url)", () => {
    const blocks = parseMarkdown("## [Dev tools](https://developer.mozilla.org/x)\n\nbody");
    expect(blocks[0].kind).toBe("heading");
    if (blocks[0].kind === "heading") {
      expect(blocks[0].inlines[0]).toMatchObject({
        kind: "link",
        text: "Dev tools",
        href: "https://developer.mozilla.org/x",
      });
    }
  });
});

describe("parseInlines", () => {
  it("parses bold, italic and inline code", () => {
    expect(parseInlines("a **b** c")[1]).toMatchObject({ kind: "bold" });
    expect(parseInlines("a *b* c")[1]).toMatchObject({ kind: "italic" });
    expect(parseInlines("a `x * y` c")[1]).toEqual({ kind: "code", text: "x * y" });
  });

  it("keeps unclosed markers as literal text", () => {
    expect(parseInlines("a **b")).toEqual([{ kind: "text", text: "a **b" }]);
    expect(parseInlines("****")).toEqual([{ kind: "text", text: "****" }]);
  });

  it("does not parse emphasis inside code spans", () => {
    const inlines = parseInlines("`*not italic*`");
    expect(inlines).toEqual([{ kind: "code", text: "*not italic*" }]);
  });

  it("renders http links as links", () => {
    expect(parseInlines("[MDN](https://example.com)")[0]).toMatchObject({
      kind: "link",
      href: "https://example.com",
    });
  });

  it("drops javascript: destinations but keeps the label", () => {
    expect(parseInlines("[click](javascript:alert(1))")).toEqual([{ kind: "text", text: "click" }]);
  });

  it("drops data: and protocol-relative destinations", () => {
    expect(parseInlines("[x](data:text/html;base64,AAAA)")).toEqual([{ kind: "text", text: "x" }]);
    expect(parseInlines("[x](//evil.example)")).toEqual([{ kind: "text", text: "x" }]);
  });

  it("handles unmatched brackets as text", () => {
    expect(parseInlines("[label](no-closing")).toEqual([
      { kind: "text", text: "[label](no-closing" },
    ]);
  });

  it("stays finite on adversarial marker runs", () => {
    const input = "*".repeat(5000);
    const inlines = parseInlines(input);
    expect(inlinesToRaw(inlines)).toBe(input);
  });

  it("drops obfuscated javascript destinations (whitespace and case)", () => {
    expect(parseInlines("[x](  javascript:alert(1)  )")).toEqual([{ kind: "text", text: "x" }]);
    expect(parseInlines("[x](JaVaScRiPt:alert(1))")).toEqual([{ kind: "text", text: "x" }]);
  });

  it("stays bounded on deeply nested emphasis", () => {
    let input = "x";
    for (let i = 0; i < 40; i += 1) input = `**${input}**`;
    const inlines = parseInlines(input);
    expect(inlinesToRaw(inlines)).toContain("x");
  });

  it("does not treat empty bold markers as emphasis", () => {
    expect(parseInlines("a **** b")).toEqual([{ kind: "text", text: "a **** b" }]);
  });
});

function inlinesToRaw(inlines: ReturnType<typeof parseInlines>): string {
  // Test helper: reassemble only text-bearing leaves (emphasis markers are
  // consumed when they parse; unconsumed ones survive verbatim).
  return inlines
    .map((n) => {
      if (n.kind === "text" || n.kind === "code" || n.kind === "link") return n.text;
      return inlinesToRaw(n.children);
    })
    .join("");
}

describe("markdownToPlainText", () => {
  it("drops structure markers but keeps content words", () => {
    const text = markdownToPlainText("## Заголовок\n\n**Важно** и `код`\n\n- пункт");
    expect(text).toContain("Заголовок");
    expect(text).toContain("Важно и код");
    expect(text).toContain("пункт");
    expect(text).not.toContain("##");
    expect(text).not.toContain("**");
  });

  it("keeps the label of links, not the URL", () => {
    expect(markdownToPlainText("[MDN](https://example.com)")).toBe("MDN");
  });

  it("keeps code fence content", () => {
    expect(markdownToPlainText("```\na * b\n```")).toContain("a * b");
  });

  it("returns plain text unchanged for plain notes", () => {
    expect(markdownToPlainText("просто заметка\nс переносом")).toBe("просто заметка\nс переносом");
  });
});
