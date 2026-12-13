import { useCallback, useEffect, useRef, useState } from "react";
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
  /**
   * The server says this surface is not there for this viewer (no such
   * plugin or slot, a context they may not see): nothing to draw, and
   * nothing to say about it.
   */
  isGone: boolean;
  /**
   * What the viewer should be told while the last document stays on screen:
   * "action" when the last action did not go through, "stale" when the
   * document could not be refreshed. Null when there is nothing to say.
   */
  notice: SduiNotice | null;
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

export type SduiNotice = "action" | "stale";

/** How long a failed surface waits before it asks again, at most. */
export const SDUI_ERROR_RETRY_MS = 30_000;

/**
 * The waits after the first failures in a row: a plugin woken by this very
 * request, or restarted by an update, answers a few seconds later.
 */
export const SDUI_ERROR_BACKOFF_MS = [2_000, 5_000, 15_000] as const;

/**
 * How long one request may take. The server gives a plugin five seconds to
 * answer; past this the request is given up, so a server that went away
 * does not hold the controls for the length of the general timeout.
 */
export const SDUI_REQUEST_TIMEOUT_MS = 15_000;

/** The wait before asking again after `failures` failures in a row. */
export function sduiRetryDelay(failures: number): number {
  return SDUI_ERROR_BACKOFF_MS[failures - 1] ?? SDUI_ERROR_RETRY_MS;
}

// An answer that will not change by asking again: the surface is not there
// for this viewer, or the request itself is refused. It comes back when
// something else changes (the plugin list reloads, the screen is opened
// again), never on a timer.
function isDefinitive(error: unknown): boolean {
  const status = (error as { httpStatus?: unknown } | null)?.httpStatus;
  return typeof status === "number" && status >= 400 && status < 500 && status !== 408 && status !== 429;
}

/**
 * Who is looking, from the session's token: the account and the profile.
 * A document is the viewer's own, so it is kept under their name: what one
 * profile was shown is never what the next one finds.
 */
export function sduiViewer(accessToken: string | null): string {
  if (!accessToken) return "";
  try {
    const part = accessToken.split(".")[1] ?? "";
    const claims = JSON.parse(atob(part.replace(/-/g, "+").replace(/_/g, "/"))) as Record<string, unknown>;
    const sub = typeof claims.sub === "string" ? claims.sub : "";
    const profile = typeof claims.profile_id === "string" ? claims.profile_id : "";
    return `${sub}/${profile}`;
  } catch {
    // Not a token this client can read: every session is then its own viewer.
    return accessToken.slice(-24);
  }
}

/** The viewer of the current session, for what a client keeps per viewer. */
export function useSduiViewer(): string {
  return useAuthStore((s) => sduiViewer(s.accessToken));
}

// One request, given up after SDUI_REQUEST_TIMEOUT_MS or when `outer` (the
// query's own signal) is aborted, whichever comes first.
function withDeadline(outer?: AbortSignal): { signal: AbortSignal; done: () => void } {
  const controller = new AbortController();
  const abort = () => controller.abort();
  const timer = setTimeout(abort, SDUI_REQUEST_TIMEOUT_MS);
  if (outer?.aborted) abort();
  else outer?.addEventListener("abort", abort, { once: true });
  return {
    signal: controller.signal,
    done: () => {
      clearTimeout(timer);
      outer?.removeEventListener("abort", abort);
    },
  };
}

function contextId(context: Record<string, unknown> | undefined, key: string): string | undefined {
  const v = context?.[key];
  return typeof v === "string" && v !== "" ? v : undefined;
}

/** The query of one surface. It sits under the plugin list's key, so whatever reloads the list reloads the surfaces. */
export function sduiQueryKey(pluginId: string, slot: string, mediaId?: string, libraryId?: string, viewer?: string) {
  return [...PLUGIN_LIST_QUERY_KEY, pluginId, "sdui", slot, mediaId ?? "", libraryId ?? "", viewer ?? ""] as const;
}

type Invoke = Extract<SduiAction, { type: "invoke" }>;
interface Sent {
  action: Invoke;
  /** The document the answer belongs to, and whose it is. */
  key: ReturnType<typeof sduiQueryKey>;
  viewer: string;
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
  const viewer = useSduiViewer();
  const queryClient = useQueryClient();
  const mediaId = contextId(context, "mediaId");
  const libraryId = contextId(context, "libraryId");
  const queryKey = sduiQueryKey(pluginId, slot, mediaId, libraryId, viewer);
  const url = `/api/v1/plugins/${encodeURIComponent(pluginId)}/sdui/${encodeURIComponent(slot)}`;
  const params: Record<string, unknown> = { surface, version: SDUI_VERSION };
  if (mediaId) params.mediaId = mediaId;
  if (libraryId) params.libraryId = libraryId;

  // Failures in a row, for the wait before the next try.
  const failures = useRef(0);
  const query = useQuery<SduiDocument>({
    queryKey,
    // The server already normalized the plugin's answer; a client sanitizes
    // again because it may be older than the server it talks to.
    queryFn: async ({ signal }) => {
      const deadline = withDeadline(signal);
      try {
        const doc = sanitizeSduiDocument(await eveyFetch<unknown>({ url, method: "GET", params, signal: deadline.signal }));
        failures.current = 0;
        return doc;
      } catch (err) {
        failures.current += 1;
        throw err;
      } finally {
        deadline.done();
      }
    },
    enabled: isAuthenticated,
    staleTime: 30_000,
    retry: false,
    refetchInterval: (q) => {
      if (q.state.status === "error") return isDefinitive(q.state.error) ? false : sduiRetryDelay(failures.current);
      const refresh = q.state.data?.refresh ?? 0;
      return refresh > 0 ? refresh * 1000 : false;
    },
  });

  // Set in the same tick as the press: two presses before the next render
  // send one action, not two.
  const sending = useRef(false);
  // The viewer as it is now, for an answer that comes back after they changed.
  const viewerNow = useRef(viewer);
  viewerNow.current = viewer;
  // Whether this surface is still on screen. An action outlives the surface
  // that sent it: answered after the screen was left, it has no document to
  // write and no request to take away, whatever sits under its key by then
  // (nothing after a sign-out, or the same surface opened again).
  const onScreen = useRef(true);
  useEffect(() => {
    onScreen.current = true;
    return () => {
      onScreen.current = false;
    };
  }, []);
  // The answer to `sender`'s action still belongs on this surface.
  const stillTheirs = (sender: string) => onScreen.current && viewerNow.current === sender;
  const [actionFailed, setActionFailed] = useState(false);
  // A new viewer or another surface starts with nothing to report.
  const keyId = queryKey.join("\u0000");
  useEffect(() => {
    setActionFailed(false);
    sending.current = false;
  }, [keyId]);

  const invoke = useMutation({
    mutationFn: async ({ action }: Sent) => {
      const deadline = withDeadline();
      try {
        return sanitizeSduiDocument(
          await eveyFetch<unknown>({ url: `${url}/actions`, method: "POST", params, data: { name: action.name, params: action.params }, signal: deadline.signal }),
        );
      } finally {
        deadline.done();
      }
    },
    // The answer to an action is the slot's new document - for the viewer
    // who sent it, on the surface that sent it. A viewer who has left since,
    // or a surface no longer on screen, gets nothing written.
    onSuccess: async (doc, { key, viewer: sender }) => {
      if (!stillTheirs(sender)) return;
      // A refresh still on its way, asked before the action or while it ran,
      // carries an older document: its answer must not land over this one.
      await queryClient.cancelQueries({ queryKey: key });
      // The surface may have left, or the viewer changed, during that wait.
      if (!stillTheirs(sender)) return;
      failures.current = 0;
      queryClient.setQueryData(key, doc);
    },
    onError: (_err, { viewer: sender }) => {
      if (stillTheirs(sender)) setActionFailed(true);
    },
    onSettled: () => {
      sending.current = false;
    },
  });

  const { refetch } = query;
  const { mutate, isPending } = invoke;
  const navigate = useCallback((to: string) => { if (to) onNavigate(to); }, [onNavigate]);
  const runAction = useCallback(
    (action: SduiAction | null, values?: Record<string, string>) => {
      if (!action || sending.current) return;
      if (action.type === "navigate") navigate(action.to);
      else if (action.type === "refresh") void refetch();
      else {
        sending.current = true;
        setActionFailed(false);
        mutate({ action: values ? { ...action, params: withTypedValues(action.params, values) } : action, key: queryKey, viewer });
      }
    },
    // queryKey is rebuilt at every render: keyId is what it is made of.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [navigate, refetch, mutate, keyId, viewer],
  );

  const gone = query.isError && isDefinitive(query.error);
  const doc = gone ? undefined : query.data;
  let notice: SduiNotice | null = null;
  if (doc !== undefined) {
    if (actionFailed) notice = "action";
    else if (query.isError) notice = "stale";
  }
  return {
    doc,
    isLoading: query.isLoading,
    isError: query.isError && !gone && query.data === undefined,
    isGone: gone,
    notice,
    busy: isPending,
    runAction,
    navigate,
  };
}
