# App updates served by the instance

The phone and TV apps load their JavaScript from the Evey instance they are
connected to. A fix to the app's JavaScript then reaches a device without a
store release, as soon as its server is upgraded. Native changes still need
one.

An app only ever moves forward: it takes a release newer than what it runs
and keeps its own code in front of an older server.

## How it fits together

- **The image ships the bundles.** `make client-updates` builds one signed
  bundle per app, platform (the phone for Android and iOS, the TV for
  Android) and native runtime into `client-updates/`, and the image copies that directory
  to `/app/client-updates` (`EVEY_CLIENT_UPDATES_DIR`). An image built without
  that step serves no update and the apps keep the code they were built with.
- **The server only hands bytes out.** `GET /api/v1/client-updates/{app}/manifest`
  and `.../assets/{platform}/{runtime}/{name}` speak the Expo Updates protocol
  (`internal/adapters/driving/http/client_update_handler.go`). The instance
  holds no key and builds no manifest, and only opens files inside that
  directory.
- **The apps verify.** Every bundle is signed by the project and sent with
  the certificate of the key that signed it; the apps check that certificate
  against the root compiled into them, `frontend/client-updates/certificate.pem`.
  An instance can only distribute published code; anything else is refused on
  the device.
- **The apps never go back.** See "Release floor" below.
- **The apps follow the active server.** Once a server is chosen the app points
  expo-updates at it and downloads its bundle in the background
  (`frontend/packages/client/src/native/clientUpdates.ts`). The bundle starts
  with the next launch. The phone offers a restart when it is another app
  version than the one running, never over the player; the TV never does, a
  reload in place being too heavy for a small box. With no server chosen the
  app asks nobody.

## Native runtime version

A bundle only runs on the native build it was made for. Each app declares a
`runtimeVersion` in its `app.json` (`mobile-3`, `tv-3`), and a bundle is stored
and requested under that name.

**Bump `runtimeVersion` in the same change as anything native**: a new or
upgraded native module, an Expo SDK or React Native upgrade, a config plugin,
the Android manifest, or the Go code bound into `offline-audio`. The phone
keeps its Android project in git, so the value also lives in
`frontend/apps/mobile/android/app/src/main/res/values/strings.xml`.

An instance has no bundle for a runtime it was not built with: an older or
newer store build simply keeps its own code.

## The previous native runtime

A store takes days to publish a build, and devices take longer to install it.
So that they keep receiving the app's code meanwhile, a release also carries
bundles for the runtime before the declared one: the same commit, built
against the dependencies those store builds were made with.

`frontend/previous-runtime/` holds what differs, and nothing else:

- `runtime.json`: the previous runtime of each app, its platforms, and the
  dependencies pinned to their earlier versions;
- `previous-pnpm-lock.yaml` and `patches/`: the lockfile and the patches for them.

`frontend/scripts/previous-runtime-tree.mjs` lays out a copy of the frontend
with those dependencies, outside the repository, and
`build-client-update.mjs --previous-runtime` builds from it. CI does both on
every pull request, and type checks the apps there: code that needs something
the previous native build lacks fails before it is merged. A native feature
must therefore be looked for at run time, never assumed.

- After a dependency change in the apps, run `make previous-runtime-lock` and
  commit `previous-pnpm-lock.yaml`. Its name keeps it out of Dependabot's reach: audit it
  with the layout script and `pnpm audit`.
- When `runtimeVersion` goes up, replace the content of the folder with the
  versions, lockfile and patches of the runtime being left. Only one previous
  runtime is served: a device two runtimes behind keeps its own code.
- When the devices have moved on, delete the folder. Nothing else changes.

## Release floor

A signature says who published a release, not that it is recent. Without more,
any server, or anyone on the path of a plain HTTP connection, could hand an app
an old signed release and bring back a bug fixed since.

- A release is dated by the commit it was built from (`createdAt` in the
  signed manifest, committer time).
- Each device keeps a floor: the newer of the commit its store build was made
  from (recorded by the build) and the newest served release that rendered on
  it.
  The floor only goes up.
- The app downloads nothing below the floor and starts the newest release it
  holds at or above it, whichever server it came from. A server that serves
  nothing, or something older, leaves the app on what it has.
- The code built into the app is always allowed to run. It is what starts when
  nothing stored qualifies. It is dated by its commit too, not by the moment
  the app was compiled, so the release of the same commit, and of any later
  one, is taken over it.
- The JavaScript keeps the same floor on its side and refuses to run below it.

What follows from it:

- Facing an older server, an app runs newer JavaScript than that server
  shipped, like a store build does. The server API has to stay compatible with
  newer clients.
- When the guard drops a release that had already rendered, the one before it
  is usually below the floor: the app runs its built-in code until the instance
  publishes a newer release.
- A build is dated by the commit Gradle records (`evey_client_update_floor`,
  referenced from the Android manifest so the release build's resource
  shrinker keeps it). A build that lost that record is dated by its built-in
  manifest, a few minutes after the commit. Nothing that is not a signature
  may make a build refuse every update: a store build cannot be repaired by
  an update it refuses. `scripts/check-expo-updates-patch.mjs` holds both.
  The iOS build records the same commit in `Expo.plist`
  (`EveyClientUpdateFloor`): the config plugin `withClientUpdatesIos` writes
  it at prebuild and a build phase refreshes it at every Xcode build.
- Two builds of one commit are two releases with nearly the same date. The
  apps store one release per date: should both dates collide, the second is
  not stored and the app keeps what it runs. Build once per release.

Nothing unsigned steers any of this: the apps ignore manifest filters,
server-defined headers, the extensions part and directives, and send servers
neither an installation id nor the text of a previous crash.

## When an update misbehaves

- A bundle that crashes before its first render is dropped by expo-updates,
  which falls back to the previous one or to the code built into the app.
- A bundle that renders and then dies at every launch is caught by the app's
  own guard (`clientUpdateBootGuard`): after three launches in a row that
  ended without settling, the next one asks for the same fallback.
- A dropped bundle is not tried again. The instance must publish another one.
- When the dropped bundle leaves nothing to start (the one before it is below
  the floor), the app starts again by itself on its built-in code. On iOS, which
  cannot restart itself, the built-in code is loaded in place.

## The expo-updates patch

`frontend/patches/expo-updates@*.patch` carries what the design needs and
expo-updates has no setting for:

- asset addresses in a manifest may be relative, resolved against the manifest
  address, so one signed manifest is valid on every instance;
- the guard's rollback request drops an update even when it has started
  successfully before;
- when that leaves nothing to start, the app is started again on its built-in
  code (Android) or loads it in place (iOS) instead of crashing;
- the release floor, and launching by release instead of by server address;
- the code built into the app is dated by its commit;
- a release already stored is adopted, not downloaded again, when another
  address serves it (the same instance from the local network and from
  outside);
- every asset must carry its hash in the signed manifest;
- certificates are checked at the later of the device clock and the floor, and
  a release cannot be dated after the expiry of its signing certificate;
- the unsigned inputs and identifying headers listed above are dropped.

The patch carries each rule twice, in the Kotlin and in the Swift sources of
the package. iOS already resolves relative asset addresses on its own.

Re-create the patch when expo-updates is upgraded; the dependency is pinned to
the exact patched version.

## What a build must have

`frontend/scripts/check-expo-updates-patch.mjs` checks, for both apps: that
the patch is in the sources Android and iOS compile, that the certificate and its
metadata are configured (without a certificate expo-updates verifies nothing),
that the certificate is a root and the apps verify through it, that the build
records its release floor, that no setting widens what the apps accept, and
that the native runtime version matches `app.json`. The phone's iOS project is
generated by prebuild, so its settings are checked in the config plugin that
writes them. It runs before every Gradle build of the apps, and
in the gate on any branch that touches the dependencies, their patches, the
certificate or an app's native side.

## Keys

Two keys, made by `frontend/scripts/client-update-certificate.sh`:

- **The root** (`root <dir>`), once. Its certificate is
  `frontend/client-updates/certificate.pem`, compiled into every store build;
  its key is encrypted under a passphrase and stays offline, with a backup.
  It never goes to a build machine. Losing it, or having to replace it, means
  a new store build of both apps before any update can be served again.
- **The signing certificate** (`leaf <dir> [days]`), one year by default,
  issued by the root. Its key is what a release build holds.

Its certificate is public (every signed manifest carries it), and a copy is
committed as `frontend/client-updates/signing-certificate.pem`. CI checks it
on every run: a warning from 60 days before it expires, a failure from 30
(`make client-update-cert-check`). The signing job also requires the key it
holds to be that certificate's.

Renew it with `make client-update-cert-renew`, on the machine that holds the
root key: the current pair moves to `retired/`, a new one is issued for a
year, the public copy is updated, and the two secrets of the
`client-update-signing` environment are replaced through `gh` (the commands
are printed when `gh` is not logged in). Commit the new public copy. Nothing
changes in the apps: they only know the root. It refuses while the current
certificate has more than 60 days left (`EVEY_CLIENT_UPDATE_RENEW_FORCE=1`
overrides).

Renew the signing certificate before it expires: the publication tool refuses
one with less than 30 days left, and devices refuse a release once its
certificate has expired, so an image stops handing out its bundle a year after
its certificate was issued (devices keep what they already hold). There is no
revocation: a leaked signing key is good until its certificate expires, and
only for releases dated before that. Replacing the root is the only earlier
cut-off.

## Releasing

1. `EVEY_CLIENT_UPDATE_KEY_FILE=<signing key> EVEY_CLIENT_UPDATE_CERT_FILE=<signing certificate> make client-updates`
   once, on the release commit with a clean tree, before the image build. The
   Hermes bytecode is not reproducible: two runs give two different updates,
   so every architecture of a release must ship the same output. The tool
   refuses to publish over a newer release.
2. Build the image. The build fails on a bundle that is unsigned, was built
   from another commit, or is for neither the runtime the apps declare nor the
   previous one.

CI does this for release tags (`v*.*.*`) only, in two jobs
(`.github/workflows/ci.yml`):

- one builds the bundles unsigned, with every dependency of the apps and no
  key;
- one signs them, with the key and nothing but a checkout:
  `frontend/scripts/sign-client-update.mjs` loads no dependency, and refuses a
  bundle that is not the tagged commit's, for the runtimes the apps declare at
  that commit and the previous ones, dated by that commit, with files that are what the manifest
  says.

Every architecture's image build then takes that same signed output. A tag
whose bundles cannot be signed fails, it does not ship without them.

What the signature does not cover: the building job runs the apps'
dependencies, and one of them could alter the JavaScript before it is signed.
The signing job checks the shape, the commit and the date of a bundle, not
what its bytecode does. The defence is the frozen lockfile and the review of
every dependency bump.

Images built from a branch or by hand carry no bundle. A bundle signed for a
branch would be accepted by every released app, from any server, and raise
its floor above the releases.

The signing job runs in the GitHub environment `client-update-signing`, which
holds the two secrets `EVEY_CLIENT_UPDATE_SIGNING_KEY` and
`EVEY_CLIENT_UPDATE_SIGNING_CERT` (both PEM files, whole) and only lets
`v*.*.*` tags in: a branch that edits the workflow cannot read them. Replace
both when the signing certificate is renewed.

No private key ever enters the repository or an image, and keys are only ever
given as file paths.

<!-- sources
routes and what the server serves: internal/adapters/driving/http/client_update_handler.go ; internal/adapters/driving/http/client_update_handler_test.go ; internal/config/config.go - EVEY_CLIENT_UPDATES_DIR
following the active server, restart prompt, launch guard: frontend/packages/client/src/native/clientUpdates.ts - followClientUpdateSource, clientUpdateBootGuard, clientUpdateMarkSettled ; frontend/packages/client/src/native/clientUpdates.test.ts ; i18n common.clientUpdate.*
floor, launch by release, certificates, dropped inputs: frontend/patches - the expo-updates patch
build checks: frontend/scripts/check-expo-updates-patch.mjs ; Dockerfile
keys and publication: frontend/scripts/client-update-certificate.sh ; frontend/scripts/build-client-update.mjs ; frontend/scripts/previous-runtime-tree.mjs ; frontend/previous-runtime/runtime.json ; frontend/scripts/sign-client-update.mjs ; .github/workflows/ci.yml (client-updates-build, client-updates-sign)
-->
