# Leaflet

The maps module draws its maps with Leaflet, served from here: the
engine loads no script from other servers (only the map's tiles come
from the tile server set on the module's page).

- Package: `leaflet` 1.9.4 (npm), BSD-2-Clause (`LICENSE`).
- `leaflet.min.js` - the package's `dist/leaflet.js` without the source
  map comment (the maps aren't here); `leaflet.min.css` - its
  `dist/leaflet.css` as it is; `images/` - its `dist/images/`, which the
  stylesheet points to. Named `.min.*` for the module's assets
  (`entity.Module.CSS`, `JS`).

Updating: take the files of a new 1.x version the same way, check a map
on a content page, the map of a list (clusters, labels) and picking a
point in the content form.
