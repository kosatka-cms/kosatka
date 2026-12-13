(function() {
    'use strict';

    // The page of an export as a table (admin/config/export_table.html):
    // the columns of the type chosen, how many rows and columns there will
    // be.

    var form = document.getElementById('export-form');
    if (!form) return;

    var type = form.elements.type;
    var loaded = type.value;

    // Another type has other columns: its own page.
    type.addEventListener('change', function() {
        var only = form.querySelector('input[name="only"]:checked');
        var query = new URLSearchParams({ type: type.value });
        if (only && only.value) query.set('only', only.value);
        location.assign(form.getAttribute('data-export') + '?' + query);
    });
    // Back to this page: the browser may keep the type chosen last.
    window.addEventListener('pageshow', function() { type.value = loaded; });

    var sum = form.querySelector('[data-export-sum]');
    if (!sum) return;
    var boxes = Array.from(form.querySelectorAll('[data-export-column] input[type="checkbox"]'));
    var all = form.querySelector('[data-export-all]');

    function everyChosen() {
        return boxes.every(function(box) { return box.checked; });
    }
    function show() {
        boxes.forEach(function(box) { box.closest('tr').classList.toggle('is-off', !box.checked); });
        sum.textContent = Kosatka.t('Rows: @rows, columns: @columns', {
            '@rows': form.querySelector('input[name="only"]:checked').getAttribute('data-count'),
            '@columns': boxes.filter(function(box) { return box.checked; }).length
        });
        all.textContent = all.getAttribute(everyChosen() ? 'data-none' : 'data-all');
    }
    all.hidden = false;
    all.addEventListener('click', function() {
        var on = !everyChosen();
        boxes.forEach(function(box) { if (!box.disabled) box.checked = on; });
        show();
    });
    form.addEventListener('change', show);
    window.addEventListener('pageshow', show);
    show();
})();
