// Which HDR formats the attached DISPLAY renders, and what to declare from it.
//
// Third member of the same family as the audio half of this package: the codec
// declaration asks the SINK, not the decoder (declarableAudioCodecs), the
// channel ceiling asks the OUTPUT, not the decoder (resolveMaxOutputChannels),
// and HDR asks the PANEL, not the decoder. A box whose HEVC decoder eats Main10
// all day still needs the server's tone-map when the screen behind the HDMI
// cable is SDR.

/** evey names for Display.HdrCapabilities types (Android). */
export type DisplayHdrType = "hdr10" | "hlg" | "hdr10plus" | "dovi";

// The server reads `hdr=1` as "HDR10-capable panel": it is what lets an HDR10
// picture through untouched. So a display that reports Dolby Vision ALONE must
// not set it: we would be claiming an HDR10 capability nothing has evidenced.
// Dolby Vision is declared apart, beside it (displaySupportsDolbyVision).
const HDR10_FAMILY: readonly string[] = ["hdr10", "hlg", "hdr10plus"];

/**
 * Whether to declare `?hdr=1` for this display. No evidence (empty list, null,
 * probe absent) means NO: a PQ source re-encoded without tone-mapping renders
 * washed out, so guessing HDR is the expensive mistake and guessing SDR only
 * costs an encode the server was already doing.
 */
export function displaySupportsHdr(types: readonly string[] | null | undefined): boolean {
  if (!types) return false;
  return types.some((t) => HDR10_FAMILY.includes(t.toLowerCase()));
}

/**
 * Whether to declare `?dv=1` beside `?hdr=1`: the display lists Dolby Vision
 * AND an HDR10 family format. The server then serves a dual-layer profile 7
 * track converted to profile 8.1, whose base layer is the HDR10 picture, so a
 * display that lists Dolby Vision alone claims nothing here either.
 *
 * The list is the display's, not the decoder's: a device with no Dolby Vision
 * decoder plays the same stream as HDR10 (the player falls back to its HEVC
 * decoder on the base layer), and a decoder that fails makes the app drop the
 * declaration for the title.
 */
export function displaySupportsDolbyVision(types: readonly string[] | null | undefined): boolean {
  if (!types || !displaySupportsHdr(types)) return false;
  return types.some((t) => t.toLowerCase() === "dovi");
}
