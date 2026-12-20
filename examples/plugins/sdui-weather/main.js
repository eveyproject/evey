/**
 * Evey example plugin - the weather plugin as native surfaces.
 *
 * The weather plugin draws its sky, its settings and its admin page in web
 * modules, which a television cannot host. This one declares `sdui`
 * surfaces instead: Evey asks it for a document ("sdui.render") and every
 * client draws that document with its own components. What the viewer
 * presses or types comes back as "sdui.action".
 *
 *   home.section               the sky (a video of assets/sky), the sun or
 *                              the moon (an image), the figures over them
 *   settings.user.appearance   a profile's own city and unit
 *   admin.plugin.config        the server's default city and unit
 *
 * Whose permissions: every call below runs as the plugin, not as the
 * viewer; what the viewer may change is the plugin's to decide (backend.js).
 * A profile's choices, and its last city search, are kept in its prefs,
 * reached through the request's "viewer" grant (prefs permission), which
 * never says who is looking: the weather plugin's web module keeps the
 * choices there too. The server's default is written from the admin surface
 * only (surface.js, readAction).
 *
 * The forecast, the city search and the day's photo of the sun are read
 * through the host's brokered Fetch: the plugin has no network of its own,
 * the host allows only the hosts of external_fetch.
 */
const grpc = require("@grpc/grpc-js");
const protoLoader = require("@grpc/proto-loader");
const fs = require("fs");
const path = require("path");
const { createBackend } = require("./backend");

const PLUGIN_SOCK = process.env.EVEY_PLUGIN_SOCK || "/tmp/evey/plugins/sdui-weather.sock";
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
const call = (method, request) => new Promise((resolve, reject) => host[method](request, (err, res) => (err ? reject(err) : resolve(res))));

async function fetchBytes(url) {
  const res = await call("Fetch", { url, method: "GET" });
  if (Number(res.status_code) !== 200 || res.truncated) throw new Error(`HTTP ${res.status_code}`);
  return Buffer.from(res.body || []);
}

// The day's photo of the sun, a picture this plugin writes itself: read
// from NASA's Solar Dynamics Observatory through the host, checked, and
// written under the web_root, where Evey serves it like any other asset.
// Until one is read, the bundled photo is shown.
const SUN_URL = "https://sdo.gsfc.nasa.gov/assets/img/latest/latest_512_0171.jpg";
const SUN_EVERY_MS = 6 * 60 * 60 * 1000;
const LIVE_DIR = path.join(__dirname, "assets", "live");
let sunPhoto = { src: "sun-photo.jpg", rev: "bundled" };
async function updateSunPhoto() {
  try {
    const jpeg = await fetchBytes(SUN_URL);
    // A JPEG of a plausible size: Evey refuses a picture over 2 MiB, and an
    // instrument that is off answers a near-empty frame.
    if (jpeg.length < 8 * 1024 || jpeg.length > 2 * 1024 * 1024 || jpeg[0] !== 0xff || jpeg[1] !== 0xd8 || jpeg[2] !== 0xff) throw new Error(`unusable frame (${jpeg.length} bytes)`);
    fs.mkdirSync(LIVE_DIR, { recursive: true });
    const tmp = path.join(LIVE_DIR, ".sun.jpg.tmp");
    fs.writeFileSync(tmp, jpeg);
    fs.renameSync(tmp, path.join(LIVE_DIR, "sun.jpg"));
    // The revision changes with the file: clients fetch it again, once.
    sunPhoto = { src: "live/sun.jpg", rev: `t${Math.floor(Date.now() / 1000)}` };
  } catch (err) {
    log("LOG_LEVEL_WARN", `sun photo not updated: ${err.message || err}`);
  }
}

function readPayload(evt) {
  try {
    const value = JSON.parse(evt.payload_json || "{}");
    return value && typeof value === "object" && !Array.isArray(value) ? value : {};
  } catch {
    return {};
  }
}

// The host's calls, as backend.js asks for them.
const backend = createBackend({
  getConfig: async (key) => {
    const res = await call("GetConfig", { key });
    return res && res.found ? res.value : "";
  },
  setConfig: (key, value) => call("SetConfig", { key, value }),
  getData: async (key, viewer) => {
    const res = await call("GetData", { key, viewer });
    return res && res.found ? res.value : "";
  },
  setData: (key, viewer, value) => call("SetData", { key, value, viewer }),
  deleteData: (key, viewer) => call("DeleteData", { key, viewer }),
  fetchJson: async (url) => JSON.parse((await fetchBytes(url)).toString("utf8")),
  now: () => Date.now(),
  sunPhoto: () => sunPhoto,
  log: (level, message) => log(level === "warn" ? "LOG_LEVEL_WARN" : "LOG_LEVEL_INFO", message),
});

let sunTimer = null;
const pluginImpl = {
  Initialize(_call, callback) {
    callback(null, { success: true });
    void updateSunPhoto();
    sunTimer = setInterval(() => void updateSunPhoto(), SUN_EVERY_MS);
    if (sunTimer.unref) sunTimer.unref();
  },
  Shutdown(_call, callback) {
    if (sunTimer) clearInterval(sunTimer);
    callback(null, {});
    setTimeout(() => process.exit(0), 200);
  },
  OnEvent(evtCall, callback) {
    const type = evtCall.request.event_type;
    if (type !== "sdui.render" && type !== "sdui.action") {
      return callback(null, { handled: false });
    }
    backend
      .answer(type, readPayload(evtCall.request))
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
    console.error(`[sdui-weather] bind failed: ${err.message}`);
    process.exit(1);
  }
  console.error(`[sdui-weather] listening on ${PLUGIN_SOCK}`);
});
