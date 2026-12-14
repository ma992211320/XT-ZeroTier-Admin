<?php
$activePage = $activePage ?? '';
$userRole = $userRole ?? ($_SESSION['user']['role'] ?? 'user');
$navPendingStoraged = (int) ($navPendingStoraged ?? 0);
// 手机底部五个标签；「我的」收纳其余页面
$tabMine = ['profile', 'recharge-code', 'orders', 'storaged-members', 'storaged-license', 'cloud-files', 'node-management', 'node-pricing'];
$tabs = [
    ['概览', '/user/dashboard', 'bi-grid-1x2', ['dashboard'], 0],
    ['网络', '/user/networks', 'bi-diagram-3', ['networks', 'routers', 'mesh-devices', 'exit-subscription'], 0],
];
if ($userRole === 'subadmin') {
    $tabs[] = ['团队', '/user/team', 'bi-people', ['team'], 0];
}
$tabs[] = ['商城', '/user/platform-mall', 'bi-bag', ['platform-mall'], 0];
$tabs[] = ['我的', '/user/profile', 'bi-person', $tabMine, $navPendingStoraged];
?>
        </main>
    </div>
</div>
<nav class="u-tabbar" aria-label="底部导航">
    <?php foreach ($tabs as $tab): $on = in_array($activePage, $tab[3], true); ?>
    <a href="<?php echo $tab[1]; ?>" class="<?php echo $on ? 'is-on' : ''; ?>"<?php echo $on ? ' aria-current="page"' : ''; ?>>
        <i class="bi <?php echo $tab[2]; ?>" aria-hidden="true"></i><?php echo $tab[0]; ?>
        <?php if ((int) $tab[4] > 0): ?><span class="u-count"><?php echo (int) $tab[4]; ?></span><?php endif; ?>
    </a>
    <?php endforeach; ?>
</nav>
<script>
(function () {
    var side = document.getElementById('userSidebar');
    var overlay = document.getElementById('userOverlay');
    var toggle = document.getElementById('userMenuToggle');
    function close() {
        side.classList.remove('open');
        overlay.classList.remove('show');
        if (toggle) toggle.setAttribute('aria-expanded', 'false');
    }
    if (toggle && side && overlay) {
        toggle.addEventListener('click', function () {
            var open = !side.classList.contains('open');
            side.classList.toggle('open', open);
            overlay.classList.toggle('show', open);
            toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
        });
        overlay.addEventListener('click', close);
        document.addEventListener('keydown', function (e) { if (e.key === 'Escape') close(); });
    }
    // 复制按钮：data-copy="#输入框ID" 或 data-copy-text="文字"
    document.addEventListener('click', function (e) {
        var btn = e.target.closest('[data-copy],[data-copy-text]');
        if (!btn) return;
        var text = btn.getAttribute('data-copy-text');
        if (text === null) {
            var el = document.querySelector(btn.getAttribute('data-copy'));
            text = el ? (el.value || el.textContent) : '';
        }
        if (!text) return;
        var done = function () {
            var old = btn.getAttribute('data-label') || btn.textContent;
            btn.setAttribute('data-label', old);
            btn.textContent = '已复制';
            setTimeout(function () { btn.textContent = old; }, 1500);
        };
        if (navigator.clipboard && window.isSecureContext) {
            navigator.clipboard.writeText(text).then(done);
        } else {
            var ta = document.createElement('textarea');
            ta.value = text; document.body.appendChild(ta); ta.select();
            try { document.execCommand('copy'); done(); } catch (err) {}
            document.body.removeChild(ta);
        }
    });
})();
</script>
<?php echo $userExtraScripts ?? ''; ?>
</body>
</html>
