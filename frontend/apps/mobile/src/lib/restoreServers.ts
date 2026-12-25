import { migrateFromSingleServer, useAuthStore, useServerListStore } from "@evey/store";
import { storeHydrated } from "../i18n";
import { getServerUrl } from "./server-config";
import { migrateSavedCredentials } from "./saved-credentials";

// The saved list first, the single-server migration after: run on a list still
// being read, it takes it for empty and writes the last address over all of it.
export async function restoreServers(): Promise<void> {
  await Promise.all([storeHydrated(useServerListStore), storeHydrated(useAuthStore)]);
  if (!useServerListStore.persist.hasHydrated()) return;
  await migrateFromSingleServer({ readLegacyServerUrl: getServerUrl });
  await migrateSavedCredentials();
}
