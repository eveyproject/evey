import { StyleSheet, Text, View } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { useTheme } from "../providers/ThemeProvider";

// The community rating of a poster, in the web card's language: IMDb yellow on
// a dark plate, bottom right, facing the quality chip (QualityBadges). Set for
// a poster rather than for the page, since it sits on any picture. One
// component for every poster of the app, so the home rows, the grids and the
// media pages cannot drift apart.
const RATING = { bg: "rgba(0,0,0,0.75)", fg: "#f5c518" };

export function RatingBadge({ rating, bottom = 6 }: { rating?: number; bottom?: number }) {
  const theme = useTheme();
  if (rating == null || rating <= 0) return null;
  return (
    <View
      style={[styles.badge, { bottom, right: 6, backgroundColor: RATING.bg, borderRadius: theme.radii.sm }]}
      pointerEvents="none"
      testID="rating-badge"
    >
      <Ionicons name="star" size={11} color={RATING.fg} />
      <Text style={[styles.text, { color: RATING.fg }]} numberOfLines={1}>{rating.toFixed(1)}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  badge: { position: "absolute", flexDirection: "row", alignItems: "center", gap: 3, paddingHorizontal: 5, paddingVertical: 3 },
  text: { fontSize: 11, fontWeight: "700" },
});
