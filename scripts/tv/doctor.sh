#!/usr/bin/env bash
# tv-doctor - check every precondition and name the remedy.
#
# Each of these has silently produced "the screen does not change" at least
# once. A symptom that generic is worth a checklist that answers WHICH one.
set -uo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

PROBLEMS=0
check() { # check <label> <command...> ; on failure prints the remedy in $REMEDY
  local label="$1"; shift
  if "$@" >/dev/null 2>&1; then ok "$label"; else
    fail "$label"; [[ -n "${REMEDY:-}" ]] && printf '    %s\n' "$REMEDY"
    PROBLEMS=$((PROBLEMS + 1))
  fi
}

REMEDY="install the Android SDK or export ANDROID_SDK=..." check "adb present ($ADB)" test -x "$ADB"
REMEDY="make tv-up" check "emulator \"$TV_AVD\" running" emulator_running
REMEDY="make tv-up (or accept the debugging popup on the screen)" check "device attached ($TV_SERIAL)" device_ready

if device_ready; then
  REMEDY="the emulator is still booting, wait" check "guest booted" boot_completed

  # No D-pad means the remote cannot be simulated at all, and the whole app is
  # undrivable from a keyboard. It is an AVD setting, not an app bug.
  if adb_ shell dumpsys input 2>/dev/null | grep -q "Sources:.*DPAD"; then
    ok "D-pad exposed by the AVD"
  else
    fail "no D-pad device"
    printf '    %s\n' "set hw.dPad = yes AND hw.keyboard = yes in ~/.android/avd/$TV_AVD.avd/config.ini, then restart the emulator"
    PROBLEMS=$((PROBLEMS + 1))
  fi

  for spec in "$TV_DEVICE_METRO_PORT→$TV_METRO_PORT" "$TV_API_PORT→$TV_API_PORT"; do
    dev_port="${spec%%→*}"
    if adb_ reverse --list 2>/dev/null | grep -q "tcp:$dev_port"; then
      ok "reverse tunnel tcp:$dev_port"
    else
      fail "reverse tunnel tcp:$dev_port missing"
      printf '    %s\n' "make tv-up (without it the app reaches neither Metro nor the API: blank screen, no error)"
      PROBLEMS=$((PROBLEMS + 1))
    fi
  done

  REMEDY="make tv-up" check "app installed ($TV_PKG)" bash -c "adb -s '$TV_SERIAL' shell pm list packages | grep -q '$TV_PKG'"
fi

REMEDY="make tv-up" check "Metro listening ($TV_METRO_PORT)" metro_up

if metro_up; then
  # A bundle that still builds is indistinguishable, from the outside, from an
  # app that hangs on a black screen.
  size=$(curl -s -o /dev/null -w '%{size_download}' --max-time 20 "$(tv_bundle_url)" || echo 0)
  if [[ "$size" -gt 100000 ]]; then ok "bundle served ($((size / 1024)) KiB)"
  else fail "bundle not served (size $size)"; printf '    %s\n' "make tv-up, then ${TMPDIR:-/tmp}/evey-tv-metro.log"; PROBLEMS=$((PROBLEMS + 1)); fi
fi

if [[ -n "${EVEY_TV_USER:-}" ]]; then ok "dev account configured (${EVEY_TV_USER})"
else warn "EVEY_TV_USER missing - the automatic login will be skipped (scripts/tv/.env)"; fi

say ""
if [[ "$PROBLEMS" -eq 0 ]]; then ok "everything is in place"; else fail "$PROBLEMS problem(s)"; exit 1; fi
