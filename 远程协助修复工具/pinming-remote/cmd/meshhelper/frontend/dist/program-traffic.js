(() => {
  'use strict';
  const get = id => document.getElementById(id);
  const escape = value => String(value ?? '').replace(/[&<>"']/g, character => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[character]));
  const bytes = value => {
    let amount = Math.max(0, Number(value) || 0), index = 0;
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    while (amount >= 1024 && index < units.length - 1) { amount /= 1024; index++; }
    return (index ? amount.toFixed(amount >= 100 ? 0 : amount >= 10 ? 1 : 2) : Math.round(amount)) + ' ' + units[index];
  };
  const rate = value => bytes(value) + '/s';
  let opened = false, loading = false, generation = 0, latest;

  function connectionRows(program) {
    const connections = program.connections || [];
    if (!connections.length) return '<p class="muted">暂无最近连接，已采集的累计流量仍会保留。</p>';
    const rows = connections.map(connection => {
      const target = connection.host || connection.ip || '未知地址';
      const detail = connection.host && connection.ip && connection.host !== connection.ip ? connection.ip : '';
      const start = connection.start ? new Date(connection.start) : null;
      const started = start && !Number.isNaN(start.getTime()) ? start.toLocaleTimeString() : '';
      const route = connection.route === 'DIRECT' ? '直连' : connection.route || '未知';
      return `<tr class="${connection.active ? '' : 'is-closed'}"><td>${escape(target)}${connection.port ? ':' + escape(connection.port) : ''}<small>${escape(detail)}${started ? ' · ' + escape(started) : ''}${connection.active ? '' : ' · 已结束'}</small></td><td>${escape(connection.network)}<small>${escape(route)}</small></td><td>${connection.active ? rate(connection.down) : '—'}</td><td>↑ ${bytes(connection.upload)}<br>↓ ${bytes(connection.download)}</td></tr>`;
    }).join('');
    const count = connections.length < program.connectionCount ? `<p class="muted">下方展示 ${connections.length} 条近期连接，共已记录 ${Number(program.connectionCount) || 0} 条。</p>` : '';
    return count + `<table><thead><tr><th>访问地址 / 开始时间</th><th>协议 / 路径</th><th>下载速度</th><th>连接累计</th></tr></thead><tbody>${rows}</tbody></table>`;
  }

  function programNode(program) {
    const details = document.createElement('details');
    details.className = 'traffic-program';
    details.dataset.programId = program.id;
    details.innerHTML = '<summary><span><b class="traffic-name"></b><small class="traffic-count"></small></span><span class="traffic-up"></span><span class="traffic-down"></span><span class="traffic-upload"></span><span class="traffic-download"></span></summary><div class="traffic-program-body"><p class="traffic-path"></p><div class="traffic-connections"></div></div>';
    return details;
  }

  function render() {
    if (!latest) return;
    const view = latest;
    const query = get('trafficSearch').value.trim().toLocaleLowerCase();
    const sort = get('trafficSort').value;
    const programs = (view.programs || []).filter(program => {
      const targets = (program.connections || []).map(connection => [connection.host, connection.ip, connection.port, connection.route].join(' ')).join(' ');
      return [program.name, program.path, targets].join(' ').toLocaleLowerCase().includes(query);
    }).sort((a, b) => (Number(b[sort]) || 0) - (Number(a[sort]) || 0) || (Number(b.download) || 0) - (Number(a.download) || 0) || String(a.id).localeCompare(String(b.id)));
    get('trafficSummary').textContent = view.available
      ? `${view.source || 'XT'} · ${view.programCount || 0} 个程序 · ${view.active || 0} 个活动连接 · 已记录 ↑ ${bytes(view.upload)} / ↓ ${bytes(view.download)}` + (view.truncated ? ' · 显示下载排行前 256 个程序' : '')
      : view.message || '暂时无法读取程序流量，正在重试。';
    get('trafficTable').hidden = !view.available || programs.length === 0;
    get('trafficEmpty').hidden = !view.available || programs.length > 0;
    get('trafficEmpty').textContent = query ? '没有匹配的程序或访问地址。' : '暂无联网记录，打开网页或下载文件后会自动显示。';
    const list = get('trafficPrograms');
    const existing = new Map([...list.children].map(node => [node.dataset.programId, node]));
    const visible = new Set();
    programs.forEach((program, index) => {
      visible.add(program.id);
      const node = existing.get(program.id) || programNode(program);
      node.querySelector('.traffic-name').textContent = program.name || '未识别程序';
      node.querySelector('.traffic-name').title = program.path || program.name || '';
      node.querySelector('.traffic-count').textContent = `${program.active || 0} 个活动连接 · 已记录 ${program.connectionCount || 0} 条`;
      node.querySelector('.traffic-up').textContent = rate(program.up);
      node.querySelector('.traffic-down').textContent = rate(program.down);
      node.querySelector('.traffic-upload').textContent = bytes(program.upload);
      node.querySelector('.traffic-download').textContent = bytes(program.download);
      node.querySelector('.traffic-path').textContent = program.path || '未取得程序位置';
      node.querySelector('.traffic-connections').innerHTML = connectionRows(program);
      if (list.children[index] !== node) list.insertBefore(node, list.children[index] || null);
    });
    existing.forEach((node, id) => { if (!visible.has(id)) node.remove(); });
  }

  async function refresh() {
    if (!opened || loading || document.hidden || get('steps').hidden || get('speedBox').hidden || get('speedBox').closest('[data-page]')?.hidden) return;
    const request = generation;
    loading = true;
    try {
      const view = await window.go.meshdesk.App.ProgramTraffic();
      if (!opened || request !== generation) return;
      latest = view;
      render();
    } catch (_) {
      if (opened && request === generation) {
        latest = {available:false, message:'程序明细读取失败，正在重试。'};
        render();
      }
    } finally { loading = false; }
  }

  window.addEventListener('load', () => {
    get('trafficToggle').onclick = () => {
      opened = !opened;
      generation++;
      get('programTrafficPanel').hidden = !opened;
      get('trafficToggle').setAttribute('aria-expanded', String(opened));
      get('trafficArrow').textContent = opened ? '⌃' : '⌄';
      if (opened) refresh();
    };
    get('trafficSearch').oninput = render;
    get('trafficSort').onchange = render;
    setInterval(refresh, 1000);
  });
})();
