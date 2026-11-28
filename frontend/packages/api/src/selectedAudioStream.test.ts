import { describe, expect, it } from "vitest";
import { pickAudioStream } from "./selectedAudioStream";

// A real production release: the FIRST audio track is an English TrueHD Atmos
// 7.1, and the French tracks come after. This is exactly the shape that made
// the panel lie.
const STREAMS = [
  { type: "MEDIA_STREAM_TYPE_VIDEO", index: 0, codec: "hevc" },
  { type: "MEDIA_STREAM_TYPE_AUDIO", index: 1, codec: "truehd", language: "eng" },
  { type: "MEDIA_STREAM_TYPE_AUDIO", index: 2, codec: "ac3", language: "fre" },
  { type: "MEDIA_STREAM_TYPE_AUDIO", index: 3, codec: "ac3", language: "fre" },
  { type: "MEDIA_STREAM_TYPE_SUBTITLE", index: 5, codec: "hdmv_pgs_subtitle" },
];

describe("pickAudioStream", () => {
  it("finds the track by its ABSOLUTE index (mobile / TV)", () => {
    expect(pickAudioStream(STREAMS, { absolute: 3 })?.codec).toBe("ac3");
    expect(pickAudioStream(STREAMS, { absolute: 3 })?.index).toBe(3);
  });

  it("finds the track by its ordinal RELATIVE to audio tracks (web)", () => {
    // relative 0 = TrueHD, 1 = first AC3, 2 = second AC3
    expect(pickAudioStream(STREAMS, { relative: 2 })?.index).toBe(3);
  });

  // The bug: the panel always showed the first audio track of the file.
  it("does NOT return the first track when another one is selected", () => {
    expect(pickAudioStream(STREAMS, { absolute: 2 })?.index).not.toBe(1);
    expect(pickAudioStream(STREAMS, { relative: 1 })?.index).not.toBe(1);
  });

  it("ignores video and subtitle tracks in the relative count", () => {
    // If video counted, relative 0 would return it.
    expect(pickAudioStream(STREAMS, { relative: 0 })?.type).toBe("MEDIA_STREAM_TYPE_AUDIO");
  });

  it("falls back to the first audio track when nothing is selected", () => {
    expect(pickAudioStream(STREAMS, {})?.index).toBe(1);
  });

  it("falls back to the first audio track when the selection matches nothing", () => {
    expect(pickAudioStream(STREAMS, { absolute: 99 })?.index).toBe(1);
    expect(pickAudioStream(STREAMS, { relative: 99 })?.index).toBe(1);
  });

  it("returns nothing when the media has no audio track", () => {
    expect(pickAudioStream([{ type: "MEDIA_STREAM_TYPE_VIDEO", index: 0 }], { absolute: 1 })).toBeUndefined();
    expect(pickAudioStream(undefined, { absolute: 1 })).toBeUndefined();
  });
});
