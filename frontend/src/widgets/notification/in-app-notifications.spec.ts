import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  inAppNotifications,
  markInAppNotificationRead,
  refreshInAppNotifications,
  resetInAppNotificationsState,
  setInAppNotificationsArrivalHandler,
  startInAppNotificationsPolling,
  stopInAppNotificationsPolling,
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

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

describe("in-app notifications store — COMET-1 + DEFECT-FIX-1", () => {
  // DEFECT-FIX-1 FB-03: every piece of module state is reset between tests so
  // one test's baseline cannot leak into the next.
  beforeEach(() => {
    resetInAppNotificationsState();
    apiMock.listNotifications.mockReset();
    apiMock.markNotificationRead.mockReset();
  });

  it("treats the first load as baseline and pushes only later arrivals to the handler", async () => {
    const handler = vi.fn();
    setInAppNotificationsArrivalHandler(handler);

    apiMock.listNotifications.mockResolvedValue({
      items: [{ ...base, id: "existing", title: "Existing" }],
      unread_count: 1,
    });
    await refreshInAppNotifications();

    expect(inAppNotifications.unreadCount).toBe(1);
    expect(handler).not.toHaveBeenCalled();

    apiMock.listNotifications.mockResolvedValue({
      items: [
        { ...base, id: "new", title: "New reminder" },
        { ...base, id: "existing", title: "Existing" },
      ],
      unread_count: 2,
    });
    await refreshInAppNotifications();

    // DEFECT-FIX-1 FB-04: exactly one push per arrival batch…
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler.mock.calls[0][0].map((item: { id: string }) => item.id)).toEqual(["new"]);

    // …and a repeat poll of the same state does not fire again.
    await refreshInAppNotifications();
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("FB-01: after logout/login the first refresh of the new user is baseline again", async () => {
    const handler = vi.fn();
    setInAppNotificationsArrivalHandler(handler);

    // Session of user A: one already-unread reminder becomes the baseline.
    apiMock.listNotifications.mockResolvedValue({
      items: [{ ...base, id: "a1", title: "User A reminder" }],
      unread_count: 1,
    });
    startInAppNotificationsPolling();
    await flush();
    expect(inAppNotifications.items.map((item) => item.id)).toEqual(["a1"]);
    expect(handler).not.toHaveBeenCalled();

    // logout — polling stops with the auth flip; login of user B restarts it.
    stopInAppNotificationsPolling();
    apiMock.listNotifications.mockResolvedValue({
      items: [{ ...base, id: "b1", title: "User B reminder" }],
      unread_count: 1,
    });
    startInAppNotificationsPolling();
    await flush();

    // b1 was already unread when user B opened the app: it belongs in the
    // list, not in a toast storm.
    expect(inAppNotifications.items.map((item) => item.id)).toEqual(["b1"]);
    expect(handler).not.toHaveBeenCalled();

    // Only a genuinely new arrival of user B's session fires the handler.
    apiMock.listNotifications.mockResolvedValue({
      items: [
        { ...base, id: "b1", title: "User B reminder" },
        { ...base, id: "b2", title: "Arrived later" },
      ],
      unread_count: 2,
    });
    await refreshInAppNotifications();
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler.mock.calls[0][0].map((item: { id: string }) => item.id)).toEqual(["b2"]);

    stopInAppNotificationsPolling();
  });

  it("FB-02: a failed mark-read reports failure and leaves the item unread", async () => {
    apiMock.listNotifications.mockResolvedValue({
      items: [{ ...base, id: "u1", title: "Unread" }],
      unread_count: 1,
    });
    await refreshInAppNotifications();

    apiMock.markNotificationRead.mockRejectedValueOnce(new Error("network down"));
    const saved = await markInAppNotificationRead("u1");

    expect(saved).toBe(false);
    expect(inAppNotifications.items[0].read_at).toBeNull();
    expect(inAppNotifications.unreadCount).toBe(1);
  });

  it("FB-02: a successful mark-read updates state and reports success", async () => {
    apiMock.listNotifications.mockResolvedValue({
      items: [{ ...base, id: "u1", title: "Unread" }],
      unread_count: 1,
    });
    await refreshInAppNotifications();

    apiMock.markNotificationRead.mockResolvedValueOnce(undefined);
    const saved = await markInAppNotificationRead("u1");

    expect(saved).toBe(true);
    expect(inAppNotifications.items[0].read_at).not.toBeNull();
    expect(inAppNotifications.unreadCount).toBe(0);
  });
});
