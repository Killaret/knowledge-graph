// UX-6.2: a merged parallel edge must expose the types of every link it
// carries — the counter alone does not say what merged.
import { describe, it, expect, afterEach } from "vitest";
import { render, cleanup } from "@testing-library/svelte";
import LinkTooltip from "./LinkTooltip.svelte";
import tooltipSource from "./LinkTooltip.svelte?raw";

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

  it("lists directions and types for a mixed-direction merged group in the DOM", () => {
    const { container } = render(LinkTooltip, {
      props: {
        ...baseProps,
        parallelCount: 2,
        parallelTypes: ["parent", "related"],
        parallelEntries: [
          {
            sourceId: "a",
            targetId: "b",
            type: "parent",
            sourceTitle: "Alpha",
            targetTitle: "Beta",
          },
          {
            sourceId: "b",
            targetId: "a",
            type: "related",
            sourceTitle: "Beta",
            targetTitle: "Alpha",
          },
        ],
      },
    });

    const directions = container.querySelector("[data-testid='parallel-directions']");
    expect(directions).not.toBeNull();
    expect(directions!.textContent).toContain("Alpha → Beta");
    expect(directions!.textContent).toContain("Beta → Alpha");
    expect(directions!.textContent).toContain("Parent");
    expect(directions!.textContent).toContain("Related");
  });

  it("does not present representative From/To as the direction of a mixed group", () => {
    const { container } = render(LinkTooltip, {
      props: {
        ...baseProps,
        parallelCount: 2,
        parallelTypes: ["parent", "related"],
        parallelEntries: [
          {
            sourceId: "a",
            targetId: "b",
            type: "parent",
            sourceTitle: "Alpha",
            targetTitle: "Beta",
          },
          {
            sourceId: "b",
            targetId: "a",
            type: "related",
            sourceTitle: "Beta",
            targetTitle: "Alpha",
          },
        ],
      },
    });

    expect(container.textContent).not.toContain("From:");
    expect(container.textContent).not.toContain("To:");
  });

  it("keeps the compact type list and common From/To for a same-direction group", () => {
    const { container } = render(LinkTooltip, {
      props: {
        ...baseProps,
        parallelCount: 2,
        parallelTypes: ["parent", "related"],
        parallelEntries: [
          {
            sourceId: "a",
            targetId: "b",
            type: "parent",
            sourceTitle: "Alpha",
            targetTitle: "Beta",
          },
          {
            sourceId: "a",
            targetId: "b",
            type: "related",
            sourceTitle: "Alpha",
            targetTitle: "Beta",
          },
        ],
      },
    });

    expect(container.querySelector("[data-testid='parallel-directions']")).toBeNull();
    expect(container.querySelector("[data-testid='parallel-types']")).not.toBeNull();
    expect(container.textContent).toContain("From:");
    expect(container.textContent).toContain("To:");
  });

  it("renders no parallel row for a lone edge", () => {
    const { container } = render(LinkTooltip, {
      props: { ...baseProps, parallelCount: 1, parallelTypes: ["parent"] },
    });
    expect(container.querySelector("[data-testid='parallel-types']")).toBeNull();
  });

  it("does not capture canvas input outside its action buttons", () => {
    render(LinkTooltip, { props: { ...baseProps, onEdit: () => {} } });
    // jsdom does not apply Svelte's scoped stylesheet to getComputedStyle, so
    // the regression pins the hit-testing contract in the component CSS itself.
    // The tooltip is transient information, not a panel: wheel/pan input over
    // its body belongs to the canvas underneath. Buttons stay interactive.
    expect(tooltipSource).toMatch(/\.link-tooltip\s*\{[^}]*pointer-events:\s*none/s);
    expect(tooltipSource).toMatch(/\.action-btn\s*\{[^}]*pointer-events:\s*auto/s);
  });

  it("renders no parallel row when the props are absent — single links unchanged", () => {
    const { container } = render(LinkTooltip, { props: baseProps });
    expect(container.querySelector("[data-testid='parallel-types']")).toBeNull();
  });
});
