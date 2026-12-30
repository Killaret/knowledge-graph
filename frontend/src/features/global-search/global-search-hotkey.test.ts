import { describe, it, expect } from "vitest";
import { shouldHandleGlobalSearchShortcut } from "./global-search-hotkey";

function event(target: EventTarget | null, init: KeyboardEventInit = {}): KeyboardEvent {
  const e = new KeyboardEvent("keydown", {
    key: "f",
    ctrlKey: true,
    bubbles: true,
    cancelable: true,
    ...init,
  });
  Object.defineProperty(e, "target", { value: target, configurable: true });
  return e;
}

describe("global search shortcut targeting", () => {
  it("accepts Ctrl+F and Ctrl+K outside editable content", () => {
    expect(shouldHandleGlobalSearchShortcut(event(document.body))).toBe(true);
    expect(shouldHandleGlobalSearchShortcut(event(document.body, { key: "k" }))).toBe(true);
    expect(
      shouldHandleGlobalSearchShortcut(event(document.body, { ctrlKey: false, metaKey: true }))
    ).toBe(true);
  });

  it("rejects plain keys and modified chords that are not the search shortcut", () => {
    expect(shouldHandleGlobalSearchShortcut(event(document.body, { ctrlKey: false }))).toBe(false);
    expect(shouldHandleGlobalSearchShortcut(event(document.body, { shiftKey: true }))).toBe(false);
    expect(shouldHandleGlobalSearchShortcut(event(document.body, { key: "x" }))).toBe(false);
  });

  it("leaves Ctrl+F to the browser inside input, textarea, select and contenteditable", () => {
    for (const tag of ["input", "textarea", "select"]) {
      const element = document.createElement(tag);
      document.body.appendChild(element);
      expect(shouldHandleGlobalSearchShortcut(event(element))).toBe(false);
      element.remove();
    }

    const editable = document.createElement("div");
    editable.setAttribute("contenteditable", "true");
    const child = document.createElement("span");
    editable.appendChild(child);
    document.body.appendChild(editable);
    expect(shouldHandleGlobalSearchShortcut(event(child))).toBe(false);
    editable.remove();
  });

  it("still handles the shortcut inside an explicitly non-editable contenteditable host", () => {
    const host = document.createElement("div");
    host.setAttribute("contenteditable", "false");
    document.body.appendChild(host);

    expect(shouldHandleGlobalSearchShortcut(event(host))).toBe(true);
    host.remove();
  });
});
