// The document of the sdui-library-stats example, built from plain data.
//
// Nothing here talks to Evey: main.js fetches the counts, this file turns
// them into a server-driven UI document (schema version 1). Keeping the two
// apart lets the document be tested without a server.
//
// Node types shown here: panel, statBar, kv, table, text, link.
// The button node and the actions are in the sdui-watch-notes example.

const STRINGS = {
  en: {
    title: "Library at a glance",
    everywhere: "All libraries",
    thisLibrary: "This library",
    movie: "Films",
    series: "Series",
    episode: "Episodes",
    total: "Titles in all",
    share: "Share of the titles",
    kind: "Kind",
    count: "Titles",
    empty: "Nothing here yet. Add a library folder and run a scan.",
    counted: "Counted when this panel was drawn; it redraws every five minutes.",
    open: "Open this library",
    search: "Search the library",
  },
  fr: {
    title: "La bibliothèque en bref",
    everywhere: "Toutes les bibliothèques",
    thisLibrary: "Cette bibliothèque",
    movie: "Films",
    series: "Séries",
    episode: "Épisodes",
    total: "Titres au total",
    share: "Part des titres",
    kind: "Type",
    count: "Titres",
    empty: "Rien pour l'instant. Ajoutez un dossier de bibliothèque et lancez une analyse.",
    counted: "Compté à l'affichage de ce panneau ; il se redessine toutes les cinq minutes.",
    open: "Ouvrir cette bibliothèque",
    search: "Chercher dans la bibliothèque",
  },
};

const KINDS = ["movie", "series", "episode"];

// The strings of the viewer's locale ("fr-CA" reads as "fr"), English otherwise.
function strings(locale) {
  const lang = String(locale || "").toLowerCase().split(/[-_]/)[0];
  return STRINGS[lang] || STRINGS.en;
}

// buildDocument turns the request of an "sdui.render" event and the counts
// main.js fetched into the document.
//
//   request: the event's payload ({slot, surface, locale, context, ...})
//   counts:  {movie, series, episode} - how many titles of each kind
function buildDocument(request, counts) {
  const t = strings(request && request.locale);
  const libraryId = (request && request.context && request.context.library_id) || "";
  const safe = (n) => (Number.isFinite(n) && n > 0 ? Math.floor(n) : 0);
  const byKind = KINDS.map((kind) => ({ kind, label: t[kind], n: safe(counts && counts[kind]) }));
  const total = byKind.reduce((sum, k) => sum + k.n, 0);
  const subtitle = libraryId ? t.thisLibrary : t.everywhere;

  if (total === 0) {
    return {
      version: 1,
      nodes: [{ type: "panel", title: t.title, subtitle, children: [{ type: "text", value: t.empty, tone: "muted" }] }],
    };
  }

  // A link only leads inside the app: an internal path under /home, /library,
  // /media, /player, /settings or /search. Anything else is drawn as text.
  const target = libraryId ? `/library/${libraryId}` : "/search";

  return {
    version: 1,
    // Two panels side by side where there is room (the web); the phone and
    // the television stack them.
    layout: "grid",
    // Ask again every five minutes while the panel is on screen.
    refresh: 300,
    nodes: [
      {
        type: "panel",
        title: t.title,
        subtitle,
        children: [
          { type: "kv", pairs: [{ k: t.total, v: String(total), tone: "accent" }] },
          // A bar per kind, filled in proportion of the whole.
          { type: "statBar", items: byKind.map((k) => ({ label: k.label, value: k.n, max: total })) },
          { type: "text", value: t.counted, tone: "muted" },
        ],
      },
      {
        type: "panel",
        title: t.share,
        children: [
          {
            type: "table",
            columns: [t.kind, t.count, "%"],
            // A row with a "to" is a control: one press (or OK on the remote)
            // opens it. Rows without one are plain text.
            rows: byKind.map((k) => ({
              cells: [k.label, String(k.n), `${Math.round((k.n * 100) / total)} %`],
              tone: k.n === 0 ? "muted" : "default",
              ...(libraryId ? { to: target } : {}),
            })),
          },
          { type: "link", label: libraryId ? t.open : t.search, to: target, tone: "accent" },
        ],
      },
    ],
  };
}

module.exports = { buildDocument, KINDS };
