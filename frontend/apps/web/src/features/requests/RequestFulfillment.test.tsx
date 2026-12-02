import { screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderWithQueryClient } from "@/test/test-utils";

const api = vi.hoisted(() => ({ resend: vi.fn(), confirm: vi.fn() }));

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminMediaRequestServiceResendFulfillment: () => ({ mutate: api.resend, isPending: false }),
  useAdminMediaRequestServiceConfirmFulfillment: () => ({ mutate: api.confirm, isPending: false }),
}));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import { RequestHandOver, RequestProgress } from "./RequestFulfillment";

beforeEach(() => {
  api.resend.mockReset();
  api.confirm.mockReset();
});

describe("RequestProgress", () => {
  it("shows the plugin's message as text, never as markup", () => {
    const { container } = renderWithQueryClient(
      <RequestProgress
        request={{ status: "approved", progressStatus: "downloading", progress: 42, progressMessage: '<img src=x onerror="alert(1)"><b>bold</b>' }}
      />,
    );
    expect(screen.getByTestId("request-progress-message").textContent).toBe('<img src=x onerror="alert(1)"><b>bold</b>');
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("b")).toBeNull();
    expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("42");
  });

  it("shows nothing for a status the plugin may not report", () => {
    const { container } = renderWithQueryClient(<RequestProgress request={{ progressStatus: "available", progressMessage: "x" }} />);
    expect(container.textContent).toBe("");
  });
});

describe("RequestHandOver", () => {
  it("offers send again and mark as received on an uncertain hand-over", () => {
    renderWithQueryClient(
      <RequestHandOver
        designated
        request={{ id: "req-1", status: "approved", fulfillmentState: "uncertain", fulfillmentPluginName: "Radarr", fulfillmentError: "no answer" }}
      />,
    );
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(2);
    fireEvent.click(buttons[0]);
    expect(api.resend).toHaveBeenCalledWith({ id: "req-1", data: {} });
    fireEvent.click(buttons[1]);
    expect(api.confirm).toHaveBeenCalledWith({ id: "req-1", data: {} });
  });

  it("offers send again once the plugin reported the request failed", () => {
    renderWithQueryClient(
      <RequestHandOver designated request={{ id: "req-1", status: "approved", fulfillmentState: "accepted", progressStatus: "failed", progressMessage: "no release" }} />,
    );
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(1);
    fireEvent.click(buttons[0]);
    expect(api.resend).toHaveBeenCalledWith({ id: "req-1", data: {} });
  });

  it("offers nothing on a hand-over the plugin took", () => {
    renderWithQueryClient(
      <RequestHandOver designated request={{ id: "req-1", status: "approved", fulfillmentState: "accepted", fulfillmentExternalRef: "603" }} />,
    );
    expect(screen.queryAllByRole("button")).toHaveLength(0);
    expect(screen.getByTestId("request-hand-over").textContent).toContain("603");
  });

  it("offers a first hand-over only when a plugin is designated and the request approved", () => {
    const { rerender } = renderWithQueryClient(<RequestHandOver designated={false} request={{ id: "req-1", status: "approved" }} />);
    expect(screen.queryByTestId("request-hand-over")).toBeNull();
    rerender(<RequestHandOver designated request={{ id: "req-1", status: "pending" }} />);
    expect(screen.queryByTestId("request-hand-over")).toBeNull();
    rerender(<RequestHandOver designated request={{ id: "req-1", status: "approved" }} />);
    expect(screen.getAllByRole("button")).toHaveLength(1);
  });
});
