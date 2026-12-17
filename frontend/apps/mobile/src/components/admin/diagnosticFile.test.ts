import { describe, it, expect, vi, beforeEach } from "vitest";

const fs = vi.hoisted(() => ({ pick: vi.fn(), createFile: vi.fn(), write: vi.fn() }));
vi.mock("expo-file-system", () => ({ Directory: { pickDirectoryAsync: fs.pick } }));

import { saveDiagnosticFile } from "./diagnosticFile";

beforeEach(() => {
  fs.write.mockReset();
  fs.createFile.mockReset().mockReturnValue({ write: fs.write });
  fs.pick.mockReset().mockResolvedValue({ createFile: fs.createFile });
});

describe("saveDiagnosticFile", () => {
  it("writes the text as a JSON file in the chosen folder", async () => {
    await expect(saveDiagnosticFile("d.json", "{}")).resolves.toBe(true);
    expect(fs.createFile).toHaveBeenCalledWith("d.json", "application/json");
    expect(fs.write).toHaveBeenCalledWith("{}");
  });

  it("writes nothing when the picker is closed", async () => {
    fs.pick.mockRejectedValueOnce(new Error("The file picker was cancelled by the user"));
    await expect(saveDiagnosticFile("d.json", "{}")).resolves.toBe(false);
    expect(fs.createFile).not.toHaveBeenCalled();
  });

  it("reports a folder that refuses the file", async () => {
    fs.pick.mockRejectedValueOnce(new Error("permission denied"));
    await expect(saveDiagnosticFile("d.json", "{}")).rejects.toThrow("permission denied");
  });
});
