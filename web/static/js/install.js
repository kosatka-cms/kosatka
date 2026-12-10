// The web installer's pages (web/templates/install): the browser's time
// zone on the site step, the modules' list shown for "Choose" only.
(function () {
    'use strict';

    var zone = document.querySelector('select[data-install-zone="detect"]');
    if (zone && window.Intl) {
        var tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
        if (tz && zone.querySelector('option[value="' + tz.replace(/"/g, '') + '"]')) {
            zone.value = tz;
        }
    }

    var list = document.querySelector('[data-install-modules]');
    var mode = document.querySelector('[data-install-modules-mode]');
    if (list && mode) {
        var update = function () {
            var checked = mode.querySelector('input:checked');
            list.hidden = !checked || checked.value !== 'choose';
        };
        mode.addEventListener('change', update);
        update();
    }
})();
