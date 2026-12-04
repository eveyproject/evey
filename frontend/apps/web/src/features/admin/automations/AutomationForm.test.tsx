import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

type ProbeOptions = { mutation?: { onSuccess?: (res: unknown, vars: { data: { url?: string } }) => void } };
// react-query hands a mutation still in flight the options of the LAST render,
// with the variables it was sent with: the probe below keeps the latest options
// and lets the test answer with the sent variables, as the library does.
let probeOptions: ProbeOptions = {};
const probeMutate = vi.fn();

vi.mock("@evey/api", () => ({
  useAutomationServiceProbeAutomationTarget: (opts: ProbeOptions) => {
    probeOptions = opts;
    return { mutate: probeMutate, isPending: false };
  },
  useAutomationServicePreviewAutomation: () => ({ mutate: vi.fn(), isPending: false }),
  useAutomationServiceSaveAutomation: () => ({ mutate: vi.fn(), isPending: false }),
  useAutomationServiceListAutomationTriggers: () => ({ data: { triggers: [], requestVariables: [], commonVariables: [] } }),
  useLibraryServiceListLibraries: () => ({ data: { libraries: [] } }),
  useUserServiceListUsers: () => ({ data: { users: [] } }),
  apiErrorMessage: (_e: unknown, _t: unknown, fallback: string) => fallback,
}));
vi.mock("@evey/store", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/hooks/useDemoMode", () => ({ useDemoLockFor: () => ({ locked: false, lock: {} }) }));

import { AutomationForm } from "./AutomationForm";

beforeEach(() => {
  vi.clearAllMocks();
  probeOptions = {};
});

function urlInput(): HTMLInputElement {
  return screen.getByPlaceholderText("http://192.168.1.20:7878/api/v3/movie") as HTMLInputElement;
}

describe("automation form (web)", () => {
  // The administrator checks one address, then changes the port while the
  // check is still running: the answer is about the address that was checked,
  // so the new one is still unchecked and cannot be saved on its strength.
  it("does not give a check's answer to an address typed while it ran", () => {
    render(<AutomationForm onSaved={vi.fn()} />);
    fireEvent.change(urlInput(), { target: { value: "http://nas:7878/api" } });
    fireEvent.click(screen.getByText("Check address").closest("button") as HTMLButtonElement);
    expect(probeMutate).toHaveBeenCalledWith({ data: { url: "http://nas:7878/api" } });

    fireEvent.change(urlInput(), { target: { value: "http://nas:8989/api" } });
    act(() => probeOptions.mutation?.onSuccess?.({ reachable: true }, { data: { url: "http://nas:7878/api" } }));

    expect(screen.queryByTestId("automation-probe")).toBeNull();
  });

  // The symmetric case: the answer for the address on screen shows.
  it("shows the answer of the address it checked", () => {
    render(<AutomationForm onSaved={vi.fn()} />);
    fireEvent.change(urlInput(), { target: { value: "http://nas:7878/api" } });
    fireEvent.click(screen.getByText("Check address").closest("button") as HTMLButtonElement);
    act(() => probeOptions.mutation?.onSuccess?.({ reachable: true }, { data: { url: "http://nas:7878/api" } }));

    expect(screen.getByTestId("automation-probe")).toBeTruthy();
  });
});
