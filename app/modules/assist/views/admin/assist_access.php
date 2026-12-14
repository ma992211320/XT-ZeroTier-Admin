<?php
$adminTitle = '品茗激活授权';
$adminPageHeading = $adminTitle;
$adminExtraHead = '<style>.assist-grid{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:20px}.assist-grid>*{min-width:0}.assist-inline{display:flex;align-items:center;gap:8px;flex-wrap:wrap}.assist-copy{min-width:0;flex:1}.assist-code{overflow-wrap:anywhere;white-space:normal}.assist-settings summary{cursor:pointer;font-weight:600;color:var(--admin-text)}.assist-settings[open] summary{margin-bottom:18px}.assist-filter{max-width:300px;min-width:180px}.assist-nodes .pa-card-body{padding-top:16px}@media(max-width:1100px){.assist-grid{grid-template-columns:1fr}}@media(max-width:640px){.assist-filter{max-width:none;width:100%}.assist-inline .form-control{width:100%}}</style>';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h = static function($v) { return htmlspecialchars((string)$v, ENT_QUOTES, 'UTF-8'); };
$labels = ['customer'=>'客户','employee'=>'员工','admin'=>'管理员节点'];
$states = ['pending'=>'待激活','active'=>'有效','revoking'=>'撤权中','expired'=>'已到期 / 停用','unused'=>'未使用','used'=>'已兑换','revoked'=>'已作废'];
$post = static function($action) use ($h,$csrf) {
    echo '<input type="hidden" name="csrf_token" value="'.$h($csrf).'"><input type="hidden" name="action" value="'.$h($action).'">';
};
$staffCount = count(array_filter($nodeTypes,static function($n){return in_array($n['node_type'],['employee','admin'],true);}));
?>
<div class="pa-stack">
    <div class="pa-head"><div><div class="pa-title-row"><h1>品茗激活授权</h1><span class="pa-badge warn">测试版</span></div><p>按 ZeroTier 节点 ID 区分员工和客户，管理淘宝激活码与本机授权。</p></div><div class="pa-head-actions"><a href="/assist-activate" class="btn btn-outline" target="_blank" rel="noreferrer"><i class="bi bi-box-arrow-up-right"></i> 买家激活页</a><a href="#assist-settings" class="btn btn-outline" id="assist-open-settings"><i class="bi bi-gear"></i> 接入设置</a></div></div>
    <?php if($flash): ?><div class="alert alert-success" role="status"><?= $h($flash) ?></div><?php endif; ?>
    <?php if($error): ?><div class="alert alert-danger" role="alert"><?= $h($error) ?></div><?php endif; ?>
    <div class="pa-stats">
        <div class="pa-stat"><span class="pa-stat-label">未使用激活码</span><span class="pa-stat-value"><?= (int)($stats['unused']??0) ?><small> 张</small></span></div>
        <div class="pa-stat"><span class="pa-stat-label">已兑换激活码</span><span class="pa-stat-value"><?= (int)($stats['used']??0) ?><small> 张</small></span></div>
        <div class="pa-stat"><span class="pa-stat-label">员工 / 管理员节点</span><span class="pa-stat-value"><?= $staffCount ?><small> 台</small></span></div>
    </div>
    <div class="assist-grid">
        <section class="pa-card pa-card-body"><h2 class="admin-card-title">淘宝订单发码</h2><p class="help-text">首次成功激活开始计时。一机一码，原电脑兑换新码可累加续期。</p>
            <form method="post" action="/admin/assist-access/post" class="pa-form-row"><?php $post('issue'); ?>
                <label class="pa-field" style="flex:0 1 140px" for="assist-days">有效天数<input class="form-control" id="assist-days" type="number" name="days" min="1" max="3650" value="30" required></label>
                <label class="pa-field" style="flex:1 1 220px" for="assist-note">订单号 / 客户备注<input class="form-control" id="assist-note" name="note" maxlength="150" placeholder="例如：淘宝订单号、客户姓名"></label>
                <button class="btn btn-primary" type="submit"><i class="bi bi-plus-lg"></i> 生成激活码</button>
            </form>
        </section>
        <section class="pa-card pa-card-body"><h2 class="admin-card-title">设置节点身份</h2><p class="help-text">输入工具显示的 10 位 ZeroTier ID，可提前登记。登录账号及网站管理员角色不会自动获得员工权限。</p>
            <form method="post" action="/admin/assist-access/post" class="pa-form-row"><?php $post('node-type'); ?>
                <label class="pa-field" style="flex:1 1 170px" for="assist-node-id">ZeroTier 节点 ID<input class="form-control pa-mono" id="assist-node-id" name="node_id" minlength="10" maxlength="10" pattern="[a-fA-F0-9]{10}" placeholder="例如 a1b2c3d4e5" autocomplete="off" list="assist-known-nodes" required></label>
                <datalist id="assist-known-nodes"><?php foreach($devices as $d): ?><option value="<?= $h($d['node_id']) ?>"><?= $h(($d['device_name']?:'未命名电脑').' / '.($d['username']??'未绑定账号')) ?></option><?php endforeach; ?></datalist>
                <label class="pa-field" style="flex:0 1 150px" for="assist-node-type">节点身份<select class="form-select" id="assist-node-type" name="node_type"><?php foreach($labels as $key=>$label): ?><option value="<?= $key ?>"><?= $label ?></option><?php endforeach; ?></select></label>
                <button class="btn btn-primary" type="submit">保存身份</button>
            </form>
        </section>
    </div>
    <section class="pa-card pa-clip" id="assist-devices"><div class="pa-card-head"><div><h2>设备与授权</h2><span class="pa-sub">身份由节点 ID 决定，账号仅记录登录及兑换归属。最近 200 台设备。</span></div><label class="assist-filter"><span class="visually-hidden">搜索设备</span><input class="form-control" id="assist-device-search" type="search" placeholder="搜索节点 ID、账号或电脑"></label></div>
        <?php if(!$devices): ?><div class="pa-empty"><b>还没有设备记录</b>用户登录工具并准备网络后，设备会显示在这里。员工节点也可提前在上方登记。</div><?php else: ?>
        <div class="pa-scroll"><table class="pa-table" id="assist-device-table"><thead><tr><th>ZeroTier ID / 网络</th><th>电脑 / 关联账号</th><th>节点身份</th><th>客户授权</th><th>到期 / 最近在线</th><th class="act">操作</th></tr></thead><tbody>
        <?php foreach($devices as $d): $staff=in_array($d['node_type'],['employee','admin'],true); ?>
        <tr><td><strong class="pa-mono"><?= $h($d['node_id']) ?></strong><span class="pa-sub pa-mono"><?= $h($d['network_id']) ?></span></td><td><?= $h($d['device_name']?:'未命名电脑') ?><span class="pa-sub"><?= $h($d['username']??'账号已移除') ?></span></td>
            <td><span class="pa-badge <?= $staff?'ok':'' ?>"><?= $h($labels[$d['node_type']]??$d['node_type']) ?></span></td>
            <td><?php if($staff): ?><span class="pa-badge ok">免激活码</span><?php elseif($d['access_type']==='customer'): ?><span class="pa-badge <?= $d['state']==='active'?'ok':($d['state']==='revoking'?'warn':'bad') ?>"><?= $h($states[$d['state']]??$d['state']) ?></span><?php else: ?><span class="pa-muted">未兑换客户激活码</span><?php endif; ?></td>
            <td class="nowrap"><?= $staff?'不受客户期限限制':$h($d['expires_at']?:'—') ?><span class="pa-sub"><?= $h($d['last_seen_at']?:'尚未上报') ?></span></td>
            <td class="act"><div class="pa-acts"><button class="btn btn-sm btn-outline js-edit-node" type="button" data-node="<?= $h($d['node_id']) ?>" data-type="<?= $h($d['node_type']) ?>">修改身份</button>
                <?php if(!$staff && $d['access_type']==='customer' && $d['state']!=='expired'): ?><form method="post" action="/admin/assist-access/post" data-confirm="停用该节点的客户授权？服务器将撤销其网络访问权限。"><?php $post('disable'); ?><input type="hidden" name="device_id" value="<?= (int)$d['id'] ?>"><button class="btn btn-sm btn-ghost-danger">停用</button></form><?php endif; ?>
                <?php if($d['access_type']!=='customer'||$d['state']==='expired'): ?><form method="post" action="/admin/assist-access/post" data-confirm="移除这条绑定记录？节点身份标记与原手动网络授权会保留。"><?php $post('unbind'); ?><input type="hidden" name="device_id" value="<?= (int)$d['id'] ?>"><button class="btn btn-sm btn-ghost-danger">解绑</button></form><?php endif; ?>
            </div></td></tr><?php endforeach; ?>
        </tbody></table></div><div class="pa-empty" id="assist-device-empty" hidden>没有匹配的设备</div><?php endif; ?>
    </section>
    <section class="pa-card pa-clip"><div class="pa-card-head"><h2>节点身份登记</h2><span class="pa-muted"><?= count($nodeTypes) ?> 条</span></div>
        <?php if(!$nodeTypes): ?><div class="pa-empty"><b>尚未设置节点身份</b>未标记节点默认为客户；已有手动授权仍可诊断修复，不会自动接管。</div><?php else: ?><div class="pa-scroll"><table class="pa-table"><thead><tr><th>ZeroTier 节点 ID</th><th>身份</th><th>更新时间</th><th class="act">操作</th></tr></thead><tbody><?php foreach($nodeTypes as $n): ?><tr><td class="pa-mono"><?= $h($n['node_id']) ?></td><td><span class="pa-badge <?= $n['node_type']==='customer'?'':'ok' ?>"><?= $h($labels[$n['node_type']]??$n['node_type']) ?></span></td><td class="pa-muted"><?= $h($n['updated_at']) ?></td><td class="act"><button class="btn btn-sm btn-outline js-edit-node" type="button" data-node="<?= $h($n['node_id']) ?>" data-type="<?= $h($n['node_type']) ?>">修改身份</button></td></tr><?php endforeach; ?></tbody></table></div><?php endif; ?>
    </section>
    <section class="pa-card pa-clip"><div class="pa-card-head"><h2>激活码记录</h2><span class="pa-muted">最近 100 条</span></div>
        <?php if(!$codes): ?><div class="pa-empty"><b>还没有激活码</b>在上方选择天数并生成第一张。</div><?php else: ?><div class="pa-scroll"><table class="pa-table"><thead><tr><th>编号 / 订单备注</th><th>期限</th><th>状态</th><th>激活码 / 兑换节点</th><th class="act">操作</th></tr></thead><tbody>
        <?php foreach($codes as $c): ?><tr><td><span class="pa-mono">#<?= (int)$c['id'] ?></span><span class="pa-sub"><?= $h($c['note']?:'无备注') ?></span></td><td class="nowrap"><?= (int)$c['duration_days'] ?> 天</td><td><span class="pa-badge <?= $c['state']==='unused'?'ok':($c['state']==='revoked'?'bad':'') ?>"><?= $h($states[$c['state']]??$c['state']) ?></span></td><td><?php if($c['code_plain']): ?><code class="pa-mono assist-code"><?= $h($c['code_plain']) ?></code><?php else: ?><span class="pa-muted"><?= $c['state']==='used'?'已兑换，明文已清除':'已作废' ?><?php if(!empty($c['redeemed_node'])): ?><span class="pa-sub pa-mono"><?= $h($c['redeemed_node']) ?></span><?php endif; ?></span><?php endif; ?></td>
            <td class="act"><div class="pa-acts"><?php if($c['code_plain']): ?><button class="btn btn-sm btn-outline js-assist-copy" type="button" data-copy="<?= $h($c['code_plain']) ?>">复制激活码</button><button class="btn btn-sm btn-outline js-assist-copy" type="button" data-copy="<?= $h('https://zero.kj1001.top/assist-activate#'.$c['code_plain']) ?>">复制激活链接</button><?php endif; ?>
                <?php if($c['state']==='unused'): ?><form method="post" action="/admin/assist-access/post" data-confirm="作废后该激活码将无法兑换，确定继续？"><?php $post('revoke-code'); ?><input type="hidden" name="code_id" value="<?= (int)$c['id'] ?>"><button class="btn btn-sm btn-ghost-danger">作废</button></form><?php endif; ?></div></td></tr><?php endforeach; ?>
        </tbody></table></div><?php endif; ?>
    </section>
    <details class="pa-card pa-card-body assist-settings" id="assist-settings"><summary>接入设置与到期任务</summary>
        <form method="post" action="/admin/assist-access/post" class="pa-form-row"><?php $post('settings'); ?>
            <label class="pa-field" for="assist-network">目标网络 ID<input class="form-control pa-mono" id="assist-network" name="network_id" minlength="16" maxlength="16" value="<?= $h($cfg['network_id']) ?>" required></label>
            <label class="pa-field" for="assist-host">锁主机 IP<input class="form-control" id="assist-host" name="lock_host" value="<?= $h($cfg['lock_host']) ?>" required></label>
            <label class="pa-field" style="flex:0 1 120px" for="assist-port">端口<input class="form-control" id="assist-port" type="number" name="lock_port" min="1" max="65535" value="<?= (int)$cfg['lock_port'] ?>" required></label><button class="btn btn-primary">保存设置</button>
        </form><p class="help-text" style="margin-top:12px">切换网络不会迁移已有激活码。节点 ID 为 10 位，网络 ID 为 16 位，请勿混用。</p>
        <div class="pa-note warn" style="margin-top:18px"><i class="bi bi-clock"></i><span>已接入现有定时任务。需要按分钟撤权时，请在宝塔新增每分钟访问下方地址的任务。含管理密钥，请勿发送给客户。</span></div>
        <div class="assist-inline" style="margin-top:12px"><input class="form-control pa-mono assist-copy" type="password" id="assist-cron-url" value="<?= $h($assistCronUrl) ?>" readonly aria-label="到期任务地址"><button class="btn btn-outline js-assist-copy" type="button" data-copy-target="assist-cron-url">复制任务地址</button></div>
    </details>
    <div class="help-text" role="status" id="assist-copy-status" aria-live="polite"></div>
</div>
<script>
(() => {
 const notice=document.getElementById('assist-copy-status');
 document.querySelectorAll('.js-assist-copy').forEach(button=>button.addEventListener('click',async()=>{
  const value=button.dataset.copyTarget?document.getElementById(button.dataset.copyTarget).value:button.dataset.copy;
  try{await navigator.clipboard.writeText(value);const old=button.textContent;button.textContent='已复制';notice.textContent='已复制到剪贴板';setTimeout(()=>button.textContent=old,1800);}
  catch(e){notice.textContent='浏览器不支持自动复制，请在下方文本框中选择并复制。';let box=document.getElementById('assist-copy-fallback');if(!box){box=document.createElement('textarea');box.id='assist-copy-fallback';box.className='form-control pa-mono';notice.appendChild(box);}box.value=value;box.focus();box.select();}
 }));
 document.querySelectorAll('form[data-confirm]').forEach(form=>form.addEventListener('submit',event=>{if(!confirm(form.dataset.confirm))event.preventDefault();}));
 document.querySelectorAll('.js-edit-node').forEach(button=>button.addEventListener('click',()=>{const input=document.getElementById('assist-node-id');input.value=button.dataset.node;document.getElementById('assist-node-type').value=button.dataset.type;input.scrollIntoView({behavior:'smooth',block:'center'});input.focus();}));
 document.getElementById('assist-open-settings').addEventListener('click',()=>document.getElementById('assist-settings').open=true);
 const search=document.getElementById('assist-device-search');search.addEventListener('input',()=>{const q=search.value.trim().toLowerCase();let shown=0;document.querySelectorAll('#assist-device-table tbody tr').forEach(row=>{row.hidden=!row.textContent.toLowerCase().includes(q);if(!row.hidden)shown++;});const empty=document.getElementById('assist-device-empty');if(empty)empty.hidden=shown>0;});
})();
</script>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
