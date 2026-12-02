import { render, screen } from "@testing-library/react";
import { describe, it, expect } from "vitest";
import { Callout } from "./Callout";

describe("Callout", () => {
  it("is a note by default, with a decorative warning icon", () => {
    render(<Callout data-testid="c">Heads up</Callout>);
    const box = screen.getByRole("note");
    expect(box).toHaveTextContent("Heads up");
    expect(box).toHaveAttribute("data-variant", "warning");
    expect(box.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("is announced when live", () => {
    render(<Callout live>Changed</Callout>);
    expect(screen.getByRole("alert")).toHaveTextContent("Changed");
  });

  it("has an info variant", () => {
    render(<Callout variant="info">For your information</Callout>);
    expect(screen.getByRole("note")).toHaveAttribute("data-variant", "info");
  });
});
