import { useCallback, useEffect, useRef, useState } from "react";

// What the host's confirmations (trash, purge, request, merge) share: one dialog at
// a time for the whole page, an answer that is always given and says what
// really happened, and two guards against a plugin that times or repeats its
// request. Each dialog only adds what it reads, shows and does.

/** How long the dialogs hold back: tests shorten them. */
export const confirmGuards = {
  /** The confirm button stays disabled this long after the dialog opens: a click aimed elsewhere cannot land on it. */
  armDelayMs: 1000,
  /** After a no, the same plugin cannot open a confirmation for this long. */
  cooldownMs: 2000,
};

/** The plugin a confirmation answers, as the host knows it. */
export interface AskingPlugin {
  id: string;
  /** The display name shown in the dialog: the host's record, never a string the plugin sent. */
  name: string;
}

// One host confirmation at a time, whichever call asked for it: a plugin
// cannot stack a second dialog over the one being read.
let confirmOpen = false;

function claimConfirm(): () => void {
  if (confirmOpen) throw new Error("a confirmation is already open");
  confirmOpen = true;
  let held = true;
  return () => {
    if (held) confirmOpen = false;
    held = false;
  };
}

// Until when each plugin may not ask again, after the administrator said no.
// On the monotonic clock: the wall clock can be set back or forward (a time
// sync, a host whose clock drifts), which stretched or cut the wait.
const refusedUntil = new Map<string, number>();

interface Pending<R> {
  resolve: (r: R) => void;
  reject: (e: Error) => void;
  release: () => void;
}

/**
 * The lifecycle of one confirmation for `pluginId`. `open(load)` takes the
 * single slot, reads what the dialog is built from and waits for the answer;
 * `run(action)` is the yes, `cancel()` the no, `answer(result)` a close that
 * is neither, `refuse(error)` the close of a dialog that could only say why
 * nothing can be done. `data` is what was loaded while the dialog is open.
 */
export function useHostConfirm<D, R>(pluginId: string) {
  const [data, setData] = useState<D | null>(null);
  const [busy, setBusy] = useState(false);
  const [armed, setArmed] = useState(false);
  const pending = useRef<Pending<R> | null>(null);
  const running = useRef(false);
  const mounted = useRef(true);
  // Bumped when the page leaves or turns to another plugin: a read still in
  // flight then belongs to a confirmation nobody will see.
  const epoch = useRef(0);

  const close = useCallback((result: { value: R } | { error: Error }) => {
    const p = pending.current;
    if (!p) return;
    pending.current = null;
    if ("value" in result) p.resolve(result.value);
    else p.reject(result.error);
    p.release();
    if (mounted.current) {
      setData(null);
      setBusy(false);
      setArmed(false);
    }
  }, []);

  const open = useCallback(async (load: () => Promise<D>): Promise<R> => {
    if (performance.now() < (refusedUntil.get(pluginId) ?? -Infinity)) {
      throw new Error("a confirmation was just refused: wait a moment before asking again");
    }
    const release = claimConfirm();
    const asked = epoch.current;
    let loaded: D;
    try {
      loaded = await load();
    } catch (err) {
      release();
      throw err;
    }
    if (asked !== epoch.current) {
      release();
      throw new Error("cancelled");
    }
    return new Promise<R>((resolve, reject) => {
      pending.current = { resolve, reject, release };
      setArmed(confirmGuards.armDelayMs <= 0);
      setData(loaded);
    });
  }, [pluginId]);

  useEffect(() => {
    if (data === null || armed) return;
    const timer = setTimeout(() => setArmed(true), confirmGuards.armDelayMs);
    return () => clearTimeout(timer);
  }, [data, armed]);

  /** The administrator's no. Ignored once the action runs. */
  const cancel = useCallback(() => {
    if (running.current || !pending.current) return;
    refusedUntil.set(pluginId, performance.now() + confirmGuards.cooldownMs);
    close({ error: new Error("cancelled") });
  }, [close, pluginId]);

  /** Closes with a result when there was nothing to say yes to. */
  const answer = useCallback((value: R) => {
    if (!running.current) close({ value });
  }, [close]);

  /** Closes with an error that is not the administrator's no: there was nothing to confirm, so no cooldown. */
  const refuse = useCallback((error: Error) => {
    if (!running.current) close({ error });
  }, [close]);

  /** The administrator's yes: runs the action and answers with what it did. */
  const run = useCallback(async (action: (loaded: D) => Promise<R>, loaded: D) => {
    if (running.current || !pending.current) return;
    running.current = true;
    setBusy(true);
    try {
      close({ value: await action(loaded) });
    } catch (err) {
      close({ error: err instanceof Error ? err : new Error(String(err)) });
    } finally {
      running.current = false;
    }
  }, [close]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  // Leaving the page, or turning it to another plugin, answers the plugin
  // and frees the slot. An action already running is not cancelled: the
  // server is doing it, so it ends and answers with its real result.
  useEffect(() => () => {
    epoch.current++;
    if (!running.current) close({ error: new Error("cancelled") });
  }, [pluginId, close]);

  return { data, busy, armed, open, cancel, answer, refuse, run };
}

/**
 * The Cancel of a host confirmation. It holds the focus when the dialog
 * opens, so its focus ring is neutral: the accent ring next to a danger
 * button read as the primary action. Important, since the global
 * focus-visible rule sits outside the utility layer.
 */
export const CANCEL_CLASS = "focus-visible:outline-[color:var(--text-muted)]!";
