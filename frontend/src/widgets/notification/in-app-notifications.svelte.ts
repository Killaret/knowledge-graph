// COMET-1 review №11: polling and arrival detection for in-app reminders.
import {
  listNotifications,
  markNotificationRead,
  type InAppNotification,
} from "$shared/api/notifications";
import { isAuthenticated } from "$shared/stores/auth.svelte.js";

export const IN_APP_NOTIFICATIONS_POLL_INTERVAL_MS = 15_000;

interface InAppNotificationsState {
  items: InAppNotification[];
  unreadCount: number;
  loaded: boolean;
}

export const inAppNotifications = $state<InAppNotificationsState>({
  items: [],
  unreadCount: 0,
  loaded: false,
});

let timer: ReturnType<typeof setInterval> | null = null;
let initialized = false;
const knownUnreadIds = new Set<string>();
let consecutiveErrors = 0;

// DEFECT-FIX-1 FB-04: arrivals are pushed to a registered handler at the moment
// they are detected instead of being queued in reactive state that a layout
// effect both reads and mutates.
type ArrivalHandler = (arrivals: InAppNotification[]) => void;
let arrivalHandler: ArrivalHandler | null = null;

export function setInAppNotificationsArrivalHandler(handler: ArrivalHandler | null): void {
  arrivalHandler = handler;
}

function reset() {
  inAppNotifications.items = [];
  inAppNotifications.unreadCount = 0;
  inAppNotifications.loaded = false;
  initialized = false;
  knownUnreadIds.clear();
}

// DEFECT-FIX-1 FB-03: test isolation hook — drops every piece of module state
// so spec files do not leak one test's baseline into the next.
export function resetInAppNotificationsState(): void {
  stopInAppNotificationsPolling();
  arrivalHandler = null;
  consecutiveErrors = 0;
  reset();
}

export async function refreshInAppNotifications(): Promise<void> {
  if (!isAuthenticated()) {
    reset();
    return;
  }
  try {
    const response = await listNotifications();
    const unread = response.items.filter((item) => !item.read_at);

    if (!initialized) {
      // First load is the baseline: reminders already unread when the app
      // opened belong in the list, not in a popup storm.
      unread.forEach((item) => knownUnreadIds.add(item.id));
      initialized = true;
    } else {
      const arrivals = unread.filter((item) => !knownUnreadIds.has(item.id));
      if (arrivals.length > 0) {
        arrivals.forEach((item) => knownUnreadIds.add(item.id));
        arrivalHandler?.(arrivals);
      }
    }

    inAppNotifications.items = response.items;
    inAppNotifications.unreadCount = response.unread_count;
    inAppNotifications.loaded = true;
    consecutiveErrors = 0;
  } catch (error) {
    consecutiveErrors += 1;
    if (import.meta.env.DEV) {
      console.error("in-app notifications refresh failed", error);
    }
    if (consecutiveErrors >= 5) stopInAppNotificationsPolling();
  }
}

export function startInAppNotificationsPolling(): void {
  if (timer) return;
  // DEFECT-FIX-1 FB-01: a fresh polling session means a fresh auth session —
  // the previous user's baseline must not survive, otherwise the first refresh
  // of the new user reports every already-unread reminder as a new arrival.
  reset();
  consecutiveErrors = 0;
  void refreshInAppNotifications();
  timer = setInterval(() => {
    void refreshInAppNotifications();
  }, IN_APP_NOTIFICATIONS_POLL_INTERVAL_MS);
}

export function stopInAppNotificationsPolling(): void {
  if (timer) clearInterval(timer);
  timer = null;
}

// DEFECT-FIX-1 FB-02: API failures are caught here so a failed mark-read never
// surfaces as an unhandled rejection; the caller learns about it through the
// boolean and the item stays unread.
export async function markInAppNotificationRead(id: string): Promise<boolean> {
  try {
    await markNotificationRead(id);
  } catch (error) {
    if (import.meta.env.DEV) {
      console.error("marking in-app notification read failed", error);
    }
    return false;
  }
  const readAt = new Date().toISOString();
  inAppNotifications.items = inAppNotifications.items.map((item) =>
    item.id === id ? { ...item, read_at: readAt } : item
  );
  inAppNotifications.unreadCount = inAppNotifications.items.filter((item) => !item.read_at).length;
  return true;
}
