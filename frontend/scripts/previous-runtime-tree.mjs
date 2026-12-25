#!/usr/bin/env node
// Lays out the frontend as the previous native runtime needs it: this
// checkout's code, with the dependencies the store builds still in use were
// made with. build-client-update.mjs --previous-runtime builds from it.
//
//   node scripts/previous-runtime-tree.mjs --out <dir> [--update-lock yes]
//
// frontend/previous-runtime/ holds only what differs (docs/client-updates.md):
// the runtime versions and the pinned dependencies (runtime.json), the
// lockfile and the patches.
// --update-lock resolves the lockfile again and writes it back: needed after
// any dependency change in the apps, or the frozen install below refuses it.
//
// The API client (pnpm --filter @evey/api run generate) must exist already.

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const FRONTEND = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const REPO = path.resolve(FRONTEND, "..");
const PREVIOUS = path.join(FRONTEND, "previous-runtime");
const GENERATED = "frontend/packages/api/src/generated";

// React Native names the instance a ref holds since the current runtime; the
// previous one uses the component's own type. Types only: a value the previous
// React Native lacks must still fail the type check there.
const INSTANCE_TYPES = `
export type ViewInstance = import("react").ComponentRef<typeof import(".").View>;
export type ScrollViewInstance = import("react").ComponentRef<typeof import(".").ScrollView>;
export type TextInputInstance = import("react").ComponentRef<typeof import(".").TextInput>;
`;

function fail(message) {
  console.error(`previous-runtime-tree: ${message}`);
  process.exit(1);
}

const args = {};
const argv = process.argv.slice(2);
for (let i = 0; i < argv.length; i += 2) {
  if (!argv[i].startsWith("--") || argv[i + 1] === undefined) fail(`bad argument at position ${i + 1}`);
  args[argv[i].slice(2)] = argv[i + 1];
}
if (!args.out) fail("--out is required");
const out = path.resolve(args.out);
if (out === REPO || out.startsWith(REPO + path.sep)) fail("--out must be outside the repository");
if (fs.existsSync(out) && fs.readdirSync(out).length > 0) fail("--out must be a new or empty directory");
if (!fs.existsSync(path.join(REPO, GENERATED))) fail("the API client is not generated (pnpm --filter @evey/api run generate)");

const readJson = (file) => JSON.parse(fs.readFileSync(file, "utf8"));
const writeJson = (file, value) => fs.writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`);
const runtime = readJson(path.join(PREVIOUS, "runtime.json"));

const tracked = execFileSync("git", ["ls-files", "-z", "frontend", "i18n"], { cwd: REPO, encoding: "utf8", maxBuffer: 64 << 20 })
  .split("\0")
  .filter((file) => file && !file.startsWith("frontend/previous-runtime/") && !file.startsWith("frontend/patches/"));
for (const file of tracked) {
  if (fs.existsSync(path.join(REPO, file))) fs.cpSync(path.join(REPO, file), path.join(out, file));
}
fs.cpSync(path.join(REPO, GENERATED), path.join(out, GENERATED), { recursive: true });

const tree = path.join(out, "frontend");
for (const [file, pins] of Object.entries(runtime.dependencies)) {
  const manifest = readJson(path.join(tree, file));
  for (const [name, version] of Object.entries(pins)) {
    const section = manifest.devDependencies?.[name] !== undefined ? "devDependencies" : "dependencies";
    if (version === null) delete manifest[section][name];
    else manifest[section][name] = version;
  }
  writeJson(path.join(tree, file), manifest);
}
const root = readJson(path.join(tree, "package.json"));
Object.assign(root.pnpm.overrides, runtime.overrides);
root.pnpm.patchedDependencies = runtime.patchedDependencies;
writeJson(path.join(tree, "package.json"), root);
fs.cpSync(path.join(PREVIOUS, "patches"), path.join(tree, "patches"), { recursive: true });
fs.copyFileSync(path.join(PREVIOUS, "previous-pnpm-lock.yaml"), path.join(tree, "pnpm-lock.yaml"));

for (const [app, { runtimeVersion }] of Object.entries(runtime.apps)) {
  const appJson = path.join(tree, "apps", app, "app.json");
  const config = readJson(appJson);
  config.expo.runtimeVersion = runtimeVersion;
  writeJson(appJson, config);
}

const updateLock = args["update-lock"] === "yes";
try {
  execFileSync("pnpm", ["install", updateLock ? "--no-frozen-lockfile" : "--frozen-lockfile"], { cwd: tree, stdio: "inherit", env: { ...process.env, CI: "true" } });
} catch {
  fail(updateLock ? "the install failed" : "the install failed; after a dependency change, run make previous-runtime-lock and commit frontend/previous-runtime/previous-pnpm-lock.yaml");
}
for (const app of Object.keys(runtime.apps)) {
  const reactNative = path.dirname(createRequire(path.join(tree, "apps", app, "package.json")).resolve("react-native/package.json"));
  const types = path.join(reactNative, "types", "index.d.ts");
  const content = fs.readFileSync(types, "utf8");
  // Replaced, not written in place: pnpm links these files to its shared store.
  fs.rmSync(types);
  fs.writeFileSync(types, `${content.replace(INSTANCE_TYPES, "")}${INSTANCE_TYPES}`);
}
if (updateLock) fs.copyFileSync(path.join(tree, "pnpm-lock.yaml"), path.join(PREVIOUS, "previous-pnpm-lock.yaml"));
console.log(`previous runtime (${Object.values(runtime.apps).map((app) => app.runtimeVersion).join(", ")}) laid out in ${tree}`);
