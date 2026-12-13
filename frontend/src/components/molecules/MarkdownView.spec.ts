import { describe, it, expect, afterEach } from "vitest";
import { render, cleanup } from "@testing-library/svelte";
import MarkdownView from "./MarkdownView.svelte";

afterEach(cleanup);

describe("MarkdownView", () => {
  it("renders a heading as a heading element without the markers", () => {
    const { container } = render(MarkdownView, {
      props: { source: "## Консоль JavaScript" },
    });
    const heading = container.querySelector("h2");
    expect(heading).not.toBeNull();
    expect(heading?.textContent).toBe("Консоль JavaScript");
    expect(heading?.textContent).not.toContain("#");
  });

  it("renders emphasis, inline code and keeps code literal", () => {
    const { container } = render(MarkdownView, {
      props: { source: "текст **важно** и `a * b`" },
    });
    expect(container.querySelector("strong")?.textContent).toBe("важно");
    expect(container.querySelector("code")?.textContent).toBe("a * b");
    expect(container.querySelector("code")?.textContent).toContain("*");
  });

  it("renders fenced code as a pre block with markup shown as text", () => {
    const { container } = render(MarkdownView, {
      props: { source: "```\n<div>x</div>\n```" },
    });
    const pre = container.querySelector("pre");
    expect(pre?.textContent).toBe("<div>x</div>");
    expect(container.querySelector("pre div")).toBeNull();
  });

  it("never renders HTML embedded in the source", () => {
    const { container } = render(MarkdownView, {
      props: { source: '<img src=x onerror="alert(1)">\n\n<script>alert(2)</script>' },
    });
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
    expect(container.textContent).toContain("<img src=x");
  });

  it("renders http links as anchors and javascript: labels as plain text", () => {
    const { container } = render(MarkdownView, {
      props: { source: "[MDN](https://developer.mozilla.org)\n\n[x](javascript:alert(1))" },
    });
    const anchor = container.querySelector("a");
    expect(anchor?.getAttribute("href")).toBe("https://developer.mozilla.org");
    expect(anchor?.getAttribute("rel")).toContain("noopener");
    const anchors = container.querySelectorAll("a");
    expect(anchors).toHaveLength(1);
    expect(container.textContent).toContain("x");
  });

  it("renders tables as tables", () => {
    const { container } = render(MarkdownView, {
      props: { source: "| Время | Пример |\n|---|---|\n| Future Perfect | will have |" },
    });
    expect(container.querySelectorAll("th")).toHaveLength(2);
    expect(container.querySelectorAll("td")).toHaveLength(2);
    expect(container.querySelector("td")?.textContent).toBe("Future Perfect");
  });

  it("renders lists as list elements", () => {
    const { container } = render(MarkdownView, { props: { source: "- раз\n- два" } });
    expect(container.querySelectorAll("ul li")).toHaveLength(2);
  });

  it("keeps plain notes readable without structural elements", () => {
    const { container } = render(MarkdownView, {
      props: { source: "просто заметка\nс переносом строки" },
    });
    expect(container.querySelector("h1,h2,h3")).toBeNull();
    expect(container.textContent).toContain("просто заметка");
    expect(container.textContent).toContain("с переносом строки");
    expect(container.querySelector("br")).not.toBeNull();
  });
});
