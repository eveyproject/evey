# Writing a plugin

This page takes a developer from a clone of Evey to a plugin running on a
local server, then to a signed package other administrators can install. The
tutorial in [section 3](#3-your-first-plugin-step-by-step) is the happy path;
the rest is reference you will come back to. The calls and fields themselves
are in the [Plugin API reference](api-reference.md).

```mermaid
flowchart LR
  subgraph server["Evey server"]
    host["HostService<br/>checks every call against<br/>the declared permissions"]
    ui["Web interface<br/>plugin slots"]
  end
  subgraph plugin["Plugin, in its sandbox"]
    backend["PluginService<br/>your backend process"]
    front["Frontend module<br/>isolated iframe"]
  end
  backend <-->|"gRPC over a Unix socket"| host
  front <-->|"postMessage bridge"| ui
  host -->|"Fetch: declared hosts only"| net(("Internet"))
```

A plugin is a ZIP with a `plugin.yaml` at its root and a backend process the
server starts in a sandbox. The process serves a small gRPC service on a Unix
socket and calls the server back on another one. It may also ship an interface
module, drawn in a sandboxed frame of the page, and talk to the outside world
only through the server, to the hosts it declared.

## 1. Prerequisites

| Tool | Why |
|---|---|
| Go 1.27, Node.js 22 with pnpm, Docker with Compose | The dev stack (`make dev`) builds the server and the web app. |
| `bubblewrap` (`bwrap`) | Only for the `bubblewrap` and `strict` sandbox modes. The default `auto` mode uses Landlock and needs nothing on a kernel 5.13 or later. |
| [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) | To sign your package before distributing it ([section 7](#7-sign-your-plugin)). Not needed to develop. |

Pick the language of your plugin. The entrypoint names what runs it: a
runtime of the image (`node main.js`, `python3 main.py`, `java -jar
plugin.jar`, `dotnet plugin.dll`) or a binary the package ships (`go`, with the
`native-binary` permission). The default image carries Python, Node.js, PHP,
Ruby and Lua; the `-nodejs` image keeps Python and Node.js and the `-lean`
image keeps Python only. Any other runtime is added to the image
([below](#a-runtime-the-image-does-not-carry)). A plugin whose entrypoint names
a command the image lacks, and that its package does not ship, is refused at
install.

What each image gives a plugin, by `language`:

| `language` | Images | Interpreter | gRPC provided by the image | What the package brings |
|---|---|---|---|---|
| `python` | default, `-nodejs`, `-lean` | Python 3.13 | `grpcio`, `protobuf` | Its code. The server copies the generated stubs next to the entrypoint. |
| `nodejs` | default, `-nodejs` | Node.js 24 from 0.1.21, 20 up to 0.1.20 | `@grpc/grpc-js` 1.14.7, `@grpc/proto-loader` 0.8.1, from 0.1.9 | Its code. Up to 0.1.8, both gRPC modules in its `node_modules`. |
| `php` | default | PHP 8.4 | none | A gRPC implementation and the stubs it generated. |
| `ruby` | default | Ruby 3.3 | none | A gRPC implementation and the stubs it generated. |
| `lua` | default | Lua 5.4 | none | A gRPC implementation and the stubs it generated. |
| `bash`, `sh` | all three | bash 5.2, dash | none | Whatever serves the gRPC socket. |
| `go` | all three | none, compiled | not needed | A static binary, with the `native-binary` permission. |

Node.js is the upstream binary of the long-term support line the table
names, pinned in the image build. The other interpreters and the Python
modules are the packages of the Debian
release the image is built on, so their major versions only move with that
release; the two Node.js modules are pinned in
`docker/plugin-runtime-node/package.json`. The image build fails when one of
them cannot be loaded, so an image never ships without what this table
promises.

The gRPC contract is one file, `proto/plugin/v1/plugin_api.proto`. Only
the Python SDK ships generated stubs; the other languages under
`sdk/<language>/` hold the `.proto`. The server copies the files of your
language next to your entrypoint when the plugin starts. The image provides
`grpcio` to Python plugins, so a Python plugin has nothing to vendor. The
`nodejs` and `full` images provide `@grpc/grpc-js` and `@grpc/proto-loader`
to Node.js plugins the same way. The images up to 0.1.8 do not: a Node.js
plugin that must also run on them keeps both in the `node_modules` of its
package, and one that relies on the image says so with `min_evey_version`.
A `node_modules` shipped in the package always wins over the image's. For
another language, generate stubs with `protoc` and ship them in the ZIP:

```bash
protoc --proto_path=proto \
       --<lang>_out=OUT_DIR --grpc_<lang>_out=OUT_DIR \
       proto/plugin/v1/plugin_api.proto
```

`make plugin-sdk` regenerates the shipped stubs; each `sdk/<lang>/README.md`
names the gRPC plugin its language needs.

### A runtime the image does not carry

Install the runtime in an image built on top of Evey's, and use that image in
your `compose.yaml`. The server starts any command on its `PATH`, so nothing
else changes. Two examples, a JRE for plugins shipped as a `.jar` and the .NET
runtime for plugins shipped as a `.dll`:

```dockerfile title="Dockerfile"
FROM eveyproject/evey:latest

# Java: plugins shipped as a .jar, started by "java -jar plugin.jar"
# (the JRE's install script links its manual page, a slim image has no man1)
RUN mkdir -p /usr/share/man/man1 \
    && apt-get update && apt-get install -y --no-install-recommends openjdk-21-jre-headless \
    && rm -rf /var/lib/apt/lists/*

# .NET: plugins shipped as a .dll, started by "dotnet plugin.dll"
RUN curl -fsSL https://packages.microsoft.com/config/debian/13/packages-microsoft-prod.deb -o /tmp/ms.deb \
    && dpkg -i /tmp/ms.deb && rm /tmp/ms.deb \
    && apt-get update && apt-get install -y --no-install-recommends dotnet-runtime-8.0 \
    && rm -rf /var/lib/apt/lists/*
```

The plugin's manifest names the runtime in its entrypoint. A `.jar` or a
`.dll` cannot be read by the static analysis, so the package declares
`native-binary`, like a compiled Go plugin:

```yaml title="plugin.yaml"
language: java                  # a label: no stubs are copied for it
entrypoint: java -jar plugin.jar
permissions:
  - native-binary
```

The package brings its gRPC implementation (grpc-java inside the `.jar`,
Grpc.Net inside the `.dll` folder). In the sandbox the plugin sees, beyond the
usual system directories, the runtime's install directory when it lives
under `/opt` and the directories of `/etc` the runtime's package
links to (`/etc/alternatives`, `/etc/java-21-openjdk`), nothing more. A
runtime installed anywhere else outside the system directories, or in a
directory that also holds the plugins or the server, is refused: install it
under `/usr` or in a directory of its own under `/opt`. The JVM
and the .NET garbage collector size their heap from the plugin's memory limit
(**Max memory (MiB)** in **Resource limits**), not from the host's memory; an
`-Xmx` on the entrypoint still takes precedence for Java.

## 2. Bring up Evey locally

```sh
git clone git@github.com:eveyproject/evey.git
cd evey
cp .env.dev.example .env.dev   # then set MEDIA_DIR, EVEY_DB_PASSWORD, MEILI_MASTER_KEY
make setup                      # once: adds evey.test to /etc/hosts
make dev                        # postgres, meilisearch, the server (Air), the web app (Vite)
```

Open `https://evey.test`. The setup wizard creates the administrator account
on first launch, as described in [First setup](../getting-started/first-setup.md).
In this dev stack, plugin files land in `./plugins/<plugin-id>/`, mounted as
`/data/plugins` in the container.

## 3. Your first plugin, step by step

The example `examples/plugins/nodejs-example` is the smallest complete plugin:
it serves `PluginService`, dials `HostService`, and writes a line in its log
when the server starts it. We copy it, change one thing, and install it.

1. **Copy the example.**

    ```sh
    cp -r examples/plugins/nodejs-example ~/hello-plugin
    cd ~/hello-plugin
    ```

2. **Give it a name.** Edit `plugin.yaml`:

    ```yaml title="plugin.yaml"
    name: hello-plugin          # unique, kebab-case
    kind: plugin
    version: 1.0.0              # semver: bump it at every upload
    description: Says hello in its log
    author: you
    language: nodejs            # the runtime the server must have
    entrypoint: node main.js    # the command line the server runs
    permissions:
      - api.library             # lets the backend read media items
    ```

    `language` tells the server which stubs to copy; `entrypoint` is what it
    runs, in the plugin's directory, with the environment of the next step.
    Its first word is a command of the image (`node`) or a file of the
    package.

3. **Read `main.js`.** The server passes three variables to the process:
   `EVEY_PLUGIN_ID`, `EVEY_PLUGIN_SOCK` (the socket *your* process must listen
   on, serving `PluginService`) and `EVEY_HOST_SOCK` (the socket you dial to
   call `HostService`). The example loads `plugin_api.proto` from its own
   directory, where the server copied it, and implements the five methods of
   `PluginService`. Change the message in `Initialize`:

    ```js title="main.js (excerpt)"
    Initialize(call, callback) {
      hostLog("LOG_LEVEL_INFO", `hello from ${process.env.EVEY_PLUGIN_ID}`);
      callback(null, { success: true });
    },
    ```

    New code reads an event's payload from `payload_json` and its date from
    `occurred_at`, and answers in a typed field or in `result_json`; the
    `google.protobuf.Struct` fields are deprecated but still filled and
    read. A plugin that sends one gets a **Deprecated API** badge on its
    card ([types and deprecated fields](api-reference.md#types-and-deprecated-fields)).

4. **Zip it.** The manifest must sit at the root of the archive, not in a
   sub-directory:

    ```sh
    zip -r ../hello-plugin.zip . -x ".*"
    ```

5. **Install it.** In **Admin → Plugins**, **Install Plugin**, choose the ZIP
   and **Preview & Install**: the preview lists `api.library` and the result
   of the static analysis. Through the API, the same upload is:

    ```sh
    curl -F "plugin=@hello-plugin.zip" \
         -H "Authorization: Bearer $EVEY_TOKEN" \
         https://evey.test/api/v1/admin/plugins/upload
    ```

6. **Read the log.** On the plugin's card, **Logs** shows the line written by
   `Initialize`. `docker compose logs evey` carries the server side of the
   same start, under the plugin's id.

7. **Iterate.** Change the code, bump `version`, zip again and use **Update
   from source…** on the card. An upload with the same or a lower version is
   refused; a new permission in the manifest triggers the consent step the
   administrator must approve.

What you have is the whole backend contract. From here, a plugin grows in
three directions: calling the server (`HostService`, section 4), drawing an
interface (section 5), and reaching the outside world (section 6).

## 4. Call the server from the backend

Every `HostService` call carries the plugin's identity: the server checks the
process on the socket by its PID, and an interceptor refuses any call whose
permission the manifest does not declare. Three groups need no permission at
all:

- `Log` writes to the plugin's log, shown on its card;
- `GetConfig` reads the values the administrator set in **Config** (declared
  in `config_schema`), `SetConfig` lets the plugin keep its own keys there;
- `GetData` / `SetData` / `DeleteData` / `ListDataKeys` is the plugin's
  private key/value store, wiped at uninstall. It is stored in clear: a
  credential goes in a config field marked secret (`type: password` or
  `secret: true`), which the server encrypts at rest.

`GetMediaItem` and `ListMediaItems` need `api.library` or `media.read`;
`Fetch` needs `network`, `FetchLan` needs `network.lan` and
`ImportWatchHistory` needs `history.import`. The full table, with the methods declared in the
contract but not served yet, is in the
[API reference](api-reference.md#hostservice-what-the-plugin-can-call).

## 5. Add an interface

An interface is a JavaScript module the page loads in a sandboxed frame, in
one of the slots the server allows. Declare where the files are and where the
module goes:

```yaml title="plugin.yaml"
web_root: dist               # the directory served as static assets
frontend:
  - slot: home.section       # see the slot list
    src: dist/index.js       # must be under web_root
```

The module gets a `window.evey` bridge: `evey.onInit` hands it the plugin's
config, the locale, the theme and the surface it landed on; `evey.resize`,
`evey.toast` and `evey.navigate` act on the page within fixed limits; and,
when the manifest declares `prefs` or `public`, `evey.prefs.*` and
`evey.media.*` reach the server through a short-lived token the host holds for
the frame. [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) is a complete widget with a build step;
`examples/plugins/data-demo` shows `prefs`, `public` and the `admin.nav` slot.
The bridge and the slots are described in the
[API reference](api-reference.md#frontend-api).

A plugin that only shows information and a few buttons can skip the module
altogether: it declares the slot under `sdui`, answers a request with a JSON
document, and every app draws it with its own components, the television
included. See [Native interface](native-ui.md).

## 6. Reach the outside world

A plugin process can open no socket to the internet, in every mode where the
launcher runs (`basic` without the launcher only denies `execve`). The
only way out is the `Fetch` call of `HostService`: the server checks the
target against the manifest, then performs the request itself.

```yaml title="plugin.yaml"
permissions:
  - network
external_fetch:
  - api.open-meteo.com       # bare hostnames: no scheme, no wildcard, no IP
```

`network` without `external_fetch` is refused at install. At run time the
broker accepts `http` and `https`, `GET` and `HEAD`, answers up to 8 MiB
within 20 seconds, and refuses private or reserved addresses even through a
redirect. The frame of the interface gets the same host list as its
`connect-src`, so a widget may call those hosts directly over `https`. The
rules are in [Permissions and slots](security-model.md#external-fetch-rules).

!!! note "Hosts are a contract with the administrator"
    The administrator sees the host list at update and on the Security
    Dashboard, and must approve any addition at update. Keep it to what the plugin needs, and say in your
    README what each host receives.

### Servers of the administrator's network

`Fetch` refuses private addresses, so a plugin that talks to a server of the
administrator's own network (a Jellyfin, a Plex, a NAS) declares `network.lan`
instead. The manifest names no host: which servers is the administrator's
choice, made on the plugin's card after the install. Each server is a
*source*: a label, an address, an API key and how it is sent, and optionally
its kind (`jellyfin`, `plex`, or empty when the plugin finds out itself). The
administrator may grant several.

```yaml title="plugin.yaml"
permissions:
  - network.lan
```

The plugin then calls `FetchLan` with a path, never a URL, and the
`source_id` of the source to read; the server adds the scheme, the host, the
port and the key. The `history.users` and `history.export` events give the
`source_id` (and the `server_kind`) in their payload. An empty `source_id`
works only when the plugin holds exactly one source; with several, the call
answers `FAILED_PRECONDITION` ("several sources: say which one"):

```js title="main.js (excerpt)"
host.FetchLan({ source_id: payload.source_id, path: "/System/Info", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err && err.code === grpc.status.FAILED_PRECONDITION) {
    // no server granted yet, or its address changed: tell the administrator
  }
});
```

The plugin never learns where a server is nor what its key is, so it
cannot send them elsewhere. Say in your README which server the plugin
expects, which key it needs (an API key, a token) and whether it goes in a
header or a query parameter, so that the administrator fills the form
right. Until a server is granted, every call answers `FAILED_PRECONDITION`:
show that state rather than retrying in a loop. Revoking a source makes the
host forget its import mapping and its last report. The rules, the limits and
the error codes are in
[Permissions and slots](security-model.md#lan-destination-rules).

## 7. Sign your plugin

!!! info "What a signature proves"
    A signature says the ZIP the administrator installs is byte for byte the
    one **you** published. Your public key travels inside the package
    (`cosign.pub` at the ZIP root), and Evey pins its fingerprint to the
    plugin at install: an update signed with another key, or no longer
    signed, is refused until the administrator accepts the change. It says
    nothing about what the plugin does: the permissions, the hosts and the
    analysis of the preview still apply. Evey checks it offline and in
    process (ECDSA P-256 over the SHA-256 of the ZIP, the format `cosign
    sign-blob --key` produces): no `cosign` binary on the server, no network,
    no transparency log.

You need [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) on your
machine only.

Use cosign 2: cosign 3 refuses `--tlog-upload=false` without a signing
configuration, and the commands below are the ones Evey's format is checked
against.

1. **Once: generate a key pair.**

    ```sh
    # choose a real passphrase; cosign.key stays private, never commit it
    COSIGN_PASSWORD="your-passphrase" cosign generate-key-pair
    # -> cosign.key (private) and cosign.pub (the file you hand out)
    ```

2. **At each release: put your public key at the root of the plugin, zip,
   then sign** the exact file you will distribute.

    ```sh
    cp cosign.pub hello-plugin/cosign.pub
    cd hello-plugin && zip -r ../hello-plugin.zip . && cd ..

    COSIGN_PASSWORD="your-passphrase" cosign sign-blob \
      --key cosign.key --tlog-upload=false --yes \
      --output-signature hello-plugin.zip.sig \
      hello-plugin.zip
    ```

3. **Check it before shipping**, with the same verification the server does:

    ```sh
    cosign verify-blob --key cosign.pub --signature hello-plugin.zip.sig \
      --insecure-ignore-tlog hello-plugin.zip      # -> Verified OK
    ```

4. **Publish the two files together**: `hello-plugin.zip` (your public key is
   inside) and `hello-plugin.zip.sig`, next to each other, so an install by
   URL finds the signature at `<url>.sig`. Put the key's fingerprint
   (`sha256:...`, shown by Evey on the plugin card) in your README and release
   notes, so administrators can compare it before trusting the key.

On the instance that installs it, the administrator chooses the ZIP in
**Admin → Plugins** and, in **Signature file (.zip.sig, optional)**, its
`.zip.sig`; through the API, the signature is the `sig` field of the upload.
Evey verifies the package against the key it carries and shows one of:

- **Signed by <publisher>**: the key is in the instance's **Trusted
  publishers** list.
- **Signed, unknown key sha256:...**: the signature is good, the key is not
  trusted yet. One click, **Trust this key**, adds it to the list under a name.
- **Unsigned**, or **Invalid signature**.

The policy decides what happens: `EVEY_PLUGINS_COSIGN_POLICY=enforce`
(default) admits trusted keys only, so an unsigned package does not install;
`warn` records the verdict and lets every install through. The administrator
installing your plugin sees your key in the install preview and trusts it
there with one click, then installs. Whatever the policy, an update whose key differs from the installed
version, or that drops the signature, is refused until the administrator
ticks **The publisher changed, I accept the new key** in the update dialog.
`EVEY_PLUGINS_COSIGN_PUBLIC_KEY` is optional: it seeds the trusted list with
one key at boot (marked as the server operator's).

Things that trip people up:

- **Any change to the ZIP breaks the signature**, even re-zipping the same
  files. Sign the file you distribute, and sign again for every version.
- **Keep the same key** from one version to the next. A new key is a new
  publisher for every administrator who installed you: they will be asked to
  accept it. Rotate on purpose, and say so in your release notes.
- **Only ECDSA P-256 keys are accepted**, which is what `cosign
  generate-key-pair` makes. Keyless signing and KMS references are not
  verified.
- A `.sig` without `cosign.pub` in the ZIP, or the other way round, counts as
  **Unsigned**.
- A wrong key, a tampered ZIP and a missing `.sig` all read as a failed
  signature: under `enforce`, the install or the update is refused.

## 8. What the installer checks, in order

Every step can refuse the package; the administrator sees the reason, and the
server log carries the detail.

1. **Manifest.** `plugin.yaml` is read straight out of the ZIP: required
   fields, semver, known permissions and capabilities, slots in the allowed
   list, `external_fetch` entries that are bare hostnames, `web_root` present
   when `frontend` is declared. The entrypoint must be able to start: its
   first word is a file of the package or a command of the image, and a
   script started through its shebang (`entrypoint: main.py`) needs the
   interpreter of its `language` in the image.
2. **Version and escalation.** For a plugin already installed, the new
   version must be higher, and any new permission, capability, slot or host
   stops the install here until the administrator approves the difference
   (`accept_permission_changes=true` on the upload route).
3. **Signature and hash.** The signature is verified against the `cosign.pub`
   the package carries, unless the policy is `off`; a failure blocks only
   under `enforce`. The hash of the ZIP is
   recorded, and checked again when an update previewed earlier is applied.
4. **Extraction** into a staging directory: at most 5,000 entries, 100 MB per
   file, 500 MB in total, a compression ratio of 100:1, no symbolic link, no
   path leaving the archive. An update never touches the running version
   until every later step passes.
5. **Themes only:** the stylesheet is sanitized and written back, and a
   `theme.js` that matches a forbidden pattern refuses the package.
6. **Static analysis** of every text file: a critical finding refuses the
   package; the `deserialization` and `obfuscation` warnings refuse it too,
   and `native_code`, compiled binaries and embedded archives refuse it unless
   the manifest declares `native-binary`.
7. **Persist and start.** The staging directory is swapped into place, the
   row is written, and the process is started.

What the analysis looks for is listed in
[Plugin sandbox and threat model](../SECURITY.md#static-analysis). Comments
are stripped before the analysis, so a commented-out line is not reported.

## 9. What your process runs under

The server starts the process under a lower CPU priority, with a memory
ceiling, a limit on processes and threads, and a size limit on its directory;
a monitor stops a plugin that exceeds them. The defaults are 256 MiB, 64
processes and 100 MiB, adjustable by the administrator in **Admin → Plugins →
Resource limits**. Without the `subprocess` permission, the process cannot
spawn children, whatever the language; threads work.

In every mode where the launcher runs, the sandbox confines the filesystem to
the plugin's directory and cuts every network socket (`basic` without the
launcher only denies `execve`). Which mode is in force depends on the host,
not on the plugin: [Plugin sandbox and threat model](../SECURITY.md#sandbox-modes)
describes them, and [Plugin sandbox setup](sandbox-deployment.md) tells an
administrator which to pick.

## 10. Distribute a plugin

There is no catalog. Publish the plugin as releases of its own GitHub
repository: an administrator then installs it by pasting the repository link,
`https://github.com/<owner>/<repo>`, and the plugin follows the repository for
its updates ([Automatic updates](../plugins.md#automatic-updates)). A ZIP
uploaded or linked from anywhere else installs too, but follows nothing.

- Name the repository `evey-plugin-<name>`, or `evey-theme-<name>` for a
  theme: a search on those prefixes finds every plugin.
- Tag each release `v` + the manifest's `version`, and attach exactly one
  `.zip`, its `.sig` (section 7) and its `.sha256` (`sha256sum` output). When
  there is no `.sha256`, the digest GitHub publishes for the asset is used.
- Keep the manifest's `name` from one release to the next: it is what an
  update is matched on. `display_name` can change freely.
- Sign every release with the same key. A release installs on its own only
  when it is signed by the key Evey pinned at install and asks for nothing
  new; an unsigned plugin always waits for the administrator.
- A release that asks for a new permission, capability, slot or host waits for
  the administrator's approval: say why in its notes. So does a release that
  changes the manifest's `kind` or `language`, and a pre-release
  (`1.2.0-beta.1`) never installs on its own.
- Renaming or transferring the repository is fine: Evey follows it by its
  permanent GitHub id.
- State the permissions and the `external_fetch` hosts in your README: the
  administrator sees the permissions at install and the hosts at update and on
  the Security Dashboard, and has to approve them; a surprise
  there is the first reason an install is refused.

The Evey project's plugins publish this way, with a release workflow you can
copy: [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather/blob/main/.github/workflows/release.yml)
builds a reproducible ZIP, signs it with a key kept in the repository's
secrets, and publishes the ZIP, the `.sig` and the `.sha256` when a version
tag is pushed.

## 11. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `plugin (language "nodejs", entrypoint "node main.js") cannot run on this image: the entrypoint runs "node", which is neither installed in this image nor shipped by the plugin` | The image lacks the runtime the entrypoint names. | Use the default or `-nodejs` image, [add the runtime to the image](#a-runtime-the-image-does-not-carry), or write the plugin in Python. |
| `manifest: external_fetch entry "*.tmdb.org" is a wildcard - use explicit hostnames` | Wildcards are refused at install, no exceptions. | List every hostname you need (`api.tmdb.org`, `image.tmdb.org`). |
| `manifest: frontend slot "admin.section" not allowed` | The slot is outside the allowed list. | Pick a slot from the [slot list](api-reference.md#slots); `admin.nav` is the only admin-area slot. |
| `manifest: network permission requires non-empty external_fetch` | `network` declared without hosts. | Add the hosts, or drop the permission. |
| `FetchLan` answers `FAILED_PRECONDITION` | No server is granted to the plugin, the grant was revoked (an update that changed the permissions revokes it), or the server's name now resolves to another address. | On the plugin's card, grant the server, or confirm its new address. |
| "Version 1.0.0 is already installed" (upload answers `409`, code `plugin_version_installed`, or `plugin_version_older` for an older ZIP) | The ZIP carries the installed version, or an older one. | Bump `version` above the installed one, or uninstall first. |
| `signature does not match the package and its signing key` | The `.sig` was made with another key, or the ZIP changed after signing. | Re-sign the exact ZIP with the private key matching the `cosign.pub` inside it. |
| `plugin blocked: theme.js contains forbidden pattern` | The theme script scanner matched a banned API. | A theme may only call `evey.theme.*`: see [Themes](../themes.md#what-the-scanner-refuses). |
| The log ends with `memory quota exceeded (... MB > ... MB)` | The monitor stopped the plugin past its memory limit. | Lower memory usage, or raise **Max memory (MiB)** in **Resource limits**. |
| `bwrap: ... permission denied` | `bubblewrap` mode inside Docker, blocked by the container's seccomp or AppArmor profile. | Keep the default `auto` mode. Otherwise see [Plugin sandbox setup](sandbox-deployment.md). |
| The interface module does not appear | The plugin is disabled, the slot is misspelled, or `src` is not under `web_root`. | Check the card's state, the slot name, and the `/api/v1/plugins/<id>/assets/...` requests in the browser's network panel. |

<!-- sources
runtimes, image variants: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint, shebangInterpreters ; launcher_resolve.go - lookupLauncher, computeRuntimeReadPaths, runtimeRootExposable ; runner_start.go - resolveCommand, buildPluginEnv (JAVA_TOOL_OPTIONS, DOTNET_GCHeapHardLimit) ; runner_landlock.go - safeProcFiles ; internal/app/plugin/install.go - parseAndValidateManifest ; Dockerfile (RUNTIMES lean/nodejs/full) ; added runtimes measured by pluginrunner/runner_runtimes_test.go - TestRuntimeLaunchers (scripts/plugin-runtimes-itest.sh, testdata/runtimes/Dockerfile)
stubs copied at start, NODE_PATH: internal/adapters/driven/filesystem/plugin_fs.go - CopySDKStubs ; internal/adapters/driven/pluginrunner/runner_start.go ; sdk/python/README.md ; examples/plugins/nodejs-example/package.json ; docker/plugin-runtime-node/package.json ; Dockerfile (plugin-runtime-node stage)
dev stack: DEV.md (Quick Start) ; Makefile - setup, dev ; docker-compose.yml (evey-data/plugins:/data/plugins)
example: examples/plugins/nodejs-example/main.js, plugin.yaml
env vars: internal/adapters/driven/pluginrunner/runner_start.go (EVEY_PLUGIN_ID, EVEY_PLUGIN_SOCK, EVEY_HOST_SOCK)
upload route, fields: internal/adapters/driving/http/plugin_asset_handler.go (plugin, sig, accept_permission_changes)
host RPC permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; peer auth: internal/adapters/driving/pluginhost/peer_creds.go
host RPCs: internal/adapters/driving/pluginhost/host_server.go - Log, GetConfig, SetConfig, GetData ; fetch.go - Fetch (GET/HEAD, maxFetchBytes, fetchTimeout) ; fetch_lan.go - FetchLan
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge
cosign: internal/adapters/driven/pluginrunner/cosign.go - NewCosignVerifier, readPackageKey, verifyBlobSignature ; cosign 3 vs --tlog-upload=false: release run of the project's plugin repositories (cosign-installer default) ;
distribution, repository links: internal/app/plugin/install_source.go - resolveInstallSource ; internal/adapters/driven/pluginrelease/github.go - Latest (one .zip, .sha256 or asset digest) ; internal/app/plugin/auto_update.go ; internal/config/config.go - CosignPolicy validation
install order: internal/app/plugin/install.go - installLocalZip, parseAndValidateManifest, resolveExistingPlugin, verifyPluginIntegrity, extractPluginToStaging, validateStagedPlugin, checkEscalatedWarnings, swapAndPersistPlugin ; update.go - ApplyUpdate ; zip limits: docs/SECURITY.md (ZIP extraction)
resource limits: internal/config/config.go - Plugins ; internal/adapters/driven/pluginrunner/runner_resmon.go ; i18n admin.plugins.resourceLimits.*
error texts: internal/adapters/driven/pluginrunner/manifest.go ; internal/domain/plugin/model.go ; internal/app/plugin/install.go ; cosign.go ; runner_resmon.go
-->
