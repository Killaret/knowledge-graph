import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  consumeNewInAppNotifications,
  inAppNotifications,
  refreshInAppNotifications,
} from "./in-app-notifications.svelte";

const apiMock = vi.hoisted(() => ({
  listNotifications: vi.fn(),
  markNotificationRead: vi.fn(),
}));

vi.mock("$shared/api/notifications", () => apiMock);

vi.mock("$shared/stores/auth.svelte.js", () => ({
  isAuthenticated: vi.fn(() => true),
}));

const base = {
  note_id: "note-1",
  type: "comet_reminder",
  body: "",
  created_at: "2026-12-05T10:00:00Z",
  read_at: null,
};

describe("in-app notifications store — COMET-1", () => {
  beforeEach(() => {
    apiMock.listNotifications.mockReset();
  });

  it("treats the first load as baseline and reports only later unread arrivals", async () => {
    apiMock.listNotifications.mockResolvedValueOnce({
      items: [{ ...base, id: "existing", title: "Existing" }],
      unread_count: 1,
    });
    await refreshInAppNotifications();

    expect(inAppNotifications.unreadCount).toBe(1);
    expect(inAppNotifications.newItems).toHaveLength(0);

    apiMock.listNotifications.mockResolvedValueOnce({
      items: [
        { ...base, id: "new", title: "New reminder" },
        { ...base, id: "existing", title: "Existing" },
      ],
      unread_count: 2,
    });
    await refreshInAppNotifications();

    expect(inAppNotifications.newItems.map((item) => item.id)).toEqual(["new"]);

    const consumed = consumeNewInAppNotifications();
    expect(consumed.map((item) => item.id)).toEqual(["new"]);
    expect(inAppNotifications.newItems).toHaveLength(0);
  });
});
