import { describe, it, expect, vi } from "vitest";
import { act, render, screen } from "@testing-library/react";
import React from "react";

const scroller = vi.hoisted(() => ({ props: null as any }));
vi.mock("react-native", async () => {
  const { rnDom } = await import("../../../test/rnDom");
  const ScrollView = React.forwardRef<unknown, any>((props, _ref) => {
    scroller.props = props;
    return React.createElement("div", null, props.children);
  });
  return { ...rnDom, ScrollView };
});
vi.mock("../../../providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: new Proxy({}, { get: () => "#000" }), radii: { sm: 4, md: 8, lg: 12 } }),
}));

import { SectionTabs } from "./SectionTabs";

describe("SectionTabs", () => {
  it("points at the tabs left on the right until the row reaches its end", () => {
    render(<SectionTabs label="Sections" tabs={[{ id: "a", label: "A" }, { id: "b", label: "B" }]} value="a" onChange={vi.fn()} />);
    expect(screen.queryByTestId("section-tabs-more")).toBeNull();
    act(() => {
      scroller.props.onLayout({ nativeEvent: { layout: { width: 400 } } });
      scroller.props.onContentSizeChange(600);
    });
    expect(screen.getByTestId("section-tabs-more")).toBeTruthy();
    act(() => scroller.props.onScroll({ nativeEvent: { contentOffset: { x: 200 } } }));
    expect(screen.queryByTestId("section-tabs-more")).toBeNull();
  });
});
