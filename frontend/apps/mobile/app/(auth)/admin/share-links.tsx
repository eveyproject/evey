import { useCallback } from "react";
import { View, Text, FlatList, Pressable, ActivityIndicator, StyleSheet } from "react-native";
import Ionicons from "@expo/vector-icons/Ionicons";
import { Stack, router } from "expo-router";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  useShareServiceListShareLinks,
  useShareServiceRevokeShareLink,
  getShareServiceListShareLinksQueryKey,
  apiErrorMessage,
  type shareServiceListShareLinks,
} from "@evey/api";
import { toast } from "@evey/store";
import { AppAlert as Alert } from "../../../src/components/AppAlert";
import { useTheme } from "../../../src/providers/ThemeProvider";
import { LoadFailed } from "../../../src/components/LoadFailed";

type ShareLink = NonNullable<Awaited<ReturnType<typeof shareServiceListShareLinks>>["items"]>[number];

// Web parity (admin/share-links): every live share link, and a way to take one
// back before it expires - a link shared by mistake stayed valid until then.
export default function AdminShareLinksScreen() {
  const theme = useTheme();
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data, isLoading, isError, refetch } = useShareServiceListShareLinks();
  const links = data?.items ?? [];

  const revoke = useShareServiceRevokeShareLink({
    mutation: {
      onSuccess: async () => {
        toast.success(t("admin.shareLinks.revoked"));
        await qc.invalidateQueries({ queryKey: getShareServiceListShareLinksQueryKey() });
      },
      onError: (err: Error) => toast.error(apiErrorMessage(err, t, t("admin.shareLinks.failedRevoke"))),
    },
  });

  const confirmRevoke = useCallback((link: ShareLink, title: string) => {
    if (!link.id) return;
    const id = link.id;
    Alert.alert(t("admin.shareLinks.revokeTitle"), t("admin.shareLinks.revokeConfirm", { title }), [
      { text: t("common.cancel"), style: "cancel" },
      { text: t("admin.shareLinks.revoke"), style: "destructive", onPress: () => revoke.mutate({ id }) },
    ]);
  }, [revoke, t]);

  return (
    <View style={{ flex: 1, backgroundColor: theme.colors.bg }}>
      <Stack.Screen options={{
        headerShown: true,
        title: t("admin.shareLinks.title"),
        headerStyle: { backgroundColor: theme.colors.surface },
        headerTintColor: theme.colors.text,
      }} />
      {isLoading ? (
        <View style={styles.center}>
          <ActivityIndicator color={theme.colors.accent} size="large" />
        </View>
      ) : isError ? (
        <LoadFailed onRetry={() => void refetch()} />
      ) : (
        <FlatList
          data={links}
          keyExtractor={(l: ShareLink) => l.id ?? ""}
          contentContainerStyle={{ padding: 16, gap: 8 }}
          refreshing={false}
          onRefresh={refetch}
          ListHeaderComponent={
            <Text style={{ color: theme.colors.textMuted, fontSize: 13, marginBottom: 8 }}>{t("admin.shareLinks.description")}</Text>
          }
          renderItem={({ item }: { item: ShareLink }) => {
            // The list carries the title itself: one request, not one per link.
            const title = item.mediaTitle || item.mediaItemId || "-";
            const expiresAt = item.expiresAt ? new Date(item.expiresAt) : null;
            const expired = expiresAt !== null && expiresAt.getTime() < Date.now();
            const views = item.maxViews != null
              ? `${item.viewCount ?? 0} / ${item.maxViews}`
              : `${item.viewCount ?? 0} / ${t("admin.shareLinks.unlimited")}`;
            return (
              <View style={[styles.card, { backgroundColor: theme.colors.surface, borderRadius: theme.radii.md }]}>
                <Pressable
                  style={{ flex: 1, gap: 4 }}
                  disabled={!item.mediaItemId}
                  onPress={() => item.mediaItemId && router.push(`/media/${item.mediaItemId}` as never)}
                  accessibilityRole="link"
                  accessibilityLabel={title}
                >
                  <Text style={{ color: theme.colors.text, fontSize: 14, fontWeight: "600" }} numberOfLines={2}>{title}</Text>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>
                    {t("admin.shareLinks.tableHeaders.expires")}: {expiresAt ? expiresAt.toLocaleString(i18n.language) : "-"}
                    {expired ? ` · ${t("admin.shareLinks.expired")}` : ""}
                  </Text>
                  <Text style={{ color: theme.colors.textMuted, fontSize: 12 }}>
                    {t("admin.shareLinks.tableHeaders.views")}: {views}
                  </Text>
                </Pressable>
                <Pressable
                  onPress={() => confirmRevoke(item, title)}
                  disabled={revoke.isPending}
                  hitSlop={8}
                  accessibilityRole="button"
                  accessibilityLabel={t("admin.shareLinks.revoke")}
                >
                  <Ionicons name="trash-outline" size={18} color={theme.colors.error} />
                </Pressable>
              </View>
            );
          }}
          ListEmptyComponent={
            <View style={{ alignItems: "center", paddingTop: 60 }}>
              <Text style={{ color: theme.colors.textMuted }}>{t("admin.shareLinks.noLinks")}</Text>
            </View>
          }
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, justifyContent: "center", alignItems: "center" },
  card: { flexDirection: "row", alignItems: "center", gap: 12, padding: 14 },
});
