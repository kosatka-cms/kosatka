// Maps module: picking a location's point on a map in the content form
// (a field script, modulekit.AddFieldScript: every location field while
// the module is on). Under a field's rows ([data-field-locations], the
// core's; a row - [data-field-location] with its coordinates and address
// inputs) a map with a marker for each row's coordinates: a click on the
// map puts the point of the row last chosen (else the first without
// coordinates, else a new one, else the last), a marker dragged moves its
// row's; typed coordinates move the marker. Leaflet and the module's
// stylesheet load once a form has such a field; the tiles are the
// module's settings (/api/maps/tiles).
(function() {
    'use strict';

    const script = document.currentScript;
    const base = script ? script.src.replace(/[^/]*$/, '') : '/static/modules/maps/';
    const version = script ? (script.src.split('?')[1] || '') : '';
    const fields = document.querySelectorAll('[data-field-locations]');
    if (!fields.length) {
        return;
    }

    function asset(path) {
        return base + path + (version ? '?' + version : '');
    }

    function load(tag, attrs) {
        return new Promise(function(resolve, reject) {
            const e = document.createElement(tag);
            Object.keys(attrs).forEach(function(k) { e[k] = attrs[k]; });
            e.onload = resolve;
            e.onerror = reject;
            document.head.appendChild(e);
        });
    }

    // leaflet - Leaflet and the stylesheets, loaded once.
    function leaflet() {
        const css = [asset('leaflet/leaflet.min.css'), asset('maps.min.css')].map(function(href) {
            return load('link', {rel: 'stylesheet', href: href});
        });
        const js = window.L ? Promise.resolve() : load('script', {src: asset('leaflet/leaflet.min.js')});
        return Promise.all(css.concat([js]));
    }

    // parse - typed coordinates as [lat, lng]; null - not a point.
    function parse(text) {
        const numbers = (text || '').match(/-?\d+(?:[.,]\d+)?/g);
        if (!numbers || numbers.length !== 2) {
            return null;
        }
        const lat = parseFloat(numbers[0].replace(',', '.'));
        const lng = parseFloat(numbers[1].replace(',', '.'));
        if (Math.abs(lat) > 90 || Math.abs(lng) > 180) {
            return null;
        }
        return [lat, lng];
    }

    function format(latlng) {
        const ll = latlng.wrap();
        return (+ll.lat.toFixed(6)) + ', ' + (+ll.lng.toFixed(6));
    }

    function picker(field, settings) {
        const list = field.querySelector('[data-field-row-list]');
        const box = document.createElement('div');
        box.className = 'maps-picker';
        const hint = document.createElement('div');
        hint.className = 'form-text maps-picker-hint';
        hint.textContent = Kosatka.t('Click the map to put the point; drag a marker to move it.');
        list.parentNode.insertBefore(box, list.nextSibling);
        box.parentNode.insertBefore(hint, box.nextSibling);

        const map = L.map(box, {scrollWheelZoom: false, worldCopyJump: true}).setView([20, 0], 1);
        map.attributionControl.setPrefix('<a href="https://leafletjs.com">Leaflet</a>');
        L.tileLayer(settings.url, {maxZoom: settings.maxZoom || 19, attribution: settings.attribution || ''}).addTo(map);
        map.once('click', function() { map.scrollWheelZoom.enable(); });

        let active = null;
        const markers = new Map();

        function rows() {
            return Array.prototype.slice.call(list.querySelectorAll('[data-field-location]'));
        }

        function input(row) {
            return row.querySelector('[data-field-location-coordinates]');
        }

        function set(row, latlng) {
            const coords = input(row);
            coords.value = format(latlng);
            coords.dispatchEvent(new Event('input', {bubbles: true}));
            coords.dispatchEvent(new Event('change', {bubbles: true}));
        }

        // sync - a marker for each row with coordinates; fit - the view to
        // them.
        function sync(fit) {
            const seen = new Set();
            rows().forEach(function(row) {
                const point = parse(input(row).value);
                seen.add(row);
                let m = markers.get(row);
                if (!point) {
                    if (m) {
                        map.removeLayer(m);
                        markers.delete(row);
                    }
                    return;
                }
                if (!m) {
                    m = L.marker(point, {draggable: true, icon: L.divIcon({className: 'maps-marker', html: '<span class="maps-pin"></span>', iconSize: null})}).addTo(map);
                    m.on('dragend', function() { set(row, m.getLatLng()); });
                    m.on('click', function() { active = row; });
                    markers.set(row, m);
                } else {
                    m.setLatLng(point);
                }
            });
            markers.forEach(function(m, row) {
                if (!seen.has(row)) {
                    map.removeLayer(m);
                    markers.delete(row);
                }
            });
            if (fit && markers.size) {
                const points = Array.from(markers.values()).map(function(m) { return m.getLatLng(); });
                if (points.length === 1) {
                    map.setView(points[0], 15);
                } else {
                    map.fitBounds(points, {padding: [24, 24], maxZoom: 15});
                }
            }
        }

        // target - the row a click on the map puts its point in.
        function target() {
            const all = rows();
            if (active && all.indexOf(active) >= 0) {
                return active;
            }
            const empty = all.filter(function(row) { return !input(row).value.trim(); })[0];
            if (empty) {
                return empty;
            }
            const add = field.querySelector('[data-field-row-add]');
            if (add && !add.disabled && !add.hidden) {
                add.click();
                const added = rows();
                if (added.length > all.length) {
                    return added[added.length - 1];
                }
            }
            return all[all.length - 1];
        }

        map.on('click', function(e) {
            const row = target();
            if (row) {
                active = row;
                set(row, e.latlng);
            }
        });
        field.addEventListener('focusin', function(e) {
            const row = e.target.closest('[data-field-location]');
            if (row) {
                active = row;
            }
        });
        field.addEventListener('input', function(e) {
            if (e.target.matches('[data-field-location-coordinates]')) {
                sync(false);
            }
        });
        new MutationObserver(function() { sync(false); }).observe(list, {childList: true});
        if (window.ResizeObserver) {
            new ResizeObserver(function() { map.invalidateSize(); }).observe(box);
        }
        sync(true);
    }

    Promise.all([
        leaflet(),
        fetch('/api/maps/tiles', {credentials: 'same-origin', headers: {'Accept': 'application/json'}}).then(function(r) {
            if (!r.ok) {
                throw new Error(String(r.status));
            }
            return r.json();
        })
    ]).then(function(results) {
        fields.forEach(function(field) { picker(field, results[1]); });
    }).catch(function() {
        // No map: the coordinates are typed, as without the module.
    });
})();
