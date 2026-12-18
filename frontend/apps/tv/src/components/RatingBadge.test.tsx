import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import React from "react";

vi.mock("react-native", () => ({
  View: ({ children, ...p }: any) => React.createElement("div", { "data-testid": p.testID }, children),
  Text: ({ children }: any) => React.createElement("span", null, children),
  StyleSheet: { create: (s: any) => s },
}));
vi.mock("@expo/vector-icons/Ionicons", () => ({ default: ({ name }: any) => React.createElement("i", { "data-icon": name }) }));
vi.mock("../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: {}, radii: { sm: 4 } }),
}));

import { RatingBadge } from "./RatingBadge";

// One rating badge for every poster: the home rows, the grids and the media
// page's similar titles each drew their own, in three different colours, and
// the similar titles drew none.
describe("RatingBadge", () => {
  it("shows the rating to one decimal behind a star", () => {
    render(<RatingBadge rating={8.06} />);
    expect(screen.getByTestId("rating-badge").textContent).toBe("8.1");
    expect(document.querySelector("[data-icon='star']")).toBeTruthy();
  });

  it("draws nothing for an unrated title", () => {
    const { rerender } = render(<RatingBadge rating={0} />);
    expect(screen.queryByTestId("rating-badge")).toBeNull();
    rerender(<RatingBadge rating={undefined} />);
    expect(screen.queryByTestId("rating-badge")).toBeNull();
  });
});
