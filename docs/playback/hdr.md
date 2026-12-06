# HDR and Dolby Vision

**In short:**

- **HDR** is a picture with brighter highlights and richer colours than the
  usual picture (called **SDR**). Dolby Vision is one kind of HDR. HDR needs
  a screen that can show it.
- On an HDR screen with the Android or Android TV app (and a device that
  decodes HEVC), you get the original HDR picture, as long as nothing else
  forces a conversion.
- On any screen that is not HDR, the server converts the picture to SDR. That
  is on purpose: HDR shown on an SDR screen looks grey and washed out. A web
  browser on an SDR display gets SDR; one that reports an HDR display and
  decodes HEVC keeps HDR10 and HLG.
- Dolby Vision reaches a screen that declares it, through the Android TV or
  Android phone app.
  Every other HDR screen gets the HDR10 picture the title carries underneath,
  when it carries one. See [Dolby Vision](#dolby-vision).
- Converting HDR to SDR is the heaviest work the processor can do. A
  graphics card helps: see
  [Hardware acceleration](../administration/hardware-acceleration.md).

The rest of this page explains each case: the original picture, a re-encode
that keeps the HDR, or an SDR conversion. The general rules of playback are
in [How playback is decided](how-playback-is-decided.md).

## What you will see, by device

| Your screen | What arrives |
| --- | --- |
| An HDR screen on Android TV or an Android phone, with an HEVC decoder | The HDR10 or HLG original, untouched, unless something else (bitrate, resolution, a burned-in subtitle) forces a re-encode. |
| A browser | An SDR conversion on an SDR display. When the browser reports an HDR display (`dynamic-range: high`) and decodes HEVC, HDR10 and HLG are kept. For a Dolby Vision title, see [Dolby Vision](#dolby-vision). |
| A cast receiver | What the receiver reported about its own screen: see [Casting](casting.md). |
| An SDR screen, anywhere | An SDR conversion. |

Showing HDR on an SDR screen without conversion gives washed-out, grey
colours, so the server never sends it. The Android apps probe the display at
each playback start, not once at install: plugging an HDR television into a
box takes effect at the next title, track switch or quality change.

## When the original is kept

The HDR10 or HLG video is sent as it is when the player reports that its
screen displays HDR and it decodes the codec, and no other reason (bitrate,
resolution, container) requires a re-encode.

## When the video must be re-encoded anyway

A bitrate limit, a resolution limit or a subtitle to burn in can force a
re-encode of an HDR source. The HDR is then kept if all of these hold:

- the player reports an HDR screen and decodes HEVC;
- the server has a graphics card that proved, during its measurement, that it
  encodes HEVC 10-bit with HDR;
- that card is available for this stream.

The result is HEVC 10-bit with the source's HDR signalling (BT.2020 colour,
PQ or HLG transfer) carried over. HDR10+ dynamic metadata is not carried: an
HDR10+ title plays as HDR10 on this path.

When one of the conditions fails, the processor or the card tone-maps the
picture to SDR before encoding it. Stream info then lists **HDR converted to
SDR (tone-mapping)**.

If the original could have been sent but the server cannot serve it as a copy
yet (its seek index is still being built, for example), the video is re-encoded
with the HDR kept on such a card, and Stream info shows **Copy unavailable, HDR
kept through the re-encode**.

## When the screen is SDR

A player that does not report an HDR screen receives a tone-mapped SDR
picture. Tone mapping runs on the graphics card when it has proved it can
(VAAPI with OpenCL, for example), otherwise on the processor: with a
SIMD-optimised filter (AVX2) when the ffmpeg build provides it, with a
portable filter chain otherwise.

!!! note
    On the processor, tone mapping is the most expensive transcode there is.
    The server measures a separate, usually lower, resolution ceiling for HDR,
    so an HDR title may be converted at a lower resolution than an SDR one on
    the same machine. See [Transcoding](transcoding.md#the-server-measures-itself).

## Dolby Vision

A player says two separate things about its screen: whether it displays HDR,
and whether it displays Dolby Vision. Evey never infers the second from the
first: sending Dolby Vision to a screen that only handles HDR10 gives wrong
colours. Today the Android TV and Android phone apps declare Dolby Vision,
from what the screen reports; a browser and a cast receiver declare HDR
alone.

What is served depends on the profile of the track:

| Dolby Vision profile | Screen that declares Dolby Vision | Other HDR screen | SDR screen |
| --- | --- | --- | --- |
| **8.1** (HDR10-compatible base layer) | Kept as it is, and announced as Dolby Vision. | Treated as HDR10: the rules above apply, the original can be kept. | Tone-mapped to SDR. |
| **7** (UHD Blu-ray, two layers) | Copied as profile 8.1: the enhancement layer is dropped, the Dolby Vision metadata of every picture is kept. Stream info: **Converted to profile 8.1, not re-encoded**. | Its HDR10 base layer is copied alone. Stream info: **HDR10 base layer served alone, not re-encoded**. | Tone-mapped to SDR. |
| **5** (no HDR10 base layer) | Tone-mapped to SDR. | Tone-mapped to SDR. | Tone-mapped to SDR. |

A profile 7 track is copied from a Matroska file whose seek index is known.
From an MP4 file, or while the index is still being built, its base layer is
re-encoded instead: as HEVC 10-bit with HDR kept where the server has such an
encoder (Stream info: **Dolby Vision base layer re-encoded (HDR kept)**),
tone-mapped to SDR otherwise.

HDR10+ metadata, when the title carries it, sits in the base layer and goes
through each of these copies untouched.

If the device fails to decode the profile 8.1 stream, the app asks for the
title again once, without declaring Dolby Vision, and plays the HDR10 base
layer.

## Checking what happened

**Stream info** shows the video decision and, among the reasons, the tone
mapping or the HDR kept. Every route that tone-maps reports it there, with one
exception: when the graphics card is full at the moment a stream starts, the
stream moves to the processor after Stream info was computed. **Admin → Now
Playing** shows the backend actually used.

<!-- sources
decision: internal/app/transcoding/decision.go - evaluateVideo (hdr_tonemapping_needed, dovi_profile81_copy, dovi_base_layer_copy, dovi_base_layer, DoViBaseLayerServable, doViBaseLayerIsHDR10)
profile 7 copy and its fallback: internal/app/transcoding/playback_plan_resolver.go - settleDoViBaseLayer, matroskaSource ; internal/adapters/driven/mkvgo/ondemand.go - buildPlan (DolbyVisionToProfile81, DolbyVisionToBaseLayer) ; internal/adapters/driving/http/transcode_ondemand.go - planDolbyVision, stampOfPlan ; tests: internal/app/transcoding/playback_plan_resolver_dovi_test.go
dolby vision announced: internal/app/transcoding/manifest_generator.go (CopySupplementalCodecs) ; internal/adapters/driving/http/transcode_ondemand.go - buildHybridMaster
who declares Dolby Vision: frontend/packages/media-caps/src/displayHdr.ts - displaySupportsDolbyVision ; frontend/packages/client/src/native/displayHdr.ts - probeDisplayDolbyVision ; frontend/apps/tv/src/hooks/usePlaySession.ts, frontend/apps/mobile/src/hooks/usePlaySession.ts (probeDolbyVision) ; frontend/packages/client/src/native/deviceCodecs.ts - getDeviceDolbyVisionSupport ; internal/adapters/driving/http/client_capabilities.go - dvQuerySupported
retry without Dolby Vision: frontend/packages/client/src/native/playSession.ts - refuseDolbyVision ; frontend/packages/client/src/native/playerErrorDiag.ts - videoDecoderFailure ; frontend/apps/tv/app/(auth)/player/[id].tsx, frontend/apps/mobile/app/(auth)/player/[id].tsx (native_dolby_vision_refused)
re-encode with HDR kept, copy unavailable: internal/app/transcoding/playback_plan_resolver.go - Decide (hdr_copy_unavailable) ; internal/app/transcoding/resolver_route.go - naturalRoute, passthroughWanted, hwTonemapWanted
hdr signalling carried: internal/adapters/driven/ffmpeg/hls_args_hw.go - hwHDRPassthroughArgs (no HDR10+ metadata)
dovi copy rule: internal/app/transcoding/copy_eligibility.go (dovi_profile, DoViBLCompat)
who declares an HDR screen: frontend/packages/client/src/native/displayHdr.ts - probeDisplayHdr ; frontend/packages/client/src/native/playSession.ts (supportsHdr) ; frontend/apps/web/src/cast-receiver/receiverLogic.ts (hdr=1) ; frontend/packages/client/src/web/codec.ts - canDisplayHdr (dynamic-range: high)
tonemapx, software HDR ceiling: internal/adapters/driven/ffmpeg/tonemapx.go ; internal/pkg/hdr/hdr.go ; docs/adr/0017-software-hdr-tonemap-delivery-resolution.md
tests: internal/app/transcoding/route_golden_test.go ; internal/app/transcoding/route_tonemap_report_test.go
labels: i18n player.streamInfo.reason.* ; player.streamInfo.doviProfile81Copy, doviBaseLayerCopy ; admin.nowPlaying
plain opening: rules below ; tone mapping cost: internal/app/transcoding/calibration_service.go (separate HDR ceiling)
-->
