import { useState } from "react";
import { View, Text, Pressable } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTranslation } from "react-i18next";
import { episodeFileRows, formatBytes, formatChannelLayout, formatDurationMs, languageDisplayName, type V1MediaItem, type V1MediaStream } from "@evey/api";
import { resolutionLabel } from "@evey/client";
import { useTheme } from "../../providers/ThemeProvider";

const STREAM_TYPE_KEYS: Record<string, string> = {
  MEDIA_STREAM_TYPE_VIDEO: "media.streams.video",
  MEDIA_STREAM_TYPE_AUDIO: "media.streams.audio",
  MEDIA_STREAM_TYPE_SUBTITLE: "media.streams.subtitles",
};

const SUBTITLE_CODECS: Record<string, string> = {
  hdmv_pgs_subtitle: "PGS",
  dvd_subtitle: "VobSub",
  dvb_subtitle: "DVB",
  subrip: "SRT",
  mov_text: "TX3G",
  webvtt: "WebVTT",
};

function codecName(codec?: string): string | undefined {
  return codec ? SUBTITLE_CODECS[codec.toLowerCase()] ?? codec.toUpperCase() : undefined;
}

function hdrLabel(s?: V1MediaStream): string | null {
  if (!s) return null;
  switch (s.colorTransfer?.trim().toLowerCase()) {
    case "smpte2084": return "HDR10";
    case "arib-std-b67": return "HLG";
  }
  const cs = s.colorSpace?.trim().toLowerCase() ?? "";
  if (cs.startsWith("bt2020") && (s.bitDepth ?? 0) >= 10) return "HDR10";
  return null;
}

/**
 * episodes: on a season, its episodes in display order. Each one's file is then
 * listed under the folder, named relative to it.
 */
export function FileInfoSection({ item, episodes }: { item: V1MediaItem; episodes?: V1MediaItem[] }) {
  const { t, i18n } = useTranslation();
  const theme = useTheme();
  const [open, setOpen] = useState(false);

  // A series or a season owns no file (the API sends its zero values as the
  // string "0"), but an admin is told the folder its episodes share.
  const hasFile =
    !!item.filePath || Number(item.fileSize ?? 0) > 0 || !!item.containerFormat || (item.streams?.length ?? 0) > 0;
  if (!hasFile && !item.folderPath) {
    return null;
  }
  const sourcePath = item.filePath || item.folderPath;
  const episodeFiles = episodeFileRows(episodes ?? [], item.folderPath);

  const videoStream = item.streams?.find((s) => s.type === "MEDIA_STREAM_TYPE_VIDEO");
  const audioStreams = item.streams?.filter((s) => s.type === "MEDIA_STREAM_TYPE_AUDIO") ?? [];
  const primaryAudio = audioStreams.find((s) => s.isDefault) ?? audioStreams[0];
  const techBadges = [
    resolutionLabel(videoStream),
    hdrLabel(videoStream),
    formatChannelLayout(primaryAudio?.channels) || null,
    Number(item.fileSize ?? 0) > 0 ? formatBytes(item.fileSize) : null,
  ].filter((b): b is string => !!b);

  return (
    <View style={{ marginTop: theme.spacing.lg }}>
      {techBadges.length > 0 && (
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginBottom: theme.spacing.sm }}>
          {techBadges.map((b, i) => <InfoBadge key={i} label={b} />)}
        </View>
      )}
      <Pressable
        onPress={() => setOpen((v) => !v)}
        style={{ flexDirection: "row", alignItems: "center", gap: 6, minHeight: 40 }}
        accessible={true}
        accessibilityLabel={t("media.detail.fileInfo")}
        accessibilityRole="button"
      >
        <Ionicons
          name={open ? "chevron-down" : "chevron-forward"}
          size={16}
          color={theme.colors.textMuted}
        />
        <Text style={{ color: theme.colors.textMuted, fontSize: 14, fontWeight: "600" }}>
          {t("media.detail.fileInfo")}
        </Text>
      </Pressable>
      {open && (
        <View style={{ gap: 8 }}>
          {sourcePath ? (
            <Text selectable style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace" }}>
              {item.filePath ? t("media.detail.filePath", "File") : t("media.detail.folderPath", "Folder")} {sourcePath}
            </Text>
          ) : null}
          {episodeFiles.length > 0 ? (
            <View style={{ gap: 4 }} testID="season-episode-files">
              {episodeFiles.map((row) => (
                <View key={row.id} style={{ flexDirection: "row", gap: 8 }}>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "600", width: 28 }}>{row.code}</Text>
                  <Text selectable style={{ color: theme.colors.textMuted, fontSize: 11, fontFamily: "monospace", flex: 1 }}>
                    {row.name}
                  </Text>
                </View>
              ))}
            </View>
          ) : null}
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
            {Number(item.fileSize ?? 0) > 0 ? <InfoBadge label={formatBytes(item.fileSize)} /> : null}
            {item.containerFormat ? <InfoBadge label={item.containerFormat.toUpperCase()} /> : null}
            {Number(item.bitrate ?? 0) > 0 ? <InfoBadge label={`${Math.round(parseInt(item.bitrate!) / 1000)} kbps`} /> : null}
            {(() => { const r = formatDurationMs(item.durationMs); return r ? <InfoBadge label={r} /> : null; })()}
          </View>
          {item.streams && item.streams.length > 0 ? (
            <View style={{ gap: 4, marginTop: 4 }}>
              {item.streams.map((s, i) => {
                const typeKey = s.type ? STREAM_TYPE_KEYS[s.type] : undefined;
                const typeLabel = typeKey ? t(typeKey) : s.type?.replace("MEDIA_STREAM_TYPE_", "") ?? "";
                // Same words as web: the tier then the frame, the language by name.
                const tier = resolutionLabel(s);
                const frame = s.width && s.height ? `${s.width}×${s.height}` : undefined;
                const res = tier && frame ? `${tier} · ${frame}` : tier ?? frame;
                const name = languageDisplayName(s.language, i18n.language);
                const language = name && name.toLowerCase() !== s.title?.trim().toLowerCase() ? name : undefined;
                return (
                  <View key={i} style={{ flexDirection: "row", gap: 8 }}>
                    <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "600", width: 72 }}>
                      {typeLabel}
                    </Text>
                    <Text style={{ color: theme.colors.textMuted, fontSize: 11, flex: 1 }} numberOfLines={1}>
                      {[codecName(s.codec), language, s.title, res].filter(Boolean).join(" - ")}
                    </Text>
                  </View>
                );
              })}
            </View>
          ) : null}
        </View>
      )}
    </View>
  );
}

function InfoBadge({ label }: { label: string }) {
  const theme = useTheme();
  return (
    <View style={{
      paddingHorizontal: 8,
      paddingVertical: 3,
      borderRadius: theme.radii.sm,
      backgroundColor: theme.colors.surface,
    }}>
      <Text style={{ color: theme.colors.textMuted, fontSize: 11, fontWeight: "500" }}>{label}</Text>
    </View>
  );
}
