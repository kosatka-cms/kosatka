(function() {
    'use strict';

    // The settings transfer's pages (admin/config/settings_transfer_*.html):
    // the comparison's filter, its long tables cut, the comparison made
    // again when a section is switched; the progress of applying.

    // shownRows - how many rows of a long table are shown at first; one a
    // little longer is shown whole.
    var shownRows = 10;
    var spareRows = 3;

    function has(el, mark) {
        return (el.getAttribute('data-marks') || '').split(' ').indexOf(mark) >= 0;
    }

    // cut - a long table shows its first rows and "Show all".
    function cut(card) {
        var rows = card.querySelectorAll('tbody > tr');
        if (rows.length <= shownRows + spareRows) return;
        card.classList.add('is-cut');
        var foot = document.createElement('div');
        foot.className = 'admin-transfer-more';
        var button = document.createElement('button');
        button.type = 'button';
        button.className = 'admin-settings-fold-all';
        button.textContent = Kosatka.t('Show all (@count)', { '@count': rows.length });
        button.addEventListener('click', function() {
            card.classList.remove('is-cut');
            foot.remove();
        });
        foot.appendChild(button);
        card.appendChild(foot);
    }

    // filter - only what mark finds is shown ('' - everything), in open
    // sections.
    function filter(form, mark) {
        form.classList.toggle('is-filtered', mark !== '');
        form.querySelectorAll('.admin-transfer-section').forEach(function(section) {
            var any = false;
            section.querySelectorAll('tbody > tr').forEach(function(row) {
                var found = mark === '' || has(row, mark);
                row.hidden = !found;
                any = any || found;
                row.querySelectorAll('.admin-transfer-inside').forEach(function(inside) {
                    var named = false;
                    inside.querySelectorAll('li[data-marks]').forEach(function(item) {
                        item.hidden = mark !== '' && !has(item, mark);
                        named = named || !item.hidden;
                    });
                    inside.hidden = !named;
                    if (mark !== '' && named) inside.open = true;
                });
            });
            section.hidden = mark !== '' && !any;
            if (mark !== '' && any) section.open = true;
        });
    }

    function setUp(form) {
        form.querySelectorAll('[data-transfer-rows]').forEach(cut);
        var choice = form.querySelector('[data-transfer-filter]');
        if (choice) {
            choice.hidden = false;
            choice.addEventListener('change', function(e) { filter(form, e.target.value); });
        }
        form.addEventListener('change', function(e) {
            if (e.target.name === 'section') compareAgain(form);
        });
    }

    // asked - the number of the last comparison asked for: the answers to
    // those before it are late.
    var asked = 0;

    // compareAgain - the comparison of the sections switched on takes the
    // place of the one shown; the folds stay as they are.
    function compareAgain(form) {
        var query = new URLSearchParams({ chosen: '1' });
        form.querySelectorAll('input[name="section"]:checked').forEach(function(input) {
            query.append('section', input.value);
        });
        var url = form.getAttribute('data-transfer-compare') + '?' + query;
        var number = ++asked;
        var focused = document.activeElement && document.activeElement.name === 'section' ? document.activeElement.value : '';
        form.setAttribute('aria-busy', 'true');
        form.querySelectorAll('[data-transfer-apply]').forEach(function(b) { b.disabled = true; });
        fetch(url, { credentials: 'same-origin' }).then(function(r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.text();
        }).then(function(html) {
            if (number !== asked) return;
            var fresh = new DOMParser().parseFromString(html, 'text/html').getElementById('transfer-compare');
            if (!fresh) throw new Error('no comparison');
            form.querySelectorAll('.admin-transfer-section').forEach(function(section) {
                var other = fresh.querySelector('#' + CSS.escape(section.id));
                if (other) other.open = section.open;
            });
            fresh = document.importNode(fresh, true);
            form.replaceWith(fresh);
            if (window.Kosatka && Kosatka.attachBehaviors) Kosatka.attachBehaviors(fresh);
            setUp(fresh);
            history.replaceState(null, '', url);
            if (focused) {
                var input = fresh.querySelector('input[name="section"][value="' + CSS.escape(focused) + '"]');
                if (input) input.focus();
            }
        }).catch(function() {
            // The whole page: it tells what is wrong.
            if (number === asked) location.assign(url);
        });
    }

    var form = document.getElementById('transfer-compare');
    if (form && window.fetch && window.DOMParser) setUp(form);

    document.querySelectorAll('[data-transfer-rows]').forEach(function(card) {
        if (!card.closest('#transfer-compare')) cut(card);
    });

    var run = document.querySelector('[data-transfer-run]');
    if (run) {
        var page = run.getAttribute('data-transfer-run');
        var meter = run.querySelector('[data-transfer-meter]');
        var progress = run.querySelector('[data-transfer-progress]');
        var ask = function() {
            fetch(page + '/status', { credentials: 'same-origin', cache: 'no-store' })
                .then(function(r) {
                    if (!r.ok) throw new Error('HTTP ' + r.status);
                    return r.json();
                })
                .then(function(answer) {
                    if (!answer.running) {
                        location.replace(page + '/result');
                        return;
                    }
                    if (answer.total) {
                        meter.style.width = Math.round(answer.done / answer.total * 100) + '%';
                        progress.textContent = Kosatka.t('@done of @total', { '@done': answer.done, '@total': answer.total });
                    }
                    setTimeout(ask, 1000);
                })
                .catch(function() { setTimeout(ask, 5000); });
        };
        setTimeout(ask, 500);
    }
})();
