/* 服务器监控卡片：服务器列表页和编辑服务器页共用。数据来自 /admin/server-metrics */
(function () {
    var ALERT = 85;
    var WARN = 70;

    function esc(s) {
        return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
            return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
        });
    }

    function bytes(n) {
        n = Number(n) || 0;
        if (n >= 1099511627776) return (n / 1099511627776).toFixed(2) + ' TB';
        if (n >= 1073741824) return (n / 1073741824).toFixed(1) + ' GB';
        return Math.round(n / 1048576) + ' MB';
    }

    function bps(n) {
        n = Number(n) || 0;
        if (n >= 1e9) return (n / 1e9).toFixed(2) + ' Gbps';
        if (n >= 1e6) return (n / 1e6).toFixed(2) + ' Mbps';
        if (n >= 1e3) return (n / 1e3).toFixed(0) + ' Kbps';
        return Math.round(n) + ' bps';
    }

    function ago(sec) {
        if (sec == null) return '从未';
        if (sec < 60) return sec + ' 秒前';
        if (sec < 3600) return Math.floor(sec / 60) + ' 分钟前';
        if (sec < 86400) return Math.floor(sec / 3600) + ' 小时前';
        return Math.floor(sec / 86400) + ' 天前';
    }

    function level(pct) {
        if (pct == null) return '';
        return pct >= ALERT ? ' is-bad' : (pct >= WARN ? ' is-warn' : '');
    }

    function bar(pct) {
        var w = pct == null ? 0 : Math.min(100, Math.max(0, pct));
        return '<div class="srv-m-bar' + level(pct) + '"><i style="width:' + w + '%"></i></div>';
    }

    function row(label, pct, main, sub) {
        return '<div class="srv-m-row">'
            + '<div class="srv-m-line"><span class="srv-m-lab">' + label + '</span>'
            + '<span class="srv-m-val' + level(pct) + '">' + main + '</span></div>'
            + bar(pct)
            + (sub ? '<div class="srv-m-sub">' + sub + '</div>' : '')
            + '</div>';
    }

    function render(el, m, serverId) {
        var editUrl = '/admin/edit-server/' + serverId + '#monitor';
        if (!m) {
            el.innerHTML = '<div class="srv-m-empty">未装监控，看不到内存、硬盘、带宽。<a href="' + editUrl + '">去安装</a></div>';
            return;
        }
        if (!m.reported) {
            el.innerHTML = '<div class="srv-m-empty">已生成安装命令，等待服务器首次上报。<a href="' + editUrl + '">查看命令</a></div>';
            return;
        }

        var compact = el.getAttribute('data-compact') === '1';
        var html = '';
        if (m.stale) {
            html += '<div class="srv-m-alert">监控失联：最后上报 ' + esc(ago(m.age)) + '，下面是当时的数据</div>';
        }

        var mem = m.mem, disk = m.disk, net = m.net;
        html += row('内存', mem.pct,
            (mem.pct == null ? '—' : mem.pct + '%'),
            compact ? '' : ('已用 ' + bytes(mem.used) + ' / ' + bytes(mem.total) + ' · 剩余 <b>' + bytes(mem.free) + '</b>'));
        html += row('硬盘', disk.pct,
            (disk.pct == null ? '—' : disk.pct + '%'),
            compact ? '' : ('已用 ' + bytes(disk.used) + ' / ' + bytes(disk.total) + ' · 剩余 <b>' + bytes(disk.free) + '</b>'));

        if (compact) {
            var bw = '上行 ' + bps(net.tx) + (net.cap > 0 ? ' / ' + bps(net.cap) : '') + ' · 下行 ' + bps(net.rx);
            if (!(net.cap > 0)) {
                bw += ' · <a href="/admin/edit-server/' + serverId + '#bandwidth_mbps">未设上限</a>';
            }
            html += '<div class="srv-m-line"><span class="srv-m-lab">带宽</span><span class="srv-m-val">' + bw + '</span></div>';
        } else if (net.cap > 0) {
            var pct = Math.max(net.tx_pct || 0, net.rx_pct || 0);
            html += row('带宽', pct,
                '上行 ' + bps(net.tx) + ' / ' + bps(net.cap),
                '上行剩余 <b>' + bps(net.tx_free) + '</b> · 下行 ' + bps(net.rx) + '，剩余 <b>' + bps(net.rx_free) + '</b>');
        } else {
            html += '<div class="srv-m-row"><div class="srv-m-line"><span class="srv-m-lab">带宽</span>'
                + '<span class="srv-m-val">上行 ' + bps(net.tx) + ' · 下行 ' + bps(net.rx) + '</span></div>'
                + '<div class="srv-m-sub">没填带宽上限，算不出剩余。<a href="/admin/edit-server/' + serverId + '#bandwidth_mbps">去填写</a></div></div>';
        }

        var foot = [];
        if (m.load1 != null) foot.push('负载 ' + m.load1 + (m.cpus ? ' / ' + m.cpus + ' 核' : ''));
        if (!compact && net.iface) foot.push('网卡 ' + esc(net.iface));
        foot.push('更新于 ' + ago(m.age));
        html += '<div class="srv-m-foot">' + foot.join(' · ') + '</div>';
        el.innerHTML = html;
    }

    function renderAll(data) {
        document.querySelectorAll('.js-clashctl-entry').forEach(function (el) {
            var m = data[el.getAttribute('data-server-id')];
            var installed = m && m.clashctl ? m.clashctl.installed : null;
            el.hidden = typeof installed !== 'boolean';
            el.textContent = installed ? '代理管理' : '安装 clashctl';
        });
        document.querySelectorAll('.js-metrics').forEach(function (el) {
            var id = el.getAttribute('data-server-id');
            render(el, data[id] || null, id);
        });
    }

    window.ServerMetricsView = {
        start: function (initial) {
            renderAll(initial || {});
            setInterval(function () {
                if (document.hidden) return;
                fetch('/admin/server-metrics', { credentials: 'same-origin', headers: { 'Accept': 'application/json' } })
                    .then(function (r) { return r.json(); })
                    .then(function (res) { if (res && res.ok) renderAll(res.servers || {}); })
                    .catch(function () {});
            }, 30000);
        }
    };
})();
