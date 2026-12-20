#!/bin/sh
# Runs the sandbox tests that need a real launcher, in the image of
# internal/adapters/driven/pluginrunner/testdata/runtimes/Dockerfile:
# - TestRuntimeLaunchers: the reference plugins of a runtime added to the image
#   (a .jar by "java -jar", a .dll by "dotnet") start in every sandbox mode;
# - TestSandboxIsolation: a probe plugin checks each wall of every sandbox
#   setting from inside, then again with Landlock refused by the container's
#   seccomp profile, the case of an old NAS kernel.
# As in production: the sandbox library is root-owned under /app, the launcher
# carries cap_setuid for uid separation, the server (here the test) runs
# unprivileged.
set -eu
repo=$(cd "$(dirname "$0")/.." && pwd)
image=evey-plugin-runtimes-itest
testdata="$repo/internal/adapters/driven/pluginrunner/testdata"
docker build -q -t "$image" --build-arg BASE="${GO_CI_IMAGE:-golang:1.27-trixie}" "$testdata/runtimes" >/dev/null
mkdir -p "$HOME/.cache/evey-gocache" "$HOME/go/pkg/mod"

# run <seccomp profile> <tests> [VAR=value...]
run() {
  seccomp=$1 tests=$2
  shift 2
  docker run --rm --security-opt seccomp="$seccomp" --security-opt apparmor=unconfined \
    -v "$repo":/src -w /src \
    -v "$HOME/go/pkg/mod":/go/pkg/mod \
    -v "$HOME/.cache/evey-gocache":/gocache \
    -e RUN_UID="$(id -u)" -e RUN_GID="$(id -g)" -e TESTS="$tests" -e EXTRA_ENV="$*" \
    "$image" sh -ec '
      as_user() { setpriv --reuid "$RUN_UID" --regid "$RUN_GID" --clear-groups env HOME=/tmp GOCACHE=/gocache GOFLAGS=-buildvcs=false "$@"; }
      mkdir -p /app && gcc -shared -fPIC -nostartfiles -o /app/libevey-sandbox.so sandbox/sandbox.c
      as_user go build -o /tmp/evey-plugin-launcher ./cmd/evey-plugin-launcher
      as_user env CGO_ENABLED=1 go build -o /tmp/evey-isolation-probe ./internal/adapters/driven/pluginrunner/testdata/isolation/probe
      setcap cap_setuid+ep /tmp/evey-plugin-launcher
      as_user env EVEY_PLUGIN_LAUNCHER=/tmp/evey-plugin-launcher EVEY_TEST_RUNTIME_FIXTURES=/fixtures \
        EVEY_TEST_ISOLATION_PROBE=/tmp/evey-isolation-probe $EXTRA_ENV \
        go test ./internal/adapters/driven/pluginrunner/ -run "$TESTS" -count=1 -v -timeout=300s
    '
}

# Unconfined, so bubblewrap can run where the host allows user namespaces.
run unconfined '^(TestRuntimeLaunchers|TestSandboxIsolation)$'
run "$testdata/isolation/no-landlock.json" '^TestSandboxIsolation$' EVEY_TEST_NO_LANDLOCK=1
