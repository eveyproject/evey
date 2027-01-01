import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { View, Text, ActivityIndicator, StyleSheet, useWindowDimensions, useTVEventHandler, BackHandler } from "react-native";
import { useLocalSearchParams, router } from "expo-router";
import { VideoView } from "expo-video";
import type { VideoPlayer } from "expo-video";
import { useSourcedVideoPlayer } from "@evey/client/native/useSourcedVideoPlayer";
import { playerBufferOptions } from "@evey/client/native/playerBufferOptions";
import { getDeviceProfile } from "@evey/media-caps";
import { useTranslation } from "react-i18next";
import { formatTime } from "@evey/api";
import type { V1StreamInfo } from "@evey/api";
import { useTheme } from "../../src/providers/ThemeProvider";
import { useServerUrl } from "../../src/hooks/useServerUrl";
import { buildStreamUrl } from "../../src/hooks/usePlaySession";
import { useSyncplay } from "../../src/hooks/useSyncplay";
import { readGuestSession, clearGuestSession } from "../../src/lib/guestSession";
import { FONT_SIZE } from "@evey/theme";

const CONTROLS_VISIBLE_MS = 5000;

// The guest player: a viewer with no account, let in by a room code typed on
// the screen the login offers. It plays the room's media with the guest's
// stream token and follows the host through the room socket.
//
// It is bare on purpose. The token opens one media and nothing else, so there
// is no menu, no track choice, no next episode: the stream is the server's
// transcode (the playback decision needs an account), and nothing here is
// focusable - OK and play/pause toggle the picture, Back leaves the room.
export default function GuestWatch() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const mediaId = id ?? "";
  const theme = useTheme();
  const { t } = useTranslation();
  const serverUrl = useServerUrl();
  const { width, height } = useWindowDimensions();
  const guest = useMemo(() => readGuestSession(mediaId), [mediaId]);

  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [isPlaying, setIsPlaying] = useState(false);
  const [isBuffering, setIsBuffering] = useState(true);
  const [failed, setFailed] = useState(false);
  const [showControls, setShowControls] = useState(true);

  const videoSource = useMemo(() => {
    if (!guest || !serverUrl) return null;
    const streamInfo = { playMethod: "PLAY_METHOD_TRANSCODE" } as V1StreamInfo;
    // The token rides the URL and the header: the playlist request reads the
    // first, every segment request the second.
    return {
      uri: buildStreamUrl(serverUrl, mediaId, streamInfo, guest.token),
      contentType: "hls" as const,
      headers: { Authorization: `Bearer ${guest.token}` },
    };
  }, [guest, serverUrl, mediaId]);

  // No guest session or server yet means no native player: see
  // useSourcedVideoPlayer for why a sourceless one is unsafe.
  const player = useSourcedVideoPlayer(videoSource, (p) => {
    p.timeUpdateEventInterval = 0.5;
    const buffer = playerBufferOptions(getDeviceProfile());
    if (buffer) p.bufferOptions = { ...p.bufferOptions, ...buffer };
    p.play();
  });
  const playerRef = useRef<VideoPlayer | null>(player);
  useEffect(() => { playerRef.current = player; }, [player]);
  // A room message may land while the native player is being released: a
  // released player throws on any touch, and that must not take the screen down.
  const withPlayer = useCallback(<T,>(fn: (p: VideoPlayer) => T): T | undefined => {
    const p = playerRef.current;
    if (!p) return undefined;
    try {
      return fn(p);
    } catch {
      return undefined;
    }
  }, []);

  const syncplay = useSyncplay({
    guestToken: guest?.token,
    getLocalPositionMs: () => withPlayer((p) => p.currentTime * 1000) ?? 0,
    onPlay: (posMs, shouldSeek) => {
      withPlayer((p) => {
        if (shouldSeek) p.currentTime = posMs / 1000;
        p.play();
      });
    },
    onPause: (posMs, shouldSeek) => {
      withPlayer((p) => {
        if (shouldSeek) p.currentTime = posMs / 1000;
        p.pause();
      });
    },
    onSeek: (posMs) => {
      withPlayer((p) => { p.currentTime = posMs / 1000; });
    },
  });

  // No guest session for this media (the app was restarted, the token is
  // gone): nothing to play, back to the login to type the code again.
  const { connect, leaveRoom } = syncplay;
  const joinedRef = useRef(false);
  useEffect(() => {
    if (!guest) {
      router.replace("/login");
      return;
    }
    // Once: a second connect would close the first socket mid-handshake.
    if (joinedRef.current) return;
    joinedRef.current = true;
    connect(guest.roomId);
  }, [guest, connect]);

  useEffect(() => {
    if (!player) return;
    const subs = [
      player.addListener("timeUpdate", (ev) => {
        setCurrentTime(ev.currentTime);
        withPlayer((p) => setDuration(p.duration));
      }),
      player.addListener("statusChange", (ev) => {
        setIsBuffering(ev.status === "loading");
        setFailed(ev.status === "error");
        withPlayer((p) => { setIsPlaying(p.playing); setDuration(p.duration); });
      }),
      player.addListener("playingChange", () => {
        withPlayer((p) => setIsPlaying(p.playing));
      }),
    ];
    return () => { for (const s of subs) s.remove(); };
  }, [player, withPlayer]);

  // The bar and the hint show at each key press, then leave the picture alone.
  const hideTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const revealControls = useCallback(() => {
    setShowControls(true);
    if (hideTimer.current) clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => setShowControls(false), CONTROLS_VISIBLE_MS);
  }, []);
  useEffect(() => {
    revealControls();
    return () => { if (hideTimer.current) clearTimeout(hideTimer.current); };
  }, [revealControls]);

  const connected = syncplay.state.connected;
  const { sendPlay, sendPause } = syncplay;
  const togglePlayPause = useCallback(() => {
    withPlayer((p) => {
      if (p.playing) {
        p.pause();
        if (connected) sendPause(p.currentTime * 1000);
      } else {
        p.play();
        if (connected) sendPlay(p.currentTime * 1000);
      }
    });
  }, [withPlayer, connected, sendPlay, sendPause]);

  // react-native keys the handler's effect on its identity: one stable
  // function reading the latest closure, not a re-registration per render.
  const remoteRef = useRef<(evt: { eventType: string } | undefined) => void>(() => {});
  remoteRef.current = (evt) => {
    if (!evt) return;
    revealControls();
    if (evt.eventType === "select" || evt.eventType === "playPause") togglePlayPause();
  };
  useTVEventHandler(useCallback((evt: { eventType: string } | undefined) => remoteRef.current(evt), []));

  const leave = useCallback(() => {
    void leaveRoom();
    clearGuestSession();
    router.replace("/login");
  }, [leaveRoom]);
  useEffect(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      leave();
      return true;
    });
    return () => sub.remove();
  }, [leave]);

  if (!guest || !player) return null;

  const progress = duration > 0 ? Math.min(1, Math.max(0, currentTime / duration)) : 0;

  return (
    <View style={styles.root}>
      <VideoView player={player} style={{ width, height }} nativeControls={false} contentFit="contain" />

      {failed && (
        <View style={styles.center} pointerEvents="none">
          <Text style={styles.time}>{t("player.playbackFailed")}</Text>
        </View>
      )}

      {isBuffering && (
        <View style={styles.center} pointerEvents="none">
          <ActivityIndicator size="large" color="#fff" />
        </View>
      )}

      {showControls && (
        <>
          <View style={styles.top} pointerEvents="none">
            <View style={[styles.pill, { backgroundColor: theme.colors.overlay, borderColor: connected ? theme.colors.success : "transparent" }]}>
              {connected ? (
                <Text style={styles.pillText}>{t("media.syncplay.followingHost", "You're synced with the host.")}</Text>
              ) : (
                <ActivityIndicator size="small" color="#fff" />
              )}
            </View>
            <Text style={styles.hint}>{t("media.syncplay.guestLeaveHint", "Press Back to leave the room.")}</Text>
          </View>

          <View style={styles.bottom} pointerEvents="none">
            <Text style={styles.time}>{isPlaying ? "" : "❚❚  "}{formatTime(currentTime)}</Text>
            <View style={styles.track}>
              <View style={{ flex: progress, backgroundColor: theme.colors.accent }} />
              <View style={{ flex: 1 - progress }} />
            </View>
            <Text style={styles.time}>{formatTime(duration)}</Text>
          </View>
        </>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: "#000" },
  center: { ...StyleSheet.absoluteFill, alignItems: "center", justifyContent: "center" },
  top: { position: "absolute", top: 40, left: 60, right: 60, flexDirection: "row", alignItems: "center", justifyContent: "space-between" },
  pill: { paddingVertical: 9, paddingHorizontal: 18, borderRadius: 24, borderWidth: 2 },
  pillText: { color: "#fff", fontSize: FONT_SIZE.base, fontWeight: "600" },
  hint: { color: "#fff", fontSize: FONT_SIZE.base, opacity: 0.8 },
  bottom: { position: "absolute", left: 60, right: 60, bottom: 48, flexDirection: "row", alignItems: "center", gap: 18 },
  time: { color: "#fff", fontSize: FONT_SIZE.lg, fontVariant: ["tabular-nums"] },
  track: { flex: 1, height: 6, borderRadius: 3, backgroundColor: "rgba(255,255,255,0.3)", flexDirection: "row", overflow: "hidden" },
});
