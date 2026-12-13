# sdui-library-stats

A read-only native panel: how many films, series and episodes the library
holds. It fills `home.section` (every library) and `library.sidebar` (the
library on screen).

It is one of the three reference plugins for server-driven UI surfaces:

| Plugin | Node types | Shows |
| --- | --- | --- |
| `sdui-library-stats` (this one) | `panel`, `statBar`, `kv`, `table`, `text`, `link` | a read-only document, the `grid` layout, the `refresh` interval, the request's `context` and `locale` |
| `sdui-watch-notes` | `panel`, `text`, `kv`, `button` | the three actions (`invoke`, `refresh`, `navigate`), the viewer's identity, a `fallback` for a node an older client does not know |
| `sdui-weather` | `layers`, `video`, `image`, `input`, `options`, and the others | pictures served from the plugin's folder, a text field and a list to choose from, a surface in the settings and one in the administration |

Files:

- `plugin.yaml`: the `sdui` block declares the surfaces. There is no
  `frontend` module and no `web_root`.
- `surface.js`: builds the document from plain data. No dependency.
- `main.js`: answers the `sdui.render` event with that document.

The host calls a plugin makes are not filtered by the viewer's parental
controls, so this example shows counts and never titles.

Package it with `make plugin-zips`, then upload `tests/plugins/sdui-library-stats.zip`
from the administration.
