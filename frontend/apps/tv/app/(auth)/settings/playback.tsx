import { memo, useState, useEffect, useCallback } from "react";
import { View, Text, ActivityIndicator, StyleSheet } from "react-native";
import { TVScrollView, RevealPressable } from "../../../src/components/FocusScroll";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  useUserServiceGetCurrentUser,
  useUserServiceListProfiles,
  useUserServiceUpdateProfile,
  getUserServiceListProfilesQueryKey,
  type V1Profile,
} from "@evey/api";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { ScreenState } from "../../../src/components/ScreenState";
import { DATA_SAVER_LABEL_KEY, DATA_SAVER_LEVELS, dataSaverLabelValues, isDemoMode, toast, useAuthStore, useDataSaverStore } from "@evey/store";

import {
  AUDIO_CHANNELS_OPTIONS,
  AUDIO_CODEC_OPTIONS,
  BITRATE_OPTIONS,
  LANG_OPTIONS,
  SUBTITLE_BURN_OPTIONS,
  TOGGLE_OPTIONS,
  VIDEO_CODEC_OPTIONS,
  resolveLangPref,
  type PrefMap,
} from "@evey/client";
import { STILL_WATCHING_DEFAULT, STILL_WATCHING_PREF_KEY, STILL_WATCHING_STEPS, stillWatchingLimit, useSubtitleStyleSetting } from "@evey/client";
import { SubtitleStylePicker } from "../../../src/components/SubtitleStylePicker";

// resolveLangPref stays exported here: the screen's test imports it by this path.
export { resolveLangPref };

export default function PlaybackSettingsScreen() {
  const theme = useTheme();
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();

  const {
    data: user,
    isLoading: userLoading,
    isError: userError,
    refetch: refetchUser,
  } = useUserServiceGetCurrentUser();
  const {
    data: profilesResp,
    isLoading: profilesLoading,
    isError: profilesError,
    refetch: refetchProfiles,
  } = useUserServiceListProfiles(user?.id ?? "", {
    query: { enabled: !!user?.id },
  });

  const isLoading = userLoading || profilesLoading;
  const isError = userError || profilesError;
  const refetch = useCallback(() => {
    void refetchUser();
    if (user?.id) void refetchProfiles();
  }, [refetchUser, refetchProfiles, user?.id]);

  const profiles = profilesResp?.profiles;
  // The profile in front of the viewer, not the household's default one. The
  // player reads audio_languages / subtitle_languages off the ACTIVE profile,
  // so preferences written onto the default one looked saved and changed
  // nothing about playback. (tabs)/settings.tsx already resolves it this way.
  const activeProfileId = useAuthStore((s) => s.profileId);
  const editedProfile: V1Profile | undefined =
    profiles?.find((p) => p.id === activeProfileId) ??
    profiles?.find((p) => p.isDefault) ??
    profiles?.[0];

  const [bitrate, setBitrate] = useState("0");
  const [subtitleLang, setSubtitleLang] = useState("");
  const [audioLang, setAudioLang] = useState("");
  const [videoCodec, setVideoCodec] = useState("auto");
  const [audioCodec, setAudioCodec] = useState("auto");
  const [audioChannels, setAudioChannels] = useState("auto");
  const [subtitleBurn, setSubtitleBurn] = useState("auto");
  const [autoplayNext, setAutoplayNext] = useState(true);
  const [stillWatchingAfter, setStillWatchingAfter] = useState(STILL_WATCHING_DEFAULT);
  // Not a profile preference: it belongs to this television alone.
  const dataSaver = useDataSaverStore((st) => st.level);
  const setDataSaver = useDataSaverStore((st) => st.setLevel);

  useEffect(() => {
    const prefs: PrefMap = editedProfile?.preferences ?? {};
    if (prefs.max_bitrate_kbps) setBitrate(prefs.max_bitrate_kbps);
    setSubtitleLang(resolveLangPref(prefs, "subtitle_languages", "default_subtitle_language"));
    setAudioLang(resolveLangPref(prefs, "audio_languages", "default_audio_language"));
    if (prefs.preferred_video_codec) setVideoCodec(prefs.preferred_video_codec);
    if (prefs.preferred_audio_codec) setAudioCodec(prefs.preferred_audio_codec);
    if (prefs.max_audio_channels) setAudioChannels(prefs.max_audio_channels);
    if (prefs.subtitle_burn_in) setSubtitleBurn(prefs.subtitle_burn_in);
    if (prefs.autoplay_next_episode !== undefined) setAutoplayNext(prefs.autoplay_next_episode !== "false");
    setStillWatchingAfter(stillWatchingLimit(prefs));
  }, [editedProfile]);

  const updateProfile = useUserServiceUpdateProfile({
    mutation: {
      onSuccess: () => {
        if (user?.id) {
          void qc.invalidateQueries({ queryKey: getUserServiceListProfilesQueryKey(user.id) });
        }
      },
    },
  });

  // Applies the value to the screen only once the server confirms it, so a
  // failed save (toasted by the global mutationErrorNet) never leaves the
  // check mark on a value the profile doesn't actually have.
  const savePref = useCallback(
    (patch: PrefMap) => {
      if (!editedProfile?.id) return Promise.reject(new Error("no default profile"));
      // Demo: these live on the shared profile and only there (the player
      // reads them from it). Shown, not changed - said on the press.
      if (isDemoMode()) {
        toast.info(t("common.demo.locked"));
        return Promise.reject(new Error("demo"));
      }
      return updateProfile.mutateAsync({
        id: editedProfile.id,
        data: { preferences: { ...editedProfile.preferences, ...patch } },
      });
    },
    [editedProfile, updateProfile, t],
  );

  async function handleBitrate(v: string) {
    try {
      await savePref({ max_bitrate_kbps: v });
      setBitrate(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleSubtitleLang(v: string) {
    try {
      await savePref({ subtitle_languages: v });
      setSubtitleLang(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleAudioLang(v: string) {
    try {
      await savePref({ audio_languages: v });
      setAudioLang(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleVideoCodec(v: string) {
    try {
      await savePref({ preferred_video_codec: v });
      setVideoCodec(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleAudioCodec(v: string) {
    try {
      await savePref({ preferred_audio_codec: v });
      setAudioCodec(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleAudioChannels(v: string) {
    try {
      await savePref({ max_audio_channels: v });
      setAudioChannels(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleSubtitleBurn(v: string) {
    try {
      await savePref({ subtitle_burn_in: v });
      setSubtitleBurn(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  async function handleStillWatching(n: number) {
    try {
      await savePref({ [STILL_WATCHING_PREF_KEY]: String(n) });
      setStillWatchingAfter(n);
    } catch {
      // the mutation's error handler already toasted the failure
    }
  }
  async function handleAutoplayNext(v: boolean) {
    try {
      await savePref({ autoplay_next_episode: v ? "true" : "false" });
      setAutoplayNext(v);
    } catch {
      // mutationErrorNet already toasted the failure
    }
  }
  const labelOf = (o: { labelKey: string; fallback: string }) =>
    o.labelKey ? t(o.labelKey, o.fallback) : o.fallback;

  // The subtitle appearance: the profile's, edited with the picker the player
  // itself opens, so both show the same choices.
  const { style: subtitleStyle, update: updateSubtitleStyle } = useSubtitleStyleSetting();
  const [stylePickerOpen, setStylePickerOpen] = useState(false);

  const optionsDisabled = !editedProfile || updateProfile.isPending;

  // A failed GetCurrentUser/ListProfiles used to leave every option row
  // permanently unselected with no explanation - indistinguishable from a
  // profile that simply has no saved preferences yet.
  if (isLoading || isError) {
    return <ScreenState loading={isLoading} error={isError} onRetry={refetch} />;
  }

  return (
    <TVScrollView
      style={[styles.container, { backgroundColor: theme.colors.bg }]}
      contentContainerStyle={{ padding: 32 }}
    >
      <Text style={[styles.header, { color: theme.colors.text }]}>{t("auth.settings.tabs.playback", "Playback")}</Text>

      {/* Data saver (this device) */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.dataSaverTitle", "Data saver (this device)")}
      </Text>
      <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.dataSaverDesc")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {DATA_SAVER_LEVELS.map((level, i) => (
          <OptionRow
            disabled={optionsDisabled}
            key={level}
            rowKey={`data-saver-${level}`}
            label={t(DATA_SAVER_LABEL_KEY[level], dataSaverLabelValues(level, i18n.language))}
            selected={dataSaver === level}
            onPress={() => setDataSaver(level)}
            hasTVPreferredFocus={i === 0}
          />
        ))}
      </View>

      {/* Max Streaming Bitrate */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.bitrateTitle", "Max Streaming Bitrate")}
      </Text>
      <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.bitrateDesc", "Limit the maximum bitrate when streaming. Lower values use less bandwidth.")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {BITRATE_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`bitrate-${opt.value}`}
            label={labelOf(opt)}
            selected={bitrate === opt.value}
            onPress={() => handleBitrate(opt.value)}

          />
        ))}
      </View>

      {/* Preferred Video Codec */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.preferredVideoCodec", "Preferred Video Codec")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {VIDEO_CODEC_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`video-codec-${opt.value}`}
            label={labelOf(opt)}
            selected={videoCodec === opt.value}
            onPress={() => handleVideoCodec(opt.value)}
          />
        ))}
      </View>

      {/* Preferred Audio Codec */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.preferredAudioCodec", "Preferred Audio Codec")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {AUDIO_CODEC_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`audio-codec-${opt.value}`}
            label={labelOf(opt)}
            selected={audioCodec === opt.value}
            onPress={() => handleAudioCodec(opt.value)}
          />
        ))}
      </View>

      {/* Max Audio Channels */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.maxAudioChannels", "Max Audio Channels")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {AUDIO_CHANNELS_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`audio-channels-${opt.value}`}
            label={labelOf(opt)}
            selected={audioChannels === opt.value}
            onPress={() => handleAudioChannels(opt.value)}
          />
        ))}
      </View>

      {/* Default Subtitle Language */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.subtitleLanguage", "Default Subtitle Language")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {LANG_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`subtitle-lang-${opt.value}`}
            label={labelOf(opt)}
            selected={subtitleLang === opt.value}
            onPress={() => handleSubtitleLang(opt.value)}
          />
        ))}
      </View>

      {/* Default Audio Language */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.audioLanguage", "Default Audio Language")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {LANG_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`audio-lang-${opt.value}`}
            label={labelOf(opt)}
            selected={audioLang === opt.value}
            onPress={() => handleAudioLang(opt.value)}
          />
        ))}
      </View>

      {/* Subtitle Burn-in Mode */}
      <Text style={[styles.sectionTitle, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.subtitleBurnIn", "Subtitle Burn-in")}
      </Text>
      <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.subtitleBurnInDesc", "Burn subtitles directly into the video stream when needed.")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {SUBTITLE_BURN_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={opt.value}
            rowKey={`subtitle-burn-${opt.value}`}
            label={labelOf(opt)}
            selected={subtitleBurn === opt.value}
            onPress={() => handleSubtitleBurn(opt.value)}
          />
        ))}
      </View>

      {/* Subtitle appearance */}
      <Text style={[styles.toggleLabel, { color: theme.colors.text }]}>
        {t("auth.settings.playback.subtitleStyleTitle", "Subtitle appearance")}
      </Text>
      <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.subtitleStyleDesc", "How subtitles look on every device signed in to this profile.")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        <OptionRow
            disabled={optionsDisabled}
          rowKey="subtitle-style"
          label={t("player.settings.subtitleStyle", "Subtitle style")}
          selected={false}
          onPress={() => setStylePickerOpen(true)}
        />
      </View>
      <SubtitleStylePicker
        visible={stylePickerOpen}
        style={subtitleStyle}
        onChange={updateSubtitleStyle}
        onClose={() => setStylePickerOpen(false)}
      />

      {/* Auto-play next episode */}
      <Text style={[styles.toggleLabel, { color: theme.colors.text }]}>
        {t("auth.settings.playback.autoplayNextTitle", "Auto-play next episode")}
      </Text>
      <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
        {t("auth.settings.playback.autoplayNextDesc", "Start the next episode automatically when this one ends.")}
      </Text>
      <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
        {TOGGLE_OPTIONS.map((opt) => (
          <OptionRow
            disabled={optionsDisabled}
            key={`autoplay-next-${String(opt.value)}`}
            rowKey={`autoplay-next-${String(opt.value)}`}
            label={t(opt.labelKey, opt.fallback)}
            selected={autoplayNext === opt.value}
            onPress={() => handleAutoplayNext(opt.value)}
          />
        ))}
      </View>

      {/* "Still watching?": only meaningful while episodes follow on their own. */}
      {autoplayNext && (
        <>
          <Text style={[styles.toggleLabel, { color: theme.colors.text }]}>
            {t("auth.settings.playback.stillWatchingTitle", "Ask if I am still watching")}
          </Text>
          <Text style={[styles.hint, { color: theme.colors.textMuted }]}>
            {t("auth.settings.playback.stillWatchingDesc", "After this many episodes in a row with no key pressed, the next one waits for you.")}
          </Text>
          <View style={[styles.section, { backgroundColor: theme.colors.surface }]}>
            {STILL_WATCHING_STEPS.map((n) => (
              <OptionRow
            disabled={optionsDisabled}
                key={`still-watching-${n}`}
                rowKey={`still-watching-${n}`}
                label={n === 0
                  ? t("auth.settings.playback.stillWatchingNever", "Never")
                  : t("auth.settings.playback.stillWatchingAfter", "After {{count}} episodes", { count: n })}
                selected={stillWatchingAfter === n}
                onPress={() => void handleStillWatching(n)}
              />
            ))}
          </View>
        </>
      )}

      {updateProfile.isPending && (
        <View style={{ paddingVertical: 16, alignItems: "center" }}>
          <ActivityIndicator color={theme.colors.accent} size="large" />
        </View>
      )}

      <View style={{ height: 64 }} />
    </TVScrollView>
  );
}

// At the module's level: declared inside the screen it was a new component at
// each render, so the focus of one row rebuilt them all, and the first one
// took the focus back - the remote never left it.
const OptionRow = memo(function OptionRow({
  label,
  selected,
  onPress,
  disabled,
  hasTVPreferredFocus,
}: {
  rowKey: string;
  label: string;
  selected: boolean;
  onPress: () => void;
  disabled: boolean;
  hasTVPreferredFocus?: boolean;
}) {
  const theme = useTheme();
  const [focused, setFocused] = useState(false);
  return (
    <RevealPressable
      style={[
        styles.row,
        { backgroundColor: focused ? theme.colors.accent + "33" : "transparent", borderRadius: theme.radii.md },
      ]}
      onPress={onPress}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
      disabled={disabled}
      accessible={true}
      accessibilityLabel={label}
      accessibilityRole="radio"
      accessibilityState={{ selected }}
      hasTVPreferredFocus={hasTVPreferredFocus}
    >
      <Text style={[styles.label, { color: theme.colors.text }]}>{label}</Text>
      {selected && (
        <Text style={{ color: theme.colors.accent, fontSize: 20, fontWeight: "600" }}>{"✓"}</Text>
      )}
    </RevealPressable>
  );
});

const styles = StyleSheet.create({
  container: { flex: 1 },
  header: { fontSize: 30, fontWeight: "700", marginBottom: 24 },
  sectionTitle: {
    fontSize: 15,
    fontWeight: "600",
    textTransform: "uppercase",
    marginTop: 24,
    marginBottom: 8,
  },
  toggleLabel: {
    fontSize: 15,
    fontWeight: "600",
    marginTop: 24,
    marginBottom: 4,
  },
  hint: { fontSize: 13, marginBottom: 8 },
  section: {
    borderRadius: 12,
    overflow: "hidden",
    padding: 4,
  },
  row: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    paddingVertical: 11,
    paddingHorizontal: 20,
  },
  label: {
    fontSize: 18,
  },
});
