import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { ConfigRow } from "./ConfigEntriesTable";

const deleteMutate = vi.fn();
const setMutate = vi.fn();
vi.mock("./hooks", () => ({
  useSetConfigEntry: () => ({ mutate: setMutate, isPending: false }),
  useDeleteConfigEntry: () => ({ mutate: deleteMutate, isPending: false }),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}));

beforeEach(() => {
  vi.clearAllMocks();
});

function renderRow() {
  render(
    <table>
      <tbody>
        <ConfigRow entry={{ key: "some.flag", value: "on" }} />
      </tbody>
    </table>,
  );
}

describe("ConfigRow long value", () => {
  const row = (value: string) => render(<table><tbody><ConfigRow entry={{ key: "k", value }} /></tbody></table>);

  it("folds a long value and opens it on demand", () => {
    row("x".repeat(500));
    const toggle = screen.getByRole("button", { name: "common.readMore" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(toggle);
    expect(screen.getByRole("button", { name: "common.showLess" })).toHaveAttribute("aria-expanded", "true");
  });

  it("offers no toggle on a short value", () => {
    row("on");
    expect(screen.queryByRole("button", { name: "common.readMore" })).toBeNull();
  });
});

// Delete asks first, in words: it opens a "Confirm" / "Cancel" pair that stays
// until answered, and only "Confirm" deletes.
describe("ConfigRow delete confirmation", () => {
  it("a single click asks and deletes nothing", () => {
    renderRow();
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    expect(deleteMutate).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "common.confirm" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.cancel" })).toBeInTheDocument();
  });

  it("the second click deletes the entry by key", () => {
    renderRow();
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    fireEvent.click(screen.getByRole("button", { name: "common.confirm" }));
    expect(deleteMutate).toHaveBeenCalledWith("some.flag");
  });

  it("the question does not time out", () => {
    vi.useFakeTimers();
    try {
      renderRow();
      fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
      act(() => {
        vi.advanceTimersByTime(60_000);
      });
      expect(screen.getByRole("button", { name: "common.confirm" })).toBeInTheDocument();
      expect(deleteMutate).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("cancel brings Delete back without deleting", () => {
    renderRow();
    fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
    fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));
    expect(screen.getByRole("button", { name: "common.delete" })).toBeInTheDocument();
    expect(deleteMutate).not.toHaveBeenCalled();
  });
});
