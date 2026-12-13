// expo-video reaches for the native module registry at import, which a test
// does not have; every screen that transitively renders a PluginSlot (and so
// the background video of a native surface) resolves here instead. Plays
// nothing: the video itself is covered by SduiVideo.test.tsx, whose richer
// per-file vi.mock takes precedence over this alias, like the player's.
import React from "react";

export function createVideoPlayer() {
  return { loop: false, muted: false, play() {}, pause() {}, release() {} };
}

export function useVideoPlayer() {
  return createVideoPlayer();
}

export class VideoView extends React.Component {
  render() {
    return null;
  }
}
