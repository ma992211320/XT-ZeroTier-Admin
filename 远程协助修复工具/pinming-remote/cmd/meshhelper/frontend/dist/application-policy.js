/* Windows v1 application policy controls. Settings are not an armed status. */
(function () {
  const app = () => window.go.meshdesk.App;
  const el = (id) => document.getElementById(id);
  const ids = ['claude', 'codex'];
  function paths(id) { return el(id + 'Paths').value.split(/\r?\n/).map(x => x.trim()).filter(Boolean); }
  let detected = [];
  let detecting = false;
  let defaultSelectionDone = false;
  const key = path => String(path).toLowerCase();
  function renderCandidates() {
    for (const id of ids) {
      const container = el(id + 'Candidates');
      if (!container || !container.replaceChildren) continue;
      container.replaceChildren();
      const selected = new Set(paths(id).map(key));
      const entries = detected.filter(candidate => candidate.id === id);
      // Include saved/manual/browser paths even when not returned by detection.
      for (const path of paths(id)) if (!entries.some(candidate => key(candidate.path) === key(path))) {
        entries.push({id, name: '已配置程序', path, source: '已保存 / 手动添加，本次检测未确认', sharedRuntime: /\\node\.exe$/i.test(path)});
      }
      if (!entries.length) {
        const message = document.createElement('p'); message.className = 'muted';
        message.textContent = '暂未找到。请先安装或运行程序，再点“重新检测程序”。'; container.appendChild(message);
      }
      for (const candidate of entries) {
        const label = document.createElement('label'); label.className = 'program-option';
        const checkbox = document.createElement('input'); checkbox.type = 'checkbox'; checkbox.checked = selected.has(key(candidate.path));
        checkbox.setAttribute('aria-label', candidate.name + ' · ' + candidate.path);
        checkbox.onchange = () => {
          const current = paths(id).filter(path => key(path) !== key(candidate.path));
          if (checkbox.checked) current.push(candidate.path);
          el(id + 'Paths').value = current.join('\n');
          if (checkbox.checked) el(id + 'Enabled').checked = true;
          el('appPathHint').textContent = candidate.sharedRuntime && checkbox.checked
            ? '已选择共享运行时：使用同一 exe 的其他程序也会走出口。点击“保存应用保护”后生效。'
            : '选择已更新，请点击“保存应用保护”。';
        };
        const text = document.createElement('span');
        const name = document.createElement('b'); name.textContent = candidate.name + (candidate.running ? ' · 运行中' : '');
        const path = document.createElement('small'); path.textContent = candidate.path;
        const source = document.createElement('small'); source.textContent = candidate.sharedRuntime ? '共享运行时：需单独勾选，会影响共用此程序的其他应用' : candidate.source || '本机已找到';
        if (candidate.sharedRuntime) source.className = 'shared-runtime';
        text.appendChild(name); text.appendChild(path); text.appendChild(source);
        label.appendChild(checkbox); label.appendChild(text); container.appendChild(label);
      }
    }
  }
  async function discoverApplications() {
    if (detecting || typeof app().DiscoverApplications !== 'function') return;
    detecting = true;
    el('detectApplications').disabled = true;
    el('applicationDiscoveryStatus').textContent = '正在查找已安装和正在运行的程序…';
    try {
      const result = await app().DiscoverApplications();
      detected = result.candidates || [];
      if (!defaultSelectionDone) {
        for (const id of ids) {
          // Preserve existing choices. For a new group, propose independent exe
          // candidates; a shared Node host always needs an explicit selection.
          if (paths(id).length) continue;
          el(id + 'Paths').value = detected.filter(candidate => candidate.id === id && candidate.autoSelect && !candidate.sharedRuntime).map(candidate => candidate.path).join('\n');
        }
        defaultSelectionDone = true;
      }
      renderCandidates();
      el('applicationDiscoveryStatus').textContent = '检测到 ' + detected.length + ' 个程序位置';
      el('applicationDiscoveryStatus').title = result.detail || '';
    } catch (error) {
      el('applicationDiscoveryStatus').textContent = '自动检测未完成：' + String(error);
      renderCandidates();
    } finally { detecting = false; el('detectApplications').disabled = false; }
  }
  async function refresh() {
    try {
      const status = await app().ApplicationProtectionStatus();
      const desired = await app().RuleSettings();
      const enabled = (desired.applications || []).length > 0;
      const samePolicy = JSON.stringify(status.applications || []) === JSON.stringify(desired.applications || []);
      const age = Date.now() - Date.parse(status.updatedAt || '');
      const stale = (status.enabled || status.dnsManaged) && (!Number.isFinite(age) || age > 90000 || age < -5000);
      el('appPolicyStatus').textContent = stale ? '后台状态过期或无效，无法确认当前保护状态' : status.error ? '保护异常：' + status.error
        : status.owner === 'clash' ? '当前由 Clash Verge 负责路由；已配置程序仅允许使用其 TUN 或本机代理，XT 固定出口和 DNS 接管未启用'
        : enabled && samePolicy && status.enabled && status.armed ? (status.dnsReady ? '系统阻断已安装；DNS 已由出口接管；请完全退出并重启浏览器使 DNS / WebRTC 策略生效' : '系统阻断已安装；DNS 等待出口和本地解析入口就绪')
        : enabled ? '等待后台安装保护，当前尚未确认受保护' : status.enabled ? '等待后台解除保护' : '未启用应用保护';
      window.meshUI?.summary('overviewApps', stale?'状态待确认':status.error?'保护异常':status.owner==='clash'?'Clash 路径限制':enabled&&samePolicy&&status.enabled&&status.armed?(status.dnsReady?'已安装':'DNS 等待就绪'):enabled?'等待安装':'未启用',!stale&&!status.error&&enabled&&samePolicy&&status.enabled&&status.armed&&status.dnsReady?'ok':enabled?'warn':'');
      el('appRuleHits').textContent = await app().ApplicationRuleHits() || '暂无连接记录';
    } catch (error) { el('appPolicyStatus').textContent = '无法确认保护状态：' + String(error); window.meshUI?.summary('overviewApps','状态读取失败','warn'); }
  }
  async function start() {
    try {
      const settings = await app().RuleSettings();
      for (const policy of settings.applications || []) {
        if (!ids.includes(policy.id)) continue;
        el(policy.id + 'Enabled').checked = true;
        el(policy.id + 'Paths').value = (policy.paths || []).join('\n');
      }
    } catch (_) { /* Status below reports any connection error. */ }
    if (el('detectApplications')) el('detectApplications').onclick = discoverApplications;
    renderCandidates();
    discoverApplications();
    el('saveAppPolicy').onclick = async () => {
      const button = el('saveAppPolicy'); button.disabled = true;
      try {
        const policies = ids.filter(id => el(id + 'Enabled').checked).map(id => ({ id, paths: paths(id) }));
        if (policies.some(policy => !policy.paths.length)) {
          el('appPolicyStatus').textContent = '请先检测并勾选实际程序；若只有共享 Node 运行时，需要单独勾选确认。';
          return;
        }
        const error = await app().SaveApplicationPolicies(JSON.stringify(policies));
        el('appPolicyStatus').textContent = error || '已保存，等待后台应用；请在确认保护后重新启动受保护应用';
        if (!error) window.meshUI?.saved();
      } catch (error) { el('appPolicyStatus').textContent = String(error); }
      finally { button.disabled = false; }
    };
    el('refreshAppHits').onclick = refresh;
    el('inspectCoreStartup').onclick = async () => {
      el('coreStartupDiagnostics').textContent = '正在读取窗口/后台版本与本次启动日志…';
      try { el('coreStartupDiagnostics').textContent = await app().CoreStartupDiagnostics(); }
      catch (error) { el('coreStartupDiagnostics').textContent = '读取失败：' + String(error); }
    };
    el('inspectDNS').onclick = async () => {
      el('dnsDiagnostics').textContent = '正在检查网卡 DNS 与浏览器安全 DNS 策略…';
      try {
        const report = await app().DNSProtectionDiagnostics();
        const lines = [];
        if (report.error) lines.push('检查异常：' + report.error);
        for (const adapter of report.adapters || []) {
          lines.push(adapter.name + (adapter.skipManage ? ' [其他软件虚拟网卡，不接管]' : adapter.active ? ' [活动]' : ' [未连接]') + '：' + (adapter.servers || []).join(', ') + (adapter.dhcp ? '（自动 DNS）' : '（静态 DNS）'));
          if ((adapter.ipv6Servers || []).length) lines.push('IPv6 DNS 原配置：' + adapter.ipv6Servers.join(', ') + '（保护期间阻断外部 53/853 端口）');
        }
        lines.push(report.probeOK ? 'XT 虚拟网卡 DNS 入口的 UDP/TCP 上游响应检查通过' : 'XT DNS 入口尚未确认就绪');
        for (const policy of report.policies || []) lines.push(policy.key + '/' + policy.name + '：' + (policy.applied ? '目标值已写入，需核对浏览器实际生效' : '未接管'));
        lines.push('浏览器策略需重启浏览器并在 chrome://policy、edge://policy 或 about:policies 核对；此检查不等于实机防泄漏验收。');
        el('dnsDiagnostics').textContent = lines.join('\n');
      } catch (error) { el('dnsDiagnostics').textContent = '检查失败：' + String(error); }
    };
    const hint = message => { el('preflightStatus').textContent = message; };
    try {
      const candidates = await app().BrowserCandidates();
      el('browserPath').replaceChildren();
      for (const browser of candidates || []) {
        const option = document.createElement('option'); option.value = browser.path; option.textContent = browser.name + ' · ' + browser.path;
        el('browserPath').appendChild(option);
      }
      if (!(candidates || []).length) hint('未发现受支持浏览器，可先选择其 exe 并加入保护。');
    } catch (error) { hint('读取浏览器失败：' + String(error)); }
    function appendClaudePath(path) {
      if (!path) return;
      const current = paths('claude');
      if (!current.some(x => x.toLowerCase() === path.toLowerCase())) current.push(path);
      el('claudePaths').value = current.join('\n'); el('claudeEnabled').checked = true;
      renderCandidates();
      el('appPathHint').textContent = '路径已填写，请点击“保存应用保护”，等待生效后重启应用和浏览器。';
    }
    for (const id of ids) el(id + 'Paths').oninput = renderCandidates;
    el('addProtectedBrowser').onclick = () => appendClaudePath(el('browserPath').value);
    el('pickClaudePath').onclick = async () => { try { appendClaudePath(await app().PickApplicationExecutable()); } catch (error) { hint(String(error)); } };
    el('openBrowserPreflight').onclick = async () => {
      try { const error = await app().OpenBrowserPreflight(el('browserPath').value); hint(error || '本地检查页已打开。请在浏览器点击“开始检查”，完成后返回并重新检查所选出口与保护。'); }
      catch (error) { hint('打开失败：' + String(error)); }
    };
    for (const [id, section] of [['openTimeSettings','time'],['openLanguageSettings','language']]) {
      el(id).onclick = async () => { try { const error = await app().OpenEnvironmentSettings(section); el('environmentHint').textContent = error || 'Windows 设置已打开；语言需手动设置。'; } catch (error) { el('environmentHint').textContent = String(error); } };
    }
    el('runPreflight').onclick = async () => {
      const button = el('runPreflight'); button.disabled = true;
      hint('正在检查所选出口与保护，约 12 秒…'); el('preflightReport').textContent = '';
      try {
        const report = await app().ApplicationPreflight();
        const state = { observed: '已观察', attention: '需处理', unknown: '未验证' };
        const lines = ['检查时间：' + report.updatedAt, '所选出口：' + (report.label || '未知') + ' / ' + (report.gateway || '未知')];
        for (const check of report.checks || []) lines.push('[' + (state[check.state] || '未验证') + '] ' + check.name + '：' + check.detail);
        lines.push('', '助手经所选出口发起的 trace（不是应用实际连接）：');
        for (const trace of report.traces || []) lines.push(trace.domain + '：' + (trace.state === 'observed' ? trace.ip + ' / ' + trace.country + ' / WARP ' + trace.warp : '未知；' + trace.detail));
        lines.push('各域名一致性：' + ({same:'本次三个域名出口一致',different:'需处理：检测到不同出口',unknown:'未知：缺少完整 trace'}[report.consistency] || '未知'));
        lines.push('', '当前运行进程快照（不含命令行或密钥，不保证未来子进程覆盖）：');
        for (const process of report.processes || []) lines.push('PID ' + process.pid + ' · ' + (process.path || process.name || '路径未知') + ' · ' + process.detail);
        if (!(report.processes || []).length) lines.push('未发现运行实例或无法读取，未验证。');
        if (report.browser) {
          const browser = report.browser; const age = Date.now() - Date.parse(browser.updatedAt || '');
          lines.push('', '实际浏览器最近回报：' + report.browserPath + ' / ' + browser.updatedAt);
          if (!Number.isFinite(age) || age > 300000 || age < -5000) lines.push('浏览器回报已过期，需重新检查。');
          lines.push('时区：' + browser.timeZone + '；语言：' + (browser.languages || []).join(', '));
          lines.push('IPv4：' + (browser.ipv4 || '未知') + '；IPv6：' + (browser.ipv6 || '未知，不能据此证明已阻断'));
          lines.push('WebRTC ICE：' + browser.iceState + '；候选地址：' + ((browser.candidates || []).join(', ') || '无；未确认，不能判定无泄漏'));
          for (const trace of browser.traces || []) lines.push('[浏览器] ' + trace.domain + '：' + (trace.state === 'observed' ? trace.ip + ' / ' + trace.country : '未知；' + trace.detail));
          lines.push('浏览器结果及环境差异详情见本地检查页。');
        } else lines.push('', '尚无当前出口的实际浏览器回报。请点击“打开受保护浏览器检查”。');
        lines.push('', 'DNS 递归路径和断线保护仍需 Windows 物理网卡抓包验收。本检查不确认地区资格、账号状态或封号概率。');
        el('preflightReport').textContent = lines.join('\n');
        const unknown = (report.checks || []).filter(x => x.state === 'unknown').length;
        const attention = (report.checks || []).filter(x => x.state === 'attention').length;
        hint('检查完成：' + attention + ' 项需处理，' + unknown + ' 项未验证。请逐项查看，不代表全部保护已验收。');
      } catch (error) { hint('检查失败，当前结果未知：' + String(error)); }
      finally { button.disabled = false; }
    };
    await refresh();
    setInterval(refresh, 2000);
  }
  window.addEventListener('load', start);
})();
