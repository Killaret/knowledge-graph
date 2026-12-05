import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/svelte";
import NotificationsCenter from "./NotificationsCenter.svelte";

vi.mock("$app/navigation", () => ({
  goto: vi.fn(),
}));

const storeMock = vi.hoisted(() => ({
  inAppNotifications: {
    items: [] as Array<{
      id: string;
      note_id: string | null;
      type: string;
      title: string;
      body: string;
      created_at: string;
      read_at: string | null;
    }>,
    unreadCount: 0,
    newItems: [],
    loaded: true,
  },
  markInAppNotificationRead: vi.fn(),
}));

vi.mock("$widgets/notification/in-app-notifications.svelte", () => storeMock);

const unreadItem = {
  id: "n-1",
  note_id: "note-1",
  type: "comet_reminder",
  title: "Dentist",
  body: "Tomorrow at 10:00",
  created_at: "2026-12-05T10:00:00Z",
  read_at: null,
};

describe("NotificationsCenter — COMET-1 in-app reminders", () => {
  beforeEach(() => {
    storeMock.markInAppNotificationRead.mockReset();
    storeMock.inAppNotifications.items = [];
    storeMock.inAppNotifications.unreadCount = 0;
  });

  afterEach(() => cleanup());

  it("shows unread count and lists reminders after opening the panel", async () => {
    storeMock.inAppNotifications.items = [unreadItem];
    storeMock.inAppNotifications.unreadCount = 1;

    render(NotificationsCenter);

    expect(screen.getByTestId("notifications-unread-count").textContent?.trim()).toBe("1");

    await fireEvent.click(screen.getByTestId("notifications-bell"));

    expect(screen.getByTestId("notifications-panel")).toBeTruthy();
    expect(screen.getByText("Dentist")).toBeTruthy();
    expect(screen.getByText("Tomorrow at 10:00")).toBeTruthy();
  });

  it("marks an unread reminder as read from the list", async () => {
    storeMock.inAppNotifications.items = [unreadItem];
    storeMock.inAppNotifications.unreadCount = 1;

    render(NotificationsCenter);
    await fireEvent.click(screen.getByTestId("notifications-bell"));
    await fireEvent.click(screen.getByTestId("notification-mark-read"));

    expect(storeMock.markInAppNotificationRead).toHaveBeenCalledWith("n-1");
  });

  it("does not offer mark-read for an already read reminder", async () => {
    storeMock.inAppNotifications.items = [{ ...unreadItem, read_at: "2026-12-05T11:00:00Z" }];
    storeMock.inAppNotifications.unreadCount = 0;

    render(NotificationsCenter);
    await fireEvent.click(screen.getByTestId("notifications-bell"));

    expect(screen.queryByTestId("notification-mark-read")).toBeNull();
  });

  it("shows the empty state when there are no reminders", async () => {
    render(NotificationsCenter);
    await fireEvent.click(screen.getByTestId("notifications-bell"));

    expect(screen.getByTestId("notifications-empty")).toBeTruthy();
  });
});
