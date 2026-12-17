/*
 * The admin pages' shared form helpers, driven by data attributes
 * (admin/header.html loads this on every admin page).
 *
 * - data-show-when="<field id>=<value>" - the element is shown only while
 *   the field (a select or an input) with that id has that value (one of
 *   several: "<id>=a|b|c").
 * - <select data-filter-by="<select id>"> - its options with
 *   data-filter-value are offered only while that select has that value;
 *   a selected option that goes away resets the select to "".
 * - <tbody data-sortable data-order-input="<input id>"> - its rows with
 *   data-sort-id are dragged to a new order (by the row, or by its
 *   .drag-handle when the row isn't draggable itself); the hidden input
 *   gets the ids, comma-separated, after a drag and when the form is
 *   submitted.
 * - <tbody data-tree-sortable data-order-input="<input id>"> - a tree
 *   (terms, menu links): rows data-sort-id, data-parent-id, data-depth,
 *   rendered depth first; a row is dragged with its subtree, before or
 *   after another row on its level, or (data-tree-nest) into the middle of
 *   a row as its child; the row's <select data-tree-parent> follows, and
 *   picking a parent there moves the row under it. data-root-parent - the
 *   select's value for no parent (default ""), data-indent - the pixels
 *   per level of the row's [data-tree-indent] cell (default 20), set as
 *   its --tree-indent (the cell's padding adds it to its own).
 *   data-parent-options="<id>" - the rows' selects come with their current
 *   parent only, the list is the options of that select or <template>
 *   (every row's list in every row would grow with the square of the
 *   rows): a row's select gets it, but the row and its subtree, when it
 *   is focused and when a drag gives it a parent it lacks.
 * - <tbody data-group-sortable data-order-input="<input id>"> - fields
 *   with groups: a group's header row (data-group-header) is dragged with
 *   its members (data-member-of="<header's data-sort-id>"), groups don't
 *   nest; a field dropped on a group's header or member joins it, dropped
 *   elsewhere leaves it; its <select data-group-select> follows (and
 *   moves it when changed). data-member-class - the member rows' class.
 *   All three drag with Kosatka.sortable (app.js); the blocks' regions
 *   have their own script on it (admin_blocks.js).
 * - <form data-autosubmit> - submitted as soon as one of its selects or
 *   checkboxes changes (filters of a list).
 * - [data-focal-picker] - an image's focal point: a click on its
 *   [data-focal-image] puts the point there (its hidden inputs focal_x,
 *   focal_y - percent; [data-focal-dot] marks it), [data-focal-clear]
 *   removes it; each [data-focal-crop] box shows the image cropped as a
 *   style cropping at the point would (centered on it, as far as the
 *   image allows; no point - the center).
 * - <button data-fill-target="<input id>" data-fill-value="…"> - puts the
 *   value into that input (a suggestion, e.g. a link field's sites).
 * - <button data-close-details> - closes the <details> it is in (a form
 *   folded in one: its Cancel), the focus back on its summary.
 * - <button data-insert-token="…"> - puts the text at the cursor of the
 *   [data-token-target] field edited last (the first one before any), the
 *   placeholders of an email.
 * - <input data-date-example="<element id>" data-date-names="{…}"> - a
 *   date format's pattern: the element shows today in it as it is typed
 *   (the pattern letters of pkg/dateformat; the names - F, f, M of the
 *   months, l, D of the weekdays - in the site's language).
 * - .menu-link-form - a menu link's target (menus/link_target_fields.html):
 *   the fields of the type chosen, the content and term searches.
 * - .admin-sidebar-toggle - on a narrow screen opens and closes the menu
 *   (#admin-sidebar) over the page; Escape or a click beside it closes it.
 * - .admin-brand-logo - the site's own logo in the menu: a dark one (by
 *   its pixels) gets the class is-dark, a light plate under it; not one
 *   with a background of its own.
 * - .admin-sidebar-resizer, .admin-sidebar-collapse - on a wide screen the
 *   menu's width: its edge dragged (200..400px; narrower than 140px - the
 *   menu collapsed to its sections' icons, body.admin-sidebar-collapsed),
 *   or moved by the keys (arrows, Home - collapsed, End - the widest,
 *   Enter - collapsed or expanded), a double click on it or the button
 *   collapse and expand it. Kept in the kosatka_admin_sidebar cookie for
 *   the server to render the next page with (interfaces/admin_sidebar.go).
 *   Collapsed, a section opened shows its pages beside the menu: one at a
 *   time, closed by a click elsewhere, Escape or the focus leaving it.
 * - .admin-search-open, #admin-search - the admin's search: the menu's
 *   pages (as the user sees them) found by their names (data-search-label
 *   - the English one too), their sections' and groups' names and their
 *   keywords (data-search-words: the English ones and their translation),
 *   in a dialog opened by the button or Ctrl+K (⌘K); arrows choose, Enter
 *   opens (with Ctrl or ⌘ - in a new tab).
 */
(function () {
    function showWhen() {
        document.querySelectorAll('[data-show-when]').forEach(function (el) {
            var rule = el.getAttribute('data-show-when');
            var eq = rule.indexOf('=');
            var field = document.getElementById(rule.slice(0, eq));
            if (!field) return;
            el.style.display = rule.slice(eq + 1).split('|').indexOf(field.value) !== -1 ? '' : 'none';
        });
    }

    function filterOptions(select) {
        var by = document.getElementById(select.getAttribute('data-filter-by'));
        if (!by) return;
        Array.prototype.forEach.call(select.options, function (o) {
            if (!o.hasAttribute('data-filter-value')) return;
            o.hidden = o.disabled = o.getAttribute('data-filter-value') !== by.value;
        });
        if (select.selectedOptions[0] && select.selectedOptions[0].disabled) {
            select.value = '';
        }
    }

    function filterAll() {
        document.querySelectorAll('select[data-filter-by]').forEach(filterOptions);
    }

    document.addEventListener('change', function (e) {
        if (!e.target.id) return;
        showWhen();
        filterAll();
    });

    function rowsOf(tbody) {
        return Array.prototype.slice.call(tbody.querySelectorAll('tr[data-sort-id]'));
    }

    function idsOf(tbody) {
        return rowsOf(tbody).map(function (row) { return row.getAttribute('data-sort-id'); }).join(',');
    }

    // dragRows - the drag of tbody's rows (Kosatka.sortable): group picks
    // the rows moved with the row dragged, over places them (none - before
    // or after the row hovered); after a drag and on the form's submit the
    // order goes into data-order-input.
    function dragRows(tbody, group, over) {
        var input = document.getElementById(tbody.getAttribute('data-order-input'));
        function done() {
            if (input) input.value = idsOf(tbody);
        }
        Kosatka.sortable(tbody, {items: 'tr[data-sort-id]', group: group, over: over, end: done});
        if (input && input.form) input.form.addEventListener('submit', done);
    }

    function treeSortable(tbody) {
        var nest = tbody.hasAttribute('data-tree-nest');
        var root = tbody.getAttribute('data-root-parent') || '';
        var indent = parseInt(tbody.getAttribute('data-indent') || '20', 10);

        var options = document.getElementById(tbody.getAttribute('data-parent-options') || '');

        function depthOf(row) { return parseInt(row.getAttribute('data-depth'), 10) || 0; }
        function byID(id) { return tbody.querySelector('tr[data-sort-id="' + id + '"]'); }
        // A row's subtree: the following rows deeper than it (the tree is
        // rendered depth first).
        function blockOf(row) {
            var block = [row];
            for (var next = row.nextElementSibling; next && depthOf(next) > depthOf(row); next = next.nextElementSibling) {
                block.push(next);
            }
            return block;
        }
        // The list of parents (data-parent-options) into a row's select,
        // its value kept: every option but the row and its subtree.
        function fillParents(select) {
            if (!options) return;
            var value = select.value;
            var own = {};
            blockOf(select.closest('tr')).forEach(function (r) { own[r.getAttribute('data-sort-id')] = true; });
            var list = document.createDocumentFragment();
            (options.content || options).querySelectorAll('option').forEach(function (o) {
                if (!own[o.value]) list.appendChild(new Option(o.textContent, o.value));
            });
            select.replaceChildren(list);
            select.value = value;
        }
        function place(block, anchor, parentID, depth) {
            var delta = depth - depthOf(block[0]);
            block.forEach(function (r) {
                tbody.insertBefore(r, anchor);
                if (delta) {
                    var d = depthOf(r) + delta;
                    r.setAttribute('data-depth', d);
                    var cell = r.querySelector('[data-tree-indent]');
                    if (cell) cell.style.setProperty('--tree-indent', (d * indent) + 'px');
                }
            });
            block[0].setAttribute('data-parent-id', parentID);
            var select = block[0].querySelector('select[data-tree-parent]');
            if (select) {
                if (!Array.prototype.some.call(select.options, function (o) { return o.value === parentID; })) fillParents(select);
                select.value = parentID;
            }
        }

        dragRows(tbody, blockOf, function (block, row, y) {
            var after = blockOf(row);
            if (nest && y > 0.25 && y < 0.75) {
                place(block, row.nextSibling, row.getAttribute('data-sort-id'), depthOf(row) + 1);
            } else if (y < (nest ? 0.25 : 0.5)) {
                place(block, row, row.getAttribute('data-parent-id') || root, depthOf(row));
            } else {
                place(block, after[after.length - 1].nextSibling, row.getAttribute('data-parent-id') || root, depthOf(row));
            }
        });

        // Picking a parent moves the row with its subtree after the
        // parent's children (no parent - to the end).
        tbody.querySelectorAll('select[data-tree-parent]').forEach(function (select) {
            select.addEventListener('focus', function () { fillParents(select); });
            select.addEventListener('change', function () {
                var row = select.closest('tr');
                var block = blockOf(row);
                if (!select.value || select.value === root) {
                    place(block, null, root, 0);
                    return;
                }
                var parent = byID(select.value);
                if (!parent || block.indexOf(parent) !== -1) return;
                var children = blockOf(parent);
                place(block, children[children.length - 1].nextSibling, select.value, depthOf(parent) + 1);
            });
        });
    }

    function groupSortable(tbody) {
        var memberClass = tbody.getAttribute('data-member-class');
        function byID(id) { return tbody.querySelector('tr[data-sort-id="' + id + '"]'); }
        function blockOf(row) {
            if (!row.hasAttribute('data-group-header')) return [row];
            var id = row.getAttribute('data-sort-id');
            var block = [row];
            for (var next = row.nextElementSibling; next && next.getAttribute('data-member-of') === id; next = next.nextElementSibling) {
                block.push(next);
            }
            return block;
        }
        // setGroup - a row's membership (its attribute, class, handle and
        // select), not its place.
        function setGroup(row, groupID) {
            var handle = row.querySelector('.drag-handle');
            var select = row.querySelector('select[data-group-select]');
            if (groupID) {
                row.setAttribute('data-member-of', groupID);
                if (memberClass) row.classList.add(memberClass);
                if (handle) {
                    handle.innerHTML = '&#8631;';
                    handle.title = Kosatka.t ? Kosatka.t('Drag to reorder or move the field out of the group') : '';
                }
            } else {
                row.removeAttribute('data-member-of');
                if (memberClass) row.classList.remove(memberClass);
                if (handle) {
                    handle.innerHTML = '&#9776;';
                    handle.title = Kosatka.t ? Kosatka.t('Drag to reorder or add the field to a group') : '';
                }
            }
            if (select) select.value = groupID || '0';
        }

        dragRows(tbody, blockOf, function (block, row, y) {
            if (block[0].hasAttribute('data-group-header')) {
                // A group goes before or after another group or field as a
                // whole, never into one: hovering a group snaps to its ends.
                var target = row.hasAttribute('data-member-of') ? byID(row.getAttribute('data-member-of')) : row;
                var targetBlock = blockOf(target);
                var first = targetBlock[0].getBoundingClientRect(), last = targetBlock[targetBlock.length - 1].getBoundingClientRect();
                var rowRect = row.getBoundingClientRect();
                var yAll = (rowRect.top + y * rowRect.height - first.top) / ((last.bottom - first.top) || 1);
                var anchor = yAll > 0.5 ? targetBlock[targetBlock.length - 1].nextSibling : targetBlock[0];
                block.forEach(function (r) { tbody.insertBefore(r, anchor); });
                return;
            }
            // A field: onto a group's header - its first member; onto a
            // member - next to it, in that group; elsewhere - out of groups.
            var field = block[0];
            if (row.hasAttribute('data-group-header')) {
                tbody.insertBefore(field, row.nextSibling);
                setGroup(field, row.getAttribute('data-sort-id'));
                return;
            }
            tbody.insertBefore(field, y > 0.5 ? row.nextSibling : row);
            setGroup(field, row.getAttribute('data-member-of'));
        });

        tbody.querySelectorAll('select[data-group-select]').forEach(function (select) {
            select.addEventListener('change', function () {
                var row = select.closest('tr');
                var groupID = select.value && select.value !== '0' ? select.value : null;
                // Into a group - after its last member; out of one - right
                // after the group it leaves.
                var header = byID(groupID || row.getAttribute('data-member-of'));
                if (groupID && !header) return;
                if (header) {
                    var block = blockOf(header).filter(function (r) { return r !== row; });
                    tbody.insertBefore(row, block[block.length - 1].nextSibling);
                }
                setGroup(row, groupID);
            });
        });
    }

    // menuLinkForm - a menu link's target: the fields of the type chosen;
    // the content and term searches (Kosatka.autocomplete) put the id in
    // their hidden inputs.
    function menuLinkForm(root) {
        var typeSelect = root.querySelector('.menu-link-type-select');
        if (!typeSelect) return;

        function applyType() {
            var type = typeSelect.value;
            root.querySelectorAll('.menu-link-target-fields').forEach(function (div) {
                div.style.display = (div.dataset.for === type) ? '' : 'none';
            });
        }
        applyType();
        typeSelect.addEventListener('change', applyType);

        // setupSearch - the input's suggestions (Kosatka.autocomplete) from
        // url(query) (none - nothing to search yet); a pick puts the id in
        // the hidden input.
        function setupSearch(inputSel, hiddenSel, url, label) {
            var input = root.querySelector(inputSel);
            var hidden = root.querySelector(hiddenSel);
            if (!input || !hidden) return;
            Kosatka.autocomplete(input, {
                source: function (q) {
                    var u = url(q);
                    if (!u) return [];
                    return fetch(u).then(function (resp) { return resp.json(); }).then(function (data) {
                        return data.nodes || data.suggestions || [];
                    });
                },
                label: label,
                empty: Kosatka.t('Nothing found'),
                pick: function (item) {
                    hidden.value = item.id;
                    input.value = label(item);
                }
            });
        }

        setupSearch('.menu-link-node-search', '.menu-link-node-id',
            function (q) { return '/api/nodes/search?q=' + encodeURIComponent(q); },
            function (item) { return item.title + ' (' + item.type + ')'; }
        );

        var vocabSelect = root.querySelector('.menu-link-vocabulary-select');
        setupSearch('.menu-link-term-search', '.menu-link-term-id',
            function (q) {
                if (!vocabSelect || !vocabSelect.value) return null;
                return '/api/taxonomy/autocomplete?vid=' + vocabSelect.value + '&q=' + encodeURIComponent(q);
            },
            function (item) { return item.name; }
        );
    }

    // dateExample - today in the pattern typed into input.
    function dateExample(input) {
        var example = document.getElementById(input.getAttribute('data-date-example'));
        var names = {};
        try {
            names = JSON.parse(input.getAttribute('data-date-names') || '{}');
        } catch (e) {
            return;
        }
        function pad(n) { return n < 10 ? '0' + n : String(n); }
        function format(d, p) {
            var out = '';
            for (var i = 0; i < p.length; i++) {
                var c = p[i];
                if (c === '\\') { if (i + 1 < p.length) { out += p[++i]; } continue; }
                switch (c) {
                    case 'd': out += pad(d.getDate()); break;
                    case 'j': out += d.getDate(); break;
                    case 'm': out += pad(d.getMonth() + 1); break;
                    case 'n': out += d.getMonth() + 1; break;
                    case 'F': case 'f': case 'M': out += (names[c] || [])[d.getMonth()] || ''; break;
                    case 'Y': out += d.getFullYear(); break;
                    case 'y': out += pad(d.getFullYear() % 100); break;
                    case 'H': out += pad(d.getHours()); break;
                    case 'G': out += d.getHours(); break;
                    case 'h': out += pad(d.getHours() % 12 || 12); break;
                    case 'g': out += d.getHours() % 12 || 12; break;
                    case 'A': out += d.getHours() < 12 ? 'AM' : 'PM'; break;
                    case 'a': out += d.getHours() < 12 ? 'am' : 'pm'; break;
                    case 'l': case 'D': out += (names[c] || [])[d.getDay()] || ''; break;
                    case 'N': out += d.getDay() || 7; break;
                    case 'i': out += pad(d.getMinutes()); break;
                    case 's': out += pad(d.getSeconds()); break;
                    default: out += c;
                }
            }
            return out;
        }
        if (!example) return;
        input.addEventListener('input', function () { example.textContent = format(new Date(), input.value); });
    }

    document.addEventListener('DOMContentLoaded', function () {
        showWhen();
        filterAll();
        document.querySelectorAll('input[data-date-example]').forEach(dateExample);
        document.querySelectorAll('.menu-link-form').forEach(menuLinkForm);
        document.querySelectorAll('tbody[data-sortable]').forEach(function (tbody) { dragRows(tbody); });
        document.querySelectorAll('tbody[data-tree-sortable]').forEach(treeSortable);
        document.querySelectorAll('tbody[data-group-sortable]').forEach(groupSortable);
        document.querySelectorAll('[data-focal-picker]').forEach(focalPicker);
    });

    // An image's focal point picked by a click.
    function focalPicker(box) {
        var image = box.querySelector('[data-focal-image]');
        var dot = box.querySelector('[data-focal-dot]');
        var x = box.querySelector('input[name="focal_x"]');
        var y = box.querySelector('input[name="focal_y"]');
        var clear = box.querySelector('[data-focal-clear]');
        if (!image || !x || !y) return;
        function point() {
            return x.value === '' ? null : {x: +x.value / 100, y: +y.value / 100};
        }
        // A crop box: the image covering it, moved so that the point is in
        // its middle without leaving a gap (the server's crop, fillAt).
        function crop(el, p) {
            var img = el.querySelector('img');
            var bw = el.clientWidth, bh = el.clientHeight;
            var iw = img.naturalWidth, ih = img.naturalHeight;
            if (!bw || !bh || !iw || !ih) return;
            var scale = Math.max(bw / iw, bh / ih);
            var w = iw * scale, h = ih * scale;
            var at = p || {x: 0.5, y: 0.5};
            var left = Math.min(0, Math.max(bw - w, bw / 2 - at.x * w));
            var top = Math.min(0, Math.max(bh - h, bh / 2 - at.y * h));
            img.style.objectPosition = left + 'px ' + top + 'px';
        }
        function show() {
            var p = point();
            if (dot) {
                dot.hidden = !p;
                if (p) {
                    dot.style.left = (p.x * 100) + '%';
                    dot.style.top = (p.y * 100) + '%';
                }
            }
            if (clear) clear.hidden = !p;
            box.querySelectorAll('[data-focal-crop]').forEach(function (el) { crop(el, p); });
        }
        image.addEventListener('click', function (e) {
            var r = image.getBoundingClientRect();
            x.value = Math.round(Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)) * 100);
            y.value = Math.round(Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) * 100);
            show();
        });
        if (clear) {
            clear.addEventListener('click', function () {
                x.value = y.value = '';
                show();
            });
        }
        box.querySelectorAll('[data-focal-crop] img').forEach(function (img) {
            if (!img.complete) img.addEventListener('load', show);
        });
        show();
    }

    // A suggestion put into its input.
    document.addEventListener('click', function (e) {
        var btn = e.target.closest('[data-fill-target]');
        if (!btn) return;
        var input = document.getElementById(btn.getAttribute('data-fill-target'));
        if (!input) return;
        input.value = btn.getAttribute('data-fill-value') || '';
        input.focus();
    });

    // A folded form's Cancel.
    document.addEventListener('click', function (e) {
        var btn = e.target.closest('[data-close-details]');
        if (!btn) return;
        var details = btn.closest('details');
        if (!details) return;
        details.open = false;
        var summary = details.querySelector('summary');
        if (summary) summary.focus();
    });

    // A placeholder put at the cursor of the field edited last.
    var tokenTarget = null;
    document.addEventListener('focusin', function (e) {
        if (e.target.matches && e.target.matches('[data-token-target]')) tokenTarget = e.target;
    });
    document.addEventListener('click', function (e) {
        var btn = e.target.closest('[data-insert-token]');
        if (!btn) return;
        var field = tokenTarget || document.querySelector('[data-token-target]');
        if (!field) return;
        var token = btn.getAttribute('data-insert-token');
        var start = field.selectionStart == null ? field.value.length : field.selectionStart;
        var end = field.selectionEnd == null ? start : field.selectionEnd;
        field.value = field.value.slice(0, start) + token + field.value.slice(end);
        field.focus();
        field.setSelectionRange(start + token.length, start + token.length);
    });

    // Filters applied when a select changes.
    document.addEventListener('change', function (e) {
        var form = e.target.closest('form[data-autosubmit]');
        if (form && (e.target.tagName === 'SELECT' || e.target.type === 'checkbox')) form.submit();
    });

    // The admin menu on a narrow screen.
    (function () {
        var toggle = document.querySelector('.admin-sidebar-toggle');
        var sidebar = document.getElementById('admin-sidebar');
        if (!toggle || !sidebar) return;
        function setOpen(open) {
            document.body.classList.toggle('admin-sidebar-open', open);
            toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
        }
        toggle.addEventListener('click', function (e) {
            e.stopPropagation();
            setOpen(!document.body.classList.contains('admin-sidebar-open'));
        });
        document.addEventListener('click', function (e) {
            if (document.body.classList.contains('admin-sidebar-open') && !sidebar.contains(e.target)) setOpen(false);
        });
        document.addEventListener('keydown', function (e) {
            if (e.key === 'Escape' && document.body.classList.contains('admin-sidebar-open')) {
                setOpen(false);
                toggle.focus();
            }
        });
    })();

    // The site's logo in the menu, whose colour is dark: is it seen there?
    (function () {
        var logo = document.querySelector('.admin-brand-logo');
        if (!logo) return;

        // The mean luminance (WCAG) of the pixels that aren't see-through;
        // a logo that fills its frame has its own background - as a light
        // one, it's left as it is.
        function dark() {
            var w = 120, h = Math.max(1, Math.round(w * logo.naturalHeight / logo.naturalWidth)) || w;
            var canvas = document.createElement('canvas');
            canvas.width = w;
            canvas.height = h;
            var ctx = canvas.getContext('2d');
            ctx.drawImage(logo, 0, 0, w, h);
            var px = ctx.getImageData(0, 0, w, h).data, seen = 0, sum = 0;
            for (var i = 0; i < px.length; i += 4) {
                if (px[i + 3] < 128) continue;
                seen++;
                sum += 0.2126 * linear(px[i]) + 0.7152 * linear(px[i + 1]) + 0.0722 * linear(px[i + 2]);
            }
            // 0.2 - between the menu's colour and white the contrast is even.
            return seen > 0 && seen < 0.9 * w * h && sum / seen < 0.2;
        }
        function linear(c) {
            c /= 255;
            return c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
        }
        function check() {
            var isDark = true;
            try {
                isDark = dark();
            } catch (e) {
                // From another address (a file storage's): its pixels can't
                // be read. Logos are mostly made for a light page.
            }
            logo.classList.toggle('is-dark', isDark);
        }
        if (logo.complete && logo.naturalWidth) check();
        else logo.addEventListener('load', check);
    })();

    // The admin menu's width on a wide screen.
    (function () {
        var MIN = 200, MAX = 400, DEFAULT = 232, COLLAPSE_BELOW = 140, COLLAPSED = 64, STEP = 16;
        var body = document.body;
        var sidebar = document.getElementById('admin-sidebar');
        var resizer = sidebar && sidebar.querySelector('.admin-sidebar-resizer');
        var button = sidebar && sidebar.querySelector('.admin-sidebar-collapse');
        if (!resizer) return;
        var wide = window.matchMedia('(min-width: 992px)');
        var sections = sidebar.querySelectorAll('details.admin-nav-section');

        function width() {
            var w = parseInt(body.style.getPropertyValue('--admin-sidebar-width'), 10);
            return w >= MIN && w <= MAX ? w : DEFAULT;
        }
        function collapsed() {
            return body.classList.contains('admin-sidebar-collapsed');
        }
        // Collapsed on a wide screen: icons only, sections open beside.
        function iconsOnly() {
            return collapsed() && wide.matches;
        }
        function save() {
            document.cookie = 'kosatka_admin_sidebar=' + (collapsed() ? 'c' : '') + width() +
                '; path=/; max-age=31536000; samesite=lax' + (location.protocol === 'https:' ? '; secure' : '');
        }
        // The sections as the page came: the current one open - unless
        // only the icons show.
        function resetSections() {
            sections.forEach(function (d) {
                d.open = !iconsOnly() && d.classList.contains('is-current');
                d.querySelector('.admin-nav-items').style.top = '';
            });
        }
        function sync() {
            var c = collapsed();
            resizer.setAttribute('aria-valuenow', String(c ? COLLAPSED : width()));
            if (button) {
                button.setAttribute('aria-expanded', c ? 'false' : 'true');
                button.querySelector('.admin-nav-label').textContent = button.getAttribute(c ? 'data-label-expand' : 'data-label-collapse');
            }
        }
        function setCollapsed(c) {
            if (c === collapsed()) return;
            body.classList.toggle('admin-sidebar-collapsed', c);
            resetSections();
            sync();
        }
        function setWidth(w) {
            body.style.setProperty('--admin-sidebar-width', Math.max(MIN, Math.min(MAX, Math.round(w))) + 'px');
            sync();
        }

        resizer.addEventListener('pointerdown', function (e) {
            if (e.button !== 0 || !wide.matches) return;
            e.preventDefault();
            resizer.focus();
            resizer.setPointerCapture(e.pointerId);
            var left = sidebar.getBoundingClientRect().left;
            body.classList.add('admin-sidebar-resizing');
            function move(ev) {
                var w = ev.clientX - left;
                if (w < COLLAPSE_BELOW) {
                    setCollapsed(true);
                } else {
                    setCollapsed(false);
                    setWidth(w);
                }
            }
            function up() {
                resizer.removeEventListener('pointermove', move);
                resizer.removeEventListener('pointerup', up);
                resizer.removeEventListener('pointercancel', up);
                body.classList.remove('admin-sidebar-resizing');
                save();
            }
            resizer.addEventListener('pointermove', move);
            resizer.addEventListener('pointerup', up);
            resizer.addEventListener('pointercancel', up);
        });
        resizer.addEventListener('dblclick', function () {
            setCollapsed(!collapsed());
            save();
        });
        resizer.addEventListener('keydown', function (e) {
            var w = width();
            switch (e.key) {
            case 'ArrowLeft':
                if (collapsed()) return;
                if (w > MIN) setWidth(w - STEP); else setCollapsed(true);
                break;
            case 'ArrowRight':
                if (collapsed()) setCollapsed(false); else setWidth(w + STEP);
                break;
            case 'Home':
                setCollapsed(true);
                break;
            case 'End':
                setCollapsed(false);
                setWidth(MAX);
                break;
            case 'Enter':
                setCollapsed(!collapsed());
                break;
            default:
                return;
            }
            e.preventDefault();
            save();
        });
        if (button) {
            button.addEventListener('click', function () {
                setCollapsed(!collapsed());
                save();
            });
        }

        // Collapsed: one section's pages beside the menu at a time, kept
        // on the screen (moved up when they'd go below it).
        sidebar.addEventListener('toggle', function (e) {
            var d = e.target;
            if (!iconsOnly() || !d.open || !d.matches('details.admin-nav-section')) return;
            sections.forEach(function (o) {
                if (o !== d) o.open = false;
            });
            var items = d.querySelector('.admin-nav-items');
            items.style.top = '';
            var over = items.getBoundingClientRect().bottom - (window.innerHeight - 8);
            if (over > 0) items.style.top = -Math.min(over, d.getBoundingClientRect().top - 8) + 'px';
        }, true);
        function closeOpen(focusSummary) {
            sections.forEach(function (d) {
                if (!d.open) return;
                d.open = false;
                if (focusSummary) d.querySelector('summary').focus();
            });
        }
        document.addEventListener('click', function (e) {
            if (iconsOnly() && !e.target.closest('details.admin-nav-section[open]')) closeOpen(false);
        });
        document.addEventListener('keydown', function (e) {
            if (e.key === 'Escape' && iconsOnly()) closeOpen(true);
        });
        // The focus moved elsewhere (Tab), not lost to a click (the click
        // decides).
        sidebar.addEventListener('focusout', function (e) {
            var d = e.target.closest('details.admin-nav-section[open]');
            if (iconsOnly() && d && e.relatedTarget && !d.contains(e.relatedTarget)) d.open = false;
        });
        // The page came collapsed (no section open): on a narrow screen
        // the menu shows in full - its current section open.
        if (collapsed() && !wide.matches) resetSections();
        wide.addEventListener('change', resetSections);
        sync();
    })();

    // The admin's search.
    (function () {
        var dialog = document.getElementById('admin-search');
        var opener = document.querySelector('.admin-search-open');
        var sidebar = document.getElementById('admin-sidebar');
        if (!dialog || !opener || !sidebar || typeof dialog.showModal !== 'function') return;
        var input = dialog.querySelector('.admin-search-input');
        var list = dialog.querySelector('.admin-search-results');
        var hint = dialog.querySelector('[data-search-hint]');
        var none = dialog.querySelector('[data-search-none]');
        var pages = null, shown = [], selected = -1;
        if (/Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)) {
            opener.querySelector('.admin-search-key').textContent = '\u2318K';
        }

        // Lower case, no accents (ё - е, é - e), words apart.
        function norm(s) {
            return (s || '').toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')
                .replace(/[^\p{L}\p{N}]+/gu, ' ').trim();
        }
        function textOf(el) {
            var copy = el.cloneNode(true);
            copy.querySelectorAll('.admin-nav-count, .admin-nav-dot').forEach(function (x) { x.remove(); });
            return copy.textContent.replace(/\s+/g, ' ').trim();
        }
        // The menu's pages: the label, where it is (section › group or
        // item of a tab, or "Create content"), its section's icon, its
        // count, the words.
        function index() {
            var out = [];
            sidebar.querySelectorAll('.admin-nav a[href]').forEach(function (a) {
                var where = [], whereSource = [], icon = a.querySelector('.admin-nav-icon');
                var section = a.closest('details.admin-nav-section');
                if (section) {
                    var summary = section.querySelector(':scope > summary');
                    where.push(textOf(summary.querySelector('.admin-nav-label')));
                    whereSource.push(summary.getAttribute('data-search-label') || '');
                    icon = summary.querySelector('.admin-nav-icon');
                    var create = a.closest('details.admin-nav-create');
                    if (create) {
                        where.push(textOf(create.querySelector(':scope > summary')));
                    } else {
                        // Its group, and a tab's item.
                        var item = a.classList.contains('admin-nav-tab'), at = where.length;
                        for (var p = a.previousElementSibling; p; p = p.previousElementSibling) {
                            var group = p.classList.contains('admin-nav-group');
                            if (!group && !(item && p.classList.contains('admin-nav-item'))) continue;
                            where.splice(at, 0, textOf(p));
                            whereSource.push(p.getAttribute('data-search-label') || '');
                            if (group) break;
                            item = false;
                        }
                    }
                }
                var label = textOf(a.querySelector('.admin-nav-label') || a);
                var count = a.querySelector('.admin-nav-count');
                out.push({
                    href: a.getAttribute('href'), label: label, where: where.join(' \u203a '), icon: icon,
                    count: count ? count.textContent : '',
                    name: norm(label), source: norm(a.getAttribute('data-search-label')),
                    words: norm(where.concat(whereSource).join(' ') + ' ' + (a.getAttribute('data-search-words') || ''))
                });
            });
            return out;
        }
        function startsWord(s, t) {
            return s.indexOf(t) === 0 || s.indexOf(' ' + t) !== -1;
        }
        // A word of the query in a page: in its name - the more, the
        // nearer its start; in its English name a little less; else in
        // the other words. 0 - not found.
        function scoreWord(page, t) {
            if (page.name.indexOf(t) === 0) return 100;
            if (page.source.indexOf(t) === 0) return 70;
            if (startsWord(page.name, t)) return 60;
            if (startsWord(page.source, t)) return 45;
            if (page.name.indexOf(t) !== -1) return 40;
            if (startsWord(page.words, t)) return 25;
            if (page.words.indexOf(t) !== -1 || page.source.indexOf(t) !== -1) return 10;
            return 0;
        }
        // Each word of the query must be found; a long one also without
        // its last one or two letters (an ending: "статью" - "статья"),
        // as a word's start, for less.
        function score(page, tokens) {
            var total = 0;
            for (var i = 0; i < tokens.length; i++) {
                var t = tokens[i], s = scoreWord(page, t);
                for (var cut = 1; !s && cut <= 2 && t.length - cut >= 4; cut++) {
                    var stem = t.slice(0, -cut);
                    if (startsWord(page.name, stem)) s = 30;
                    else if (startsWord(page.source, stem)) s = 20;
                    else if (startsWord(page.words, stem)) s = 8;
                }
                if (!s) return 0;
                total += s;
            }
            return total;
        }
        function select(i) {
            selected = i;
            Array.prototype.forEach.call(list.children, function (li, j) {
                li.setAttribute('aria-selected', j === i ? 'true' : 'false');
            });
            if (i < 0) {
                input.removeAttribute('aria-activedescendant');
                return;
            }
            input.setAttribute('aria-activedescendant', list.children[i].id);
            list.children[i].scrollIntoView({block: 'nearest'});
        }
        function go(i, newTab) {
            var page = shown[i];
            if (!page) return;
            if (newTab) window.open(page.href, '_blank');
            else window.location.href = page.href;
        }
        function render() {
            var tokens = norm(input.value).split(' ').filter(Boolean);
            shown = [];
            if (tokens.length) {
                if (!pages) pages = index();
                shown = pages.map(function (page, i) { return {page: page, score: score(page, tokens), i: i}; })
                    .filter(function (r) { return r.score > 0; })
                    .sort(function (a, b) { return b.score - a.score || a.i - b.i; })
                    .slice(0, 10)
                    .map(function (r) { return r.page; });
            }
            list.textContent = '';
            shown.forEach(function (page, i) {
                var li = document.createElement('li');
                li.id = 'admin-search-option-' + i;
                li.className = 'admin-search-option';
                li.setAttribute('role', 'option');
                if (page.icon) li.appendChild(page.icon.cloneNode(true));
                var text = document.createElement('span');
                text.className = 'admin-search-text';
                var name = document.createElement('span');
                name.className = 'admin-search-name';
                name.textContent = page.label;
                text.appendChild(name);
                if (page.where) {
                    var where = document.createElement('span');
                    where.className = 'admin-search-where';
                    where.textContent = page.where;
                    text.appendChild(where);
                }
                li.appendChild(text);
                if (page.count) {
                    var count = document.createElement('span');
                    count.className = 'admin-nav-count';
                    count.textContent = page.count;
                    li.appendChild(count);
                }
                li.addEventListener('click', function (e) { go(i, e.ctrlKey || e.metaKey); });
                li.addEventListener('mousemove', function () { if (selected !== i) select(i); });
                list.appendChild(li);
            });
            hint.hidden = tokens.length > 0;
            none.hidden = !tokens.length || shown.length > 0;
            input.setAttribute('aria-expanded', shown.length ? 'true' : 'false');
            select(shown.length ? 0 : -1);
        }
        function open() {
            if (dialog.open) {
                input.select();
                return;
            }
            pages = null; // the menu as it is now
            dialog.showModal();
            input.select();
            render();
        }

        opener.addEventListener('click', open);
        input.addEventListener('input', render);
        input.addEventListener('keydown', function (e) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                if (!shown.length) return;
                e.preventDefault();
                select((selected + (e.key === 'ArrowDown' ? 1 : -1) + shown.length) % shown.length);
            } else if (e.key === 'Enter' && !e.isComposing) {
                e.preventDefault();
                go(selected, e.ctrlKey || e.metaKey);
            }
        });
        // A click on the backdrop closes it.
        dialog.addEventListener('click', function (e) {
            if (e.target === dialog) dialog.close();
        });
        // Ctrl+K, ⌘K (any keyboard layout) - unless an editor took it
        // (a link there).
        document.addEventListener('keydown', function (e) {
            if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.code !== 'KeyK') return;
            if (e.defaultPrevented || (e.target && e.target.isContentEditable)) return;
            e.preventDefault();
            open();
        });
    })();
})();
