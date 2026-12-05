// COMET-1: in-app notifications API client.
import { api } from "./client";

export interface InAppNotification {
  id: string;
  note_id: string | null;
  type: string;
  title: string;
  body: string;
  created_at: string;
  read_at: string | null;
}

export interface NotificationsResponse {
  items: InAppNotification[];
  unread_count: number;
}

export async function listNotifications(): Promise<NotificationsResponse> {
  return api.get("v1/notifications", { cache: "no-store" }).json<NotificationsResponse>();
}

export async function markNotificationRead(id: string): Promise<void> {
  // SvelteKit 3 rejects bodyless same-origin POSTs before the /api proxy hook
  // (they look like cross-site form submissions). Send an empty JSON body so
  // the request is not in the preflight-exempt form class.
  await api.post(`v1/notifications/${id}/read`, { json: {} });
}
