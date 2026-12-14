<?php
use App\Services\BoxAppService;
$adminTitle = 'XT盒子';
$adminPageHeading = 'XT盒子';
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$h = function ($v) { return htmlspecialchars((string) $v); };
$ver = function ($pkg) use ($h) { return $pkg ? $h(preg_match('/^cs/i', $pkg['version']) ? $pkg['version'] : 'v' . $pkg['version']) : '<span class="pa-muted">—</span>'; };
$form = $editing ?: ($isNew ? ['id' => 0, 'app_key' => '', 'name' => '', 'summary' => '', 'icon' => '', 'os_note' => '', 'category' => 'client', 'file_kind' => 'setup', 'file_prefix' => '', 'beta_prefix' => '',
    'access' => 'public', 'reg_key' => '', 'reg_name' => '', 'exe_name' => '', 'beta_reg_key' => '', 'beta_exe_name' => '', 'install_args' => '', 'uninstall_args' => '', 'sso' => 0, 'sort_order' => 100, 'is_active' => 1] : null);
?>
<div class="pa-stack">
    <div class="pa-head">
        <div>
            <h1>XT盒子</h1>
            <p>盒子里列出的软件。版本号看 downloads/ 里安装包的文件名，发新版照旧传安装包即可；这里只管名称、门槛和本机怎么识别、打开、卸载。</p>
        </div>
        <div><a class="btn btn-primary" href="/admin/box-apps?new=1">添加软件</a></div>
    </div>

    <div class="pa-note">
        <i class="bi bi-box-seam"></i>
        <span>XT盒子本身：<?php echo $box ? '最新 ' . $ver($box) . '，下载中心已列出' : '还没有发布安装包（文件名 XT盒子-Setup-版本.exe）'; ?>。门槛只在盒子和接口里生效：免登录的谁都能装；「登录后」要登录盒子；「储存端使用权」要买了且没过期；管理员不受限。</span>
    </div>

    <?php if ($form): ?>
    <section class="pa-card pa-card-body" id="boxForm">
        <h2 class="admin-card-title"><?php echo $form['id'] ? '编辑 ' . $h($form['name']) : '添加软件'; ?></h2>
        <form action="/admin/box-apps/save" method="post" enctype="multipart/form-data" class="box-form">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <input type="hidden" name="id" value="<?php echo (int) $form['id']; ?>">
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 200px">名称<input class="form-control" name="name" maxlength="60" required value="<?php echo $h($form['name']); ?>"></label>
                <label class="pa-field" style="flex:0 1 180px">标识（英文，别改已用的）<input class="form-control pa-mono" name="app_key" maxlength="32" required pattern="[a-z][a-z0-9_\-]{1,31}" value="<?php echo $h($form['app_key']); ?>"></label>
                <label class="pa-field" style="flex:0 1 110px">排序<input class="form-control" type="number" name="sort_order" value="<?php echo (int) $form['sort_order']; ?>"></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:2 1 320px">一句话说明<input class="form-control" name="summary" maxlength="200" value="<?php echo $h($form['summary']); ?>"></label>
                <label class="pa-field" style="flex:1 1 180px">系统要求（选填）<input class="form-control" name="os_note" maxlength="60" placeholder="例如 仅 Win10/11 64 位" value="<?php echo $h($form['os_note']); ?>"></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 200px">软件中心分类<select class="form-select" name="category"><?php foreach (BoxAppService::CATEGORIES as $k => $v): ?><option value="<?php echo $k; ?>"<?php echo ($form['category'] ?? 'client') === $k ? ' selected' : ''; ?>><?php echo $h($v); ?></option><?php endforeach; ?></select></label>
                <label class="pa-field" style="flex:1 1 220px">下载门槛<select class="form-select" name="access"><?php foreach (BoxAppService::ACCESS as $k => $v): ?><option value="<?php echo $k; ?>"<?php echo $form['access'] === $k ? ' selected' : ''; ?>><?php echo $h($v); ?></option><?php endforeach; ?></select></label>
                <label class="pa-field" style="flex:1 1 260px">安装包形态<select class="form-select" name="file_kind"><?php foreach (BoxAppService::KINDS as $k => $v): ?><option value="<?php echo $k; ?>"<?php echo $form['file_kind'] === $k ? ' selected' : ''; ?>><?php echo $h($v); ?></option><?php endforeach; ?></select></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 220px">正式版文件名前缀<input class="form-control pa-mono" name="file_prefix" maxlength="100" required placeholder="XT组网助手-" value="<?php echo $h($form['file_prefix']); ?>"></label>
                <label class="pa-field" style="flex:1 1 220px">测试版文件名前缀（选填）<input class="form-control pa-mono" name="beta_prefix" maxlength="100" placeholder="测试版-XT组网助手-" value="<?php echo $h($form['beta_prefix']); ?>"></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 260px">卸载注册表项名（Inno 是 {AppId}_is1）<input class="form-control pa-mono" name="reg_key" maxlength="100" value="<?php echo $h($form['reg_key']); ?>"></label>
                <label class="pa-field" style="flex:1 1 200px">或按显示名称开头识别<input class="form-control" name="reg_name" maxlength="100" placeholder="ZeroTier One" value="<?php echo $h($form['reg_name']); ?>"></label>
                <label class="pa-field" style="flex:1 1 220px">打开的程序<input class="form-control pa-mono" name="exe_name" maxlength="255" placeholder="安装目录里的 exe，或 %ProgramFiles%\..." value="<?php echo $h($form['exe_name']); ?>"></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 260px">测试版注册表项名（与正式版不同时填）<input class="form-control pa-mono" name="beta_reg_key" maxlength="100" value="<?php echo $h($form['beta_reg_key']); ?>"></label>
                <label class="pa-field" style="flex:1 1 220px">测试版程序名（与正式版不同时填）<input class="form-control pa-mono" name="beta_exe_name" maxlength="255" value="<?php echo $h($form['beta_exe_name']); ?>"></label>
            </div>
            <div class="pa-form-row">
                <label class="pa-field" style="flex:1 1 260px">静默安装参数（空=默认）<input class="form-control pa-mono" name="install_args" maxlength="200" placeholder="<?php echo $h(BoxAppService::SETUP_ARGS); ?>" value="<?php echo $h($form['install_args']); ?>"></label>
                <label class="pa-field" style="flex:1 1 260px">静默卸载参数（空=默认）<input class="form-control pa-mono" name="uninstall_args" maxlength="200" placeholder="/VERYSILENT /SUPPRESSMSGBOXES /NORESTART" value="<?php echo $h($form['uninstall_args']); ?>"></label>
            </div>
            <div class="pa-form-row" style="align-items:center">
                <label class="pa-field" style="flex:1 1 260px">图标（PNG/JPG/WebP，正方形，≤300KB）<input class="form-control" type="file" name="icon_file" accept="image/png,image/jpeg,image/webp"></label>
                <?php if ($form['icon'] !== ''): ?><img src="<?php echo $h($form['icon']); ?>" alt="" width="48" height="48" style="border-radius:12px"><input type="hidden" name="icon" value="<?php echo $h($form['icon']); ?>"><?php endif; ?>
            </div>
            <div class="pa-form-row">
                <label class="box-check"><input type="checkbox" name="sso" value="1"<?php echo $form['sso'] ? ' checked' : ''; ?>> 支持用盒子账号自动登录（软件本身要支持）</label>
                <label class="box-check"><input type="checkbox" name="is_active" value="1"<?php echo $form['is_active'] ? ' checked' : ''; ?>> 在盒子里显示</label>
            </div>
            <div class="pa-form-row">
                <button type="submit" class="btn btn-primary">保存</button>
                <a class="btn btn-outline" href="/admin/box-apps">取消</a>
            </div>
        </form>
        <?php if ($form['id']): ?>
        <form action="/admin/box-apps/delete" method="post" style="margin-top:12px" onsubmit="return confirm('从盒子里删除这个软件？已安装的电脑不受影响。');">
            <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
            <input type="hidden" name="id" value="<?php echo (int) $form['id']; ?>">
            <button type="submit" class="btn btn-sm btn-outline" style="color:var(--danger,#c0392b)">从盒子删除</button>
        </form>
        <?php endif; ?>
    </section>
    <?php endif; ?>

    <section class="pa-card pa-clip">
        <?php if (!$apps): ?>
            <div class="pa-empty"><b>还没有软件</b>点右上角「添加软件」。</div>
        <?php else: ?>
        <div class="pa-scroll">
            <table class="pa-table">
                <thead><tr><th></th><th>软件</th><th>分类</th><th>下载门槛</th><th>正式版</th><th>测试版</th><th>自动登录</th><th>状态</th><th class="act">操作</th></tr></thead>
                <tbody>
                <?php foreach ($apps as $a): $l = $latest[$a['app_key']]; ?>
                    <tr>
                        <td style="width:44px"><?php if ($a['icon'] !== ''): ?><img src="<?php echo $h($a['icon']); ?>" alt="" width="32" height="32" style="border-radius:8px;display:block"><?php endif; ?></td>
                        <td><b><?php echo $h($a['name']); ?></b><div class="pa-muted pa-mono" style="font-size:12px"><?php echo $h($a['app_key']); ?> · <?php echo $h($a['file_prefix']); ?></div></td>
                        <td><?php echo $h(BoxAppService::CATEGORIES[$a['category'] ?? ''] ?? '—'); ?></td>
                        <td><?php echo $h(BoxAppService::ACCESS[$a['access']] ?? $a['access']); ?></td>
                        <td><?php echo $ver($l['stable']); ?></td>
                        <td><?php echo $a['beta_prefix'] !== '' ? $ver($l['beta']) : '<span class="pa-muted">不提供</span>'; ?></td>
                        <td><?php echo $a['sso'] ? '支持' : '<span class="pa-muted">—</span>'; ?></td>
                        <td><?php echo $a['is_active'] ? '显示' : '<span class="pa-muted">隐藏</span>'; ?></td>
                        <td class="act"><a class="btn btn-sm btn-outline" href="/admin/box-apps?edit=<?php echo (int) $a['id']; ?>#boxForm">编辑</a></td>
                    </tr>
                <?php endforeach; ?>
                </tbody>
            </table>
        </div>
        <?php endif; ?>
    </section>
</div>
<style>
.box-form .pa-form-row { margin-bottom: 12px; }
.box-check { display: inline-flex; gap: 8px; align-items: center; margin-right: 24px; font-size: 14px; }
</style>
<?php include APP_DIR . '/modules/admin/views/admin/layout_end.php'; ?>
