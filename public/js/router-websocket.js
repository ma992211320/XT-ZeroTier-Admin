/* WebSocket-compatible ttyd transport over the authenticated HTTPS relay. */
(function () {
    'use strict';
    var script = document.currentScript, prefix = script && script.getAttribute('data-router-prefix');
    if (!prefix) return;
    var Native = window.WebSocket, terminal = prefix + '/cgi-bin/luci/__kj_ttyd/';
    function bytes64(bytes) {
        var result = ''; for (var i = 0; i < bytes.length; i++) result += String.fromCharCode(bytes[i]);
        return btoa(result);
    }
    function decode(value) {
        var raw = atob(value), bytes = new Uint8Array(raw.length);
        for (var i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
        return bytes;
    }
    function RouterSocket(url, protocols) {
        var parsed = new URL(url, window.location.href), local = new URL(window.location.href);
        var path = parsed.pathname;
        var isTerminal = path.indexOf(terminal) === 0;
        // Only ttyd sockets are tunneled. Other WebSocket users keep native behavior.
        if (!isTerminal && parsed.port !== '7681') return protocols === undefined ? new Native(url) : new Native(url, protocols);
        if (parsed.hostname !== local.hostname && parsed.hostname !== '127.0.0.1' && parsed.hostname !== 'localhost') throw new DOMException('Unsupported terminal host', 'SecurityError');
        if (!(this instanceof RouterSocket)) throw new TypeError('WebSocket requires new');
        if (isTerminal) path = '/' + path.slice(terminal.length);
        var self = this, listeners = {}, queue = [], stopped = false, timer, sending = false;
        var idBytes = new Uint8Array(16); window.crypto.getRandomValues(idBytes);
        var channel = Array.from(idBytes, function (v) { return v.toString(16).padStart(2, '0'); }).join('');
        self.url = String(url); self.readyState = 0; self.bufferedAmount = 0;
        self.protocol = ''; self.extensions = ''; self.binaryType = 'blob';
        self.addEventListener = function (name, fn) { (listeners[name] || (listeners[name] = [])).push(fn); };
        self.removeEventListener = function (name, fn) { listeners[name] = (listeners[name] || []).filter(function (v) { return v !== fn; }); };
        self.dispatchEvent = function (event) {
            if (typeof self['on' + event.type] === 'function') self['on' + event.type].call(self, event);
            (listeners[event.type] || []).slice().forEach(function (fn) { if (typeof fn === 'function') fn.call(self, event); else fn.handleEvent(event); });
            return true;
        };
        function emit(name, data) {
            var event = name === 'message' ? new MessageEvent(name, { data: data }) : name === 'close' ? new CloseEvent(name, data) : new Event(name);
            self.dispatchEvent(event);
        }
        function request(action, extra) {
            return window.fetch(terminal + 'bridge', {
                method: 'POST', credentials: 'omit', headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(Object.assign({ action: action, channel: channel }, extra || {}))
            }).then(function (response) { if (!response.ok) return response.text().then(function (text) { throw new Error(text); }); return response.json(); });
        }
        function finish(code, reason) {
            if (stopped) return;
            stopped = true; clearTimeout(timer); self.readyState = 3; self.bufferedAmount = 0;
            emit('close', { code: code, reason: reason || '', wasClean: code === 1000 });
        }
        function fail(error) {
            if (stopped) return;
            console.warn('远程终端连接失败：', error.message);
            emit('error'); finish(1006, '远程终端连接中断');
            request('close').catch(function () {});
        }
        function consume(data) {
            (data.events || []).forEach(function (entry) {
                var bytes = decode(entry.data);
                emit('message', entry.type === 'text' ? new TextDecoder().decode(bytes) : self.binaryType === 'arraybuffer' ? bytes.buffer : new Blob([bytes]));
            });
            if (data.closed) finish(1000);
        }
        function pump() {
            if (stopped || self.readyState !== 1 || sending) return;
            sending = true;
            // One in-flight operation preserves input and terminal resize ordering.
            var batch = [], size = 0;
            while (queue.length && batch.length < 64 && size + queue[0].size <= 262144) {
                var item = queue.shift(); batch.push({ type: item.type, data: item.data }); size += item.size;
            }
            request(batch.length ? 'send' : 'poll', batch.length ? { messages: batch } : {}).then(function (data) {
                self.bufferedAmount -= size; consume(data);
            }).catch(fail).finally(function () { sending = false; if (!stopped) timer = setTimeout(pump, queue.length ? 0 : 100); });
        }
        var conversion = Promise.resolve();
        self.send = function (data) {
            if (self.readyState === 0) throw new DOMException('WebSocket is connecting', 'InvalidStateError');
            if (self.readyState !== 1) return;
            var type = typeof data === 'string' ? 'text' : 'binary';
            var bytes = type === 'text' ? new TextEncoder().encode(data) : data instanceof ArrayBuffer ? new Uint8Array(data) : ArrayBuffer.isView(data) ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength) : data;
            var size = bytes instanceof Blob ? bytes.size : bytes.byteLength;
            if (size === undefined || size > 262144 || self.bufferedAmount + size > 1048576) { fail(new Error('终端消息过大')); return; }
            self.bufferedAmount += size;
            conversion = conversion.then(function () { return bytes instanceof Blob ? bytes.arrayBuffer().then(function (buffer) { return new Uint8Array(buffer); }) : bytes; }).then(function (value) {
                if (!stopped) queue.push({ type: type, data: bytes64(value), size: size });
            }).catch(fail);
        };
        self.close = function (code, reason) {
            if (stopped) return;
            self.readyState = 2;
            request('close').catch(function () {}).finally(function () { finish(code || 1000, reason); });
        };
        window.addEventListener('pagehide', function () { if (!stopped) { request('close').catch(function () {}); finish(1000); } }, { once: true });
        request('open', { path: path + parsed.search, protocols: typeof protocols === 'string' ? [protocols] : protocols || [] }).then(function (data) {
            if (self.readyState !== 0) { request('close').catch(function () {}); return; }
            self.protocol = data.protocol || ''; self.readyState = 1; emit('open'); pump();
        }).catch(fail);
    }
    ['CONNECTING', 'OPEN', 'CLOSING', 'CLOSED'].forEach(function (name, i) { RouterSocket[name] = RouterSocket.prototype[name] = i; });
    window.WebSocket = RouterSocket;
})();
