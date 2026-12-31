import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/svelte";
import ApiErrorDisplay from "$components/atoms/ApiErrorDisplay.svelte";
import type { ErrorResponse } from "$shared/types/errors";

describe("ApiErrorDisplay", () => {
  const mockError: ErrorResponse = {
    code: "VALIDATION_ERROR",
    message: "Invalid input data",
  };

  const mockErrorWithDetails: ErrorResponse = {
    code: "VALIDATION_ERROR",
    message: "Invalid input data",
    details: [
      {
        field: "title",
        reason: "required",
        message: "Field is required",
        received: "",
        expected: "non-empty string",
      },
      {
        field: "content",
        reason: "too_short",
        message: "Content is too short",
      },
    ],
  };

  it("renders a localized user-facing error instead of the machine code", () => {
    render(ApiErrorDisplay, { props: { error: mockError } });

    expect(screen.getByText("Error")).toBeInTheDocument();
    expect(screen.getByText("Please check the entered data.")).toBeInTheDocument();
    expect(screen.getByText("⚠️")).toBeInTheDocument();
  });

  it("shows a localized user message for AUTH_ERROR without exposing the code", async () => {
    render(ApiErrorDisplay, {
      props: {
        error: {
          code: "AUTH_ERROR",
          message: "HTTP 401 Unauthorized",
        },
      },
    });

    expect(await screen.findByText("Invalid credentials")).toBeInTheDocument();
    expect(document.querySelector(".error-message")?.textContent).not.toContain("AUTH_ERROR");
    expect(document.querySelector(".error-message")?.textContent).not.toContain(
      "HTTP 401 Unauthorized"
    );
    expect(document.querySelector("details.error-technical-details")).not.toHaveAttribute("open");
  });

  it("falls back to a localized generic message for an unknown backend code", async () => {
    render(ApiErrorDisplay, {
      props: {
        error: {
          code: "SQLSTATE_23505",
          message: "duplicate key value violates constraint",
        },
      },
    });

    expect(await screen.findByText("Something went wrong. Please try again.")).toBeInTheDocument();
    expect(document.querySelector(".error-message")?.textContent).not.toContain("SQLSTATE_23505");
    expect(document.querySelector(".error-message")?.textContent).not.toContain(
      "duplicate key value violates constraint"
    );
    expect(document.querySelector("details.error-technical-details")).not.toHaveAttribute("open");
  });

  it("keeps code and raw server message available only in collapsed technical details", async () => {
    render(ApiErrorDisplay, {
      props: {
        error: {
          code: "INTERNAL_ERROR",
          message: "database connection failed",
        },
      },
    });

    const details = document.querySelector("details.error-technical-details");
    expect(details).toBeInTheDocument();
    expect(details).not.toHaveAttribute("open");
    expect(details?.textContent).toContain("INTERNAL_ERROR");
    expect(details?.textContent).toContain("database connection failed");
  });

  it("preserves an explicitly localized caller message", async () => {
    render(ApiErrorDisplay, {
      props: {
        error: {
          code: "VALIDATION_ERROR",
          message: "Validation failed",
          userMessage: "Title may not be empty",
        },
      },
    });

    expect(await screen.findByText("Title may not be empty")).toBeInTheDocument();
  });

  it("does not render when error is null", () => {
    const { container } = render(ApiErrorDisplay, { props: { error: null } });

    // Component should render nothing when error is null
    // Svelte leaves a comment node for empty renders, so check content instead
    expect(container.textContent).toBe("");
    expect(container.querySelector(".error-container")).not.toBeInTheDocument();
  });

  it("displays details list when details are provided", () => {
    render(ApiErrorDisplay, { props: { error: mockErrorWithDetails } });

    expect(screen.getByText("Details:")).toBeInTheDocument();
    expect(screen.getByText("title")).toBeInTheDocument();
    expect(screen.getByText("Field is required")).toBeInTheDocument();
    expect(screen.getByText("content")).toBeInTheDocument();
    expect(screen.getByText("Content is too short")).toBeInTheDocument();
  });

  it("displays received value in details when available", () => {
    render(ApiErrorDisplay, { props: { error: mockErrorWithDetails } });

    expect(screen.getByText('(received: "")')).toBeInTheDocument();
  });

  it("calls onClose when close button is clicked", async () => {
    const onClose = vi.fn();
    render(ApiErrorDisplay, { props: { error: mockError, onClose } });

    const closeButton = screen.getByLabelText("Close error");
    await fireEvent.click(closeButton);

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("has correct ARIA attributes", () => {
    render(ApiErrorDisplay, { props: { error: mockError } });

    const alert = screen.getByRole("alert");
    expect(alert).toHaveAttribute("aria-live", "assertive");
  });

  it("close button has correct aria-label", () => {
    render(ApiErrorDisplay, { props: { error: mockError } });

    const closeButton = screen.getByLabelText("Close error");
    expect(closeButton).toBeInTheDocument();
    expect(closeButton).toHaveAttribute("type", "button");
  });

  it("does not show details section when details are empty", () => {
    const errorWithoutDetails: ErrorResponse = {
      code: "NOT_FOUND",
      message: "Note not found",
      details: [],
    };

    render(ApiErrorDisplay, { props: { error: errorWithoutDetails } });

    expect(screen.queryByText("Details:")).not.toBeInTheDocument();
  });

  it("does not show details section when details are undefined", () => {
    render(ApiErrorDisplay, { props: { error: mockError } });

    expect(screen.queryByText("Details:")).not.toBeInTheDocument();
  });

  it("works without onClose callback", async () => {
    render(ApiErrorDisplay, { props: { error: mockError } });

    const closeButton = screen.getByLabelText("Close error");
    // Should not throw when clicking without onClose
    await fireEvent.click(closeButton);

    // Component should still be rendered
    expect(screen.getByText("Please check the entered data.")).toBeInTheDocument();
  });

  it("automatically renders a 404 illustration for NOT_FOUND errors", () => {
    const notFoundError: ErrorResponse = {
      code: "NOT_FOUND",
      message: "Note not found",
    };

    render(ApiErrorDisplay, { props: { error: notFoundError } });
    expect(screen.getByRole("img", { name: "404 illustration" })).toBeInTheDocument();
  });

  it("automatically renders a server-error illustration for INTERNAL_ERROR", () => {
    const serverError: ErrorResponse = {
      code: "INTERNAL_ERROR",
      message: "Something went wrong on our side",
    };

    render(ApiErrorDisplay, { props: { error: serverError } });
    expect(screen.getByRole("img", { name: "Server error illustration" })).toBeInTheDocument();
  });

  it("renders custom illustrationType when provided", () => {
    render(ApiErrorDisplay, {
      props: { error: mockError, illustrationType: "offline" },
    });
    expect(screen.getByRole("img", { name: "Offline illustration" })).toBeInTheDocument();
  });
});
