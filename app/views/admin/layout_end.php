        </div>
    </div>
</div>
<?php echo $adminBodyEnd ?? ''; ?>
<script>
(function () {
    var sidebar = document.getElementById('adminSidebar');
    var overlay = document.getElementById('adminOverlay');
    var menuToggle = document.getElementById('adminMenuToggle');
    var themeToggle = document.getElementById('adminThemeToggle');
    var body = document.body;

    function closeSidebar() {
        if (sidebar) sidebar.classList.remove('open');
        if (overlay) overlay.classList.remove('show');
    }

    if (menuToggle && sidebar && overlay) {
        menuToggle.addEventListener('click', function () {
            sidebar.classList.toggle('open');
            overlay.classList.toggle('show');
        });
        overlay.addEventListener('click', closeSidebar);
    }

    var account = document.getElementById('adminAccountMenu');
    var accountToggle = document.getElementById('adminUserToggle');
    var accountPanel = document.getElementById('adminUserMenu');
    if (account && accountToggle && accountPanel) {
        function setAccountOpen(open, restoreFocus) {
            accountPanel.hidden = !open;
            accountToggle.setAttribute('aria-expanded', open ? 'true' : 'false');
            if (restoreFocus) accountToggle.focus();
        }
        function accountItems() { return Array.prototype.slice.call(accountPanel.querySelectorAll('[role="menuitem"]')); }
        accountToggle.addEventListener('click', function () { setAccountOpen(accountPanel.hidden, false); });
        accountToggle.addEventListener('keydown', function (e) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault(); e.stopPropagation(); setAccountOpen(true, false);
                var items = accountItems(); if (items.length) items[e.key === 'ArrowDown' ? 0 : items.length - 1].focus();
            }
        });
        account.addEventListener('keydown', function (e) {
            if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setAccountOpen(false, true); return; }
            if (!accountPanel.hidden && (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End')) {
                e.preventDefault(); var items = accountItems(); var index = items.indexOf(document.activeElement);
                var next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : (index + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
                if (items[next]) items[next].focus();
            }
        });
        document.addEventListener('click', function (e) { if (!account.contains(e.target)) setAccountOpen(false, false); });
        account.addEventListener('focusout', function () { setTimeout(function () { if (!account.contains(document.activeElement)) setAccountOpen(false, false); }, 0); });
    }

    var savedTheme = localStorage.getItem('admin-theme') || 'light';
    body.setAttribute('data-theme', savedTheme);

    function updateThemeIcon(theme) {
        if (!themeToggle) return;
        themeToggle.innerHTML = theme === 'dark'
            ? '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>'
            : '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>';
    }

    updateThemeIcon(savedTheme);

    if (themeToggle) {
        themeToggle.addEventListener('click', function () {
            var nextTheme = body.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
            body.setAttribute('data-theme', nextTheme);
            localStorage.setItem('admin-theme', nextTheme);
            updateThemeIcon(nextTheme);
        });
    }
})();
</script>
<?php echo $adminExtraScripts ?? ''; ?>
</body>
</html>
