// What the sdui-weather example does with a request, apart from how it
// talks to Evey: main.js hands it the host's calls, a test hands it doubles.
//
//   host.getConfig(key)          a setting of config_schema, "" when unset
//   host.setConfig(key, value)   writes one (the server's default)
//   host.getData(key, viewer)    a value of the viewer's prefs, "" when none
//   host.setData(key, viewer, value)  writes one (a profile's choice)
//   host.deleteData(key, viewer) removes one
//   host.fetchJson(url)          a JSON answer of one of the external_fetch hosts
//   host.now()                   the time, in milliseconds
//   host.sunPhoto()              {src, rev} of the day's photo of the sun
//   host.log(level, message)
//
// Whose permissions: every one of these calls runs as the plugin, not as the
// viewer. What a viewer may change is decided here.

const surface = require("./surface");

function createBackend(host) {
  // A setting of config_schema, or the fallback when the administrator left it empty.
  async function setting(key, fallback) {
    const value = await host.getConfig(key).catch(() => "");
    return value !== "" && value != null ? String(value) : fallback;
  }

  // A value of the viewer's prefs, or "" when there is none. The request's
  // "viewer" is the grant Evey gives a plugin holding the prefs permission:
  // these are the very prefs the weather plugin's web module keeps.
  async function pref(request, key) {
    if (!request.viewer) return "";
    const value = await host.getData(key, request.viewer).catch(() => "");
    return value == null ? "" : String(value);
  }
  const setPref = (request, key, value) => host.setData(key, request.viewer, value);

  // The server's default city: the settings, their coordinates looked up once
  // when the administrator typed a name and no coordinates.
  let located = null;
  async function serverPlace() {
    const name = await setting("city", "Paris");
    if (!name) return null;
    const place = surface.normalizePlace({ name, admin1: await setting("region", ""), country: await setting("country", ""), lat: await setting("lat", ""), lon: await setting("lon", "") });
    if (place && (place.lat !== 0 || place.lon !== 0)) return place;
    if (!located || located.name !== name) {
      const first = surface.parseGeocode(await host.fetchJson(surface.geocodeUrl(name, "en")))[0];
      if (!first) throw new Error("city not found");
      located = { ...first, name };
    }
    return located;
  }

  // A profile's own city, as the web module keeps it: a name, and the
  // coordinates the city picker found (none for a name typed by hand, which
  // is looked up).
  const lookedUp = new Map();
  async function ownPlace(request) {
    const name = (await pref(request, surface.PREF.city)).trim();
    if (!name) return null;
    const place = surface.normalizePlace({
      name,
      admin1: await pref(request, surface.PREF.region),
      country: await pref(request, surface.PREF.country),
      lat: await pref(request, surface.PREF.lat),
      lon: await pref(request, surface.PREF.lon),
    });
    if (place) return place;
    if (!lookedUp.has(name)) {
      const first = surface.parseGeocode(await host.fetchJson(surface.geocodeUrl(name, "en")))[0];
      if (!first) return null;
      lookedUp.set(name, { ...first, name });
    }
    return lookedUp.get(name);
  }

  // What is in force for the viewer: their own city and unit, else the
  // server's.
  async function viewerChoices(request) {
    const serverUnits = surface.normalizeUnits(await setting("units", "celsius"));
    const own = await ownPlace(request).catch(() => null);
    const ownUnits = await pref(request, surface.PREF.units);
    const unitsOwn = surface.normalizeUnits(ownUnits, "") === ownUnits && ownUnits !== "";
    return {
      place: own || (await serverPlace().catch(() => null)),
      placeOwn: !!own,
      units: unitsOwn ? ownUnits : serverUnits,
      unitsOwn,
      serverUnits,
    };
  }

  // One forecast per place and unit, kept ten minutes: every viewer of the
  // home screen shares it, the forecast source is not asked on each render.
  const CACHE_MS = 10 * 60 * 1000;
  const cache = new Map();
  async function forecast(place, units) {
    const key = `${place.lat},${place.lon},${units}`;
    const hit = cache.get(key);
    if (hit && host.now() - hit.at < CACHE_MS) return hit.weather;
    const weather = surface.parseForecast(await host.fetchJson(surface.forecastUrl(place.lat, place.lon, units)));
    if (weather) cache.set(key, { at: host.now(), weather });
    return weather;
  }

  // The viewer's last city search, so the results are still there when the
  // document is asked again: kept in the viewer's own prefs, one per
  // surface, so the plugin never needs to know who is looking. Without a
  // grant, the results are in the action's answer only. Forgotten after
  // five minutes.
  const SEARCH_MS = 5 * 60 * 1000;
  const searchPref = (request) => `search.${request.slot === surface.SLOT_ADMIN ? "server" : "profile"}`;
  async function lastSearch(request) {
    let hit = null;
    try {
      hit = JSON.parse((await pref(request, searchPref(request))) || "null");
    } catch {
      hit = null;
    }
    if (!hit) return null;
    // Unreadable or lapsed: removed, so a search left unfinished is not kept.
    if (typeof hit !== "object" || !hit.search || host.now() - Number(hit.at) > SEARCH_MS) {
      await host.deleteData(searchPref(request), request.viewer).catch(() => {});
      return null;
    }
    return hit.search;
  }
  async function forgetSearch(request) {
    if (request.viewer && (await pref(request, searchPref(request)))) await host.deleteData(searchPref(request), request.viewer).catch(() => {});
  }
  // The search of an action, answered in that action's document whether or
  // not it could be kept.
  async function runSearch(request, query) {
    if (!query) {
      await forgetSearch(request);
      return null;
    }
    let search;
    try {
      search = { query, results: surface.parseGeocode(await host.fetchJson(surface.geocodeUrl(query, request.locale))), failed: false };
    } catch (err) {
      host.log("warn", `city search unavailable: ${err.message || err}`);
      search = { query, results: [], failed: true };
    }
    if (request.viewer) await setPref(request, searchPref(request), JSON.stringify({ at: host.now(), search })).catch(() => {});
    return search;
  }

  // Applies what an action asks for. The server's default goes to the plugin
  // config, where the administration's own form reads it too; a profile's
  // choice goes to the viewer's prefs, where the web module reads it too.
  // Returns the search the action ran, if it ran one.
  async function apply(request, action) {
    if (action.kind === "search") return runSearch(request, action.query);
    if (action.scope === "server") {
      if (action.kind === "city") {
        const p = action.place;
        for (const [key, value] of [["city", p.name], ["region", p.admin1], ["country", p.country], ["lat", String(p.lat)], ["lon", String(p.lon)]]) {
          await host.setConfig(key, value);
        }
        located = null;
        await forgetSearch(request);
      } else if (action.kind === "units") {
        await host.setConfig("units", action.value);
      }
      return;
    }
    // A profile's own choice is written through the viewer's grant: without
    // one there is no profile to write to.
    if (!request.viewer) return;
    if (action.kind === "city" || action.kind === "city-reset") {
      const p = action.kind === "city" ? action.place : { name: "", admin1: "", country: "", lat: "", lon: "" };
      for (const [key, value] of [["city", p.name], ["region", p.admin1], ["country", p.country], ["lat", String(p.lat)], ["lon", String(p.lon)]]) {
        await setPref(request, surface.PREF[key], value);
      }
      await forgetSearch(request);
    } else if (action.kind === "units") {
      await setPref(request, surface.PREF.units, action.value);
    } else if (action.kind === "units-reset") {
      await setPref(request, surface.PREF.units, "");
    }
  }

  // The document for a render, or for an action once it is applied.
  async function answer(eventType, request) {
    let searched;
    if (eventType === "sdui.action") {
      const action = surface.readAction(request);
      if (action) searched = await apply(request, action);
    }
    const search = searched !== undefined ? searched : await lastSearch(request);

    if (request.slot === surface.SLOT_ADMIN) {
      const place = await serverPlace().catch(() => null);
      const units = surface.normalizeUnits(await setting("units", "celsius"));
      return surface.buildDocument(request, { scope: "server", place, units, search });
    }

    const choices = await viewerChoices(request);
    if (request.slot === surface.SLOT_SETTINGS) {
      return surface.buildDocument(request, { scope: "profile", ...choices, search });
    }

    let weather = null;
    try {
      if (choices.place) weather = await forecast(choices.place, choices.units);
    } catch (err) {
      // The panel says the forecast is unavailable instead of disappearing.
      host.log("warn", `forecast unavailable: ${err.message || err}`);
    }
    return surface.buildDocument(request, { place: choices.place, units: choices.units, weather, nowMs: host.now(), sunPhoto: host.sunPhoto() });
  }

  return { answer };
}

module.exports = { createBackend };
