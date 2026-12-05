import { describe, it, expect } from "vitest";
import { displaySupportsDolbyVision, displaySupportsHdr } from "./displayHdr";

describe("displaySupportsHdr", () => {
  it("declares HDR for an HDR10 / HLG / HDR10+ panel", () => {
    expect(displaySupportsHdr(["hdr10"])).toBe(true);
    expect(displaySupportsHdr(["hlg"])).toBe(true);
    expect(displaySupportsHdr(["hdr10plus"])).toBe(true);
    expect(displaySupportsHdr(["hdr10", "hlg", "dovi"])).toBe(true);
  });

  // The server reads the flag as "HDR10-capable". Declaring from DoVi alone
  // would claim a capability nothing evidenced.
  it("refuses to declare HDR from Dolby Vision alone", () => {
    expect(displaySupportsHdr(["dovi"])).toBe(false);
  });

  // The Android TV box of the living room, driving an old SDR panel: supportedHdrTypes=[]
  // on every mode. The tone-map must stay.
  it("treats an SDR panel and a missing probe the same way", () => {
    expect(displaySupportsHdr([])).toBe(false);
    expect(displaySupportsHdr(null)).toBe(false);
    expect(displaySupportsHdr(undefined)).toBe(false);
  });

  it("is case-insensitive on the platform's spelling", () => {
    expect(displaySupportsHdr(["HDR10"])).toBe(true);
  });

  it("ignores a type it does not know", () => {
    expect(displaySupportsHdr(["hdr-vivid"])).toBe(false);
  });
});

describe("displaySupportsDolbyVision", () => {
  it("declares Dolby Vision for a panel that lists it beside an HDR10 family format", () => {
    expect(displaySupportsDolbyVision(["dovi", "hdr10", "hlg", "hdr10plus"])).toBe(true);
    expect(displaySupportsDolbyVision(["HDR10", "DOVI"])).toBe(true);
  });

  // The stream served is profile 8.1 over an HDR10 base layer: the declaration
  // rides beside hdr=1, never without it.
  it("declares nothing from Dolby Vision alone, an HDR10-only panel or no answer", () => {
    expect(displaySupportsDolbyVision(["dovi"])).toBe(false);
    expect(displaySupportsDolbyVision(["hdr10", "hlg"])).toBe(false);
    expect(displaySupportsDolbyVision([])).toBe(false);
    expect(displaySupportsDolbyVision(null)).toBe(false);
    expect(displaySupportsDolbyVision(undefined)).toBe(false);
  });
});
