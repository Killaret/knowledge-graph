export function shouldHandleGlobalSearchShortcut(event: KeyboardEvent): boolean {
  const key = event.key.toLowerCase();
  if (key !== "f" && key !== "k") return false;
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return false;

  const target = event.target;
  if (target instanceof Element) {
    if (target.closest("input, textarea, select")) return false;
    const editableHost = target.closest("[contenteditable]");
    if (editableHost instanceof HTMLElement && editableHost.isContentEditable) return false;
  }

  return true;
}
