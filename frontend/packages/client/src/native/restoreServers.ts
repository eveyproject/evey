import { migrateFromSingleServer, useAuthStore, useServerListStore } from "@evey/store";
import { storeHydrated } from "../lib/storeHydrated";
import { getServerUrl } from "./server-config";

// The saved list first, the single-server migration after: run on a list still
// being read, it takes it for empty and writes the last address over all of it.
// Answers whether the list could be read.
export async function restoreServers(): Promise<boolean> {
  await Promise.all([storeHydrated(useServerListStore), storeHydrated(useAuthStore)]);
  if (!useServerListStore.persist.hasHydrated()) return false;
  await migrateFromSingleServer({ readLegacyServerUrl: getServerUrl });
  return true;
}
