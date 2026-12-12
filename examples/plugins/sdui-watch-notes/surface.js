// The document of the sdui-watch-notes example, and the action it accepts.
//
// Nothing here talks to Evey: main.js reads and writes the viewer's note,
// this file turns it into a server-driven UI document (schema version 1) and
// applies a pressed button to it. Keeping the two apart lets both be tested
// without a server.
//
// Node types shown here: panel, text, kv, button (with its three actions),
// and a node of a later schema with its fallback.
// statBar, table and link are in the sdui-library-stats example.

const STRINGS = {
  en: {
    title: "Your verdict",
    none: "No verdict yet",
    liked: "You liked it",
    disliked: "Not for you",
    verdict: "Verdict",
    changed: "Changed",
    times: (n) => (n === 1 ? "once" : `${n} times`),
    like: "I liked it",
    dislike: "Not for me",
    clear: "Clear my verdict",
    reload: "Reload",
    search: "Search for something else",
    anonymous: "This panel needs to know who is watching. Ask the administrator to grant the plugin the api.user permission.",
    noMedia: "Open a film or a series to give it a verdict.",
    score: (n) => `Score: ${n} / 2`,
  },
  fr: {
    title: "Votre avis",
    none: "Pas encore d'avis",
    liked: "Vous avez aimé",
    disliked: "Pas pour vous",
    verdict: "Avis",
    changed: "Modifié",
    times: (n) => (n === 1 ? "une fois" : `${n} fois`),
    like: "J'ai aimé",
    dislike: "Pas pour moi",
    clear: "Effacer mon avis",
    reload: "Recharger",
    search: "Chercher autre chose",
    anonymous: "Ce panneau doit savoir qui regarde. Demandez à l'administrateur d'accorder au plugin la permission api.user.",
    noMedia: "Ouvrez un film ou une série pour donner votre avis.",
    score: (n) => `Note : ${n} / 2`,
  },
};

const VERDICTS = ["like", "dislike"];

function strings(locale) {
  const lang = String(locale || "").toLowerCase().split(/[-_]/)[0];
  return STRINGS[lang] || STRINGS.en;
}

// A note as it is stored: {verdict: "like" | "dislike" | "", changes: n}.
function emptyNote() {
  return { verdict: "", changes: 0 };
}

// parseNote reads a stored note; anything unreadable is an empty note.
function parseNote(raw) {
  try {
    const value = JSON.parse(raw || "");
    const verdict = VERDICTS.includes(value.verdict) ? value.verdict : "";
    const changes = Number.isInteger(value.changes) && value.changes > 0 ? value.changes : 0;
    return { verdict, changes };
  } catch {
    return emptyNote();
  }
}

// The data store key of one viewer's note on one title. The profile is part
// of it: two profiles of one account do not share a verdict.
function noteKey(request) {
  const user = (request && request.user) || {};
  const mediaId = (request && request.context && request.context.media_id) || "";
  if (!user.id || !mediaId) return "";
  return `note:${user.id}:${user.profile_id || "-"}:${mediaId}`;
}

// applyAction returns the note after a pressed button, or null when the
// action is not one of this plugin's (the note is then left alone).
//
// The client sends back the name and the params the document gave the
// button, but a client can send anything: validate both, like any input.
function applyAction(note, action) {
  const name = action && action.name;
  const params = (action && action.params) || {};
  if (name === "verdict" && VERDICTS.includes(params.value)) {
    if (note.verdict === params.value) return note;
    return { verdict: params.value, changes: note.changes + 1 };
  }
  if (name === "clear") {
    if (!note.verdict) return note;
    return { verdict: "", changes: note.changes + 1 };
  }
  return null;
}

// buildDocument turns the request of an "sdui.render" or "sdui.action" event
// and the viewer's note into the document.
function buildDocument(request, note) {
  const t = strings(request && request.locale);
  const panel = (children) => ({ version: 1, nodes: [{ type: "panel", title: t.title, children }] });

  if (!request || !request.user || !request.user.id) {
    return panel([{ type: "text", value: t.anonymous, tone: "warn" }]);
  }
  if (!request.context || !request.context.media_id) {
    return panel([{ type: "text", value: t.noMedia, tone: "muted" }]);
  }

  const state = note.verdict === "like" ? t.liked : note.verdict === "dislike" ? t.disliked : t.none;
  const tone = note.verdict === "like" ? "ok" : note.verdict === "dislike" ? "warn" : "muted";
  const score = note.verdict === "like" ? 2 : note.verdict === "dislike" ? 0 : 1;

  return panel([
    { type: "text", value: state, tone },
    { type: "kv", pairs: [{ k: t.verdict, v: state, tone }, { k: t.changed, v: t.times(note.changes) }] },
    // "gauge" is not a node of schema version 1: it stands for a node a later
    // schema may add. A client that does not know a type draws its
    // "fallback" instead (here a line of text), or nothing without one. This
    // is how a plugin uses a newer node without breaking older clients.
    { type: "gauge", value: score, max: 2, fallback: { type: "text", value: t.score(score), tone: "muted" } },
    // invoke: the client posts the name and the params back to the server,
    // the plugin receives them as an "sdui.action" event and answers the new
    // document, drawn in place of this one.
    { type: "button", label: t.like, tone: note.verdict === "like" ? "accent" : "default", action: { type: "invoke", name: "verdict", params: { value: "like" } } },
    { type: "button", label: t.dislike, tone: note.verdict === "dislike" ? "accent" : "default", action: { type: "invoke", name: "verdict", params: { value: "dislike" } } },
    ...(note.verdict ? [{ type: "button", label: t.clear, tone: "muted", action: { type: "invoke", name: "clear" } }] : []),
    // refresh: the client asks for the document again ("sdui.render").
    { type: "button", label: t.reload, tone: "muted", action: { type: "refresh" } },
    // navigate: the client opens a screen of its own; the plugin hears nothing.
    { type: "button", label: t.search, tone: "muted", action: { type: "navigate", to: "/search" } },
  ]);
}

module.exports = { buildDocument, applyAction, parseNote, emptyNote, noteKey };
