<?php
$adminTitle = '协助端令牌';
$adminPageHeading = '协助端令牌';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';

$h = function ($v) { return htmlspecialchars((string) $v); };
$activeCount = 0;
foreach ($tokens as $t) {
    $activeCount += (int) $t['status'] === 1 ? 1 : 0;
}
$fmtTime = function ($t) {
    $ts = $t ? strtotime((string) $t) : 0;
    if (!$ts) {
        return '';
    }
    return date('Y-m-d', $ts) === date('Y-m-d') ? '今天 ' . date('H:i', $ts) : date('Y-m-d H:i', $ts);
};
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>协助端令牌</h1>
            <p>XT远程修复助手用它拉取「IP → 人员名称」，一个网络发一个。已绑本站账号的节点优先显示账号姓名，未绑定的用网络备注。</p>
        </div>
    </div>

    <?php if (!empty($flashError)): ?>
        <div class="alert alert-danger"><?php echo $h($flashError); ?></div>
    <?php endif; ?>

    <section class="pa-card pa-card-body">
        <h2 class="admin-card-title">发放新令牌</h2>
        <form action="/admin/assist-tokens/issue" method="post" class="pa-form-row">
            <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
            <label class="pa-field" style="flex:1 1 280px">网络
                <select name="network_id" class="form-select" required>
                    <option value="">选择网络</option>
                    <?php foreach ($networks as $n): ?>
                        <option value="<?php echo $h($n['network_id']); ?>"><?php echo $h($n['name']); ?>（<?php echo $h($n['network_id']); ?>）</option>
                    <?php endforeach; ?>
                </select>
            </label>
            <label class="pa-field" style="flex:1 1 260px">备注（发给谁）
                <input type="text" name="name" class="form-control" maxlength="80" placeholder="例如：品茗协助端-老王" required>
            </label>
            <button type="submit" class="btn btn-primary">发放</button>
        </form>

        <?php if (!empty($issuedPlain)): ?>
            <div class="pa-note ok" style="margin-top:16px;flex-wrap:wrap">
                <i class="bi bi-check-circle"></i>
                <div style="flex:1 1 400px;min-width:0;display:flex;flex-direction:column;gap:8px">
                    <b>令牌已发放给「<?php echo $h($issuedName); ?>」。关掉本页后不能再查看，请立即复制：</b>
                    <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
                        <code id="issued-token" class="pa-mono" style="background:var(--admin-card);color:var(--admin-text);border-radius:6px;padding:4px 10px;word-break:break-all"><?php echo $h($issuedPlain); ?></code>
                        <button type="button" class="btn btn-sm btn-outline" onclick="navigator.clipboard.writeText(document.getElementById('issued-token').textContent).then(function(){ this.textContent='已复制'; }.bind(this));">复制</button>
                    </div>
                    <span>网络 <span class="pa-mono"><?php echo $h($issuedNetworkId); ?></span>。协助端 config.json 填：<code>apiBase</code> 为本站地址、<code>apiToken</code> 为上面的令牌、<code>networkId</code> 为该网络 ID。</span>
                </div>
            </div>
        <?php endif; ?>
    </section>

    <section class="pa-card pa-clip">
        <div class="pa-card-head">
            <h2>已发放令牌</h2>
            <span class="pa-muted" style="font-size:13px">有效 <?php echo $activeCount; ?> · 已吊销 <?php echo count($tokens) - $activeCount; ?></span>
        </div>
        <?php if (empty($tokens)): ?>
            <div class="pa-empty"><b>还没有发放过令牌</b></div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th>备注</th><th>网络</th><th>状态</th><th>最近使用</th><th class="num">使用次数</th><th>发放时间</th><th class="act">操作</th></tr></thead>
                <tbody>
                <?php foreach ($tokens as $t):
                    $active = (int) $t['status'] === 1;
                    $idle = $t['last_used_at'] ? (int) floor((time() - strtotime($t['last_used_at'])) / 86400) : null;
                ?>
                    <tr>
                        <td><b><?php echo $h($t['name']); ?></b></td>
                        <td><div class="pa-name"><span><?php echo $h($t['network_name'] ?? '—'); ?></span><span class="pa-mono"><?php echo $h($t['network_id']); ?></span></div></td>
                        <td><span class="pa-badge <?php echo $active ? 'ok' : ''; ?>"><?php echo $active ? '有效' : '已吊销'; ?></span></td>
                        <td class="nowrap">
                            <?php if ($t['last_used_at']): ?>
                                <?php echo $h($fmtTime($t['last_used_at'])); ?>
                                <?php if ($active && $idle !== null && $idle >= 14): ?><span class="pa-badge warn" style="margin-left:6px"><?php echo $idle; ?> 天未用</span><?php endif; ?>
                                <?php if (!empty($t['last_used_ip'])): ?><span class="pa-sub pa-mono"><?php echo $h($t['last_used_ip']); ?></span><?php endif; ?>
                            <?php else: ?><span class="pa-muted">从未使用</span><?php endif; ?>
                        </td>
                        <td class="num pa-mono"><?php echo (int) $t['use_count']; ?></td>
                        <td class="nowrap pa-muted"><?php echo $h(substr((string) $t['created_at'], 0, 10)); ?></td>
                        <td class="act">
                            <?php if ($active): ?>
                                <form action="/admin/assist-tokens/revoke" method="post" style="display:inline" onsubmit="return confirm('吊销后该协助端将无法再拉取人员名称。确定？');">
                                    <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
                                    <input type="hidden" name="id" value="<?php echo (int) $t['id']; ?>">
                                    <button type="submit" class="btn btn-sm btn-ghost-danger">吊销</button>
                                </form>
                            <?php else: ?><span class="pa-muted">—</span><?php endif; ?>
                        </td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
        <div class="pa-card-foot"><span>接口：<code>GET /api/networks/{网络ID}/ip-names</code>，请求头 <code>Authorization: Bearer 令牌</code>。账号绑定不走本页，不必另发令牌或加权限。</span></div>
    </section>
</div>

<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
