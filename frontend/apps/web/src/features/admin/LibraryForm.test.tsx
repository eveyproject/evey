import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, it, expect, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { LibraryForm } from "./LibraryForm";

const mutateMock = vi.fn();
const updateMock = vi.fn();
const fetchMock = vi.fn();

vi.mock("@evey/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@evey/api")>()),
  useLibraryServiceCreateLibrary: () => ({ mutate: mutateMock, isPending: false }),
  useLibraryServiceUpdateLibrary: () => ({ mutate: updateMock, isPending: false }),
  eveyFetch: (...args: unknown[]) => fetchMock(...args),
}));

function createWrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
}

// The form lists media directories from a mount effect; flushing that fetch
// inside act keeps its state update covered in the tests that never await.
async function renderForm() {
  const result = render(<LibraryForm onSuccess={vi.fn()} />, { wrapper: createWrapper() });
  await act(async () => {});
  return result;
}

beforeEach(() => {
  fetchMock.mockReset().mockRejectedValue(new Error("not found"));
});

describe("LibraryForm", () => {
  it("renders Name input and Type select", async () => {
    await renderForm();
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create Library" })).toBeInTheDocument();
  });

  it("Create Library button disabled when name empty", async () => {
    await renderForm();
    expect(screen.getByRole("button", { name: "Create Library" })).toBeDisabled();
  });

  it("submits library data on valid form", async () => {
    mutateMock.mockClear();
    await renderForm();
    await userEvent.type(screen.getByLabelText("Name"), "My Movies");
    const pathInput = screen.getByPlaceholderText("/media/movies");
    await userEvent.type(pathInput, "/media/movies");
    await userEvent.click(screen.getByRole("button", { name: "Create Library" }));
    expect(mutateMock).toHaveBeenCalledWith({
      data: {
        name: "My Movies",
        type: "LIBRARY_TYPE_MOVIES",
        paths: ["/media/movies"],
        realtimeMonitoring: true,
      },
    });
  });

  // A new library is watched by default; the operator can turn it off.
  it("creates a library without real-time monitoring when unticked", async () => {
    mutateMock.mockClear();
    await renderForm();
    await userEvent.type(screen.getByLabelText("Name"), "Share");
    await userEvent.type(screen.getByPlaceholderText("/media/movies"), "/media/share");
    const box = screen.getByRole("checkbox", { name: "Realtime monitoring" });
    expect(box).toBeChecked();
    await userEvent.click(box);
    await userEvent.click(screen.getByRole("button", { name: "Create Library" }));
    expect(mutateMock).toHaveBeenCalledWith({
      data: { name: "Share", type: "LIBRARY_TYPE_MOVIES", paths: ["/media/share"], realtimeMonitoring: false },
    });
  });

  // Editing shows the stored switch and sends it: the edit form had no such
  // control, so a library created without it could never be watched.
  it("edits the real-time monitoring switch of an existing library", async () => {
    updateMock.mockClear();
    render(
      <LibraryForm
        onSuccess={vi.fn()}
        library={{ id: "lib-1", name: "Series", type: "LIBRARY_TYPE_SHOWS", paths: ["/media/series"], realtimeMonitoring: false }}
      />,
      { wrapper: createWrapper() },
    );
    await act(async () => {});
    const box = screen.getByRole("checkbox", { name: "Realtime monitoring" });
    expect(box).not.toBeChecked();
    await userEvent.click(box);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(updateMock).toHaveBeenCalledWith({
      id: "lib-1",
      data: { name: "Series", paths: ["/media/series"], realtimeMonitoring: true },
    });
  });

  it("can add and remove paths", async () => {
    await renderForm();
    await userEvent.click(screen.getByRole("button", { name: "+ Add Path" }));
    const pathInputs = screen.getAllByPlaceholderText("/media/movies");
    expect(pathInputs).toHaveLength(2);
  });

  // ── With the media folders the server offers ───────────────────────────────

  const folders = [
    { name: "media", path: "/media" },
    { name: "media/films", path: "/media/films" },
  ];

  async function renderWith(library?: Parameters<typeof LibraryForm>[0]["library"]) {
    fetchMock.mockResolvedValue(folders);
    render(<LibraryForm onSuccess={vi.fn()} library={library} />, { wrapper: createWrapper() });
    await act(async () => {});
  }

  // The field turned back into the list on the first character typed, so no
  // path outside the list could be entered.
  it("keeps a custom path typed character by character", async () => {
    mutateMock.mockClear();
    await renderWith();
    await userEvent.type(screen.getByLabelText("Name"), "Films 4K");
    await userEvent.selectOptions(screen.getByTestId("library-path-0"), "__custom__");
    await userEvent.type(screen.getByPlaceholderText("/media/movies"), "/media/films/4k");

    expect(screen.getByPlaceholderText("/media/movies")).toHaveValue("/media/films/4k");
    await userEvent.click(screen.getByRole("button", { name: "Create Library" }));
    expect(mutateMock).toHaveBeenCalledWith({
      data: { name: "Films 4K", type: "LIBRARY_TYPE_MOVIES", paths: ["/media/films/4k"], realtimeMonitoring: true },
    });
  });

  it("creates a library on a folder picked from the list", async () => {
    mutateMock.mockClear();
    await renderWith();
    await userEvent.type(screen.getByLabelText("Name"), "Films");
    await userEvent.selectOptions(screen.getByTestId("library-path-0"), "/media/films");
    await userEvent.click(screen.getByRole("button", { name: "Create Library" }));
    expect(mutateMock).toHaveBeenCalledWith({
      data: { name: "Films", type: "LIBRARY_TYPE_MOVIES", paths: ["/media/films"], realtimeMonitoring: true },
    });
  });

  // Editing a library whose folder the list does not offer showed an empty
  // pick: the stored path was nowhere on screen.
  it("shows the stored path of a library the list does not offer", async () => {
    await renderWith({ id: "lib-1", name: "Deep", type: "LIBRARY_TYPE_MOVIES", paths: ["/media/films/4k"], realtimeMonitoring: true });
    expect(screen.getByPlaceholderText("/media/movies")).toHaveValue("/media/films/4k");
  });

  it("shows the stored path of a library the list offers as the pick", async () => {
    await renderWith({ id: "lib-1", name: "Films", type: "LIBRARY_TYPE_MOVIES", paths: ["/media/films"], realtimeMonitoring: true });
    expect(screen.getByTestId("library-path-0")).toHaveValue("/media/films");
  });

  it("goes back to the list from a typed path", async () => {
    await renderWith();
    await userEvent.selectOptions(screen.getByTestId("library-path-0"), "__custom__");
    await userEvent.type(screen.getByPlaceholderText("/media/movies"), "/elsewhere");
    await userEvent.click(screen.getByRole("button", { name: "Choose from the list" }));
    expect(screen.getByTestId("library-path-0")).toHaveValue("");
    expect(screen.queryByPlaceholderText("/media/movies")).not.toBeInTheDocument();
  });
});

