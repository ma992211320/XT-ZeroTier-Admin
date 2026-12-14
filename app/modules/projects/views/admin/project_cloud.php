<?php
$adminTitle = '项目云端';
$adminPageHeading = '项目云端';
$adminExtraHead = ($adminExtraHead ?? '') . '<link rel="stylesheet" href="/design-system/admin-cloud-files.css?v=20261203d">';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h = function ($v) { return htmlspecialchars((string) $v); };

$cosConfigured = $cfg['bucket'] !== '' && $cfg['secret_id_masked'] !== '' && $cfg['secret_key_configured'];
if (!$cosConfigured) {
    $cosState = ['未配置', 'pa-muted'];
} elseif (!$lastDiag) {
    $cosState = ['未检测', 'pa-muted'];
} else {
    $cosState = $lastDiag['ok'] ? ['连接正常', 'pc-ok'] : ['检测失败', 'pc-bad'];
}
$onlineCount = 0;
foreach ($licenses as $l) {
    $onlineCount += $l['online'] ? 1 : 0;
}
?>
<style>
.pc-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 16px; padding: 20px 24px; }
.pc-head h1 { margin: 0; font-size: 22px; font-weight: 700; display: flex; align-items: center; gap: 10px; }
.pc-head p { margin: 6px 0 0; font-size: 13px; color: var(--admin-text-muted); line-height: 1.6; }
.pc-sum { display: flex; flex-wrap: wrap; gap: 28px; }
.pc-sum > div { display: flex; flex-direction: column; gap: 2px; }
.pc-sum > div > span:first-child { font-size: 12px; color: var(--admin-text-muted); }
.pc-sum > div > span:last-child { font-size: 15px; font-weight: 700; }
.pc-ok { color: var(--admin-success); }
.pc-bad { color: var(--admin-danger); }
.pc-card .pa-tabs { padding: 0 24px; border-top: 1px solid var(--ad-line-soft); border-bottom: 0; overflow-x: auto; flex-wrap: nowrap; }
.pc-card .pa-tabs a { height: 48px; white-space: nowrap; }
.pc-split { display: flex; flex-wrap: wrap; gap: 20px; align-items: flex-start; }
.pc-split > .pc-main { flex: 999 1 560px; min-width: 0; }
.pc-split > .pc-side { flex: 1 1 300px; min-width: 0; display: flex; flex-direction: column; gap: 16px; }
.pc-sec-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; padding: 16px 20px; border-bottom: 1px solid var(--admin-border); }
.pc-sec-head h2 { margin: 0; font-size: 16px; font-weight: 700; }
.pc-sec-head p { margin: 4px 0 0; font-size: 13px; color: var(--admin-text-muted); }
.pc-grid2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 14px; }
.pc-actions { display: flex; flex-wrap: wrap; gap: 10px; padding-top: 18px; border-top: 1px solid var(--ad-line-soft); }
.pc-diag { display: flex; flex-direction: column; gap: 10px; font-size: 13px; }
.pc-diag > div { display: flex; justify-content: space-between; gap: 10px; }
.pc-diag small { display: block; font-family: var(--ad-mono); font-size: 11px; color: var(--admin-text-muted); word-break: break-all; }
.pc-panel[hidden] { display: none !important; }
</style>
<div class="pa-stack">
    <section class="pa-card pc-card">
        <div class="pc-head">
            <div style="flex:1 1 420px">
                <h1>项目云端 <span class="pa-badge warn">测试</span></h1>
                <p>储存端连不上时用户端先传 COS，储存端恢复后自动拉回本地并删掉云端副本；开了「云端保留」的项目会把本地最新版推一份上来。文件始终以储存端本地为准。</p>
            </div>
            <div class="pc-sum">
                <div><span>服务</span><span class="<?php echo $cfg['enabled'] ? 'pc-ok' : 'pa-muted'; ?>"><?php echo $cfg['enabled'] ? '已开启' : '未开启'; ?></span></div>
                <div><span>COS</span><span class="<?php echo $cosState[1]; ?>"><?php echo $cosState[0]; ?></span></div>
                <div><span>储存端</span><span><?php echo count($licenses); ?> 台<?php echo $licenses ? '<small class="pa-muted" style="font-weight:400"> · 在线 ' . $onlineCount . '</small>' : ''; ?></span></div>
                <div><span>总占用</span><span id="pcTotalUsed"><?php echo $licenses ? '读取中…' : '0 B'; ?></span></div>
            </div>
        </div>
        <nav class="pa-tabs" aria-label="项目云端分区">
            <a href="#storage" data-tab="storage">储存端</a>
            <a href="#files" data-tab="files">云端文件</a>
            <a href="#plans" data-tab="plans">扩容套餐</a>
            <a href="#traffic" data-tab="traffic">流量</a>
            <a href="#cos" data-tab="cos">COS 连接</a>
            <a href="#rules" data-tab="rules">开通规则</a>
        </nav>
    </section>

    <section class="pa-card pa-clip pc-panel" data-panel="storage">
        <div class="pc-sec-head">
            <div><h2>储存端使用情况</h2><p>已激活的储存端，按云端占用排序。流量是本月已用 / 本月额度（Ultra 赠送 + 买的流量包），每月 1 号清零。</p></div>
            <button type="button" class="btn btn-sm btn-outline" id="pcReloadStats" hidden>用量读取失败，重试</button>
        </div>
        <?php if (!$licenses): ?>
            <div class="pa-empty"><b>还没有已激活的储存端</b></div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>储存端</th><th>账号</th><th>状态</th><th>可用云端</th><th>云端占用</th><th>本月上传流量</th><th>本月下载流量</th><th>待接收</th><th>镜像文件</th><th>云端保留项目</th><th>操作</th></tr></thead>
                <tbody id="pcStorageRows">
                    <?php include __DIR__ . '/partials/project_cloud_storage_rows.php'; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
    </section>

    <!-- 云端文件：目录树、文件列表、对账结果由 public/js/admin-cloud-files.js 生成（切到这个标签时才读数据）；所有文字用 textContent 写入 -->
    <section class="pa-card pa-clip pc-panel" data-panel="files">
        <div class="pc-sec-head">
            <div><h2>云端文件</h2><p>按客户的目录结构浏览 COS 上的全部文件，像资源管理器一样：左边目录树点开才加载下一层，右边是当前目录的内容和合计大小。管理员不受会员过期锁定的影响，每次查看、下载、打包都记日志。这里只读：不逐个删除、改名、移动，能删的只有「对账」列出来的孤儿对象。</p></div>
        </div>
        <?php if (!$licenses): ?>
            <div class="pa-empty"><b>还没有已激活的储存端</b></div>
        <?php else: ?>
        <div id="acfRoot" data-acf-base="/admin/project-cloud" data-acf-csrf="<?php echo $h($csrfToken); ?>">
            <select id="acfLicense" class="form-select form-control-sm acf-select" aria-label="储存端">
                <?php foreach ($licenses as $l): ?><option value="<?php echo (int) $l['id']; ?>"><?php echo $h($l['machine_name'] . ' · ' . $l['username']); ?></option><?php endforeach; ?>
            </select>
            <noscript><p class="pa-muted" style="padding:16px 20px;margin:0">这一页需要浏览器启用 JavaScript。</p></noscript>
        </div>
        <?php endif; ?>
    </section>

    <section class="pa-card pa-clip pc-panel" data-panel="plans">
        <form action="/admin/project-cloud/plans" method="post">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <div class="pc-sec-head">
                <div><h2>云端扩容套餐</h2><p>只有 Ultra 能买，和会员赠送的额度叠加。改价从下次续费起生效。</p></div>
                <button type="submit" class="btn btn-primary">保存套餐</button>
            </div>
            <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>容量（GB）</th><th>连续订阅（元/月）</th><th>单月原价（元）</th><th>开通门槛</th><th>开放</th><th>在订</th></tr></thead>
                <tbody>
                <?php $i = 0; foreach (array_merge(array_values($plans), [null]) as $p): $n = $i++; ?>
                    <tr>
                        <td><input type="hidden" name="plans[<?php echo $n; ?>][key]" value="<?php echo $p ? $h($p['key']) : ''; ?>">
                            <input class="form-control" style="width:110px" type="number" min="1" name="plans[<?php echo $n; ?>][gb]" value="<?php echo $p ? (int) $p['gb'] : ''; ?>" placeholder="<?php echo $p ? '' : '新增'; ?>" aria-label="容量（GB）"></td>
                        <td><input class="form-control" style="width:110px" inputmode="decimal" name="plans[<?php echo $n; ?>][sub_price]" value="<?php echo $p ? $h($p['sub_price']) : ''; ?>" aria-label="连续订阅价"></td>
                        <td><input class="form-control" style="width:110px" inputmode="decimal" name="plans[<?php echo $n; ?>][month_price]" value="<?php echo $p ? $h($p['month_price']) : ''; ?>" aria-label="单月原价"></td>
                        <td class="pa-muted"><?php echo $p ? '余额 ≥ ¥' . $h($p['min_balance']) : ''; ?></td>
                        <td><input type="checkbox" name="plans[<?php echo $n; ?>][active]" value="1"<?php echo !$p || $p['active'] ? ' checked' : ''; ?> aria-label="开放"></td>
                        <td class="pa-muted"><?php $c = $p ? ($subCount[$p['key']] ?? null) : null; echo $c ? $c['all'] . ' 个（连续 ' . $c['auto'] . '）' : ($p ? '0' : ''); ?></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
            </div>
            <p class="pa-muted" style="margin:0;padding:14px 20px;font-size:13px;border-top:1px solid var(--ad-line-soft)">连续订阅开通时余额须不少于 3 个月订阅费，每月自动扣；单月按原价买一个月不续费。已有套餐不能删，不卖了取消「开放」（已订的照常续费）。最后一行填上即可新增。</p>
        </form>
    </section>

    <section class="pa-card pa-clip pc-panel" data-panel="traffic">
        <form action="/admin/project-cloud/traffic" method="post">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <div class="pc-sec-head">
                <div><h2>云端流量</h2><p>储存端在线时在用户端「云端」页上传才计上传流量，储存端收回这些文件计下载流量；储存端离线兜底免费。按储存端机主、自然月计，每月 1 号清零。每月额度 = 机主会员等级赠送 + 本月买的流量包。</p></div>
                <button type="submit" class="btn btn-primary">保存流量设置</button>
            </div>
            <div style="display:flex;flex-wrap:wrap;gap:18px;padding:16px 20px;border-bottom:1px solid var(--ad-line-soft);align-items:center">
                <label style="display:flex;gap:8px;align-items:center;margin:0"><input type="checkbox" name="online_enabled" value="1"<?php echo !empty($traffic['online_enabled']) ? ' checked' : ''; ?>> 储存端在线时也能用云端页上传（计流量）</label>
                <span class="pa-muted">会员每月赠送的上传/下载流量在 <a href="/admin/membership">会员</a> 里按等级设置<?php foreach ($trafficFree as $tf): ?> · <?php echo $h($tf['name']); ?> 上传 <?php echo (int) $tf['up']; ?> GB / 下载 <?php echo (int) $tf['down']; ?> GB<?php endforeach; ?></span>
            </div>
            <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>上传（GB）</th><th>下载（GB）</th><th>价格（元/月）</th><th>开放</th><th>本月已买</th></tr></thead>
                <tbody>
                <?php $i = 0; foreach (array_merge(array_values($trafficPlans), [null]) as $p): $n = $i++; ?>
                    <tr>
                        <td><input type="hidden" name="plans[<?php echo $n; ?>][key]" value="<?php echo $p ? $h($p['key']) : ''; ?>">
                            <input class="form-control" style="width:110px" type="number" min="0" name="plans[<?php echo $n; ?>][up_gb]" value="<?php echo $p ? (int) $p['up_gb'] : ''; ?>" placeholder="<?php echo $p ? '' : '新增'; ?>" aria-label="上传流量（GB）"></td>
                        <td><input class="form-control" style="width:110px" type="number" min="0" name="plans[<?php echo $n; ?>][down_gb]" value="<?php echo $p ? (int) $p['down_gb'] : ''; ?>" aria-label="下载流量（GB）"></td>
                        <td><input class="form-control" style="width:110px" inputmode="decimal" name="plans[<?php echo $n; ?>][price]" value="<?php echo $p ? $h($p['price']) : ''; ?>" aria-label="价格"></td>
                        <td><input type="checkbox" name="plans[<?php echo $n; ?>][active]" value="1"<?php echo !$p || $p['active'] ? ' checked' : ''; ?> aria-label="开放"></td>
                        <td class="pa-muted"><?php $c = $p ? ($trafficSubs[$p['key']] ?? null) : null; echo $c ? $c['all'] . ' 个（自动续费 ' . $c['auto'] . '）' : ($p ? '0' : ''); ?></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
            </div>
            <p class="pa-muted" style="margin:0;padding:14px 20px;font-size:13px;border-top:1px solid var(--ad-line-soft)">流量包当月有效、可叠加；勾自动续费的每月 1 号按现价从余额扣，余额不够就停并通知机主。已有流量包不能删，不卖了取消「开放」。最后一行填上即可新增。</p>
        </form>
    </section>

    <form id="pcDiagForm" action="/admin/project-cloud/diagnose" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
    </form>

    <!-- 「COS 连接」「开通规则」共用一个表单：保存时两页的字段一起提交 -->
    <form action="/admin/project-cloud/save" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">

        <div class="pc-split pc-panel" data-panel="cos">
            <section class="pa-card pa-card-body pc-main" style="display:flex;flex-direction:column;gap:18px">
                <div><h2 class="admin-card-title" style="margin:0">COS 连接</h2><p class="pa-muted" style="margin:4px 0 0;font-size:13px">只在换桶或换密钥时需要动这里</p></div>
                <div class="pa-form-row">
                    <label class="pa-field" style="flex:2 1 260px">存储桶（名称-APPID）<input class="form-control pa-mono" name="bucket" maxlength="64" placeholder="xtcloud-1250000000" value="<?php echo $h($cfg['bucket']); ?>"></label>
                    <label class="pa-field" style="flex:1 1 160px">地域<input class="form-control pa-mono" name="region" maxlength="32" value="<?php echo $h($cfg['region']); ?>"></label>
                </div>
                <div class="pc-grid2">
                    <label class="pa-field">SecretId<input class="form-control pa-mono" name="secret_id" maxlength="64" autocomplete="off" placeholder="<?php echo $cfg['secret_id_masked'] !== '' ? '已保存 ' . $h($cfg['secret_id_masked']) . '，不改留空' : ''; ?>"></label>
                    <label class="pa-field">SecretKey<input class="form-control pa-mono" type="password" name="secret_key" maxlength="64" autocomplete="new-password" placeholder="<?php echo $cfg['secret_key_configured'] ? '已加密保存，不改留空' : ''; ?>"></label>
                </div>
                <label style="display:flex;align-items:center;gap:10px;font-size:14px;margin:0"><input type="checkbox" name="enabled" value="1"<?php echo $cfg['enabled'] ? ' checked' : ''; ?> style="width:18px;height:18px"> 开启云端服务</label>
                <div class="pc-actions">
                    <button type="submit" name="tab" value="cos" class="btn btn-primary">保存</button>
                    <button type="submit" form="pcDiagForm" class="btn btn-outline"<?php echo $cosConfigured ? '' : ' disabled title="先填好存储桶和密钥并保存"'; ?>>检测连接</button>
                </div>
            </section>
            <aside class="pc-side">
                <section class="pa-card pa-card-body" style="display:flex;flex-direction:column;gap:12px">
                    <h3 style="margin:0;font-size:14px;font-weight:700">最近一次检测</h3>
                    <?php if (!$lastDiag): ?>
                        <span class="pa-muted" style="font-size:13px"><?php echo $cosConfigured ? '还没检测过，点「检测连接」试一下。' : '填好存储桶和密钥并保存后再检测。'; ?></span>
                    <?php else: ?>
                        <div class="pc-diag">
                        <?php foreach ($lastDiag['items'] as $d): ?>
                            <div><span><?php echo $h($d[0]); ?><?php echo (string) $d[2] !== '' ? '<small>' . $h($d[2]) . '</small>' : ''; ?></span><b class="<?php echo $d[1] ? 'pc-ok' : 'pc-bad'; ?>" style="flex:none"><?php echo $d[1] ? '通过' : '失败'; ?></b></div>
                        <?php endforeach; ?>
                        </div>
                        <span class="pa-muted" style="font-size:12px"><?php echo $h($lastDiag['at']); ?> · 在 diag/ 下写 1KB 文件，试完即删</span>
                    <?php endif; ?>
                </section>
                <div class="pa-note" style="flex-direction:column;gap:4px">
                    <b>建桶要求</b>
                    <span>· 本服务器在 ap-guangzhou，桶也建在广州，下载走内网不花流量费</span>
                    <span>· 私有读写，不开版本控制</span>
                    <span>· 密钥用只能访问这个桶的子账号</span>
                </div>
            </aside>
        </div>

        <section class="pa-card pa-card-body pc-panel" data-panel="rules" style="display:flex;flex-direction:column;gap:18px">
            <div><h2 class="admin-card-title" style="margin:0">开通规则</h2><p class="pa-muted" style="margin:4px 0 0;font-size:13px">谁能用云端、测试名单给多少容量、会员过期后取回怎么收费</p></div>
            <label class="pa-field">测试名单<input class="form-control" name="allow_users" maxlength="2000" placeholder="用户名、邮箱或用户 ID，逗号隔开" value="<?php echo $h($cfg['allow_users']); ?>"><span class="form-text">名单外的按会员：Ultra 自动开通，额度在「会员」里设</span></label>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:0 1 200px">测试名单容量（GB）<input class="form-control" type="number" min="1" name="quota_gb" value="<?php echo (int) $cfg['quota_gb']; ?>"></label>
                <label class="pa-field" style="flex:0 1 200px">过期取回解锁费（元）<input class="form-control" name="unlock_fee" inputmode="decimal" value="<?php echo $h($cfg['unlock_fee']); ?>"></label>
                <label class="pa-field" style="flex:0 1 200px">解锁天数<input class="form-control" type="number" min="1" max="60" name="unlock_days" value="<?php echo (int) $cfg['unlock_days']; ?>"></label>
            </div>
            <div class="pc-actions">
                <button type="submit" name="tab" value="rules" class="btn btn-primary">保存</button>
            </div>
        </section>
    </form>
</div>
<script>
(function () {
    var tabs = document.querySelectorAll('.pc-card [data-tab]');
    var panels = document.querySelectorAll('.pc-panel');
    function show(name) {
        var found = false;
        tabs.forEach(function (t) { if (t.dataset.tab === name) { found = true; } });
        if (!found) { name = 'storage'; }
        tabs.forEach(function (t) {
            var on = t.dataset.tab === name;
            t.classList.toggle('on', on);
            if (on) { t.setAttribute('aria-current', 'page'); } else { t.removeAttribute('aria-current'); }
        });
        panels.forEach(function (p) { p.hidden = p.dataset.panel !== name; });
        document.dispatchEvent(new CustomEvent('pa:tab-shown', { detail: name }));   // 「云端文件」听到后才开始读数据
    }
    tabs.forEach(function (t) {
        t.addEventListener('click', function (e) {
            e.preventDefault();
            history.replaceState(null, '', '#' + t.dataset.tab);
            show(t.dataset.tab);
        });
    });
    // 页面别处的按钮（储存端表格的「浏览」）要切标签：派发 pa:show-tab
    document.addEventListener('pa:show-tab', function (e) { history.replaceState(null, '', '#' + e.detail); show(e.detail); });
    show(location.hash.slice(1));
})();
</script>
<?php if ($licenses): ?>
<?php $adminExtraScripts = ($adminExtraScripts ?? '') . '<script src="/public/js/admin-cloud-files.js?v=20261203h"></script>' . <<<'HTML'
<script>
(function () {
    var overview;
    var total = document.getElementById('pcTotalUsed');
    var storageRows = document.getElementById('pcStorageRows');
    var retry = document.getElementById('pcReloadStats');
    var select = document.getElementById('acfLicense');
    function loadOverview() {
        if (overview) { return overview; }
        total.textContent = '读取中…';
        retry.hidden = true;
        overview = fetch('/admin/project-cloud/statistics', { credentials: 'same-origin' }).then(function (response) {
            if (!response.ok) { throw new Error('用量读取失败'); }
            return response.json();
        }).then(function (data) {
            if (!data.ok || !data.sizes) { throw new Error('用量读取失败'); }
            total.textContent = data.total;
            storageRows.innerHTML = data.rows;
            Array.prototype.forEach.call(select.options, function (option) {
                if (Object.prototype.hasOwnProperty.call(data.sizes, option.value)) {
                    option.setAttribute('data-acf-used', String(data.sizes[option.value]));
                }
            });
            return data.sizes;
        }).catch(function () {
            overview = null;
            total.textContent = '暂不可用';
            retry.hidden = false;
            return {};
        });
        return overview;
    }
    var acf = XTAdminCloudFiles.mount(document.getElementById('acfRoot'), {
        readUsage: function (id) { return loadOverview().then(function (sizes) { return sizes[id]; }); },
        showTab: function (name) { document.dispatchEvent(new CustomEvent('pa:show-tab', { detail: name })); }
    });
    retry.addEventListener('click', loadOverview);
    document.addEventListener('pa:tab-shown', function (e) {
        if (e.detail === 'files') { acf.load(); } else { loadOverview(); }
    });
    if (location.hash.slice(1) === 'files') { acf.load(); } else { loadOverview(); }
})();
</script>
HTML; ?>
<?php endif; ?>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
