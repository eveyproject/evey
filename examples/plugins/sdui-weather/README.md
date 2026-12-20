# sdui-weather

The weather plugin as native surfaces: the weather theme's banner on the
home screen (the sky of the moment with the sun or the moon, the temperature
and the city), a city search for
each profile in the settings, and the server's default city in the
administration. Every screen is drawn by the client's own components. It is
the counterpart of the
[weather plugin](https://github.com/eveyproject/evey-plugin-weather), which
draws the same three screens in web modules.

| | `weather` | `sdui-weather` (this one) |
| --- | --- | --- |
| Drawn by | web modules in the plugin frame | the client's own components |
| Television | not shown | shown, driven with the remote |
| Sky | drawn live by a shader | a short loop recorded from that shader, one per condition and moment of the day |
| Sun and moon | photos placed by the shader | the same, recorded into the sky: a night sky per phase of the moon |
| Rain and snow | drawn by the shader | recorded from it alone, laid over the sky in "screen" |
| City | each profile searches its own | the same: a text field and a list of results |
| Server default | the administrator's page | the same, in `admin.plugin.config` |
| Forecast | read by the browser | read by the plugin through the host's `Fetch` |

Node types used: `layers`, `video`, `overlay` (the rain and the snow), `image`, `text` (with sizes and weights, two layers stacked on one anchor), `panel`,
`kv`, `input`, `options`, `button` (the `invoke` action).

Every client draws the banner alone, as the weather theme does, with no
control in it: the document asks to be fetched again every two minutes, and
the client keeps the sky on screen until the file it names changes.

Files:

- `plugin.yaml`: the `sdui` block declares the three surfaces, `web_root`
  the folder of the pictures, `external_fetch` the hosts the plugin reads,
  `config_schema` the server's default city and unit.
- `surface.js`: builds the documents from plain data, and reads a forecast
  and a city search. No dependency. `strings.js` holds the words.
- `main.js`: reads the settings, the forecast and the search, keeps each
  profile's city and unit, writes the server's default, and answers the
  `sdui.render` and `sdui.action` events.
- `assets/`: the pictures. `sky/<mood>-<day|dusk>.mp4` and
  `sky/<mood>-night-<0..7>.mp4` are the sky loops, the sun or the moon in one
  of its eight phases drawn into them, each with its poster; `sky/phone/`
  holds the same skies in the shape of a phone's frame. The skies are dry:
  `fx/rain.mp4`, `fx/snow.mp4` and `fx/storm.mp4` (and `fx/phone/`) are the
  rain and the snow alone on black, laid over any sky in "screen". `live/sun.jpg` is
  written by the plugin itself: the day's photo of the sun.
- `tools/sky/record.sh`: records the sky loops from the weather theme's own
  renderer, given a checkout of `evey-plugin-weather`, so the clouds, the
  rain, the snow, the sun and the moon are the theme's. Not needed to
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
viewer's. So the plugin decides: a profile's city and unit are kept in that
profile's prefs, reached through the `viewer` grant Evey hands a plugin with
the `prefs` permission for the request it answers (the keys the weather
plugin's web module uses, `residence.city` and the others), and the server's
default is written only for an action that comes from `admin.plugin.config`,
which Evey draws for administrators and refuses to anyone else.

Package it with `make plugin-zips`, then upload `tests/plugins/sdui-weather.zip`
from the administration.
