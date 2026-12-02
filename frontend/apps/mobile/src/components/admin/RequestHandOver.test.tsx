import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children, testID }: any) => React.createElement("div", { "data-testid": testID }, children),
  Text: ({ children, testID }: any) => React.createElement("span", { "data-testid": testID }, children),
  Pressable: ({ children, onPress, disabled }: any) => React.createElement("button", { onClick: onPress, disabled }, children),
}));
vi.mock("../../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: { textMuted: "#888", error: "#f33", surfaceRaised: "#222", text: "#fff" }, radii: { sm: 4 } }),
}));
vi.mock("../../hooks/useDemoLock", () => ({ DEMO_LOCKED_OPACITY: 0.4, useDemoLock: () => ({ demo: false, lock: {} }) }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@tanstack/react-query", () => ({ useQueryClient: () => ({ invalidateQueries: vi.fn() }) }));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const api = vi.hoisted(() => ({ resend: vi.fn(), confirm: vi.fn() }));
vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useAdminMediaRequestServiceResendFulfillment: () => ({ mutate: api.resend, isPending: false }),
  useAdminMediaRequestServiceConfirmFulfillment: () => ({ mutate: api.confirm, isPending: false }),
}));

import { RequestHandOver } from "./RequestHandOver";

beforeEach(() => {
  api.resend.mockReset();
  api.confirm.mockReset();
});

describe("RequestHandOver (mobile)", () => {
  it("sends again a request the plugin reported failed", () => {
    render(<RequestHandOver designated request={{ id: "req-1", status: "approved", fulfillmentState: "accepted", progressStatus: "failed", progressMessage: "<b>no release</b>" }} />);
    expect(screen.getByTestId("request-hand-over-progress").textContent).toContain("<b>no release</b>");
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(1);
    fireEvent.click(buttons[0]);
    expect(api.resend).toHaveBeenCalledWith({ id: "req-1", data: {} });
  });

  it("offers send again and mark as received on an uncertain hand-over", () => {
    render(<RequestHandOver designated request={{ id: "req-2", status: "approved", fulfillmentState: "uncertain" }} />);
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(2);
    fireEvent.click(buttons[1]);
    expect(api.confirm).toHaveBeenCalledWith({ id: "req-2", data: {} });
  });

  it("offers nothing while the plugin works on it", () => {
    render(<RequestHandOver designated request={{ id: "req-3", status: "approved", fulfillmentState: "accepted", progressStatus: "downloading", progress: 40 }} />);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });
});
