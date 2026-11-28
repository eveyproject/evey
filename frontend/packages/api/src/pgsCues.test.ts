import { describe, expect, it } from "vitest";
import { findActivePGSCue, isPGSBlob, parsePGSBlob, pgsCueDataURI, type PGSCue } from "./pgsCues";

const MAGIC = "EVEYPGS1";

function blob(header: object, images: Uint8Array[]): Uint8Array {
  const hj = new TextEncoder().encode(JSON.stringify(header));
  const total = MAGIC.length + 4 + hj.length + images.reduce((n, i) => n + i.length, 0);
  const out = new Uint8Array(total);
  for (let i = 0; i < MAGIC.length; i++) out[i] = MAGIC.charCodeAt(i);
  new DataView(out.buffer).setUint32(MAGIC.length, hj.length, false);
  out.set(hj, MAGIC.length + 4);
  let off = MAGIC.length + 4 + hj.length;
  for (const im of images) {
    out.set(im, off);
    off += im.length;
  }
  return out;
}

const IMGS = [new Uint8Array([1, 2, 3]), new Uint8Array([4, 5, 6, 7])];
const HEADER = {
  screenW: 1920,
  screenH: 1080,
  cues: [
    { s: 0, e: 1000, x: 10, y: 900, w: 800, h: 60, o: 0, l: 3 },
    { s: 2000, e: 3000, x: 20, y: 100, w: 400, h: 40, o: 3, l: 4, f: true },
  ],
};

describe("parsePGSBlob", () => {
  it("returns the cues and their images at the right offsets", () => {
    const t = parsePGSBlob(blob(HEADER, IMGS));
    expect(t.cues).toHaveLength(2);
    expect(Array.from(t.cues[0].png)).toEqual([1, 2, 3]);
    expect(Array.from(t.cues[1].png)).toEqual([4, 5, 6, 7]);
  });

  // The subtitle plane is NOT the video resolution: every 2160p disc measured
  // carries a 1920x1080 plane. Scaling by the video would shift and resize
  // every cue by a factor of two.
  it("carries the subtitle plane, not the video one", () => {
    const t = parsePGSBlob(blob(HEADER, IMGS));
    expect([t.screenW, t.screenH]).toEqual([1920, 1080]);
  });

  // A "forced" track commonly mixes forced and normal cues in the same track,
  // so the flag is per cue.
  it("keeps the forced flag per cue", () => {
    const t = parsePGSBlob(blob(HEADER, IMGS));
    expect(t.cues[0].forced).toBe(false);
    expect(t.cues[1].forced).toBe(true);
  });

  it("accepts an empty track - a forced track may have no cue at all", () => {
    const t = parsePGSBlob(blob({ screenW: 1920, screenH: 1080, cues: [] }, []));
    expect(t.cues).toHaveLength(0);
    expect(t.screenW).toBe(1920);
  });

  // Refuse rather than guess: an offset outside the body would index whatever
  // follows, and so draw someone else's pixels.
  it("rejects a truncated blob, a foreign one, or one whose cue overflows", () => {
    expect(() => parsePGSBlob(new Uint8Array([1, 2, 3]))).toThrow();
    expect(() => parsePGSBlob(new TextEncoder().encode("WEBVTT\n\n"))).toThrow();
    const bad = blob({ screenW: 1, screenH: 1, cues: [{ s: 0, e: 1, x: 0, y: 0, w: 1, h: 1, o: 0, l: 9999 }] }, IMGS);
    expect(() => parsePGSBlob(bad)).toThrow();
  });
});

describe("isPGSBlob", () => {
  it("tells the blob from WebVTT, which is the player's rendering choice", () => {
    expect(isPGSBlob(blob(HEADER, IMGS))).toBe(true);
    expect(isPGSBlob(new TextEncoder().encode("WEBVTT\n\n00:00.000 --> 00:01.000\nhello\n"))).toBe(false);
    expect(isPGSBlob(new Uint8Array([]))).toBe(false);
  });
});

describe("findActivePGSCue", () => {
  const cues: PGSCue[] = [
    { startMs: 0, endMs: 1000, x: 0, y: 0, w: 1, h: 1, forced: false, png: new Uint8Array() },
    { startMs: 2000, endMs: 3000, x: 0, y: 0, w: 1, h: 1, forced: false, png: new Uint8Array() },
  ];

  it("finds the active cue and returns -1 in the gaps", () => {
    expect(findActivePGSCue(cues, 500)).toBe(0);
    expect(findActivePGSCue(cues, 2500)).toBe(1);
    expect(findActivePGSCue(cues, 1500)).toBe(-1);
    expect(findActivePGSCue(cues, 9999)).toBe(-1);
  });

  // The hint speeds up forward playback; a backwards seek must still find the
  // right cue, otherwise the subtitle stays stuck after a rewind.
  it("finds the right cue after a backwards seek despite the hint", () => {
    expect(findActivePGSCue(cues, 500, 1)).toBe(0);
  });

  it("returns -1 with no cue", () => {
    expect(findActivePGSCue([], 0)).toBe(-1);
  });
});

describe("pgsCueDataURI", () => {
  // Hand-written encoder because btoa is not reliable in React Native and
  // there is no Buffer anywhere. The three remainders modulo 3 are the trap.
  it("encodes to base64, padding included", () => {
    const uri = (bytes: number[]) =>
      pgsCueDataURI({ startMs: 0, endMs: 1, x: 0, y: 0, w: 1, h: 1, forced: false, png: new Uint8Array(bytes) });
    expect(uri([77, 97, 110])).toBe("data:image/png;base64,TWFu");
    expect(uri([77, 97])).toBe("data:image/png;base64,TWE=");
    expect(uri([77])).toBe("data:image/png;base64,TQ==");
    expect(uri([])).toBe("data:image/png;base64,");
  });
});
