// UX-6.2: a merged parallel edge must expose the types of every link it
// carries — the counter alone does not say what merged.
import { describe, it, expect, afterEach } from "vitest";
import { render, cleanup } from "@testing-library/svelte";
import LinkTooltip from "./LinkTooltip.svelte";

const baseProps = {
  visible: true,
  x: 100,
  y: 100,
  linkType: "parent",
  weight: 0.9,
  sourceType: "manual",
  sourceTitle: "Senkuro",
  targetTitle: "Manga",
};

describe("LinkTooltip parallel groups (UX-6.2)", () => {
  afterEach(() => {
    cleanup();
  });

  it("lists every type of the merged group when parallelTypes are given", () => {
    const { container } = render(LinkTooltip, {
      props: { ...baseProps, parallelCount: 2, parallelTypes: ["parent", "related"] },
    });
    const row = container.querySelector("[data-testid='parallel-types']");
    expect(row).not.toBeNull();
    expect(row!.textContent).toContain("Parent");
    expect(row!.textContent).toContain("Related");
  });

  it("shows the merged links count", () => {
    const { container } = render(LinkTooltip, {
      props: { ...baseProps, parallelCount: 3, parallelTypes: ["parent", "related", "dependency"] },
    });
    expect(container.textContent).toContain("3");
  });

  it("renders no parallel row for a lone edge", () => {
    const { container } = render(LinkTooltip, {
      props: { ...baseProps, parallelCount: 1, parallelTypes: ["parent"] },
    });
    expect(container.querySelector("[data-testid='parallel-types']")).toBeNull();
  });

  it("renders no parallel row when the props are absent — single links unchanged", () => {
    const { container } = render(LinkTooltip, { props: baseProps });
    expect(container.querySelector("[data-testid='parallel-types']")).toBeNull();
  });
});
