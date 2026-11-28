#!/usr/bin/env bash
# tv-up - bring the TV app up on the emulator, from any starting state.
#
# Target: under 30 s when the emulator is already running, well under a minute
# from cold. The two tricks that buy it:
#   - the emulator boots from its SNAPSHOT (no -no-snapshot), which is the
#     difference between ~10 s and ~90 s;
#   - Metro starts in parallel with the boot, and the bundle is warmed BEFORE
#     the app is launched, so the app never attaches to a half-built bundler.
#
# Idempotent: every step checks before acting, so this is the one command to
# type whatever state the machine is in.

set -euo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

START=$SECONDS
# Per-phase timings, so "it feels slow" can be answered with a number. The
# 30 s budget the app is held to is a wall-clock promise; without this the only
# way to find the expensive step is to guess.
LAST=$SECONDS
# ok() with the time that step actually cost appended.
okt() { ok "$* $C_DIM[$((SECONDS - LAST))s]$C_OFF"; LAST=$SECONDS; }
NO_LOGIN=false
[[ "${1:-}" == "--no-login" ]] && NO_LOGIN=true

# 1. Metro first, in the background: it is the slowest thing to become useful
#    and it does not need the emulator.
if metro_up; then
  ok "Metro already listening on $TV_METRO_PORT"
else
  step "starting Metro (port $TV_METRO_PORT)"
  # Recorded so tv-state can tell "the app did not reload" apart from "the
  # label predates your last commit" - see metro_started_sha in lib.sh.
  tv_build_sha > "$TV_METRO_SHA_FILE"
  ( cd "$TV_APP_DIR" \
    && EXPO_TV=1 EXPO_PUBLIC_BUILD_SHA="$(tv_build_sha)" \
       setsid npx expo start --port "$TV_METRO_PORT" \
       >"${TMPDIR:-/tmp}/evey-tv-metro.log" 2>&1 < /dev/null & )
fi

# 2. Emulator, also in parallel.
EMU_LOG="${TMPDIR:-/tmp}/evey-tv-emulator.log"

# Did the windowed emulator refuse to even load?
#
# Two separate ways it happens on this machine, both fatal within a second and
# both silent unless you read the log:
#   - a missing system library (libpulse, libxkbfile) - qemu never starts;
#   - Qt finding no usable platform plugin (wants libxcb-cursor0, libICE, libSM).
# The window is a convenience; the app is the point. So rather than dying, fall
# back to -no-window - which needs none of those - and say what to install.
emulator_window_failed() {
  grep -qE "error while loading shared libraries|no Qt platform plugin could be initialized" \
    "$EMU_LOG" 2>/dev/null
}

# Audio is ON by default: this is a media player, and testing it mute hides
# exactly the class of bug worth catching. Set TV_NO_AUDIO=1 on a machine with
# no working sound server.
: "${TV_NO_AUDIO:=0}"

start_emulator() { # start_emulator [--no-window]
  # Dropping -no-snapshot is what makes this fast. swiftshader keeps it working
  # on a machine with no usable GPU passthrough.
  local audio=()
  [[ "$TV_NO_AUDIO" != "0" ]] && audio=(-no-audio)
  ( "$EMULATOR" -avd "$TV_AVD" -gpu swiftshader_indirect "${audio[@]}" "$@" \
      >"$EMU_LOG" 2>&1 & )
}

if emulator_running; then
  ok "emulator \"$TV_AVD\" already running"
else
  step "starting emulator \"$TV_AVD\" (from snapshot)"
  start_emulator
  # It dies fast when it dies; two seconds is enough to know.
  sleep 2
  if emulator_window_failed; then
    warn "the emulator cannot open its window - starting headless"
    say  "  system libraries are missing. To get the window back:"
    say  "  sudo apt install -y libpulse0 libxkbfile1 libice6 libsm6 libxcb-cursor0"
    say  "  meanwhile everything stays drivable: make tv-shot · make tv-key <key>"
    start_emulator -no-window
  fi
fi

# 3. Attach and wait for the guest to be usable.
step "waiting for the emulator"
tv_connect 120 || die "cannot attach $TV_SERIAL" "check \"$EMULATOR -list-avds\" and the emulator screen."
until boot_completed; do sleep 1; done
okt "emulator ready ($TV_SERIAL)"

# 4. Reverse tunnels. The device resolves "localhost" to ITSELF, so without
#    these the app reaches neither Metro nor the API - and the symptom is a
#    blank screen with no error anywhere.
tv_reverse
okt "tunnels: device:$TV_DEVICE_METRO_PORT → metro:$TV_METRO_PORT · device:$TV_API_PORT → api:$TV_API_PORT"

# 5. Wait for Metro, then warm the bundle. This is the step whose absence
#    produced a repeatable SIGSEGV inside libreactnative.
step "waiting for Metro"
until metro_up; do sleep 1; done
step "building the bundle (first time: ~1 min)"
BUNDLE_BYTES=$(curl -s -o /dev/null -w '%{size_download}' --max-time 600 "$(tv_bundle_url)")
(( BUNDLE_BYTES > 100000 )) || die "Metro did not produce a usable bundle ($BUNDLE_BYTES bytes)" \
  "look at ${TMPDIR:-/tmp}/evey-tv-metro.log"
okt "bundle ready ($((BUNDLE_BYTES / 1024)) KiB, sha $(tv_build_sha))"

# 6. Launch, and make sure it STAYS up.
#
# Reconnecting to a Metro that has just restarted leaves the dev build with a
# bundle cache it cannot use: it boots, prints its marker, and dies ~100 ms
# later with a SIGSEGV inside libreactnative. No JavaScript guard can catch
# that, and from the outside it looks exactly like a bug in the app.
#
# The remedy is known (wipe the app's data) so this does it itself rather than
# leaving a trap for whoever types the command next.
launch() {
  adb_ shell am force-stop "$TV_PKG" >/dev/null 2>&1 || true
  # Clear the buffer so the boot marker read below can only come from THIS
  # launch - a marker left by the previous run would prove nothing.
  adb_ shell logcat -c >/dev/null 2>&1 || true
  adb_ shell am start -n "$TV_PKG/$TV_ACTIVITY" >/dev/null
  local i
  for i in $(seq 1 40); do app_running && break; sleep 1; done
  app_running || return 1
  # A live process is not a visible app: after a data wipe the activity has
  # been observed starting and immediately falling behind the TV launcher,
  # which left every later step dumping the launcher's view hierarchy and
  # reporting nonsense. Insist on the foreground.
  for i in $(seq 1 15); do
    [[ "$(current_activity)" == "$TV_PKG/$TV_ACTIVITY" ]] && break
    adb_ shell am start -n "$TV_PKG/$TV_ACTIVITY" >/dev/null 2>&1 || true
    sleep 1
  done
  [[ "$(current_activity)" == "$TV_PKG/$TV_ACTIVITY" ]] || return 3

  # Survival check. This used to be twelve blind seconds of sleep, which was
  # both the single most expensive step of the whole bring-up and weaker than
  # it looked: it proved the process had not died, never that the app worked.
  #
  # The boot marker is positive proof - the app only prints it once its
  # JavaScript is running, which is precisely what the crash-on-boot killed.
  # So: wait for the marker, checking liveness as we go, and stop the moment it
  # appears. Typically two seconds instead of twelve.
  for i in $(seq 1 60); do
    app_running || return 2
    if adb_ shell logcat -d -s ReactNativeJS:V 2>/dev/null | grep -q 'EVEY|info|boot|'; then
      # It printed the marker; give it a beat to prove it stays up, since the
      # SIGSEGV this guards against landed ~110 ms AFTER the marker.
      sleep 1
      app_running || return 2
      return 0
    fi
    sleep 0.25
  done
  # No marker within 15 s. The process is alive but its JS never spoke: report
  # it rather than declaring success on a screen nobody has seen.
  return 4
}

# Recovery, in the order that actually fixes things.
#
# The failure: the app boots, logs a line or two, then dies with a SIGSEGV
# inside libhermesvm about 130 ms in. No JavaScript error, nothing a guard can
# catch - from the outside it looks exactly like a bug in the app, and it sent
# this session hunting one twice.
#
# The cause is METRO's transform cache, not the app's. That matters, because
# the first remedy tried here used to be `pm clear`, which wipes the app's data
# and leaves the bundler exactly as broken - so it burned a login (pm clear
# drops the stored server URL) and then failed again anyway. Measured:
# purge alone failed twice, a Metro restart fixed it immediately.
#
# So: purge first (cheap, and genuinely fixes a corrupted app state), then
# restart Metro (slower, ~20 s of rebuild, but the real fix), and only then
# give up.
step "launching $TV_PKG"
if launch; then
  okt "app launched"
else
  warn "the app did not start - wiping the app data"
  adb_ shell pm clear "$TV_PKG" >/dev/null
  if launch; then
    okt "app launched after wipe"
  else
    warn "still not - Metro's transform cache is at fault, rebuilding"
    "$(dirname "${BASH_SOURCE[0]}")/metro-restart.sh" >/dev/null 2>&1 || true
    until metro_up; do sleep 1; done
    curl -s -o /dev/null --max-time 600 "$(tv_bundle_url)"
    if launch; then
      okt "app launched after bundle rebuild"
    else
      die "the app does not survive startup, even after wipe and Metro rebuild" \
          "make tv-logs --all for the native trace"
    fi
  fi
fi

# A snapshot-booted emulator comes back with media volume at 3/15, which reads
# as "no sound" on a media app. Raise it once, here, rather than have everyone
# rediscover it.
# `media volume` does not exist on this image, so press VOLUME_UP to the cap.
for _ in $(seq 1 15); do adb_ shell input keyevent 24 >/dev/null 2>&1 || true; done

if [[ "$NO_LOGIN" == false ]]; then
  "$(dirname "${BASH_SOURCE[0]}")/login.sh" || warn "automatic login failed (see make tv-login)"
  okt "login"
fi

say ""
ok "ready in $((SECONDS - START)) s"
say "   make tv-state   current state    make tv-logs   app log"
say "   make tv-shot    screenshot       make tv-key K  remote key"
