<?php
$adminTitle = '代理管理';
$adminPageHeading = '代理管理 · ' . $server['name'];
$adminExtraScripts = '<script src="/public/js/server-clashctl.js?v=20261028b"></script>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h = static function ($s) { return htmlspecialchars((string) $s, ENT_QUOTES, 'UTF-8'); };
?>
<link rel="stylesheet" href="/design-system/server-clashctl.css?v=20261028a">
<div id="clashctl-app" class="pa-stack cp-page" data-server="<?= (int) $server['id'] ?>" data-csrf="<?= $h($csrfToken) ?>">
    <div class="pa-head">
        <div><h1><?= $h($server['name']) ?> · 代理管理</h1><p>管理这台服务器的 clashctl、代理线路与订阅。</p></div>
        <a href="/admin/servers" class="btn btn-outline">返回服务器管理</a>
    </div>
    <div id="cp-message" class="admin-alert" role="status" hidden></div>
    <section class="admin-card" aria-label="代理状态">
        <div class="cp-heading"><h2>运行状态</h2><span id="cp-state" class="pa-badge">正在读取…</span></div>
        <p id="cp-detail" class="help-text">等待服务器检测。</p>
        <p id="cp-channel" class="help-text" role="status">正在连接实时通道…</p>
        <div class="cp-actions">
            <button type="button" class="btn btn-primary" data-action="install" id="cp-install" hidden>安装 clashctl</button>
            <button type="button" class="btn btn-primary" data-action="start" data-installed hidden>启动代理</button>
            <button type="button" class="btn btn-outline" data-action="stop" data-installed hidden>停止代理</button>
            <button type="button" class="btn btn-outline" data-action="refresh" data-installed hidden>刷新服务器状态</button>
            <a id="cp-monitor" href="/admin/edit-server/<?= (int) $server['id'] ?>#monitor" class="btn btn-outline" hidden>查看监控安装</a>
        </div>
        <p class="help-text">实时通道在线时，指令按秒领取，执行输出持续更新。首次安装可能需要数分钟。</p>
        <div id="cp-command" hidden><p id="cp-command-state" role="status"></p><pre id="cp-output" class="cp-output"></pre></div>
    </section>
    <div id="cp-controls" hidden>
        <section class="admin-card">
            <h2>代理模式</h2>
            <form id="cp-mode-form" class="cp-actions">
                <label for="cp-mode">当前模式</label>
                <select id="cp-mode" name="mode" class="form-control"><option value="rule">规则分流</option><option value="global">全局代理</option><option value="direct">直连</option></select>
                <button class="btn btn-primary" type="submit">保存模式</button>
            </form>
            <p class="help-text">模式会保存，更新或切换订阅后继续生效。全局代理使用 GLOBAL 组中选择的线路。启动服务后，应用仍需配置使用本机代理。</p>
        </section>
        <section class="admin-card">
            <div class="cp-heading"><h2>线路选择</h2><span class="help-text">启动代理后可读取线路</span></div>
            <div id="cp-groups" class="cp-groups"></div>
        </section>
        <section class="admin-card">
            <h2>订阅管理</h2>
            <p class="help-text">先添加订阅，再点击“启用”。正在使用的订阅需先切换后删除。</p>
            <div id="cp-profiles" class="cp-profiles"></div>
            <form id="cp-sub-form" class="cp-sub-form">
                <div class="form-group"><label for="cp-sub-name">订阅名称</label><input id="cp-sub-name" name="name" class="form-control" maxlength="128" placeholder="例如：主用订阅" required></div>
                <div class="form-group"><label for="cp-sub-url">订阅链接</label><input id="cp-sub-url" name="url" class="form-control" type="password" autocomplete="new-password" maxlength="4096" placeholder="https://…" required></div>
                <button class="btn btn-primary" type="submit">添加订阅</button>
            </form>
        </section>
    </div>
</div>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
