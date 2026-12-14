<?php
$userTitle = $userPageHeading = 'Clash 订阅';
$activePage = 'exit-subscription';
$h = static fn($value) => htmlspecialchars((string) $value, ENT_QUOTES, 'UTF-8');
$allowance = $state['allowance'];
$subscription = $state['subscription'];
$readyCount = count(array_filter($state['nodes'], static fn($node) => $node['ready']));
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>
<div class="user-page-header">
    <h2>Clash 订阅</h2>
    <p>将订阅链接导入 Clash Verge，选择出口后开启系统代理。支持 TCP 连接，流量与当前账号的出口套餐共用。</p>
</div>
<?php if ($feedback !== ''): ?><div class="user-card" role="status" style="margin-bottom:16px"><?= $h($feedback) ?></div><?php endif; ?>
<div class="user-card" style="margin-bottom:16px">
    <dl class="user-dl">
        <div class="user-dl-row"><dt>本月流量</dt><dd><?= round($allowance['used'] / 1073741824, 2) ?> GB / <?= $allowance['unlimited'] ? '不限量' : round($allowance['quota'] / 1073741824, 2) . ' GB' ?></dd></div>
        <?php if (!$allowance['unlimited'] && $allowance['expires_at']): ?><div class="user-dl-row"><dt>套餐有效期至</dt><dd><?= $h($allowance['expires_at']) ?></dd></div><?php endif; ?>
        <div class="user-dl-row"><dt>可用出口</dt><dd><?= $readyCount ?> 个</dd></div>
    </dl>
    <?php if ($allowance['device_limit'] > 0): ?><p class="user-text-muted">会员最多 <?= (int) $allowance['device_limit'] ?> 个来源公网 IP 同时使用订阅，与组网助手在线设备共用名额。</p><?php endif; ?>
    <?php if (!$allowance['allowed']): ?>
        <p><?= $allowance['quota'] > 0 ? '本月出口流量已用完。' : '开通出口流量套餐或会员后即可使用订阅。' ?></p>
        <a class="user-btn user-btn-primary" href="/user/platform-mall?t=exit_traffic">开通出口流量</a>
    <?php endif; ?>
</div>
<div class="user-card" style="margin-bottom:16px">
    <h3 style="margin-top:0">我的订阅链接</h3>
    <?php if ($state['url']): ?>
        <label for="clash-subscription-url" class="user-text-muted">此链接包含账号凭据，请妥善保管。</label>
        <input id="clash-subscription-url" class="u-input" readonly value="<?= $h($state['url']) ?>" style="margin:10px 0 14px" spellcheck="false">
        <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:center">
            <button class="user-btn user-btn-primary" type="button" id="copy-clash-subscription">复制链接</button>
            <a class="user-btn" href="<?= $h('clash://install-config?url=' . rawurlencode($state['url']) . '&name=' . rawurlencode('XT 出口')) ?>">导入 Clash Verge</a>
            <a class="user-btn" href="<?= $h($state['url']) ?>" download="XT-Clash.yaml" rel="noreferrer">下载配置</a>
        </div>
        <p id="clash-copy-status" role="status" aria-live="polite" style="min-height:20px;margin:10px 0"></p>
        <div style="display:flex;gap:10px;flex-wrap:wrap">
            <form method="post" action="/user/exit-subscription/change" onsubmit="return confirm('重置后，旧链接和已下载的配置将在约30秒内失效。继续重置？');">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="action" value="reset">
                <button class="user-btn" type="submit">重置链接</button>
            </form>
            <form method="post" action="/user/exit-subscription/change" onsubmit="return confirm('停用后，客户端将在约30秒内断开。继续停用？');">
                <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="action" value="disable">
                <button class="user-btn" type="submit">停用订阅</button>
            </form>
        </div>
    <?php else: ?>
        <?php if ($subscription): ?><p>订阅已停用。重新生成后，请在客户端导入新链接。</p><?php endif; ?>
        <form method="post" action="/user/exit-subscription/change">
            <input type="hidden" name="csrf_token" value="<?= $h($csrfToken) ?>"><input type="hidden" name="action" value="generate">
            <button class="user-btn user-btn-primary" type="submit"<?= !$allowance['allowed'] ? ' disabled' : '' ?>>生成订阅链接</button>
        </form>
    <?php endif; ?>
    <?php if ($readyCount === 0): ?><p class="user-text-muted" style="margin-bottom:0">出口正在准备或暂时离线，就绪后刷新页面并更新订阅。</p><?php endif; ?>
</div>
<div class="user-card">
    <h3 style="margin-top:0">出口状态</h3>
    <table class="user-table"><thead><tr><th>出口</th><th>状态</th></tr></thead><tbody>
        <?php foreach ($state['nodes'] as $node): ?><tr><td><?= $h($node['name']) ?></td><td><?= $node['ready'] ? '可用' : '准备中 / 离线' ?></td></tr><?php endforeach; ?>
        <?php if (!$state['nodes']): ?><tr><td colspan="2">暂未配置出口服务器</td></tr><?php endif; ?>
    </tbody></table>
    <p class="user-text-muted" style="margin-bottom:0">导入后点击订阅卡片启用配置，在代理页选择出口，再开启系统代理。需要代理更多应用时，可开启 Clash Verge 的虚拟网卡模式。</p>
</div>
<script src="/public/js/exit-subscription.js?v=20261111a"></script>
<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
