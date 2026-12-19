// lazyBlocks - lazy block placements (BlockPlacementDef.Lazy,
// partials/region_blocks.html): each [data-lazy-block] holds the
// theme's placeholder and the URL of the block's content; the content
// replaces the placeholder once the place scrolls within 400px of the
// viewport (right away without IntersectionObserver), and the behaviors
// run for it.
Kosatka.behaviors.lazyBlocks = {
    attach: function (context) {
        var places = Kosatka.once('lazy-block', '[data-lazy-block]', context);
        if (!places.length) return;
        function load(el) {
            if (el.getAttribute('data-lazy-state')) return;
            el.setAttribute('data-lazy-state', 'loading');
            fetch(el.getAttribute('data-lazy-block'), { credentials: 'same-origin' })
                .then(function (r) {
                    if (!r.ok) return Promise.reject(new Error('HTTP ' + r.status));
                    return r.text();
                })
                .then(function (html) {
                    el.innerHTML = html;
                    el.setAttribute('data-lazy-state', 'loaded');
                    Kosatka.attachBehaviors(el);
                })
                .catch(function () { el.setAttribute('data-lazy-state', 'error'); });
        }
        if (!('IntersectionObserver' in window)) {
            places.forEach(load);
            return;
        }
        var io = new IntersectionObserver(function (entries) {
            entries.forEach(function (en) {
                if (en.isIntersecting) {
                    io.unobserve(en.target);
                    load(en.target);
                }
            });
        }, { root: null, rootMargin: '400px 0px', threshold: 0 });
        places.forEach(function (el) { io.observe(el); });
    }
};

// copyText - a button copying its data-copy-text to the clipboard (its
// data-copied - the words it shows a moment after); print-page - a
// button printing the page ([data-print]).
Kosatka.behaviors.copyText = {
    attach: function (context) {
        Kosatka.once('copy-text', '[data-copy-text]', context).forEach(function (button) {
            button.addEventListener('click', function () {
                if (!navigator.clipboard) return;
                navigator.clipboard.writeText(button.getAttribute('data-copy-text')).then(function () {
                    var words = button.textContent;
                    button.textContent = button.getAttribute('data-copied') || words;
                    setTimeout(function () { button.textContent = words; }, 1500);
                });
            });
        });
        Kosatka.once('print-page', '[data-print]', context).forEach(function (button) {
            button.addEventListener('click', function () { window.print(); });
        });
    }
};

// passwordToggle - a button showing and hiding the password of the field
// its data-password-toggle names (aria-pressed; its data-label-hide -
// its label while the password shows).
Kosatka.behaviors.passwordToggle = {
    attach: function (context) {
        Kosatka.once('password-toggle', '[data-password-toggle]', context).forEach(function (button) {
            var input = document.getElementById(button.getAttribute('data-password-toggle'));
            if (!input) return;
            var showLabel = button.getAttribute('aria-label');
            button.addEventListener('click', function () {
                var show = input.type === 'password';
                input.type = show ? 'text' : 'password';
                button.setAttribute('aria-pressed', show ? 'true' : 'false');
                button.setAttribute('aria-label', show ? (button.getAttribute('data-label-hide') || showLabel) : showLabel);
                input.focus();
            });
        });
    }
};

// nodeTOC - the table of contents block (block_node_toc,
// [data-node-toc]). The section being read - the last heading it lists
// that has passed a quarter of the window from the top - gets
// .is-current on its item and aria-current on its link, and a list
// longer than its box scrolls to keep that item in view. The block is
// hidden where, in its own place, it would run below the end of the text
// (the element holding the last heading): its column fell under the text
// on a narrow screen, or the blocks above it are longer than the text -
// it would only make the page longer. Checked again when the window or
// the text changes size (pictures loading).
Kosatka.behaviors.nodeTOC = {
    attach: function (context) {
        Kosatka.once('node-toc', '[data-node-toc]', context).forEach(function (block) {
            var list = block.querySelector('ul');
            var items = Array.prototype.map.call(block.querySelectorAll('li'), function (li) {
                var link = li.querySelector('a[href^="#"]');
                var id = link ? link.getAttribute('href').slice(1) : '';
                try { id = decodeURIComponent(id); } catch (e) { /* the href as it is */ }
                return { li: li, link: link, heading: id ? document.getElementById(id) : null };
            }).filter(function (it) { return it.heading; });
            if (!items.length) {
                block.hidden = true;
                return;
            }
            var lastHeading = items[items.length - 1].heading;
            var text = lastHeading.parentElement || lastHeading;
            var current = null;
            function place() {
                // Where the block would be if it didn't stick: its place in
                // the column (sticking moves it along). Measured and put
                // back before the page is drawn again.
                block.hidden = false;
                block.style.position = 'static';
                var top = block.getBoundingClientRect().top;
                var bottom = top + block.offsetHeight;
                block.style.position = '';
                var end = Math.max(text.getBoundingClientRect().bottom, lastHeading.getBoundingClientRect().bottom);
                block.hidden = bottom > end;
            }
            function mark() {
                if (block.hidden) return;
                var line = window.innerHeight / 4;
                var found = null;
                for (var i = 0; i < items.length; i++) {
                    if (items[i].heading.getBoundingClientRect().top > line) break;
                    found = items[i];
                }
                if (found === current) return;
                if (current) {
                    current.li.classList.remove('is-current');
                    current.link.removeAttribute('aria-current');
                }
                current = found;
                if (!current) return;
                current.li.classList.add('is-current');
                current.link.setAttribute('aria-current', 'location');
                if (list && list.scrollHeight > list.clientHeight) {
                    var box = list.getBoundingClientRect();
                    var r = current.li.getBoundingClientRect();
                    if (r.top < box.top || r.bottom > box.bottom) {
                        list.scrollTop += r.top - box.top - list.clientHeight / 3;
                    }
                }
            }
            var queued = false;
            function update(full) {
                if (queued && !full) return;
                queued = true;
                window.requestAnimationFrame(function () {
                    queued = false;
                    if (full) place();
                    mark();
                });
            }
            window.addEventListener('scroll', function () { update(false); }, { passive: true });
            window.addEventListener('resize', function () { update(true); });
            window.addEventListener('load', function () { update(true); });
            if (window.ResizeObserver) {
                new ResizeObserver(function () { update(true); }).observe(text);
            }
            place();
            mark();
        });
    }
};
