import { StyleSheet, Text, View } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import type { V1MediaStream } from "@evey/api";
import { hdrLabel, resolutionLabel, videoStream } from "@evey/client";
import { useTheme } from "../providers/ThemeProvider";

// The badges along the bottom of a poster, in the web card's language: the
// resolution and HDR welded into one chip on the left (every resolution on the
// same light chip, HDR amber, HLG named), the community rating on the right in
// IMDb yellow on a dark plate. Set for a poster rather than for the page, since
// they sit on any picture. One component for every poster of the app, so the
// home rows, the library grid and the media pages cannot drift apart.
const CHIP = {
  res: { bg: "#f5f5f4", fg: "#0c0a09" },
  hdr: { bg: "#f59e0b", fg: "#000000" },
  rating: { bg: "rgba(0,0,0,0.75)", fg: "#f5c518" },
};

const INSET = 6;
// Above the resume bar when the poster shows one.
const RAISED = 14;

export function posterQuality(streams?: V1MediaStream[]): { res: string | null; hdr: string | null } {
  const video = videoStream(streams);
  const flavour = hdrLabel(video);
  // HDR10 is what "HDR" means on a poster; HLG says its own name.
  return { res: resolutionLabel(video), hdr: flavour === "HDR10" ? "HDR" : flavour };
}

export function PosterBadges({ streams, rating, raised = false }: { streams?: V1MediaStream[]; rating?: number; raised?: boolean }) {
  const theme = useTheme();
  const { res, hdr } = posterQuality(streams);
  const showRating = rating != null && rating > 0;
  if (!res && !hdr && !showRating) return null;
  const bottom = raised ? RAISED : INSET;
  const r = theme.radii.sm;
  const left = { borderTopLeftRadius: r, borderBottomLeftRadius: r };
  const right = { borderTopRightRadius: r, borderBottomRightRadius: r };
  return (
    <>
      {(res || hdr) && (
        <View style={[styles.row, { bottom, left: INSET }]} pointerEvents="none" testID="quality-badges">
          {res && (
            <View style={[styles.segment, { backgroundColor: CHIP.res.bg }, left, !hdr && right]}>
              <Text style={[styles.chipText, { color: CHIP.res.fg }]} numberOfLines={1}>{res}</Text>
            </View>
          )}
          {hdr && (
            <View style={[styles.segment, { backgroundColor: CHIP.hdr.bg }, right, !res && left]}>
              <Text style={[styles.chipText, { color: CHIP.hdr.fg }]} numberOfLines={1}>{hdr}</Text>
            </View>
          )}
        </View>
      )}
      {showRating && (
        <View
          style={[styles.rating, { bottom, right: INSET, backgroundColor: CHIP.rating.bg, borderRadius: r }]}
          pointerEvents="none"
          testID="rating-badge"
        >
          <Ionicons name="star" size={9} color={CHIP.rating.fg} />
          <Text style={[styles.ratingText, { color: CHIP.rating.fg }]} numberOfLines={1}>{rating.toFixed(1)}</Text>
        </View>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  row: { position: "absolute", flexDirection: "row" },
  segment: { paddingHorizontal: 5, paddingVertical: 2, justifyContent: "center" },
  chipText: { fontSize: 10, fontWeight: "800", letterSpacing: 0.4 },
  rating: { position: "absolute", flexDirection: "row", alignItems: "center", gap: 2, paddingHorizontal: 4, paddingVertical: 2 },
  ratingText: { fontSize: 10, fontWeight: "700" },
});
