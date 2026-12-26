import type { QueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@evey/store";

// None of a profile's cached data is valid for the next one: the parental
// filter, the libraries and the lists all depend on who asks. The pages on
// screen load again at once: clear() alone would leave them showing what they
// had until the next navigation.
export function dropSessionCache(client: QueryClient): void {
  client.removeQueries({ type: "inactive" });
  void client.resetQueries();
}

// Empties the query cache whenever the store changes hands, whichever path did
// it: a sign-out, a profile switch, an impersonation that starts, ends or
// expires, and any of these made in another tab (the storage event only
// rewrites the store). A renewed token of the same profile touches nothing.
export function watchSessionIdentity(client: QueryClient): () => void {
  return useAuthStore.subscribe((state, prev) => {
    if (!prev.accessToken) return;
    if (!state.accessToken) client.clear();
    else if (state.profileId !== prev.profileId || state.impersonatedBy !== prev.impersonatedBy) dropSessionCache(client);
  });
}
