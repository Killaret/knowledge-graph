import { describe, expect, it } from "vitest";
import { isEditableTarget } from "./editable-target";

describe("isEditableTarget", () => {
  it("recognizes input, textarea, select and editable content descendants", () => {
    for (const tag of ["input", "textarea", "select"]) {
      const element = document.createElement(tag);
      document.body.appendChild(element);
      expect(isEditableTarget(element)).toBe(true);
      element.remove();
    }

    const editable = document.createElement("div");
    editable.setAttribute("contenteditable", "true");
    const child = document.createElement("span");
    editable.appendChild(child);
    document.body.appendChild(editable);
    expect(isEditableTarget(child)).toBe(true);
    editable.remove();
  });

  it("does not treat ordinary elements or explicitly non-editable contenteditable hosts as typing", () => {
    const ordinary = document.createElement("button");
    expect(isEditableTarget(ordinary)).toBe(false);

    const host = document.createElement("div");
    host.setAttribute("contenteditable", "false");
    document.body.appendChild(host);
    expect(isEditableTarget(host)).toBe(false);
    host.remove();
  });
});
