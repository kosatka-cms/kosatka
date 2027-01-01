// initViewCarousels - Swiper init for every [data-view-carousel] container
// (Views DisplayStyle "carousel"), with options from its data-* attributes
// (set by dynamic/list.html from entity.ViewDisplayDef.Carousel*; a theme's
// View template may set them too, and two more of its own:
// data-space-between - the gap in px at every width, data-responsive="0" -
// data-slides-per-view at every width instead of fewer on narrow screens). Run
// by the viewCarousels behavior: on page load and for every piece of HTML
// put in the page (an AJAX page of a list, a lazy block). Existing
// instances are destroyed and recreated: Swiper can't cheaply re-read its
// options.
function initViewCarousels(root) {
    if (typeof Swiper === 'undefined') return;
    var scope = root || document;
    var containers = scope.querySelectorAll('[data-view-carousel]');
    containers.forEach(function (container) {
        if (container.swiper) {
            container.swiper.destroy(true, true);
        }
        var slidesPerView = parseInt(container.getAttribute('data-slides-per-view'), 10) || 1;
        // data-slides-per-view is the desktop count; narrower screens show fewer
        // slides (capped by it) so cards don't get squeezed on phones.
        var options = {
            slidesPerView: Math.min(slidesPerView, 2),
            spaceBetween: 10,
            watchOverflow: true,
            loop: container.getAttribute('data-loop') === '1',
            breakpoints: {
                640: { slidesPerView: Math.min(slidesPerView, 3), spaceBetween: 15 },
                1024: { slidesPerView: slidesPerView, spaceBetween: 20 }
            }
        };
        if (container.getAttribute('data-responsive') === '0') {
            options.slidesPerView = slidesPerView;
            delete options.breakpoints;
        }
        var spaceBetween = container.getAttribute('data-space-between');
        if (spaceBetween !== null && spaceBetween !== '') {
            options.spaceBetween = parseInt(spaceBetween, 10) || 0;
            if (options.breakpoints) {
                options.breakpoints[640].spaceBetween = options.spaceBetween;
                options.breakpoints[1024].spaceBetween = options.spaceBetween;
            }
        }
        // effect - Swiper's transition style (entity.ViewDisplayDef.CarouselEffect);
        // "fade" crossfades instead of sliding.
        if (container.getAttribute('data-effect') === 'fade') {
            options.effect = 'fade';
            options.fadeEffect = { crossFade: true };
        }
        if (container.getAttribute('data-autoplay') === '1') {
            options.autoplay = { delay: 5000, disableOnInteraction: false };
        }
        if (container.getAttribute('data-show-navigation') === '1') {
            options.navigation = {
                nextEl: container.querySelector('.swiper-button-next'),
                prevEl: container.querySelector('.swiper-button-prev')
            };
        }
        if (container.getAttribute('data-show-pagination') === '1') {
            options.pagination = {
                el: container.querySelector('.swiper-pagination'),
                clickable: true
            };
        }
        try {
            new Swiper(container, options);
        } catch (error) {
            console.error('Error initializing view carousel:', error);
        }
    });
}

Kosatka.behaviors.viewCarousels = {
    attach: function (context) {
        initViewCarousels(context);
    }
};

// initViewPagination - AJAX paging for Views: a View page that opts in
// (entity.ViewDisplayDef.PaginationAjax) and a paged View block mark their list
// container data-ajax-pagination="1"; a click on a pager link inside it
// re-fetches the href with X-Requested-With and swaps the fragment in. A
// page's links stay real "?page=N" hrefs (without JS - plain links); a
// block's lead to /api/view-block/{id} (without JS - back to the page). Delegated on the document: lazy
// blocks and swapped-in lists need no setup.
function initViewPagination() {
    document.addEventListener('click', function(e) {
        // Scope strictly to pager links - item cards/fields inside the
        // same container have their own real <a> links (title, image,
        // taxonomy term) that must keep navigating normally.
        const link = e.target.closest('.pagination a');
        const container = link ? link.closest('[data-ajax-pagination="1"]') : null;
        if (!container) return;
        e.preventDefault();
        loadViewPage(container, link.href);
    });
}

async function loadViewPage(container, url) {
    container.style.opacity = '0.5';
    container.style.pointerEvents = 'none';
    try {
        const response = await fetch(url, { headers: { 'X-Requested-With': 'XMLHttpRequest' } });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        const data = await response.json();
        container.innerHTML = data.html;
        Kosatka.attachBehaviors(container);
        // A page's list scrolls to its top; a block only into view.
        container.scrollIntoView({ behavior: 'smooth', block: container.closest('.block') ? 'nearest' : 'start' });
    } catch (error) {
        console.error('Error loading view page:', error);
        // A page's list falls back to a real navigation (its links are
        // its own pages); a block's page has no page of its own: it stays.
        if (!new URL(url, window.location.href).pathname.startsWith('/api/view-block/')) {
            window.location.href = url;
        }
        return;
    } finally {
        container.style.opacity = '1';
        container.style.pointerEvents = 'auto';
    }
}

document.addEventListener('DOMContentLoaded', initViewPagination);

// ===== Views: AJAX glossary (entity.ViewDisplayDef.ShowGlossary) =====
// Reuses loadViewPage's #view-list-container swap. The glossary bar
// (#view-glossary) is a sibling of that container, so a swap never wipes
// it; its .active class is updated here (the server sets it only on a full
// page load). Gated on the same data-ajax-pagination flag as pagination.
function initViewGlossary() {
    const glossary = document.getElementById('view-glossary');
    const container = document.getElementById('view-list-container');
    if (!glossary || !container || glossary.getAttribute('data-ajax-pagination') !== '1') return;

    glossary.addEventListener('click', function(e) {
        const link = e.target.closest('a.glossary-letter');
        if (!link) return;
        e.preventDefault();
        glossary.querySelectorAll('.glossary-letter.active').forEach(function(el) { el.classList.remove('active'); });
        link.classList.add('active');
        loadViewPage(container, link.href);
    });
}

document.addEventListener('DOMContentLoaded', initViewGlossary);


// ===== Views: filters following what is found (entity.ViewFilterDef.Faceted) =====
// Such a filter (data-follows; data-found-only in a form of an older theme)
// shows what the other filters find: only its options that find something
// (data-found-only: the streets of the district chosen), how many items
// each one finds, a number's smallest and largest value. The server sends
// them so with the page (without JS - after "Find"); here they follow the
// form while the visitor fills it in. When a filter changes, the form is
// asked for anew with the values chosen (?_filters=1) and those fields are
// taken from it. A choice that finds nothing any more is let go. Then the
// form gets the event "kosatka:filters-found" - detail.total, the number
// of items the values chosen find (undefined - not counted), and
// detail.html, the form rendered anew: a theme's own parts of it may
// follow too (the number on its button).
function initFoundFilters() {
    document.addEventListener('change', function (e) {
        const form = e.target.closest('form[data-found-filters]');
        if (form && e.target.name) refreshFoundFilters(form, e.target.name);
    });
}

async function refreshFoundFilters(form, changed) {
    // Only the last change's answer counts.
    const run = form.foundFiltersRun = (form.foundFiltersRun || 0) + 1;
    form.setAttribute('aria-busy', 'true');
    try {
        // A choice let go may widen the others' options: asked again then,
        // once per such filter at most.
        let left = Math.max(1, form.querySelectorAll('[data-found-only]').length);
        let again = true;
        let data = null;
        while (again && left-- > 0) {
            const query = new URLSearchParams(new FormData(form));
            query.set('_filters', '1');
            const response = await fetch(`${form.getAttribute('data-found-filters')}?${query}`);
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            data = await response.json();
            if (run !== form.foundFiltersRun) return;
            again = takeFoundOptions(form, data.html, changed);
        }
        form.dispatchEvent(new CustomEvent('kosatka:filters-found', {detail: {total: data.total, html: data.html}}));
    } catch (error) {
        // The options stay as they were: "Find" answers with the right ones.
        console.error('Error refreshing the filters:', error);
    } finally {
        if (run === form.foundFiltersRun) form.removeAttribute('aria-busy');
    }
}

// followingFields - the fields of root following what is found, by their
// parameter.
function followingFields(root) {
    const fields = new Map();
    root.querySelectorAll('[data-follows], [data-found-only]').forEach(function (field) {
        const name = field.dataset.follows || field.dataset.foundOnly;
        if (name && !fields.has(name)) fields.set(name, field);
    });
    return fields;
}

// takeFoundOptions puts the fields of html (the form rendered anew) into
// form; true - a choice that finds nothing was let go (never the one just
// made, changed).
function takeFoundOptions(form, html, changed) {
    const fresh = followingFields(new DOMParser().parseFromString(html, 'text/html'));
    const active = document.activeElement;
    let dropped = false;
    followingFields(form).forEach(function (field, name) {
        const now = fresh.get(name);
        if (!now) return;
        if (name !== changed) {
            now.querySelectorAll('option[data-not-found], input[data-not-found]').forEach(function (option) {
                dropped = true;
                (option.closest('.form-check') || option).remove();
            });
            // Nothing to choose from: the group is out of the form, as the
            // server has it.
            if (now.matches('fieldset[data-found-only]')) now.hidden = !now.querySelector('input');
        }
        const select = field.querySelector('select');
        const list = now.querySelector('select');
        if (select && list) {
            // The same <select>, its options new: the focus stays.
            const value = list.value;
            select.replaceChildren(...list.children);
            select.value = value;
            return;
        }
        if (!field.querySelector('input[type="checkbox"]') && !now.querySelector('input[type="checkbox"]')) {
            // A box to type in stays as it is (the visitor may be typing):
            // only its range is new.
            // A slider's scale follows too.
            const box = field.querySelector('input[data-slider]');
            const newBox = now.querySelector('input[data-slider]');
            if (box && newBox) {
                ['data-slider-min', 'data-slider-max', 'data-slider-step'].forEach(function (a) { box.setAttribute(a, newBox.getAttribute(a)); });
                box.dispatchEvent(new Event('kosatka:slider-scale'));
            }
            const range = field.querySelector('.view-filter-range');
            const newRange = now.querySelector('.view-filter-range');
            if (range && newRange) range.replaceWith(newRange);
            else if (range) range.remove();
            else if (newRange) {
                const label = field.querySelector('label');
                if (label) label.after(' ', newRange);
                else field.append(newRange);
            }
            return;
        }
        const focused = field.contains(active) ? active.value : null;
        field.replaceChildren(...now.childNodes);
        field.hidden = now.hidden;
        if (focused !== null) {
            const same = Array.from(field.querySelectorAll('input')).find(function (input) { return input.value === focused; });
            if (same) same.focus({ preventScroll: true });
        }
    });
    return dropped;
}

document.addEventListener('DOMContentLoaded', initFoundFilters);


// ===== Views: a "from-to" pair of number fields as a slider =====
// Two number fields that are the ends of a slider (data-slider, set by the
// server: entity.ViewFilterDef.ShowSlider) get two range inputs over the
// scale found (data-slider-min, -max, -step) and show the two values above
// the track; the number fields, which work without this script, are hidden
// then but stay in the form: the handles write into them. A handle at the
// end of the scale is "no limit": its field is left empty, so no parameter
// is sent.
function initFilterSliders(root) {
    const groups = new Map();
    (root || document).querySelectorAll('input[data-slider]').forEach(function (input) {
        if (!groups.has(input.dataset.slider)) groups.set(input.dataset.slider, {});
        groups.get(input.dataset.slider)[input.dataset.sliderEnd] = input;
    });
    groups.forEach(function (ends) {
        if (ends.from && ends.to && !ends.from.sliderInit) buildFilterSlider(ends.from, ends.to);
    });
}

function buildFilterSlider(fromInput, toInput) {
    const fromField = fromInput.closest('div');
    const toField = toInput.closest('div');
    const last = fromField.compareDocumentPosition(toField) & Node.DOCUMENT_POSITION_FOLLOWING ? toField : fromField;
    const wrap = document.createElement('div');
    wrap.className = 'col-12 col-md-4 view-filter-slider';
    const label = function (input) {
        const l = input.id && document.querySelector('label[for="' + input.id + '"]');
        return l ? l.textContent.trim() : '';
    };
    // The values are shown above the track, each with its field's label;
    // the handles are named by the labels too.
    const values = document.createElement('div');
    values.className = 'view-filter-slider-values';
    const track = document.createElement('div');
    track.className = 'view-filter-slider-track';
    wrap.append(values, track);
    const make = function (input) {
        const range = document.createElement('input');
        range.type = 'range';
        range.setAttribute('aria-label', label(input));
        track.append(range);
        const shown = document.createElement('span');
        shown.setAttribute('aria-hidden', 'true');
        const text = document.createElement('span');
        text.className = 'view-filter-slider-label';
        text.textContent = label(input);
        const output = document.createElement('output');
        shown.append(text, ' ', output);
        values.append(shown);
        return {range: range, output: output};
    };
    const fromEnd = make(fromInput);
    const toEnd = make(toInput);
    const from = fromEnd.range;
    const to = toEnd.range;
    last.after(wrap);
    // The slider takes the place of the two boxes: they stay in the form
    // (the handles write into them, the form sends them) but out of sight.
    [fromField, toField].forEach(function (field) { field.hidden = true; });
    fromInput.sliderInit = toInput.sliderInit = true;

    const num = function (attr) { return parseFloat(fromInput.getAttribute(attr)); };
    const decimals = function () {
        const step = fromInput.getAttribute('data-slider-step') || '1';
        return step.indexOf('.') < 0 ? 0 : step.length - step.indexOf('.') - 1;
    };
    // A field's value on the scale: empty (or beyond it) - the end.
    const place = function (input, end) {
        const v = parseFloat(String(input.value).replace(',', '.'));
        return isNaN(v) ? end : Math.min(Math.max(v, num('data-slider-min')), num('data-slider-max'));
    };
    const sync = function () {
        const min = num('data-slider-min');
        const max = num('data-slider-max');
        const step = fromInput.getAttribute('data-slider-step') || '1';
        [from, to].forEach(function (r) { r.min = min; r.max = max; r.step = step; });
        from.value = place(fromInput, min);
        to.value = place(toInput, max);
        const d = decimals();
        fromEnd.output.textContent = parseFloat(from.value).toFixed(d);
        toEnd.output.textContent = parseFloat(to.value).toFixed(d);
        const span = max - min || 1;
        wrap.style.setProperty('--slider-from', ((from.value - min) / span * 100) + '%');
        wrap.style.setProperty('--slider-to', ((to.value - min) / span * 100) + '%');
    };
    // The handle moved: the field takes its value, empty at the end.
    const move = function (range, input, other, isFrom) {
        let v = parseFloat(range.value);
        v = isFrom ? Math.min(v, parseFloat(other.value)) : Math.max(v, parseFloat(other.value));
        range.value = v;
        const edge = isFrom ? num('data-slider-min') : num('data-slider-max');
        input.value = v === edge ? '' : v.toFixed(decimals());
        sync();
    };
    const release = function (input) { input.dispatchEvent(new Event('change', {bubbles: true})); };
    from.addEventListener('input', function () { move(from, fromInput, to, true); });
    to.addEventListener('input', function () { move(to, toInput, from, false); });
    from.addEventListener('change', function () { release(fromInput); });
    to.addEventListener('change', function () { release(toInput); });
    // A new scale (the form followed the other filters) is put by
    // takeFoundOptions through this event.
    [fromInput, toInput].forEach(function (input) {
        input.addEventListener('input', sync);
        input.addEventListener('kosatka:slider-scale', sync);
    });
    sync();
}

document.addEventListener('DOMContentLoaded', function () { initFilterSliders(); });
