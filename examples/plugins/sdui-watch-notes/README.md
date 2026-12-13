# sdui-watch-notes

An interactive native panel on a title's page (`media.detail.sidebar`): each
viewer gives the title a verdict with buttons. The verdict is kept in the
plugin's own data store, one entry per viewer and profile.

It is one of the three reference plugins for server-driven UI surfaces:

| Plugin | Node types | Shows |
| --- | --- | --- |
| `sdui-library-stats` | `panel`, `statBar`, `kv`, `table`, `text`, `link` | a read-only document, the `grid` layout, the `refresh` interval, the request's `context` and `locale` |
| `sdui-watch-notes` (this one) | `panel`, `text`, `kv`, `button` | the three actions (`invoke`, `refresh`, `navigate`), the viewer's identity, a `fallback` for a node an older client does not know |
| `sdui-weather` | `layers`, `video`, `image`, `input`, `options`, and the others | pictures served from the plugin's folder, a text field and a list to choose from, a surface in the settings and one in the administration |

Files:

- `plugin.yaml`: the `sdui` block declares the surface; `api.user` puts the
  viewer's identity in the request.
- `surface.js`: builds the document and applies a pressed button. No dependency.
- `main.js`: answers the `sdui.render` and `sdui.action` events, and keeps
  the notes in the data store.

Package it with `make plugin-zips`, then upload `tests/plugins/sdui-watch-notes.zip`
from the administration.
