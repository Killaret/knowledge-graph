type NotesChangedListener = () => void;

const listeners = new Set<NotesChangedListener>();

export function onNotesChanged(listener: NotesChangedListener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function notifyNotesChanged(): void {
  for (const listener of [...listeners]) {
    try {
      listener();
    } catch (error) {
      if (import.meta.env.DEV) {
        console.error("Notes-change listener failed:", error);
      }
    }
  }
}
