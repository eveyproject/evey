import { describe, it, expect } from "vitest";
import { audioDecoderFailureCodec, diagnoseNativePlayerError, playMethodName, containerParseFailure, videoDecoderFailure } from "./playerErrorDiag";

// The message expo-video builds from an ExoPlayer PlaybackException: its own
// message (renderer, format, format_supported) then its first cause's.
const VIDEO =
  "A playback exception has occurred: MediaCodecVideoRenderer error, index=0, " +
  "format=Format(1, null, video/mp4, video/avc, avc1.640033, 35117824, und, [3840, 2160, 60.0, ColorInfo(BT709, Limited range, SDR SMPTE 170M, false, 8bit Luma, 8bit Chroma)], [-1, -1]), " +
  "format_supported=NO_EXCEEDS_CAPABILITIES Decoder init failed: c2.vendor.avc.decoder, Format(1, null, video/mp4, video/avc, avc1.640033, 35117824, und, [3840, 2160, 60.0, null], [-1, -1])";

describe("diagnoseNativePlayerError", () => {
  it("takes a video decoder failure apart", () => {
    expect(diagnoseNativePlayerError(VIDEO, "direct_play")).toEqual({
      renderer: "video",
      formatSupported: "NO_EXCEEDS_CAPABILITIES",
      decoder: "c2.vendor.avc.decoder",
      mime: "video/avc",
      codecs: "avc1.640033",
      width: 3840,
      height: 2160,
      fps: 60,
      bitrateKbps: 35117,
      playMethod: "direct_play",
      errorCode: "",
      causes: ["Decoder init failed: c2.vendor.avc.decoder, Format(1, null, video/mp4, video/avc, avc1.640033, 35117824, und, [3840, 2160, 60.0, null], [-1, -1])"],
    });
  });

  it("names an audio renderer and keeps what the format says", () => {
    const msg =
      "A playback exception has occurred: MediaCodecAudioRenderer error, index=1, " +
      "format=Format(2, null, null, audio/ac3, null, 640000, en, [-1, -1, -1.0, null], [6, 48000]), format_supported=NO_UNSUPPORTED_TYPE ";
    const d = diagnoseNativePlayerError(msg, "transcode");
    expect(d.renderer).toBe("audio");
    expect(d.formatSupported).toBe("NO_UNSUPPORTED_TYPE");
    expect(d.mime).toBe("audio/ac3");
    expect(d.codecs).toBe("");
    expect(d.width).toBe(0);
    expect(d.fps).toBe(0);
    expect(d.bitrateKbps).toBe(640);
    expect(d.causes).toEqual([]);
  });

  it("keeps a source error whole as its cause and reads an error code", () => {
    const msg = "A playback exception has occurred: Source error ERROR_CODE_IO_BAD_HTTP_STATUS Response code: 404";
    const d = diagnoseNativePlayerError(msg, "transcode");
    expect(d.renderer).toBe("");
    expect(d.errorCode).toBe("ERROR_CODE_IO_BAD_HTTP_STATUS");
    expect(d.causes).toEqual(["Source error ERROR_CODE_IO_BAD_HTTP_STATUS Response code: 404"]);
  });

  it("never throws on a message of another shape", () => {
    for (const msg of ["", "boom", "format=Format(", "MediaCodecVideoRenderer error, format=Format(1, null"]) {
      const d = diagnoseNativePlayerError(msg, "");
      expect(d.renderer === "" || d.renderer === "video").toBe(true);
      expect(Number.isFinite(d.width)).toBe(true);
    }
  });
});

// The message expo-video handed JS when a phone opened the DTS track of a
// film it played directly.
const DTS_FAILURE =
  "A playback exception has occurred: MediaCodecAudioRenderer error, index=2, format=Format(2, DTS 1509 Kbps, video/x-matroska, audio/vnd.dts, null, -1, en, [-1, -1, -1.0, null], [6, 48000]), format_supported=NO_UNSUPPORTED_TYPE Decoder init failed: [-49999], Format(2, DTS 1509 Kbps, video/x-matroska, audio/vnd.dts, null, -1, en, [-1, -1, -1.0, null], [6, 48000])";

describe("audioDecoderFailureCodec", () => {
  it("names the codec of an audio track the player could not decode", () => {
    expect(audioDecoderFailureCodec(DTS_FAILURE)).toBe("dts");
  });

  it("names the Dolby and lossless codecs by the server's names", () => {
    const of = (mime: string) =>
      audioDecoderFailureCodec(`A playback exception has occurred: MediaCodecAudioRenderer error, index=1, format=Format(1, null, video/x-matroska, ${mime}, null, -1, fr, [-1, -1, -1.0, null], [6, 48000]), format_supported=YES Decoder init failed`);
    expect(of("audio/true-hd")).toBe("truehd");
    expect(of("audio/eac3-joc")).toBe("eac3");
    expect(of("audio/ac3")).toBe("ac3");
    expect(of("audio/vnd.dts.hd")).toBe("dts");
  });

  it("ignores a video decoder failure, a source error and an unknown mime", () => {
    expect(audioDecoderFailureCodec(DTS_FAILURE.replace("MediaCodecAudioRenderer", "MediaCodecVideoRenderer"))).toBeNull();
    expect(audioDecoderFailureCodec("A playback exception has occurred: Source error ERROR_CODE_IO_BAD_HTTP_STATUS Response code: 410")).toBeNull();
    expect(audioDecoderFailureCodec(DTS_FAILURE.replaceAll("audio/vnd.dts", "audio/x-unknown"))).toBeNull();
    expect(audioDecoderFailureCodec("")).toBeNull();
  });
});

describe("playMethodName", () => {
  it("names how the stream was played", () => {
    expect(playMethodName("PLAY_METHOD_DIRECT_PLAY")).toBe("direct_play");
    expect(playMethodName("PLAY_METHOD_DIRECT_STREAM")).toBe("direct_stream");
    expect(playMethodName("PLAY_METHOD_TRANSCODE")).toBe("transcode");
    expect(playMethodName(undefined)).toBe("");
    expect(playMethodName("PLAY_METHOD_TRANSCODE", true)).toBe("offline");
  });
});

describe("containerParseFailure", () => {
  it("holds for ExoPlayer refusing a Matroska file a few stray bytes broke", () => {
    expect(
      containerParseFailure(
        "A playback exception has occurred: Source error Invalid integer size: 30 {contentIsMalformed=true, dataType=1}",
      ),
    ).toBe(true);
    expect(containerParseFailure("Source error ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED")).toBe(true);
  });

  it("does not hold for a manifest the player could not parse, nor any other failure", () => {
    expect(containerParseFailure("Source error Input does not start with the #EXTM3U header. {contentIsMalformed=true, dataType=4}")).toBe(false);
    expect(containerParseFailure("Source error Response code: 410")).toBe(false);
    expect(containerParseFailure("")).toBe(false);
  });
});

describe("videoDecoderFailure", () => {
  it("is true for a video renderer error and for a Dolby Vision decoder named alone", () => {
    expect(videoDecoderFailure(VIDEO)).toBe(true);
    expect(videoDecoderFailure("A playback exception has occurred: Decoder failed: c2.amlogic.dolby-vision.dvhe.decoder")).toBe(true);
  });

  it("is false for an audio failure, a source error and an empty message", () => {
    expect(videoDecoderFailure(DTS_FAILURE)).toBe(false);
    expect(videoDecoderFailure("A playback exception has occurred: Source error ERROR_CODE_IO_BAD_HTTP_STATUS Response code: 410")).toBe(false);
    expect(videoDecoderFailure("")).toBe(false);
  });
});
