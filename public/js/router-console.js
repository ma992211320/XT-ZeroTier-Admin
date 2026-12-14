(function () {
    'use strict';
    var current = document.currentScript;
    var prefix = current && current.getAttribute('data-router-prefix');
    if (!prefix || !/^\/router-access\/[a-f0-9]{64}$/.test(prefix)) return;
    var grant = prefix.split('/').pop();
    var assetPrefix = '/router-resource/' + grant + '/';
    var base = new URL(window.location.href);
    var terminalPrefix = prefix + '/cgi-bin/luci/__kj_ttyd/';
    function map(value, iframe) {
        if (typeof value !== 'string' || !value || /^(?:data:|blob:|javascript:|#)/i.test(value)) return value;
        var url;
        try { url = new URL(value, base.href); } catch (ignore) { return value; }
        var localHost = url.hostname === base.hostname || url.hostname === '127.0.0.1' || url.hostname === 'localhost';
        if (localHost && (url.port === '7681' || (iframe && url.port && url.port !== '80' && url.port !== '443'))) return terminalPrefix + url.pathname.replace(/^\//, '') + url.search + url.hash;
        if (url.origin !== base.origin && url.hostname !== '127.0.0.1' && url.hostname !== 'localhost') return value;
        var path = url.pathname;
        if (path.indexOf(terminalPrefix) === 0) return terminalPrefix + path.slice(terminalPrefix.length) + url.search + url.hash;
        if (base.pathname.indexOf(terminalPrefix) === 0 && path.indexOf(prefix + '/') !== 0) return terminalPrefix + path.replace(/^\//, '') + url.search + url.hash;
        if (path.indexOf(assetPrefix) === 0) return value;
        if (path.indexOf(prefix + '/') === 0) path = path.slice(prefix.length);
        if (path.indexOf('/luci-static/') === 0) {
            return assetPrefix + btoa(path).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '') + url.search + url.hash;
        }
        if (/^\/(?:cgi-bin\/luci(?:\/|$)|ubus(?:\/|$))/.test(path)) return prefix + path + url.search + url.hash;
        return value;
    }
    var fetchOriginal = window.fetch;
    if (fetchOriginal) window.fetch = function (input, options) {
        if (typeof input === 'string' || input instanceof URL) input = map(String(input));
        else if (input instanceof Request) input = new Request(map(input.url), input);
        return fetchOriginal.call(this, input, options);
    };
    var open = XMLHttpRequest.prototype.open;
    XMLHttpRequest.prototype.open = function () {
        var args = Array.prototype.slice.call(arguments); args[1] = map(String(args[1]));
        return open.apply(this, args);
    };
    var setAttribute = Element.prototype.setAttribute;
    Element.prototype.setAttribute = function (name, value) {
        if (/^(?:src|href|action|poster)$/i.test(name)) value = map(value, this.tagName === 'IFRAME');
        return setAttribute.call(this, name, value);
    };
    [[HTMLScriptElement, 'src'], [HTMLLinkElement, 'href'], [HTMLImageElement, 'src'],
     [HTMLAnchorElement, 'href'], [HTMLFormElement, 'action'],
     [typeof HTMLIFrameElement === 'undefined' ? null : HTMLIFrameElement, 'src']].forEach(function (entry) {
        if (!entry[0]) return;
        var descriptor = Object.getOwnPropertyDescriptor(entry[0].prototype, entry[1]);
        if (!descriptor || !descriptor.set || !descriptor.configurable) return;
        var original = descriptor.set;
        descriptor.set = function (value) { return original.call(this, map(value, typeof HTMLIFrameElement !== 'undefined' && this instanceof HTMLIFrameElement)); };
        Object.defineProperty(entry[0].prototype, entry[1], descriptor);
    });
    // PHP consumes multipart bodies before the proxy can forward them, so LuCI would get an empty
    // POST and silently ignore "Save". Forms without chosen files are sent urlencoded instead,
    // which keeps repeated field names (list options) intact.
    function plainEncoding(form, submitter) {
        if (!(form instanceof HTMLFormElement) || String(form.method).toLowerCase() !== 'post') return;
        var type = submitter && submitter.hasAttribute && submitter.hasAttribute('formenctype') ? submitter.getAttribute('formenctype') : form.enctype;
        if (!/^multipart\/form-data/i.test(type || '')) return;
        var files = form.querySelectorAll('input[type=file]');
        for (var i = 0; i < files.length; i++) if (files[i].files && files[i].files.length) return;
        form.enctype = 'application/x-www-form-urlencoded';
        if (submitter && submitter.hasAttribute && submitter.hasAttribute('formenctype')) submitter.setAttribute('formenctype', 'application/x-www-form-urlencoded');
    }
    document.addEventListener('submit', function (ev) { plainEncoding(ev.target, ev.submitter); }, true);
    var submitForm = HTMLFormElement.prototype.submit;
    HTMLFormElement.prototype.submit = function () { plainEncoding(this); return submitForm.call(this); };
    // Themes in old LuCI read preference cookies; keep these local to this isolated page.
    try { void document.cookie; } catch (ignore) {
        var cookies = {};
        try { Object.defineProperty(document, 'cookie', {
            get: function () { return Object.keys(cookies).map(function (key) { return key + '=' + cookies[key]; }).join('; '); },
            set: function (value) { var first = String(value).split(';')[0], index = first.indexOf('='); if (index > 0) cookies[first.slice(0, index).trim()] = first.slice(index + 1); }
        }); } catch (ignored) {}
    }
    // Sandboxed pages have no website storage access; LuCI preferences stay in memory.
    ['localStorage', 'sessionStorage'].forEach(function (name) {
        var data = {};
        try { window[name].getItem('__kj_probe'); } catch (ignore) {
            try { Object.defineProperty(window, name, { value: {
                getItem: function (key) { return Object.prototype.hasOwnProperty.call(data, key) ? data[key] : null; },
                setItem: function (key, value) { data[key] = String(value); },
                removeItem: function (key) { delete data[key]; },
                clear: function () { data = {}; },
                key: function (index) { return Object.keys(data)[index] || null; }
            }}); } catch (ignored) {}
        }
    });
})();
