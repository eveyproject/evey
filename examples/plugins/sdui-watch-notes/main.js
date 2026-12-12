/**
 * Evey example plugin - an interactive native panel (server-driven UI).
 *
 * On a title's page, each viewer gives the title a verdict with buttons. The
 * verdict is kept in the plugin's own data store, one entry per viewer.
 *
 * Evey sends this process two events and waits for a document each time:
 *
 *   "sdui.render": a client shows the slot.
 *   "sdui.action": the viewer pressed a button whose action is "invoke".
 *
 *   payload_json: {"slot": "media.detail.sidebar", "schema_version": 1,
 *                  "surface": "web"|"mobile"|"tv"|"other", "locale": "fr",
 *                  "context": {"media_id": "...", "library_id": ""},
 *                  "user": {"id": "...", "profile_id": "..."},     (api.user)
 *                  "action": {"name": "verdict", "params": {...}}} (sdui.action)
 *   answer:       {handled: true, result_json: "<the document, a JSON object>"}
 *
 * The document is data, never code: Evey validates it, and each client draws
 * it with its own components. See surface.js for the document and the action.
 */
const grpc = require("@grpc/grpc-js");
const protoLoader = require("@grpc/proto-loader");
const path = require("path");
const { buildDocument, applyAction, parseNote, emptyNote, noteKey } = require("./surface");

const PLUGIN_SOCK = process.env.EVEY_PLUGIN_SOCK || "/tmp/evey/plugins/sdui-watch-notes.sock";
const HOST_SOCK = process.env.EVEY_HOST_SOCK || "/tmp/evey/plugins/evey-host.sock";

// plugin_api.proto is copied next to main.js by the installer.
const pkgDef = protoLoader.loadSync(path.join(__dirname, "plugin_api.proto"), {
  keepCase: true,
  longs: String,
  enums: String,
  defaults: true,
  oneofs: true,
});
const proto = grpc.loadPackageDefinition(pkgDef).plugin.v1;
const host = new proto.HostService(`unix://${HOST_SOCK}`, grpc.credentials.createInsecure());

const log = (level, message) => host.Log({ level, message, fields: {} }, () => {});

// The plugin's own key/value store: no permission, wiped at uninstall.
const getData = (key) => new Promise((resolve, reject) => host.GetData({ key }, (err, res) => (err ? reject(err) : resolve(res))));
const setData = (key, value) => new Promise((resolve, reject) => host.SetData({ key, value }, (err) => (err ? reject(err) : resolve())));

function readPayload(evt) {
  try {
    const value = JSON.parse(evt.payload_json || "{}");
    return value && typeof value === "object" && !Array.isArray(value) ? value : {};
  } catch {
    return {};
  }
}

async function loadNote(key) {
  if (!key) return emptyNote();
  const res = await getData(key);
  return res && res.found ? parseNote(res.value) : emptyNote();
}

// The document for a render, or for an action once it is applied.
async function answer(evt) {
  const request = readPayload(evt);
  const key = noteKey(request);
  let note = await loadNote(key);
  if (evt.event_type === "sdui.action" && key) {
    const next = applyAction(note, request.action);
    if (next && next !== note) {
      await setData(key, JSON.stringify(next));
      note = next;
    }
  }
  // An action always answers the document as it now stands, changed or not.
  return buildDocument(request, note);
}

const pluginImpl = {
  Initialize(_call, callback) {
    callback(null, { success: true });
  },
  Shutdown(_call, callback) {
    callback(null, {});
    setTimeout(() => process.exit(0), 200);
  },
  OnEvent(call, callback) {
    const type = call.request.event_type;
    if (type !== "sdui.render" && type !== "sdui.action") {
      return callback(null, { handled: false });
    }
    answer(call.request)
      .then((doc) => callback(null, { handled: true, result_json: JSON.stringify(doc) }))
      .catch((err) => {
        log("LOG_LEVEL_ERROR", `${type} failed: ${err}`);
        callback(null, { handled: false });
      });
  },
  HealthCheck(_call, callback) {
    callback(null, { healthy: true, status: "running" });
  },
  GetCapabilities(_call, callback) {
    callback(null, { api_version: "1", capabilities: [] });
  },
};

const server = new grpc.Server();
server.addService(proto.PluginService.service, pluginImpl);
server.bindAsync(`unix://${PLUGIN_SOCK}`, grpc.ServerCredentials.createInsecure(), (err) => {
  if (err) {
    console.error(`[sdui-watch-notes] bind failed: ${err.message}`);
    process.exit(1);
  }
  console.error(`[sdui-watch-notes] listening on ${PLUGIN_SOCK}`);
});
