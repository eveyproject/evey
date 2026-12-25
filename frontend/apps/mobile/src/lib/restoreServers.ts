import { restoreServers as restoreSavedServers } from "@evey/client/native/restoreServers";
import { migrateSavedCredentials } from "./saved-credentials";

export async function restoreServers(): Promise<void> {
  if (await restoreSavedServers()) await migrateSavedCredentials();
}
