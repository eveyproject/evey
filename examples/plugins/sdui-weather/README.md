# sdui-weather

The weather plugin as native surfaces: the sky of the moment, the current
conditions and the next three days on the home screen, a city search for
each profile in the settings, and the server's default city in the
administration. Every screen is drawn by the client's own components. It is
the counterpart of the
[weather plugin](https://github.com/eveyproject/evey-plugin-weather), which
draws the same three screens in web modules.

| | `weather` | `sdui-weather` (this one) |
| --- | --- | --- |
| Drawn by | web modules in the plugin frame | the client's own components |
| Television | not shown | shown, driven with the remote |
| Sky | drawn live by a shader | a short video, one per condition and moment of the day |
| Sun and moon | photos placed by the shader | images placed by a layer, the moon in its phase |
| City | each profile searches its own | the same: a text field and a list of results |
| Server default | the administrator's page | the same, in `admin.plugin.config` |
| Forecast | read by the browser | read by the plugin through the host's `Fetch` |

Node types used: `layers`, `video`, `image`, `text` (with sizes), `panel`,
`kv`, `statBar`, `table`, `input`, `options`, `button` (the `invoke` and
`refresh` actions).

On a television the page scrolls to the control that holds the focus, so
the refresh button sits inside the sky frame when the request says
`surface: "tv"`: the remote lands on the sky, not under it. On the web and
the phone it stays in the details panel.

Files:

- `plugin.yaml`: the `sdui` block declares the three surfaces, `web_root`
  the folder of the pictures, `external_fetch` the hosts the plugin reads,
  `config_schema` the server's default city and unit.
- `surface.js`: builds the documents from plain data, and reads a forecast
  and a city search. No dependency. `strings.js` holds the words.
- `main.js`: reads the settings, the forecast and the search, keeps each
  profile's city and unit, writes the server's default, and answers the
  `sdui.render` and `sdui.action` events.
- `assets/`: the pictures. `sky/<mood>-<phase>.mp4` are the eighteen sky
  loops (six conditions, three moments of the day) with their posters,
  `moon/` the sixteen phases, `sun.png` the sun. `live/sun.jpg` is written
  by the plugin itself: the day's photo of the sun.
- `tools/make_assets.py`: draws and encodes `assets/` again. Not needed to
  install the plugin.

## The pictures

A document names a picture by its path under `web_root`; it cannot name an
address. Evey serves the file to the signed-in viewer and checks it before
the document leaves: a video must be an H.264 MP4 of at most 3 MiB, an image
a PNG, JPEG or WebP of at most 2 MiB. One refused is replaced by its
`fallback`.

The loops here are small on purpose: 640 by 360, six seconds, soft shapes.
The largest is under half a mebibyte. A document carries one video, the sky
of the moment, so a client downloads that one and no other; it keeps it, and
a refresh that names the same file downloads nothing.

The moon is a photo by NASA/GSFC, the sun a photo by NASA/SDO and the AIA
science team; both are in the public domain.

## Who may change what

The plugin's calls to Evey run with the plugin's permissions, not the
viewer's. So the plugin decides: a profile's city and unit are kept under
that profile's key, and the server's default is written only for an action
that comes from `admin.plugin.config`, which Evey draws for administrators
and refuses to anyone else.

Package it with `make plugin-zips`, then upload `tests/plugins/sdui-weather.zip`
from the administration.
