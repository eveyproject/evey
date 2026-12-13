import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { eveyFetch } from "@evey/api";
import { useAuthStore } from "@evey/store";
import { PLUGIN_LIST_QUERY_KEY } from "../plugins/slotEntries";
import { SDUI_LIMITS, SDUI_VERSION, sanitizeSduiDocument, type SduiAction, type SduiDocument } from "./schema";

// Loading one plugin's server-driven UI surface: what the web, the phone and
// the television share. Each renders the document with its own components
// and gives its own router to `onNavigate`.

/** The kind of client asking, as the plugin reads it in its request. */
export type SduiSurfaceKind = "web" | "mobile" | "tv" | "other";

export interface SduiSurfaceOptions {
  pluginId: string;
  slot: string;
  /** The slot's context, as the frames receive it: mediaId, libraryId. */
  context?: Record<string, unknown>;
  surface: SduiSurfaceKind;
  /** Follows a navigate action or a link; the path is already a safe app route. */
  onNavigate: (to: string) => void;
}

export interface SduiSurfaceState {
  /** The sanitized document; undefined until the first answer. */
  doc: SduiDocument | undefined;
  isLoading: boolean;
  /** The plugin did not answer, and there is no earlier document to keep showing. */
  isError: boolean;
  /** An invoke action is on its way: controls are held until the new document is in. */
  busy: boolean;
  /**
   * Runs an action. A `null` action (one this client does not understand)
   * does nothing. `values` are what the viewer typed, sent with an invoke
   * action as parameters of their own: an input's value under its name.
   */
  runAction: (action: SduiAction | null, values?: Record<string, string>) => void;
  /** Follows a link or a table row; "" goes nowhere. */
  navigate: (to: string) => void;
}

/** How long a failed surface waits before it asks again. */
export const SDUI_ERROR_RETRY_MS = 30_000;

function contextId(context: Record<string, unknown> | undefined, key: string): string | undefined {
  const v = context?.[key];
  return typeof v === "string" && v !== "" ? v : undefined;
}

/** The query of one surface. It sits under the plugin list's key, so whatever reloads the list reloads the surfaces. */
export function sduiQueryKey(pluginId: string, slot: string, mediaId?: string, libraryId?: string) {
  return [...PLUGIN_LIST_QUERY_KEY, pluginId, "sdui", slot, mediaId ?? "", libraryId ?? ""] as const;
}

// What the viewer typed joins the action's own parameters, within the bounds
// the server puts on an action: a typed value never replaces a parameter the
// document set, and never grows the map past its limit.
function withTypedValues(params: Record<string, string>, values: Record<string, string>): Record<string, string> {
  const out = { ...params };
  for (const [key, value] of Object.entries(values)) {
    if (key in out || Object.keys(out).length >= SDUI_LIMITS.maxParams) continue;
    out[key] = Array.from(value).slice(0, SDUI_LIMITS.maxString).join("");
  }
  return out;
}

export function useSduiSurface({ pluginId, slot, context, surface, onNavigate }: SduiSurfaceOptions): SduiSurfaceState {
  const isAuthenticated = useAuthStore((s) => !!s.accessToken);
  const queryClient = useQueryClient();
  const mediaId = contextId(context, "mediaId");
  const libraryId = contextId(context, "libraryId");
  const queryKey = sduiQueryKey(pluginId, slot, mediaId, libraryId);
  const url = `/api/v1/plugins/${encodeURIComponent(pluginId)}/sdui/${encodeURIComponent(slot)}`;
  const params: Record<string, unknown> = { surface, version: SDUI_VERSION };
  if (mediaId) params.mediaId = mediaId;
  if (libraryId) params.libraryId = libraryId;

  const query = useQuery<SduiDocument>({
    queryKey,
    // The server already normalized the plugin's answer; a client sanitizes
    // again because it may be older than the server it talks to.
    queryFn: async () => sanitizeSduiDocument(await eveyFetch<unknown>({ url, method: "GET", params })),
    enabled: isAuthenticated,
    staleTime: 30_000,
    retry: false,
    refetchInterval: (q) => {
      if (q.state.status === "error") return SDUI_ERROR_RETRY_MS;
      const refresh = q.state.data?.refresh ?? 0;
      return refresh > 0 ? refresh * 1000 : false;
    },
  });

  const invoke = useMutation({
    mutationFn: async (action: Extract<SduiAction, { type: "invoke" }>) =>
      sanitizeSduiDocument(await eveyFetch<unknown>({ url: `${url}/actions`, method: "POST", params, data: { name: action.name, params: action.params } })),
    // The answer to an action is the slot's new document.
    onSuccess: (doc) => queryClient.setQueryData(queryKey, doc),
  });

  const { refetch } = query;
  const { mutate, isPending } = invoke;
  const navigate = useCallback((to: string) => { if (to) onNavigate(to); }, [onNavigate]);
  const runAction = useCallback(
    (action: SduiAction | null, values?: Record<string, string>) => {
      if (!action || isPending) return;
      if (action.type === "navigate") navigate(action.to);
      else if (action.type === "refresh") void refetch();
      else mutate(values ? { ...action, params: withTypedValues(action.params, values) } : action);
    },
    [isPending, navigate, refetch, mutate],
  );

  return {
    doc: query.data,
    isLoading: query.isLoading,
    isError: query.isError && query.data === undefined,
    busy: isPending,
    runAction,
    navigate,
  };
}
