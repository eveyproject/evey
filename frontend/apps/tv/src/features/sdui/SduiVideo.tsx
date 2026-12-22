import { useCallback, useEffect, useRef, useState } from "react";
import { Dimensions, StyleSheet, View, type StyleProp, type ViewStyle, type ViewInstance } from "react-native";
import { Image } from "expo-image";
import { useFocusEffect } from "expo-router";
import { createVideoPlayer, VideoView, type VideoPlayer } from "expo-video";
import { registerSduiVideo, useSduiVideosHeld } from "@evey/client";
import type { SduiVideoProps } from "@evey/client/native/SduiView";

// The background video of a native surface: a short muted loop of the
// plugin, without controls and without focus.
//
// It holds a decoder only while it can be seen: its screen is the one in
// front, the surface is inside the window, and no playback holds the gate
// (packages/client/src/sdui/videoGate.ts). Otherwise the poster stands in
// its place and nothing is fetched. The file is cached on the device, so a
// document that refreshes with the same video downloads nothing.

/** How often an off-screen surface checks whether it scrolled into view. */
const VISIBILITY_POLL_MS = 750;

// Whether the view intersects the window. A surface below the fold of a
// long home screen must not fetch its video until it is scrolled to.
function useOnScreen(active: boolean) {
  const ref = useRef<ViewInstance>(null);
  const [onScreen, setOnScreen] = useState(false);
  const measure = useCallback(() => {
    ref.current?.measureInWindow((x, y, width, height) => {
      const win = Dimensions.get("window");
      setOnScreen(width > 0 && height > 0 && y < win.height && y + height > 0 && x < win.width && x + width > 0);
    });
  }, []);
  useEffect(() => {
    if (!active) {
      setOnScreen(false);
      return;
    }
    measure();
    const timer = setInterval(measure, VISIBILITY_POLL_MS);
    return () => clearInterval(timer);
  }, [active, measure]);
  return { ref, onScreen, measure };
}

function Loop({ source, alt, style }: Pick<SduiVideoProps, "source" | "alt" | "style">) {
  const [player, setPlayer] = useState<VideoPlayer | null>(null);
  const { uri, headers } = source;
  const auth = headers?.Authorization;
  useEffect(() => {
    const created = createVideoPlayer({ uri, headers: auth ? { Authorization: auth } : undefined, useCaching: true });
    created.loop = true;
    created.muted = true;
    created.play();
    setPlayer(created);
    // The decoder is given back once, by whichever comes first: a playback
    // that holds the gate, or this view going away.
    let released = false;
    const release = () => {
      if (released) return;
      released = true;
      try {
        created.release();
      } catch {
        // Already gone.
      }
    };
    const unregister = registerSduiVideo(release);
    return () => {
      unregister();
      release();
      setPlayer(null);
    };
  }, [uri, auth]);
  if (!player) return null;
  return (
    <VideoView
      testID="sdui-video-player"
      player={player}
      style={style}
      nativeControls={false}
      contentFit="cover"
      // A texture clips to the rounded frame and lets the layers draw over it.
      surfaceType="textureView"
      allowsPictureInPicture={false}
      focusable={false}
      accessibilityLabel={alt}
    />
  );
}

export function SduiVideo({ source, poster, alt, style }: SduiVideoProps) {
  const held = useSduiVideosHeld();
  const [focused, setFocused] = useState(false);
  useFocusEffect(
    useCallback(() => {
      setFocused(true);
      return () => setFocused(false);
    }, []),
  );
  const { ref, onScreen, measure } = useOnScreen(focused && !held);
  const playing = focused && !held && onScreen;
  return (
    <View ref={ref} onLayout={measure} style={style as StyleProp<ViewStyle>} collapsable={false}>
      {poster && <Image testID="sdui-video-poster" source={poster} style={StyleSheet.absoluteFill} contentFit="cover" cachePolicy="disk" accessibilityLabel={alt} />}
      {/* One loop per file and token: when either changes the loop is taken
          away whole and a new one put in its place. A view handed another
          player after its own was let go makes the renderer read the old
          one, which can no longer be read. */}
      {playing && <Loop key={`${source.uri}\n${source.headers?.Authorization ?? ""}`} source={source} alt={alt} style={StyleSheet.absoluteFill} />}
    </View>
  );
}
