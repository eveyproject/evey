// The documents of the sdui-weather example, built from plain data.
//
// Nothing here talks to Evey or to the network: main.js reads the settings,
// the forecast and the city search, this file turns them into server-driven
// UI documents (schema version 1). Keeping the two apart lets the documents
// be tested without a server.
//
// Three surfaces:
//   home.section               the sky and the figures
//   settings.user.appearance   a profile's own city and unit
//   admin.plugin.config        the server's default city and unit
//
// Node types shown here: layers, video, image, text (sizes), panel, kv,
// statBar, table, input, options, button.

const { STRINGS, CONDITIONS, MOONS } = require("./strings");

const UNITS = ["celsius", "fahrenheit"];
const SLOT_HOME = "home.section";
const SLOT_SETTINGS = "settings.user.appearance";
const SLOT_ADMIN = "admin.plugin.config";

function language(locale) {
  const lang = String(locale || "").toLowerCase().split(/[-_]/)[0];
  return STRINGS[lang] ? lang : "en";
}

// conditionKey names a WMO weather code; isDay only tells a clear sky apart.
function conditionKey(code, isDay) {
  if (code === 0) return isDay === false ? "clear_night" : "clear_day";
  if (code === 1) return "mainly_clear";
  if (code === 2) return "partly_cloudy";
  if (code === 3) return "overcast";
  if (code === 45 || code === 48) return "fog";
  if (code >= 51 && code <= 55) return "drizzle";
  if (code === 56 || code === 57) return "freezing_drizzle";
  if (code >= 61 && code <= 65) return "rain";
  if (code === 66 || code === 67) return "freezing_rain";
  if (code >= 71 && code <= 77) return "snow";
  if (code >= 80 && code <= 82) return "showers";
  if (code === 85 || code === 86) return "snow_showers";
  if (code >= 95 && code <= 99) return "thunderstorm";
  return "unknown";
}

// skyMood is which sky a WMO code is drawn with: one of the six loops of
// assets/sky.
function skyMood(code) {
  if (code === 0 || code === 1 || code === 2) return "clear";
  if (code === 45 || code === 48) return "fog";
  if ((code >= 71 && code <= 77) || code === 85 || code === 86 || code === 56 || code === 57) return "snow";
  if (code >= 95 && code <= 99) return "storm";
  if ((code >= 51 && code <= 67) || (code >= 80 && code <= 82)) return "rain";
  return "cloudy";
}

// An ISO date and hour in the city's own time: the hour is read as written.
const clock = (iso) => (typeof iso === "string" && iso.length >= 16 ? iso.slice(11, 16) : "");
const minutes = (iso) => {
  const c = clock(iso);
  return c ? Number(c.slice(0, 2)) * 60 + Number(c.slice(3, 5)) : NaN;
};

/** How long before and after sunrise and sunset the sky is the dusk one. */
const TWILIGHT_MIN = 45;

// skyPhase is the moment of the day: "dusk" around sunrise and sunset,
// else "day" or "night". All three hours are in the city's own time.
function skyPhase(weather) {
  const now = minutes(weather.time);
  for (const edge of [minutes(weather.sunrise), minutes(weather.sunset)]) {
    if (Number.isFinite(now) && Number.isFinite(edge) && Math.abs(now - edge) <= TWILIGHT_MIN) return "dusk";
  }
  return weather.isDay === false ? "night" : "day";
}

const REF_NEW_MOON_MS = Date.UTC(2000, 0, 6, 18, 14, 0);
const SYNODIC_MS = 29.530588853 * 24 * 3600 * 1000;

// moonPhase: 0 new, 0.5 full, 1 new again, from the synodic period.
function moonPhase(nowMs) {
  const p = ((nowMs - REF_NEW_MOON_MS) % SYNODIC_MS) / SYNODIC_MS;
  return p < 0 ? p + 1 : p;
}

// moonStep is which of the sixteen pictures of assets/moon shows a phase.
const moonStep = (phase) => Math.round(phase * 16) % 16;
// moonName is one of the eight names a phase goes by.
const moonName = (phase, lang) => MOONS[Math.round(phase * 8) % 8][lang];

// normalizeUnits keeps a unit this plugin knows, the fallback otherwise.
function normalizeUnits(value, fallback) {
  return UNITS.includes(value) ? value : UNITS.includes(fallback) ? fallback : "celsius";
}

// profileOf is whose choices a request reads and writes: the viewer's
// profile, or "" for an anonymous request (no api.user permission).
function profileOf(request) {
  const user = request && request.user;
  return user && user.id ? String(user.profile_id || user.id) : "";
}
const unitsKey = (request) => (profileOf(request) ? `units:${profileOf(request)}` : "");
const placeKey = (request) => (profileOf(request) ? `place:${profileOf(request)}` : "");

// normalizePlace keeps a place that can be forecast: a name and coordinates
// on the globe. Anything else is null.
function normalizePlace(value) {
  if (!value || typeof value !== "object") return null;
  const name = String(value.name || "").trim().slice(0, 100);
  if (!name || value.lat === "" || value.lon === "" || value.lat == null || value.lon == null) return null;
  const lat = Number(value.lat);
  const lon = Number(value.lon);
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || Math.abs(lat) > 90 || Math.abs(lon) > 180) return null;
  return { name, admin1: String(value.admin1 || "").trim().slice(0, 100), country: String(value.country || "").trim().slice(0, 100), lat, lon };
}

// placeDetail tells two cities of the same name apart: "Texas, United States".
const placeDetail = (place) => [place.admin1, place.country].filter(Boolean).join(", ");
const placeLabel = (place) => (placeDetail(place) ? `${place.name} - ${placeDetail(place)}` : place.name);
const samePlace = (a, b) => !!a && !!b && Math.abs(a.lat - b.lat) < 1e-4 && Math.abs(a.lon - b.lon) < 1e-4;

// readAction says what an "sdui.action" event asks for, or null when it is
// not one of this plugin's, or not one the surface it comes from may take:
// the server's default is changed from the admin surface only. Evey draws
// that surface for administrators alone, and refuses its actions to anyone
// else, so the slot is the proof.
function readAction(request) {
  const action = request && request.action;
  const slot = request && request.slot;
  if (!action || typeof action.name !== "string" || (slot !== SLOT_SETTINGS && slot !== SLOT_ADMIN)) return null;
  const params = action.params && typeof action.params === "object" ? action.params : {};
  const scope = slot === SLOT_ADMIN ? "server" : "profile";
  switch (action.name) {
    case "search":
      // `q` is the value the viewer typed in the input named "q".
      return { kind: "search", scope, query: String(params.q || "").trim().slice(0, 100) };
    case "city": {
      const place = normalizePlace(params);
      return place ? { kind: "city", scope, place } : null;
    }
    case "city-reset":
      return scope === "profile" ? { kind: "city-reset", scope } : null;
    case "units":
      if (params.value === "default") return scope === "profile" ? { kind: "units-reset", scope } : null;
      return UNITS.includes(params.value) ? { kind: "units", scope, value: params.value } : null;
    default:
      return null;
  }
}

const degrees = (n, units) => `${Math.round(n)} ${units === "fahrenheit" ? "°F" : "°C"}`;
const short = (n) => `${Math.round(n)}°`;
const percent = (n) => Math.max(0, Math.min(100, Math.round(Number(n) || 0)));

function weekday(date, lang) {
  const at = Date.parse(`${date}T00:00:00Z`);
  if (!Number.isFinite(at)) return String(date || "");
  return new Intl.DateTimeFormat(lang, { weekday: "long", timeZone: "UTC" }).format(new Date(at));
}

// The home surface.
//
//   state: {place, units, weather, nowMs, sunPhoto}
//     place     {name, admin1, country, lat, lon}, or null when none is set
//     weather   null when the forecast could not be read, else what
//               parseForecast answers, temperatures already in `units`
//     sunPhoto  {src, rev}: the day's photo of the sun (see main.js)
function buildHome(request, state) {
  const lang = language(request && request.locale);
  const t = STRINGS[lang];
  const place = state.place;
  const units = normalizeUnits(state.units);
  const weather = state.weather;
  const title = place ? `${t.title} - ${place.name}` : t.title;
  // refresh: the client asks for the document again ("sdui.render").
  const reload = { type: "button", label: t.reload, tone: "muted", action: { type: "refresh" } };

  if (!weather) {
    return {
      version: 1,
      refresh: 300,
      nodes: [{ type: "panel", title, children: [{ type: "text", value: t.unavailable, tone: "warn" }, reload] }],
    };
  }

  const key = conditionKey(weather.code, weather.isDay);
  const condition = CONDITIONS[key][lang];
  const mood = skyMood(weather.code);
  const phase = skyPhase(weather);
  const moon = moonPhase(state.nowMs);
  const sky = `sky/${mood}-${phase}`;
  const phone = request && request.surface === "mobile";

  // The sky, and what is read over it. A layer holds one node and says
  // where it sits in the frame; the first is the lowest.
  const layers = [
    {
      anchor: "fill",
      child: {
        // One video per document, the one of the sky right now: the client
        // downloads no other. It is muted, loops, and has no controls.
        type: "video",
        src: `${sky}.mp4`,
        poster: `${sky}.jpg`,
        alt: condition,
        // A client that plays no video shows the still sky.
        fallback: { type: "image", src: `${sky}.jpg`, fit: "cover", size: "fill", alt: condition },
      },
    },
  ];
  // The sun and the moon are seen through a clear sky only.
  if (mood === "clear") {
    layers.push(
      phase === "night"
        ? { anchor: "top-end", child: { type: "image", src: `moon/${moonStep(moon)}.png`, size: phone ? "md" : "lg", alt: moonName(moon, lang) } }
        : { anchor: phase === "dusk" ? "end" : "top-end", child: { type: "image", src: "sun.png", size: phone ? "md" : "lg", alt: t.sun } },
    );
  }
  layers.push(
    { anchor: "top-start", child: { type: "text", value: place ? place.name : t.title, size: "lg" } },
    { anchor: "start", child: { type: "text", value: degrees(weather.temperature, units), size: "xl" } },
    { anchor: "bottom-start", child: { type: "text", value: `${condition} - ${t.feels} ${short(weather.feelsLike)}` } },
  );
  if (Number.isFinite(weather.todayMin) && Number.isFinite(weather.todayMax)) {
    layers.push({ anchor: "bottom-end", child: { type: "text", value: `${t.high} ${short(weather.todayMax)} - ${t.low} ${short(weather.todayMin)}` } });
  }
  // A television scrolls to what holds the focus, and nothing else in the
  // sky does: the refresh button sits in it there, at the top, so that
  // reaching it brings the whole sky on screen.
  const tv = Boolean(request) && request.surface === "tv";
  if (tv) layers.push({ anchor: "top", child: reload });

  // The temperature is read over the sky; the panel holds the rest.
  const now = [{ k: t.wind, v: `${Math.round(weather.windKph)} km/h` }];
  if (clock(weather.sunrise)) now.push({ k: t.sunrise, v: clock(weather.sunrise) });
  if (clock(weather.sunset)) now.push({ k: t.sunset, v: clock(weather.sunset) });
  now.push({ k: t.moon, v: moonName(moon, lang) });

  const details = {
    type: "panel",
    title: t.now,
    children: [
      { type: "kv", pairs: now },
      { type: "statBar", items: [
        { label: t.humidity, value: percent(weather.humidity), max: 100 },
        { label: t.clouds, value: percent(weather.cloudCover), max: 100 },
      ] },
      ...(tv ? [] : [reload]),
    ],
  };

  const nodes = [
    {
      type: "layers",
      ratio: phone ? "16:9" : "3:1",
      layers,
      // A client from before the layers shows the figures in a panel.
      fallback: { type: "panel", title, children: [{ type: "text", value: `${degrees(weather.temperature, units)} - ${condition}`, tone: "accent" }] },
    },
    details,
  ];

  const days = Array.isArray(weather.days) ? weather.days.slice(0, 3) : [];
  if (days.length > 0) {
    nodes.push({
      type: "panel",
      title: t.next,
      children: [
        {
          type: "table",
          columns: [t.day, t.sky, t.low, t.high],
          rows: days.map((d) => ({
            cells: [weekday(d.date, lang), CONDITIONS[conditionKey(d.code)][lang], degrees(d.min, units), degrees(d.max, units)],
          })),
        },
        { type: "text", value: t.source, tone: "muted" },
      ],
    });
  }

  // The day's photo of the sun: a picture the plugin wrote itself. `rev`
  // changes with the file, so the client keeps the one it has until then.
  if (state.sunPhoto && phase !== "night") {
    nodes.push({
      type: "panel",
      title: t.sunToday,
      children: [
        { type: "image", src: state.sunPhoto.src, rev: state.sunPhoto.rev, size: "lg", alt: t.sunToday },
        { type: "text", value: t.sunCredit, tone: "muted", size: "sm" },
      ],
    });
  }

  return {
    version: 1,
    // Side by side where there is room (the web, the television); the
    // phone stacks.
    layout: "grid",
    // The sky does not change by the second: every fifteen minutes.
    refresh: 900,
    nodes,
  };
}

// The settings surfaces: a profile's own city and unit, or the server's
// default ones. Same document, two scopes.
//
//   state: {scope, place, placeOwn, units, unitsOwn, serverUnits, search}
//     scope      "profile" or "server"
//     place      the city in force for this scope, or null
//     placeOwn   profile only: the profile chose it (else it is the server's)
//     unitsOwn   profile only: the profile chose its unit
//     search     null, or {query, results: [place], failed}
function buildSettings(request, state) {
  const lang = language(request && request.locale);
  const t = STRINGS[lang];
  const server = state.scope === "server";
  const units = normalizeUnits(state.units);
  const unitLabel = (u) => (u === "fahrenheit" ? t.fahrenheit : t.celsius);
  const place = state.place;

  const children = [
    {
      type: "kv",
      pairs: [
        { k: server ? t.serverCity : t.yourCity, v: place ? placeLabel(place) : t.noCity, tone: place ? "accent" : "warn" },
        ...(server || state.placeOwn ? [] : [{ k: t.origin, v: t.fromServer, tone: "muted" }]),
      ],
    },
    {
      // What the viewer types leaves with the action, as the parameter
      // named like the input: here `q`.
      type: "input",
      name: "q",
      label: t.searchLabel,
      placeholder: t.searchPlaceholder,
      value: state.search ? state.search.query : "",
      submit: t.search,
      action: { type: "invoke", name: "search" },
      fallback: { type: "text", value: t.needsUpdate, tone: "muted" },
    },
  ];

  const search = state.search;
  if (search && search.failed) {
    children.push({ type: "text", value: t.searchFailed, tone: "warn" });
  } else if (search && search.results.length === 0) {
    children.push({ type: "text", value: t.noResult, tone: "warn" });
  } else if (search) {
    children.push({
      type: "options",
      label: t.results,
      // The region and the country tell two cities of one name apart.
      items: search.results.map((r) => ({
        label: r.name,
        detail: placeDetail(r),
        selected: samePlace(r, place),
        action: { type: "invoke", name: "city", params: { name: r.name, admin1: r.admin1, country: r.country, lat: String(r.lat), lon: String(r.lon) } },
      })),
    });
  }
  if (!server && state.placeOwn) {
    children.push({ type: "button", label: t.useServerCity, tone: "muted", action: { type: "invoke", name: "city-reset" } });
  }

  const unitItems = UNITS.map((u) => ({
    label: unitLabel(u),
    selected: (server || !!state.unitsOwn) && units === u,
    action: { type: "invoke", name: "units", params: { value: u } },
  }));
  if (!server) {
    unitItems.unshift({
      label: t.serverUnits,
      detail: unitLabel(normalizeUnits(state.serverUnits)),
      selected: !state.unitsOwn,
      action: { type: "invoke", name: "units", params: { value: "default" } },
    });
  }
  children.push({ type: "options", label: t.units, items: unitItems, fallback: { type: "kv", pairs: [{ k: t.units, v: unitLabel(units) }] } });

  return {
    version: 1,
    nodes: [{ type: "panel", title: t.title, subtitle: server ? t.serverScope : t.profileScope, children }],
  };
}

// buildDocument answers the document of the slot a request names.
function buildDocument(request, state) {
  const slot = request && request.slot;
  if (slot === SLOT_SETTINGS || slot === SLOT_ADMIN) return buildSettings(request, state);
  return buildHome(request, state);
}

// forecastUrl is the Open-Meteo request for a place: the current conditions,
// today's sunrise and sunset and the days to come, hours in the city's time.
function forecastUrl(lat, lon, units) {
  const unit = units === "fahrenheit" ? "&temperature_unit=fahrenheit" : "";
  return (
    `https://api.open-meteo.com/v1/forecast?latitude=${lat}&longitude=${lon}` +
    "&current=temperature_2m,apparent_temperature,relative_humidity_2m,cloud_cover,wind_speed_10m,weather_code,is_day" +
    "&daily=weather_code,temperature_2m_min,temperature_2m_max,sunrise,sunset" +
    `&forecast_days=4&wind_speed_unit=kmh&timezone=auto${unit}`
  );
}

// parseForecast reads an Open-Meteo answer into the `weather` of buildHome,
// or null when it does not carry the current conditions.
function parseForecast(data) {
  const cur = data && data.current;
  if (!cur || !Number.isFinite(cur.temperature_2m) || !Number.isFinite(cur.weather_code)) return null;
  const daily = (data && data.daily) || {};
  const at = (list, i) => (Array.isArray(list) ? list[i] : undefined);
  const dates = Array.isArray(daily.time) ? daily.time : [];
  const days = [];
  // Index 0 is today: the table shows the days after it.
  for (let i = 1; i < dates.length; i++) {
    const min = at(daily.temperature_2m_min, i);
    const max = at(daily.temperature_2m_max, i);
    if (!Number.isFinite(min) || !Number.isFinite(max)) continue;
    days.push({ date: dates[i], code: Number(at(daily.weather_code, i)), min, max });
  }
  return {
    time: typeof cur.time === "string" ? cur.time : "",
    temperature: cur.temperature_2m,
    feelsLike: Number.isFinite(cur.apparent_temperature) ? cur.apparent_temperature : cur.temperature_2m,
    windKph: Number(cur.wind_speed_10m) || 0,
    humidity: Number(cur.relative_humidity_2m) || 0,
    cloudCover: Number(cur.cloud_cover) || 0,
    code: cur.weather_code,
    isDay: cur.is_day !== 0,
    sunrise: at(daily.sunrise, 0) || "",
    sunset: at(daily.sunset, 0) || "",
    todayMin: at(daily.temperature_2m_min, 0),
    todayMax: at(daily.temperature_2m_max, 0),
    days,
  };
}

/** How many cities a search answers. */
const MAX_RESULTS = 8;

// geocodeUrl is the Open-Meteo city search, names in the viewer's language.
function geocodeUrl(query, locale) {
  return `https://geocoding-api.open-meteo.com/v1/search?count=${MAX_RESULTS}&language=${language(locale)}&name=${encodeURIComponent(query)}`;
}

// parseGeocode reads a city search into places, the ones that cannot be
// forecast left out.
function parseGeocode(data) {
  const results = data && Array.isArray(data.results) ? data.results : [];
  return results
    .map((r) => normalizePlace({ name: r && r.name, admin1: r && r.admin1, country: r && r.country, lat: r && r.latitude, lon: r && r.longitude }))
    .filter(Boolean)
    .slice(0, MAX_RESULTS);
}

module.exports = {
  SLOT_HOME,
  SLOT_SETTINGS,
  SLOT_ADMIN,
  buildDocument,
  readAction,
  normalizeUnits,
  normalizePlace,
  placeLabel,
  profileOf,
  unitsKey,
  placeKey,
  conditionKey,
  skyMood,
  skyPhase,
  moonPhase,
  moonStep,
  forecastUrl,
  parseForecast,
  geocodeUrl,
  parseGeocode,
};
