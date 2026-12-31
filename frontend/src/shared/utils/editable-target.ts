/**
 * Returns true when a keyboard event target belongs to editable content.
 *
 * Global application shortcuts must not reinterpret keystrokes meant for text
 * entry. `contenteditable=false` is explicitly excluded because it is a
 * non-editable host despite carrying the attribute.
 */
export function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  if (target.closest("input, textarea, select")) return true;

  const editableHost = target.closest("[contenteditable]");
  return editableHost instanceof HTMLElement && editableHost.isContentEditable;
}

export function isEditableKeyboardTarget(event: KeyboardEvent): boolean {
  if (isEditableTarget(event.target)) return true;
  return isEditableTarget(document.activeElement);
}
