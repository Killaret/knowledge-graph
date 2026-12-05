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
  newItems: InAppNotification[];
  loaded: boolean;
}

export const inAppNotifications = $state<InAppNotificationsState>({
  items: [],
  unreadCount: 0,
  newItems: [],
  loaded: false,
});

let timer: ReturnType<typeof setInterval> | null = null;
let initialized = false;
const knownUnreadIds = new Set<string>();
let consecutiveErrors = 0;

function reset() {
  inAppNotifications.items = [];
  inAppNotifications.unreadCount = 0;
  inAppNotifications.newItems = [];
  inAppNotifications.loaded = false;
  initialized = false;
  knownUnreadIds.clear();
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
        inAppNotifications.newItems = [...inAppNotifications.newItems, ...arrivals];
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

export function consumeNewInAppNotifications(): InAppNotification[] {
  const items = inAppNotifications.newItems;
  inAppNotifications.newItems = [];
  return items;
}

export async function markInAppNotificationRead(id: string): Promise<void> {
  await markNotificationRead(id);
  const readAt = new Date().toISOString();
  inAppNotifications.items = inAppNotifications.items.map((item) =>
    item.id === id ? { ...item, read_at: readAt } : item
  );
  inAppNotifications.unreadCount = inAppNotifications.items.filter((item) => !item.read_at).length;
}
