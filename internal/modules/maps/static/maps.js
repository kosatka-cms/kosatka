// Maps module: the maps of a page ([data-maps], maps_map in
// templates/blocks/view_map.html) drawn with Leaflet (static/leaflet,
// loaded before this script) and the tiles of the module's settings
// (data-maps-tiles, -attribution, -max-zoom). The markers:
// data-maps-points (a location field's, JSON), or data-maps-source asked
// with the page's query (the View map block: what the list finds with the
// filters of the page's address). A marker with a label is a tag with it,
// one without - a pin; a click opens the item's title (a link), label and
// address. Markers close together gather into one with their number
// (Leaflet.markercluster). A map is drawn once it has a size (a hidden one
// - when shown: a phone's list / map switch); with data-maps-click it
// waits for a click on its button.
(function() {
    'use strict';

    if (!window.L) {
        return;
    }

    function el(tag, className, text) {
        const e = document.createElement(tag);
        if (className) {
            e.className = className;
        }
        if (text) {
            e.textContent = text;
        }
        return e;
    }

    // icon - a marker's look: its label as a tag, or a pin.
    function icon(label) {
        const html = el('span', label ? 'maps-tag' : 'maps-pin', label || '');
        return L.divIcon({className: 'maps-marker', html: html, iconSize: null});
    }

    // popup - what a click on a marker opens: the item's title (a link to
    // it), its label, the address; null - nothing to say.
    function popup(p) {
        const box = el('div', 'maps-popup');
        if (p.title) {
            const title = el(p.url ? 'a' : 'strong', 'maps-popup-title', p.title);
            if (p.url) {
                title.href = p.url;
            }
            box.appendChild(title);
        }
        if (p.label) {
            box.appendChild(el('span', 'maps-popup-label', p.label));
        }
        if (p.address) {
            box.appendChild(el('span', 'maps-popup-address', p.address));
        }
        return box.childNodes.length ? box : null;
    }

    // note - a line under the map (box): how much of the list it shows.
    function note(box, text) {
        const p = el('p', 'maps-note', text);
        box.parentNode.insertBefore(p, box.nextSibling);
    }

    // newMap - a Leaflet map in box with the site's tiles.
    function newMap(box) {
        const map = L.map(box, {scrollWheelZoom: false});
        map.attributionControl.setPrefix('<a href="https://leafletjs.com">Leaflet</a>');
        L.tileLayer(box.dataset.mapsTiles, {
            maxZoom: parseInt(box.dataset.mapsMaxZoom, 10) || 19,
            attribution: box.dataset.mapsAttribution || ''
        }).addTo(map);
        // The wheel scrolls the page until the map is clicked.
        map.once('click', function() { map.scrollWheelZoom.enable(); });
        return map;
    }

    // show - the points on the map (in a group of clusters for the View
    // map), the view fitting them.
    function show(box, map, points) {
        const many = points.length > 1 && box.dataset.mapsSource && L.MarkerClusterGroup;
        const labelled = points.some(function(p) { return p.label; });
        const layer = many ? new L.MarkerClusterGroup({
            showCoverageOnHover: false,
            maxClusterRadius: 48,
            // Markers at one place open in a circle: wide labels need it
            // wider than pins do.
            spiderfyDistanceMultiplier: labelled ? 3 : 1.5,
            iconCreateFunction: function(cluster) {
                return L.divIcon({className: 'maps-marker', html: el('span', 'maps-cluster', String(cluster.getChildCount())), iconSize: null});
            }
        }) : L.layerGroup();
        const bounds = [];
        points.forEach(function(p) {
            const m = L.marker([p.lat, p.lng], {icon: icon(p.label), title: p.title || p.address || ''});
            const content = popup(p);
            if (content) {
                m.bindPopup(content);
            }
            layer.addLayer(m);
            bounds.push([p.lat, p.lng]);
        });
        layer.addTo(map);
        if (bounds.length === 1) {
            map.setView(bounds[0], Math.min(16, map.getMaxZoom()));
        } else {
            map.fitBounds(bounds, {padding: [32, 32], maxZoom: 16});
        }
    }

    // points - the map's markers: its own, or its source's for the page's
    // query.
    function points(box) {
        if (!box.dataset.mapsSource) {
            try {
                return Promise.resolve({points: JSON.parse(box.dataset.mapsPoints || '[]')});
            } catch (e) {
                return Promise.reject(e);
            }
        }
        return fetch(box.dataset.mapsSource + window.location.search, {credentials: 'same-origin', headers: {'Accept': 'application/json'}})
            .then(function(r) {
                if (!r.ok) {
                    throw new Error(String(r.status));
                }
                return r.json();
            });
    }

    // draw - the map in box with its markers.
    function draw(box) {
        points(box).then(function(data) {
            const list = data.points || [];
            if (!list.length) {
                box.classList.add('maps-map--empty');
                box.textContent = '';
                box.appendChild(el('p', 'maps-empty', Kosatka.t('Nothing found to show on the map.')));
                return;
            }
            const map = newMap(box);
            show(box, map, list);
            if (data.more) {
                note(box, Kosatka.t('The map shows the first @count of @found found.', {'@count': list.length, '@found': data.found}));
            }
            if (window.ResizeObserver) {
                new ResizeObserver(function() { map.invalidateSize(); }).observe(box);
            }
        }).catch(function() {
            box.classList.add('maps-map--empty');
            box.textContent = '';
            box.appendChild(el('p', 'maps-empty', Kosatka.t('The map could not be loaded.')));
        });
    }

    // waitForClick - the map's button: the tiles load once clicked.
    function waitForClick(box) {
        const button = el('button', 'maps-load', Kosatka.t('Show the map'));
        button.type = 'button';
        const hint = el('span', 'maps-load-hint', Kosatka.t('The map comes from @host.', {'@host': box.dataset.mapsClick}));
        const wrap = el('div', 'maps-load-wrap');
        wrap.appendChild(button);
        wrap.appendChild(hint);
        box.appendChild(wrap);
        button.addEventListener('click', function() {
            box.removeChild(wrap);
            draw(box);
        });
    }

    // start - box's map once it has a size (now, or when shown).
    function start(box) {
        if (box.dataset.mapsReady) {
            return;
        }
        box.dataset.mapsReady = '1';
        const go = box.dataset.mapsClick ? waitForClick : draw;
        if ((box.offsetWidth && box.offsetHeight) || !window.ResizeObserver) {
            go(box);
            return;
        }
        const ro = new ResizeObserver(function() {
            if (box.offsetWidth && box.offsetHeight) {
                ro.disconnect();
                go(box);
            }
        });
        ro.observe(box);
    }

    function scan(root) {
        if (root.matches && root.matches('[data-maps]')) {
            start(root);
        }
        if (root.querySelectorAll) {
            root.querySelectorAll('[data-maps]').forEach(start);
        }
    }

    scan(document);
    // Maps that come later: a lazy block, a list's page loaded in place.
    new MutationObserver(function(records) {
        records.forEach(function(r) {
            r.addedNodes.forEach(function(n) {
                // Not a map's own parts (its tiles, its markers).
                if (n.nodeType === 1 && !n.closest('.leaflet-container')) {
                    scan(n);
                }
            });
        });
    }).observe(document.body, {childList: true, subtree: true});
})();
