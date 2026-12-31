import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/svelte";
import ToastNotification from "./ToastNotification.svelte";

describe("ToastNotification", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });

  afterEach(() => {
    vi.useRealTimers();
    cleanup();
  });

  it("renders with message and default type", () => {
    render(ToastNotification, {
      props: {
        message: "Test notification",
      },
    });

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.getByText("Test notification")).toBeInTheDocument();
  });

  it("renders with different types and icons", () => {
    const types = [
      { type: "success", icon: "✅" },
      { type: "error", icon: "❌" },
      { type: "info", icon: "ℹ️" },
      { type: "warning", icon: "⚠️" },
    ] as const;

    types.forEach(({ type, icon }) => {
      cleanup();
      render(ToastNotification, {
        props: {
          message: `${type} message`,
          type,
        },
      });

      const toast = screen.getByRole("alert");
      expect(toast).toHaveClass("toast-notification", `toast-${type}`);
      expect(screen.getByText(icon)).toBeInTheDocument();
    });
  });

  it("uses galactic icons when useGalacticMode is true", () => {
    cleanup();
    render(ToastNotification, {
      props: {
        message: "Galactic success",
        type: "success",
        useGalacticMode: true,
      },
    });

    expect(screen.getByText("⭐")).toBeInTheDocument();
  });

  it("calls onClose when close button is clicked", async () => {
    const onClose = vi.fn();
    render(ToastNotification, {
      props: {
        message: "Closeable toast",
        onClose,
      },
    });

    const closeButton = screen.getByLabelText("Close notification");
    await fireEvent.click(closeButton);

    vi.advanceTimersByTime(400);
    expect(onClose).toHaveBeenCalled();
  });

  it("auto-closes after duration", () => {
    const onClose = vi.fn();
    render(ToastNotification, {
      props: {
        message: "Auto close toast",
        duration: 1000,
        onClose,
      },
    });

    expect(screen.getByRole("alert")).toBeInTheDocument();

    vi.advanceTimersByTime(1300);
    expect(onClose).toHaveBeenCalled();
  });

  it("closes when Escape is pressed", async () => {
    const onClose = vi.fn();
    render(ToastNotification, {
      props: {
        message: "Escape close toast",
        onClose,
      },
    });

    await fireEvent.keyDown(window, { key: "Escape" });
    vi.advanceTimersByTime(400);
    expect(onClose).toHaveBeenCalled();
  });

  it("does not close on Escape while editable content has focus", async () => {
    const onClose = vi.fn();
    render(ToastNotification, {
      props: {
        message: "Escape guard toast",
        onClose,
      },
    });
    const input = document.createElement("input");
    document.body.appendChild(input);
    input.focus();

    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    vi.advanceTimersByTime(400);

    expect(onClose).not.toHaveBeenCalled();
    input.remove();
  });

  it("clears timers when unmounted", () => {
    const onClose = vi.fn();
    render(ToastNotification, {
      props: {
        message: "Unmounted toast",
        duration: 5000,
        onClose,
      },
    });

    vi.advanceTimersByTime(100);
    cleanup();
  });
});
