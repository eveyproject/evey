import { renderHook, render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { LibraryRuleSelect, useRuleText } from "./rules";

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useLibraryServiceListLibraries: () => ({ data: { libraries: [{ id: "lib-1", name: "Films" }] } }),
}));

describe("useRuleText", () => {
  it.each([
    [{ field: "genre", operator: "eq", value: "Drama" }, "Genre = Drama"],
    [{ field: "type", operator: "eq", value: "MEDIA_ITEM_TYPE_MOVIE" }, "Type = Movie"],
    [{ field: "library_id", operator: "eq", value: "lib-1" }, "Library = Films"],
    [{ field: "library_id", operator: "eq", value: "gone" }, "Library = gone"],
    [{ field: "rating_gte", operator: "gte", value: "7" }, "Rating ≥ 7"],
  ])("reads %o as %s", (rule, text) => {
    const { result } = renderHook(() => useRuleText());
    expect(result.current(rule)).toBe(text);
  });
});

describe("LibraryRuleSelect", () => {
  it("picks a library by name and stores its id", () => {
    const onChange = vi.fn();
    render(<LibraryRuleSelect value="" onChange={onChange} aria-label="lib" />);
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "lib-1" } });
    expect(onChange).toHaveBeenCalledWith("lib-1");
  });

  it("keeps showing a library that no longer exists", () => {
    render(<LibraryRuleSelect value="gone" onChange={vi.fn()} aria-label="lib" />);
    expect(screen.getByRole("combobox")).toHaveValue("gone");
  });
});
