    </main>
    <footer class="site-footer">
        <div class="inner">
            <div class="footer-cols">
                <div>
                    <span class="name">ZeroTier 管理平台</span>
                    <span class="about">一张 ZeroTier 私有网络，把打印机、项目资料、网络锁和各地的电脑连在一起。万物互联，全球互联。</span>
                </div>
                <nav aria-label="产品">
                    <span class="title">产品</span>
                    <a href="/console">网页控制台</a>
                    <a href="/printer">XT远程打印</a>
                    <a href="/projects">XT项目管理</a>
                    <a href="/lock">XT网络锁助手</a>
                    <a href="/repair">XT远程修复助手</a>
                    <a href="/#pricing">价格</a>
                </nav>
                <nav aria-label="使用说明">
                    <span class="title">使用说明</span>
                    <a href="/console-guide">网页控制台</a>
                    <a href="/printer-guide">XT远程打印</a>
                    <a href="/projects-guide">XT项目管理</a>
                    <a href="/lock-guide">XT网络锁助手</a>
                    <a href="/repair-guide">远程协助诊断</a>
                </nav>
                <nav aria-label="帮助">
                    <span class="title">帮助</span>
                    <a href="/download">下载中心</a>
                    <a href="/projects-faq">常见问题</a>
                    <a href="/projects-changelog">版本更新说明</a>
                    <a href="/download#zerotier">ZeroTier 客户端（国内镜像）</a>
                </nav>
                <nav aria-label="账户">
                    <span class="title">账户</span>
                    <?php if (!empty($homeLoggedIn)): ?>
                    <a href="<?php echo htmlspecialchars($homeAccountHref); ?>"><?php echo htmlspecialchars($homeAccountName); ?> · 用户中心</a>
                    <a href="/logout">退出登录</a>
                    <?php else: ?>
                    <a href="/login">登录</a>
                    <a href="/register">免费注册</a>
                    <?php endif; ?>
                </nav>
            </div>
            <div class="footer-bottom">
                <span>&copy; <?php echo date('Y'); ?> ZeroTier 管理平台 · 基于 ZeroTier 虚拟网络</span>
            </div>
        </div>
    </footer>
    <script>
    // 皮肤切换：记住选择，按钮显示当前状态
    (function () {
        var root = document.documentElement;
        var media = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : null;
        function current() {
            var t = root.getAttribute('data-theme');
            if (t === 'light' || t === 'dark') { return t; }
            return media && media.matches ? 'light' : 'dark';
        }
        function paint() {
            var t = current();
            document.querySelectorAll('[data-theme-set]').forEach(function (b) {
                b.setAttribute('aria-pressed', b.getAttribute('data-theme-set') === t ? 'true' : 'false');
            });
        }
        document.querySelectorAll('[data-theme-set]').forEach(function (b) {
            b.addEventListener('click', function () {
                var t = b.getAttribute('data-theme-set');
                root.setAttribute('data-theme', t);
                try { localStorage.setItem('zt-theme', t); } catch (e) {}
                paint();
            });
        });
        if (media && media.addEventListener) { media.addEventListener('change', paint); }
        paint();
    })();
    </script>
</body>
</html>
