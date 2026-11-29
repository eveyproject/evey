// Example Metadata Provider Plugin (plugin API version 2)
//
// Flow:
// 1. Evey host starts this process and calls Initialize via gRPC; this
//    plugin declares api_version "2" in GetCapabilities.
// 2. Each time Evey enriches a movie or a series from TMDB, it sends an
//    OnEvent with event_type="metadata.request". payload_json is a JSON
//    object with the item's media_item_id, type ("movie" or "series"),
//    title, original_title, year (absent when unknown), provider_ids
//    ({tmdb, imdb, ...}), language (the locale of the TMDB text) and
//    locales (every locale the server shows). occurred_at is an RFC 3339
//    date.
// 3. This plugin looks the item up in its own source (stubbed here) and
//    answers with the typed field metadata: a MetadataResult whose texts
//    are one {locale, title, overview, tagline} per locale. Leave a field
//    empty when you do not cover it; answer handled=false when you do not
//    know the item.
// 4. Evey keeps the answer beside TMDB's text and shows the fields the
//    administrator lets this plugin replace (the overview and the tagline
//    unless they choose otherwise). TMDB stays the item's identity.

const grpc = require("@grpc/grpc-js");
const protoLoader = require("@grpc/proto-loader");
const path = require("path");

const PROTO_PATH = path.join(__dirname, "plugin_api.proto");
const pkgDef = protoLoader.loadSync(PROTO_PATH, { keepCase: true });
const proto = grpc.loadPackageDefinition(pkgDef).plugin.v1;

// The request of a metadata.request event, {} when payload_json is empty.
function readPayload(evt) {
  if (!evt.payload_json) return {};
  try {
    const value = JSON.parse(evt.payload_json);
    return value && typeof value === "object" && !Array.isArray(value) ? value : {};
  } catch {
    return {};
  }
}

// The answer to one metadata.request; a real plugin queries its source here.
function answerMetadata(evt) {
  const req = readPayload(evt);
  console.log("metadata request for: %s (%s) at %s", req.title, req.type, evt.occurred_at);
  if (!req.title) return { handled: false };
  return {
    handled: true,
    metadata: {
      texts: [{ locale: "en", overview: "Metadata fetched by example-metadata plugin" }],
    },
  };
}

// PluginService implementation (host -> plugin)
const pluginImpl = {
  Initialize(call, callback) {
    console.log("initialize: plugin_id=%s", call.request.plugin_id);
    callback(null, { success: true });
  },

  Shutdown(call, callback) {
    console.log("shutdown: reason=%s", call.request.reason);
    callback(null, {});
    setTimeout(() => process.exit(0), 500);
  },

  OnEvent(call, callback) {
    if (call.request.event_type !== "metadata.request") {
      return callback(null, { handled: false });
    }
    callback(null, answerMetadata(call.request));
  },

  HealthCheck(_call, callback) {
    callback(null, { healthy: true, status: "ok" });
  },

  GetCapabilities(_call, callback) {
    callback(null, {
      api_version: "2",
      capabilities: [{ name: "metadata.provider", description: "Provides metadata lookups" }],
    });
  },
};

function main() {
  const PLUGIN_SOCK = process.env.EVEY_PLUGIN_SOCK;
  if (!PLUGIN_SOCK) {
    console.error("EVEY_PLUGIN_SOCK not set");
    process.exit(1);
  }
  const server = new grpc.Server();
  server.addService(proto.PluginService.service, pluginImpl);
  server.bindAsync(`unix://${PLUGIN_SOCK}`, grpc.ServerCredentials.createInsecure(), (err) => {
    if (err) {
      console.error("bind failed:", err);
      process.exit(1);
    }
    console.error(`metadata plugin listening on ${PLUGIN_SOCK}`);
  });
}

if (require.main === module) main();

module.exports = { pluginImpl, answerMetadata, pkgDef };
