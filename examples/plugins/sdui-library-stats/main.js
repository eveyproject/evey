/**
 * Evey example plugin - a native panel (server-driven UI), read-only.
 *
 * The manifest declares `sdui` surfaces instead of a `frontend` module. When
 * a client shows one of those slots, Evey sends this process an OnEvent with
 * event_type "sdui.render" and waits for the document to draw:
 *
 *   payload_json: {"slot": "home.section", "schema_version": 1,
 *                  "surface": "web"|"mobile"|"tv"|"other", "locale": "fr",
 *                  "context": {"media_id": "", "library_id": ""}}
 *   answer:       {handled: true, result_json: "<the document, a JSON object>"}
 *
 * The document is data, never code: Evey validates it, and each client draws
 * it with its own components. See surface.js for the document itself.
 */
const grpc = require("@grpc/grpc-js");
const protoLoader = require("@grpc/proto-loader");
const path = require("path");
const { buildDocument, KINDS } = require("./surface");

const PLUGIN_SOCK = process.env.EVEY_PLUGIN_SOCK || "/tmp/evey/plugins/sdui-library-stats.sock";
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

// How many titles of one kind the library (or every library) holds. Only the
// total is read: limit 1 keeps the answer small.
function countKind(kind, libraryId) {
  return new Promise((resolve) => {
    host.ListMediaItems({ type: kind, library_id: libraryId, limit: 1 }, (err, res) => resolve(err ? 0 : Number(res.total) || 0));
  });
}

function readPayload(evt) {
  try {
    const value = JSON.parse(evt.payload_json || "{}");
    return value && typeof value === "object" && !Array.isArray(value) ? value : {};
  } catch {
    return {};
  }
}

async function render(evt) {
  const request = readPayload(evt);
  const libraryId = (request.context && request.context.library_id) || "";
  const totals = await Promise.all(KINDS.map((kind) => countKind(kind, libraryId)));
  const counts = Object.fromEntries(KINDS.map((kind, i) => [kind, totals[i]]));
  return buildDocument(request, counts);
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
    if (call.request.event_type !== "sdui.render") {
      return callback(null, { handled: false });
    }
    // Evey waits a few seconds for the answer, then tells the client the
    // plugin did not answer. Answer handled=false to draw nothing.
    render(call.request)
      .then((doc) => callback(null, { handled: true, result_json: JSON.stringify(doc) }))
      .catch((err) => {
        log("LOG_LEVEL_ERROR", `sdui.render failed: ${err}`);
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
    console.error(`[sdui-library-stats] bind failed: ${err.message}`);
    process.exit(1);
  }
  console.error(`[sdui-library-stats] listening on ${PLUGIN_SOCK}`);
});
