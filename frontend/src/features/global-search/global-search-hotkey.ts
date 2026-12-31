import { isEditableKeyboardTarget } from "$shared/utils/editable-target";

export function shouldHandleGlobalSearchShortcut(event: KeyboardEvent): boolean {
  const key = event.key.toLowerCase();
  if (key !== "f" && key !== "k") return false;
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return false;

  return !isEditableKeyboardTarget(event);
}
