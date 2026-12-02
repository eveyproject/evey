import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { PermissionExplanations, permissionInfoKey } from "./pluginPermissionInfo";

describe("PermissionExplanations", () => {
  it("explains network.lan and history.import, bare or as escalation entries", () => {
    expect(permissionInfoKey("permission:network.lan")).toBe("admin.plugins.permissionInfo.networkLan");
    expect(permissionInfoKey("network")).toBeUndefined();
    render(<PermissionExplanations permissions={["network", "permission:network.lan", "history.import"]} />);
    const list = screen.getByTestId("permission-explanations");
    expect(list.querySelectorAll("li")).toHaveLength(2);
    expect(list).toHaveTextContent("network.lan: may reach one server of your network");
    expect(list).toHaveTextContent("history.import: may write watch history");
  });

  it("renders nothing when no listed permission has an explanation", () => {
    const { container } = render(<PermissionExplanations permissions={["network", "subprocess"]} />);
    expect(container.innerHTML).toBe("");
  });
});
