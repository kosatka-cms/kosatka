(function() {
    'use strict';

    // An import source's page (admin/config/import.html): the file sent in
    // parts before the form, the progress of a run under way.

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

    var run = document.querySelector('[data-import-run]');
    if (run) {
        var page = run.getAttribute('data-import-run');
        var progress = run.querySelector('[data-import-progress]');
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
                    setTimeout(ask, 1500);
                })
                .catch(function() { setTimeout(ask, 5000); });
        };
        setTimeout(ask, 1000);
    }
})();
