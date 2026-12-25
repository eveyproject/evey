import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { FatalErrorOverlay, ShedOverlay } from "./PlayerOverlays";

describe("player error overlays", () => {
  it.each([
    ["fatal", (onBack?: () => void) => <FatalErrorOverlay mediaId="m1" onRetry={vi.fn()} onBack={onBack} />],
    ["shed", (onBack?: () => void) => <ShedOverlay shedReason="too_many_streams" onRetry={vi.fn()} onBack={onBack} />],
  ])("%s: leaves the player when the page can be left", async (_name, overlay) => {
    const onBack = vi.fn();
    const view = render(overlay(onBack));
    await userEvent.click(screen.getByTestId("player-overlay-back"));
    expect(onBack).toHaveBeenCalledOnce();
    view.rerender(overlay());
    expect(screen.queryByTestId("player-overlay-back")).toBeNull();
  });
});
