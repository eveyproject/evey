import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import React from "react";

vi.mock("react-native", async () => (await import("../../../src/test/rnDom")).rnDom);
vi.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 50, bottom: 20, left: 40, right: 0 }) }));
vi.mock("expo-router", () => ({ Stack: { Screen: () => null } }));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string, o?: unknown) => (typeof o === "string" ? o : k) }),
}));
vi.mock("../../../src/providers/ThemeProvider", () => ({
  useTheme: () => ({ colors: new Proxy({}, { get: () => "#000" }), radii: { sm: 4, md: 8, lg: 12 } }),
}));
vi.mock("../../../src/components/BottomSheet", () => ({
  BottomSheet: ({ children, visible }: any) => (visible ? React.createElement("div", { "data-testid": "sheet" }, children) : null),
}));
vi.mock("@tanstack/react-query", () => ({
  useQuery: () => ({ data: undefined, isLoading: false }),
  useMutation: () => ({ mutate: vi.fn(), isPending: false }),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));
const scan = vi.hoisted(() => vi.fn());
const libraries = [
  { id: "l1", name: "Movies", type: "LIBRARY_TYPE_MOVIES", paths: ["/media"] },
  { id: "l2", name: "Songs", type: "LIBRARY_TYPE_MUSIC", paths: ["/music"] },
];
vi.mock("@evey/api", async (importOriginal) => {
  const idle = () => ({ mutate: vi.fn(), isPending: false });
  return {
    ...(await importOriginal<typeof import("@evey/api")>()),
    useLibraryServiceListLibraries: () => ({ data: { libraries }, isLoading: false, isError: false, refetch: vi.fn() }),
    useLibraryServiceScanLibrary: () => ({ mutate: scan, isPending: false }),
    useLibraryServiceCreateLibrary: idle,
    useLibraryServiceUpdateLibrary: idle,
    useLibraryServiceDeleteLibrary: idle,
  };
});

import AdminLibrariesScreen from "./libraries";

const styleOf = (el: Element | null | undefined) => JSON.parse(el?.getAttribute("data-style") ?? "{}") as Record<string, unknown>;

beforeEach(() => vi.clearAllMocks());

describe("AdminLibrariesScreen", () => {
  it("keeps the actions of a library in a labelled menu, provider matching for movies only", () => {
    render(<AdminLibrariesScreen />);
    expect(screen.queryByTestId("sheet")).toBeNull();
    fireEvent.click(screen.getByTestId("library-menu-l2"));
    expect(screen.queryByTestId("library-action-orphans")).toBeNull();
    fireEvent.click(screen.getByTestId("library-action-scan"));
    expect(scan).toHaveBeenCalledWith({ id: "l2" });
    expect(screen.queryByTestId("sheet")).toBeNull();
    fireEvent.click(screen.getByTestId("library-menu-l1"));
    expect(screen.getByTestId("library-action-orphans")).toBeTruthy();
  });

  it("keeps the schedule form's bar inside the insets, its title giving way to the actions", () => {
    render(<AdminLibrariesScreen />);
    fireEvent.click(screen.getByTestId("library-menu-l1"));
    fireEvent.click(screen.getByTestId("library-action-schedule"));
    const bar = screen.getByRole("button", { name: "Cancel" }).parentElement;
    expect(styleOf(bar)).toMatchObject({ paddingTop: 54, paddingLeft: 56 });
    expect(styleOf(screen.getByText("admin.libraries.scanScheduleTitle"))).toMatchObject({ flex: 1 });
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
  });
});
