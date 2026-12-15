---
title: Maps
description: Locations on a map - a location field shown as a map, its point picked on a map in the content form, and a block showing what a list finds as markers labelled by a field.
sidebar:
  order: 21
---

The *Maps* module (`maps`) puts [location fields](../../guides/content-types.md)
on a map:

- an item's page shows its locations on a map;
- in the content form the point of a location is picked on a map;
- the **Map of a View** block shows what a [View](../../guides/views.md)
  finds as markers on a map, each labelled by a field of its own (a
  price, say), following the filters the list's visitor chose.

A new site gets the module installed and enabled (it is one of the
standard modules of `app install`). On a site created before the engine
had it, it starts disabled: enable it on the **Modules** page (see
[Using modules](../using-modules.md)).

The maps are drawn with [Leaflet](https://leafletjs.com) and their
pictures (tiles) come from a tile server: OpenStreetMap's unless set
otherwise (see [The tile server](#the-tile-server)).

## An item's map

On the content type's *Display: detail page* tab, pick **Map** in the
location field's *How to show*. The item's page then shows the field as
a map with a marker at each location, and the addresses under it (the
coordinates of a location without one). A click on a marker shows its
address. *Several values* decides whether all the locations are on the
map or only the first.

## Picking the point

In the content form every location field gets a map under its rows. A
click on the map puts the point into a row: the row being edited, or
else the first empty one, or else a new row (while the field takes
more), or else the last one. A marker can be dragged to move its point.
The coordinates in the row change with it; the address stays as typed -
nothing is looked up.

The map in the form uses the same tile server as the site's maps; it
loads whether the field is shown as a map or not.

## The map of a View

The block **Map of a View** (the **Blocks** page, *Place a block*) shows
on a map what a View's display finds - all of it, up to 1000 items, not
one page of the list. Its settings:

| Setting | |
|---|---|
| *Shows* | The View's display whose items are the markers. |
| *Location field* | The field whose locations are the markers. |
| *Label on a marker* | A number, list or text field shown on the marker - the price of a flat, the date of an event; *None: a pin* - a plain pin. A number shows with its field's prefix, suffix and decimals, as on the item's page. |
| *Height, px* | The map's height (200-1000; 420 by default). |

Placed on the page of the same list, the map follows its filters: a
visitor who chose two rooms and a district sees those flats on the map,
the page's address (`?rooms=2&district=…`) going with the map's
request. On another page the map shows what the display finds without
filters. A click on a marker shows the item's title as a link to its
page, the label and the address. Markers close together gather into one
with their number; a click on it zooms in.

The map is drawn when it has a size: a theme that hides it on phones
behind a *Map* switch gets it drawn when shown. When the list finds more
than the map can show, a note under it says how many of how many are
on it.

The markers come from `/api/maps/view-map/<placement>` (a JSON answer:
`points`, `found`, `more`), with the visibility of the placement: a role
that doesn't see the block gets 404. The fields shown are the block's,
set by the administrator; the request can't ask for others.

## The tile server

**Configuration → Maps** (`/admin/config/maps`, in the *Modules*
group):

| Setting | |
|---|---|
| *Tile server* | The address of the tiles with `{z}`, `{x}` and `{y}` (`{s}` - the server's subdomains, `{r}` - sharper tiles on sharp screens; a key in the address is fine). Empty - OpenStreetMap's own server, `https://tile.openstreetmap.org/{z}/{x}/{y}.png`. |
| *Whose map it is* | The line in the map's corner, as the tile service asks (links allowed). Empty with OpenStreetMap's server - its own. |
| *Closest zoom* | The closest zoom the server has tiles for (OpenStreetMap's - 19). |
| *The map on a click* | Off (the default) - maps load with the page. On - a map's place holds a *Show the map* button naming the tile server, and the tiles load after a click: the tile server learns nothing about a visitor who doesn't open the map. |

OpenStreetMap's tile server is run by volunteers on donations. It is
free for sites of moderate traffic, with no guarantee of service, and
may block a site that uses too much: read its
[tile usage policy](https://operations.osmfoundation.org/policies/tiles/).
The site keeps what the policy asks - the attribution in the map's
corner, the site's address in the `Referer` of the tile requests, no
tiles loaded in advance. A busy site, or one that can't depend on a
volunteers' service, sets another server: a commercial tile service
(with its key in the address) or its own.

A visitor's browser asks the tile server for the tiles directly: the
server sees the visitor's IP address and the site's address. Where
that needs the visitor's consent, turn on *The map on a click*.

## Themes

A map is the template `maps_map` in `blocks/view_map.html`, the View
map block `block_view_map` in the same file, and an item's map
`maps_field` in `maps/field.html`; a theme may have its own (see
[Templates](../../themes/templates.md)), keeping `{{attach "maps"}}`
and the `data-maps` attributes the script reads.

The classes: `maps-map` (with `maps-map--field` or `maps-map--view`),
`maps-field`, `maps-field-places`, `block-view-map`, `maps-tag` (a
marker's label), `maps-pin`, `maps-cluster`, `maps-popup` (with
`maps-popup-title`, `maps-popup-label`, `maps-popup-address`),
`maps-load` (the button of *The map on a click*), `maps-empty` (nothing
to show), `maps-note` (more found than shown), `maps-picker` (the
content form's map). The
look changes with the variables, on `.maps-map` or above:

| Variable | |
|---|---|
| `--maps-height` | the height of a map without its own (an item's) |
| `--maps-radius` | the corners |
| `--maps-tag-bg`, `--maps-tag-color`, `--maps-tag-border` | a marker's label |
| `--maps-pin` | a pin's colour |
| `--maps-cluster-bg`, `--maps-cluster-color` | a group of markers |

A list beside its map on a wide screen and a *List / Map* switch on a
phone are the theme's: place the block in a region next to the list,
and show or hide it with the theme's styles and script.

## Libraries

The module ships [Leaflet](https://leafletjs.com) 1.9.4 (BSD 2-Clause
license) and
[Leaflet.markercluster](https://github.com/Leaflet/Leaflet.markercluster)
2.0.0 (MIT license), with their license files, in its static files: the
site loads nothing from a CDN.

## Uninstalling

Uninstalling the module deletes its settings, makes the location fields
shown as a map show as addresses and removes the **Map of a View**
blocks. The locations stay.
