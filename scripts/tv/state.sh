#!/usr/bin/env bash
# tv-state - one screenful answering "what is running, and is it my code?".
#
# The longest wrong turn of the session that motivated these scripts was
# believing the device ran the current commit when it ran an older bundle. The
# build sha below is the answer to that, in one second.
set -uo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

printf 'emulator  : %s\n' "$(emulator_running && echo "running ($TV_AVD)" || echo "stopped")"
printf 'device    : %s\n' "$(device_ready && echo "$TV_SERIAL ready" || echo "not attached")"
printf 'Metro     : %s\n' "$(metro_up && echo "port $TV_METRO_PORT" || echo "stopped")"
printf 'local sha : %s\n' "$(tv_build_sha)"

if device_ready; then
  printf 'app       : %s\n' "$(app_running && echo "running (pid $(adb_ shell pidof "$TV_PKG" | tr -d '\r'))" || echo "stopped")"
  printf 'screen    : %s\n' "$(current_activity || echo unknown)"
  # The app announces its build at boot (see src/lib/log.ts bootMarker).
  # lib.sh runs with -e, so a grep that matches nothing would abort this
  # informational script: every lookup below is explicitly tolerant.
  loaded=$(adb_ logcat -d 2>/dev/null | grep -oE 'EVEY\|info\|boot\| boot sha=[^ ]+' | tail -1 | sed -E 's/.*sha=//' || true)
  # What the marker can prove, and what it cannot.
  #
  # The sha is inlined when Metro transforms a module, so it is frozen at
  # Metro's launch: an old label does NOT mean old code, because Metro
  # recompiles what changes. Comparing it to HEAD used to print a scary
  # "stale bundle" on a perfectly fresh app right after any commit. What the
  # marker genuinely answers is whether the APP reloaded since Metro started.
  served=$(metro_started_sha)
  if [[ -z "$loaded" ]]; then
    warn "no build marker (app not started yet, or log cleared)"
  elif [[ "$loaded" == "unknown" ]]; then
    warn "loaded bundle: unknown sha - Metro was not started by tv-up (retry: make tv-metro-restart)"
  elif [[ "$served" == "unknown" ]]; then
    warn "loaded bundle: $loaded - Metro was not started by tv-up, cannot tell whether it is up to date"
  elif [[ "$loaded" == "$served" ]]; then
    ok "loaded bundle: $loaded (the one Metro serves)"
    [[ "$served" != "$(tv_build_sha)" ]] && \
      say "  ${C_DIM}the label dates from Metro's launch; the served code follows your files${C_OFF}"
  else
    warn "the app has not reloaded: it holds $loaded, Metro serves $served - make tv-up"
  fi
  last_err=$( (adb_ logcat -d 2>/dev/null | grep -E 'EVEY\|error\||FATAL|SIGSEGV' | tail -1) || true)
  if [[ -n "$last_err" ]]; then printf 'last error: %s\n' "${last_err:0:160}"; fi
  # An informational command must never fail: `make tv-state` returning 1
  # because the app happens to be stopped reads as "the tool is broken".
  exit 0
fi
