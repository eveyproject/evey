/**
 * Evey plugin example: approved movie requests handed to Radarr.
 *
 * The administrator designates this plugin (Admin > Media Requests > Plugin)
 * and grants it the Radarr server (Servers on your network). For each
 * approved request Evey sends "request.fulfill"; the plugin adds the movie
 * through FetchLan, on the routes plugin.yaml declares, and answers with
 * request_fulfill. Evey adds Radarr's key: the plugin never sees it.
 */
const grpc = require("@grpc/grpc-js");
const protoLoader = require("@grpc/proto-loader");
const path = require("path");

// Copied next to main.js by the installer.
const proto = grpc.loadPackageDefinition(
  protoLoader.loadSync(path.join(__dirname, "plugin_api.proto"), { keepCase: true }),
).plugin.v1;
const host = new proto.HostService(`unix://${process.env.EVEY_HOST_SOCK}`, grpc.credentials.createInsecure());

function call(method, req) {
  return new Promise((resolve, reject) =>
    host[method](req, { deadline: new Date(Date.now() + 25_000) }, (err, res) => (err ? reject(err) : resolve(res))));
}

// One call on the granted Radarr. A route missing from lan_routes answers
// PERMISSION_DENIED and never leaves Evey.
async function radarr(method, p, body) {
  const res = await call("FetchLan", {
    path: p,
    method,
    headers: { "Content-Type": "application/json" },
    body: body ? Buffer.from(JSON.stringify(body)) : Buffer.alloc(0),
  });
  const text = Buffer.from(res.body).toString();
  return { status: res.status_code, json: text ? JSON.parse(text) : null };
}

async function fulfill(req) {
  if (req.media_type !== "movie" || !req.provider_ids.tmdb) {
    return { accepted: false, message: "Only movies with a TMDB id go to Radarr" };
  }
  const [roots, profiles] = await Promise.all([radarr("GET", "/api/v3/rootfolder"), radarr("GET", "/api/v3/qualityprofile")]);
  if (!roots.json?.length || !profiles.json?.length) {
    return { accepted: false, message: "Radarr has no root folder or quality profile" };
  }
  const added = await radarr("POST", "/api/v3/movie", {
    tmdbId: Number(req.provider_ids.tmdb),
    title: req.title,
    year: req.year,
    qualityProfileId: profiles.json[0].id,
    rootFolderPath: roots.json[0].path,
    monitored: true,
    addOptions: { searchForMovie: true },
  });
  if (added.status < 200 || added.status >= 300) {
    return { accepted: false, message: `Radarr answered ${added.status}` };
  }
  // Progress is reported later with UpdateRequestStatus, on this request_id
  // only; "available" stays Evey's, after its own library scan.
  // Best effort: the movie is in Radarr whatever happens to this report.
  await call("UpdateRequestStatus", { request_id: req.request_id, status: "searching", progress: 0, message: "Added to Radarr" })
    .catch(() => {});
  return { accepted: true, external_ref: String(added.json.id), message: "Added to Radarr" };
}

const server = new grpc.Server();
server.addService(proto.PluginService.service, {
  Initialize(_call, cb) { cb(null, { success: true }); },
  Shutdown(_call, cb) { cb(null, {}); setTimeout(() => process.exit(0), 200); },
  HealthCheck(_call, cb) { cb(null, { healthy: true, status: "ok" }); },
  GetCapabilities(_call, cb) { cb(null, { capabilities: [], api_version: "1.0.0" }); },
  OnEvent(c, cb) {
    if (c.request.event_type !== "request.fulfill") return cb(null, { handled: false });
    fulfill(JSON.parse(c.request.payload_json)).then(
      (result) => cb(null, { handled: true, request_fulfill: result }),
      (err) => cb(null, { handled: true, request_fulfill: { accepted: false, message: String(err.details || err.message) } }),
    );
  },
});
server.bindAsync(`unix://${process.env.EVEY_PLUGIN_SOCK}`, grpc.ServerCredentials.createInsecure(), (err) => {
  if (err) {
    console.error(err);
    process.exit(1);
  }
});
