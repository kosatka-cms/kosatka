(function() {
    'use strict';

    // An import source's page (admin/config/import.html; of a table -
    // import_table.html): the file sent in parts before the form, the
    // progress of a run under way; where a table's columns go, the rows of
    // its report.

    // partSize - small enough for a slow connection to send a part within
    // the server's read timeout, and for a proxy's limit on a request.
    var partSize = 512 * 1024;
    var attempts = 4;

    function post(url, body, type) {
        return fetch(url, {
            method: 'POST',
            credentials: 'same-origin',
            headers: { 'Content-Type': type },
            body: body
        }).then(function(r) {
            return r.json().catch(function() { return {}; }).then(function(answer) {
                if (r.ok) return answer;
                var error = new Error(answer.error || Kosatka.t('The upload was interrupted. Try again.'));
                // Refused, not lost: the same request won't do.
                error.refused = r.status === 409 || r.status === 403;
                throw error;
            });
        });
    }

    // send - the file's parts one after another; onProgress(share) after
    // each. A part lost on the way is sent again, a little later.
    function send(url, file, onProgress) {
        return post(url, JSON.stringify({ name: file.name, size: file.size }), 'application/json').then(function(begun) {
            var partURL = url + '/' + encodeURIComponent(begun.id) + '?offset=';
            function part(offset, attempt) {
                if (offset >= file.size) return Promise.resolve();
                return post(partURL + offset, file.slice(offset, offset + partSize), 'application/octet-stream').then(function(answer) {
                    onProgress(answer.received / file.size);
                    return part(answer.received, 1);
                }, function(error) {
                    if (error.refused || attempt >= attempts) throw error;
                    return new Promise(function(resolve) { setTimeout(resolve, 1000 * attempt); })
                        .then(function() { return part(offset, attempt + 1); });
                });
            }
            return part(0, 1);
        });
    }

    var form = document.getElementById('import-form');
    if (form) {
        // Other settings than the checked ones: the import waits for
        // another check.
        form.addEventListener('change', function() {
            var start = document.querySelector('[data-import-start]');
            var note = document.querySelector('[data-import-changed]');
            if (start) start.disabled = true;
            if (note) note.hidden = false;
        });
    }
    if (form && form.hasAttribute('data-import-upload') && window.fetch) {
        var input = form.querySelector('input[type="file"]');
        var meter = form.querySelector('[data-import-meter]');
        var bar = meter.querySelector('.admin-meter > span');
        var status = meter.querySelector('[role="status"]');
        var buttons = form.querySelectorAll('button');
        var busy = false;

        form.addEventListener('submit', function(e) {
            var file = input.files[0];
            if (busy) {
                e.preventDefault();
                return;
            }
            // Nothing chosen: the file uploaded before. The browser says so
            // when there is none (required).
            if (!file || !file.size) return;
            e.preventDefault();
            busy = true;
            buttons.forEach(function(b) { b.disabled = true; });
            meter.hidden = false;
            status.classList.remove('text-danger');
            function show(share) {
                var percent = Math.round(share * 100);
                bar.style.width = percent + '%';
                status.textContent = Kosatka.t('Uploading: @percent%', { '@percent': percent });
            }
            show(0);
            send(form.getAttribute('data-import-upload'), file, show).then(function() {
                // The server has it: the form goes without the file.
                input.disabled = true;
                form.submit();
            }).catch(function(error) {
                busy = false;
                buttons.forEach(function(b) { b.disabled = false; });
                status.classList.add('text-danger');
                status.textContent = error.message;
            });
        });
        // Back from the next page: the form as it was.
        window.addEventListener('pageshow', function(e) {
            if (!e.persisted) return;
            busy = false;
            input.disabled = false;
            buttons.forEach(function(b) { b.disabled = false; });
            meter.hidden = true;
        });
    }

    // The sample and the export are of the type chosen.
    var samples = document.querySelectorAll('[data-import-sample]');
    if (form && samples.length) {
        var point = function() {
            samples.forEach(function(sample) {
                var url = new URL(sample.href);
                Array.from(url.searchParams.keys()).forEach(function(name) {
                    if (form.elements[name]) url.searchParams.set(name, form.elements[name].value);
                });
                sample.href = url.href;
            });
        };
        form.addEventListener('change', point);
        window.addEventListener('pageshow', point);
    }

    var run = document.querySelector('[data-import-run]');
    if (run) {
        var page = run.getAttribute('data-import-run');
        var progress = run.querySelector('[data-import-progress]');
        var share = run.querySelector('[data-import-share]');
        var ask = function() {
            fetch(page + '/status', { credentials: 'same-origin', cache: 'no-store' })
                .then(function(r) {
                    if (!r.ok) throw new Error('HTTP ' + r.status);
                    return r.json();
                })
                .then(function(answer) {
                    if (!answer.running) {
                        location.replace(page);
                        return;
                    }
                    progress.textContent = answer.progress;
                    if (share && answer.total) {
                        share.style.width = Math.min(100, 100 * answer.done / answer.total) + '%';
                        progress.textContent = Kosatka.t('@done of @total', { '@done': answer.done, '@total': answer.total }) +
                            (answer.progress ? ': ' + answer.progress : '');
                    }
                    setTimeout(ask, 1500);
                })
                .catch(function() { setTimeout(ask, 5000); });
        };
        setTimeout(ask, 1000);
    }

    // --- A table's columns ---

    var columns = document.querySelector('.admin-import-columns');
    if (columns) {
        var rows = columns.querySelectorAll('[data-import-column]');
        var key = document.querySelector('[data-import-key]');

        // names - tells in note the places among those marked with mark
        // that no column goes to.
        var names = function(note, taken, mark) {
            var labels = [];
            rows[0].querySelectorAll('option[' + mark + ']').forEach(function(o) {
                var missing = !taken[o.value] && (mark === 'data-required' || !o.hasAttribute('data-required'));
                if (missing) labels.push(o.textContent);
            });
            note.hidden = !labels.length;
            note.lastElementChild.textContent = labels.join(', ');
        };
        var show = function() {
            var taken = {};
            rows.forEach(function(row) {
                var select = row.querySelector('[data-import-target]');
                var chosen = select.selectedOptions[0];
                var isKey = !!key && key.value === row.getAttribute('data-import-column');
                if (select.value) taken[select.value] = taken[chosen.getAttribute('data-fills')] = true;
                row.classList.toggle('is-off', !select.value && !isKey);
                row.querySelector('[data-import-is-key]').hidden = !isKey;
                row.querySelector('[data-import-hint]').textContent = select.value ? chosen.getAttribute('data-hint')
                    : (isKey ? Kosatka.t('Only to know the row by') : '');
            });
            names(document.querySelector('[data-import-missing]'), taken, 'data-required');
            names(document.querySelector('[data-import-empty]'), taken, 'data-field');
            var none = document.querySelector('[data-import-none]');
            if (key && none) none.hidden = key.value !== '';
        };
        if (rows.length) {
            columns.addEventListener('change', show);
            if (key) key.addEventListener('change', show);
            show();
            window.addEventListener('pageshow', show);
        }
    }

    // --- The rows of a table's report ---

    // "Show more": the rows of the page it leads to, under these ones.
    document.addEventListener('click', function(e) {
        var more = e.target.closest('[data-import-more]');
        if (!more || !more.closest('.admin-transfer-section') || !window.fetch || !window.DOMParser) return;
        e.preventDefault();
        if (more.getAttribute('aria-busy')) return;
        more.setAttribute('aria-busy', 'true');
        fetch(more.href, { credentials: 'same-origin' }).then(function(r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.text();
        }).then(function(html) {
            var fresh = new DOMParser().parseFromString(html, 'text/html').querySelector('[data-import-rows]');
            if (!fresh) throw new Error('no rows');
            var body = more.closest('[data-import-rows]').querySelector('tbody');
            var first = null;
            fresh.querySelectorAll('tbody > tr').forEach(function(row) {
                row = document.importNode(row, true);
                first = first || row;
                body.appendChild(row);
            });
            var next = fresh.querySelector('[data-import-more]');
            if (next) {
                more.href = next.getAttribute('href');
                more.removeAttribute('aria-busy');
            } else {
                more.parentNode.remove();
                // The link is gone: the focus goes to the rows it brought.
                if (first) {
                    first.tabIndex = -1;
                    first.focus({ preventScroll: true });
                }
            }
        }).catch(function() { location.assign(more.href); });
    });

    var filter = document.querySelector('[data-import-filter]');
    if (filter) {
        filter.hidden = false;
        filter.addEventListener('change', function(e) {
            var kind = e.target.value;
            document.querySelectorAll('[data-import-kind]').forEach(function(section) {
                section.hidden = kind !== '' && section.getAttribute('data-import-kind') !== kind;
                if (kind !== '' && !section.hidden) section.open = true;
            });
        });
    }

    document.querySelectorAll('[data-import-open]').forEach(function(link) {
        link.addEventListener('click', function() {
            var fold = document.getElementById(link.getAttribute('data-import-open'));
            if (fold) fold.open = true;
        });
    });
})();
