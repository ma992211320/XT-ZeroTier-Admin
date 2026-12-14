<?php
// 产品页首屏右侧的软件界面示意图（没有真实截图时用）。样式在 guide_style.php 的 .mk-*。
include_once APP_DIR . '/modules/site/views/home/partials/guide_style.php';

$heroMockIco = function ($paths, $bg) {
    return '<span class="mk-logo" style="background: ' . $bg . '"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' . $paths . '</svg></span>';
};

$heroMock = function ($kind) use ($heroMockIco) {
    $printer = '<path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path>';
    ob_start();
    if ($kind === 'printer'): ?>
<div class="hero-mock" role="img" aria-label="XT远程打印界面示意：已添加的远程打印机和打印记录">
<div class="mk" aria-hidden="true">
    <div class="mk-bar"><span class="t">XT远程打印</span><span class="wc">— ▢ ✕</span></div>
    <div class="mk-app">
        <aside class="mk-side">
            <div class="mk-brand"><?php echo $heroMockIco($printer, '#0F766E'); ?><div>XT远程打印<small>Windows / Mac</small></div></div>
            <div class="mk-nav"><span class="on">远程打印机</span><span>共享本机打印机</span><span>打印记录</span></div>
            <div class="mk-foot">
                <div class="mk-kv"><span>本机</span><b>ZHANGSAN-NB</b></div>
                <div class="mk-kv"><span>ZeroTier</span><b class="mono">10.147.20.35</b></div>
                <div class="mk-kv"><span>后台服务</span><b style="color: var(--mok)">运行中</b></div>
            </div>
        </aside>
        <div class="mk-main">
            <div class="mk-card">
                <h4>已添加的远程打印机</h4>
                <div class="mk-remote"><span class="ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><?php echo $printer; ?></svg></span><div class="body"><b>HP LaserJet Pro M404（OFFICE-PC）</b><span class="mk-pill ok">在线</span><div class="sub">经 ZeroTier，延迟 38 毫秒</div></div><span class="mk-btn ghost sm">打印测试页</span></div>
            </div>
            <div class="mk-card">
                <h4>打印记录</h4>
                <table class="mk-tbl"><tbody>
                    <tr><td class="mono">14:02</td><td>施工合同-终版.docx</td><td><span class="mk-pill ok" style="margin: 0">成功</span></td></tr>
                    <tr><td class="mono">13:47</td><td>1#楼结构图.pdf</td><td><span class="mk-pill ok" style="margin: 0">成功</span></td></tr>
                    <tr><td class="mono" style="border: 0">11:20</td><td style="border: 0">总平面图.dwg</td><td style="border: 0"><span class="mk-pill ok" style="margin: 0">成功</span></td></tr>
                </tbody></table>
            </div>
        </div>
    </div>
</div>
</div>
    <?php elseif ($kind === 'projects'): ?>
<div class="hero-mock" role="img" aria-label="XT项目管理用户端界面示意：共享、项目分类和文件列表">
<div class="mk" aria-hidden="true">
    <div class="mk-bar"><span class="t">XT项目管理 · 用户端　<span style="color: var(--mok)">● 公司项目库</span></span><span style="color: var(--mtext)">张三</span><span class="wc">— ▢ ✕</span></div>
    <div class="mk-app">
        <aside class="mk-side">
            <div class="mk-nav"><span class="mk-hint">共享</span><span class="on">2026 在建项目</span><span>老资料盘</span></div>
            <div class="mk-foot"><span class="mk-link">我的网盘</span><span class="mk-link">我的任务</span><span class="mk-link">回收站</span></div>
        </aside>
        <div class="mk-main">
            <div class="mk-row"><b style="flex: 1">滨江花园 / 图纸</b><span class="mk-btn sm">新建</span></div>
            <div class="mk-row"><span class="mk-btn sm">上传 ▾</span><span class="mk-btn ghost sm">下载所选</span><span class="mk-btn ghost sm">打包下载</span></div>
            <div class="mk-card" style="padding: 6px 8px">
                <table class="mk-tbl">
                    <thead><tr><th></th><th>名称</th><th class="hide-sm">修改时间</th><th>大小</th></tr></thead>
                    <tbody>
                        <tr><td><span class="mk-box on"></span></td><td>总平面图.dwg</td><td class="hide-sm">2026-10-20</td><td>8.2 MB</td></tr>
                        <tr><td><span class="mk-box"></span></td><td>1#楼结构图.pdf</td><td class="hide-sm">2026-10-18</td><td>23 MB</td></tr>
                        <tr><td><span class="mk-box"></span></td><td>施工照片</td><td class="hide-sm">2026-10-16</td><td>—</td></tr>
                        <tr><td style="border: 0"><span class="mk-box"></span></td><td style="border: 0">变更单-2026-10.xlsx</td><td class="hide-sm" style="border: 0">2026-10-12</td><td style="border: 0">96 KB</td></tr>
                    </tbody>
                </table>
            </div>
        </div>
    </div>
</div>
</div>
    <?php elseif ($kind === 'repair'): ?>
<div class="hero-mock" role="img" aria-label="远程协助诊断界面示意：概览页逐项列出检测结果">
<div class="mk" aria-hidden="true">
    <div class="mk-bar"><span class="t">XT远程修复助手</span><span class="wc">— ▢ ✕</span></div>
    <div class="mk-app">
        <aside class="mk-side">
            <div class="mk-brand"><?php echo $heroMockIco('<circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path>', '#B7791F'); ?><div>远程协助诊断<small>品茗网络锁</small></div></div>
            <div class="mk-nav"><span class="on">概览</span><span>ZeroTier</span><span>检测日志</span><span>授权明细</span><span>网络锁设置</span></div>
        </aside>
        <div class="mk-main">
            <div class="mk-row"><b style="flex: 1">概览</b><span class="mk-btn ghost sm">复制报告</span><span class="mk-btn sm">开始检测</span></div>
            <div class="mk-card" style="gap: 0; padding: 4px 10px">
                <table class="mk-tbl"><tbody>
                    <tr><td><b>ZeroTier 网络</b><div class="mk-hint">已授权 · 10.147.17.23</div></td><td style="text-align: right"><span class="mk-pill ok">正常</span></td></tr>
                    <tr><td><b>网卡网络类别</b><div class="mk-hint">公用，入站会被拦</div></td><td style="text-align: right"><span class="mk-pill warn">一键改专用</span></td></tr>
                    <tr><td><b>远程读锁</b><div class="mk-hint">读到 1 把锁</div></td><td style="text-align: right"><span class="mk-pill ok">正常</span></td></tr>
                    <tr><td style="border: 0"><b>本机网络锁设置</b><div class="mk-hint">jencli.ini 正常</div></td><td style="text-align: right; border: 0"><span class="mk-pill ok">正常</span></td></tr>
                </tbody></table>
            </div>
        </div>
    </div>
</div>
</div>
    <?php else: ?>
<div class="hero-mock" role="img" aria-label="网页控制台界面示意：网络成员列表，在线状态和授权">
<div class="mk mk-web" aria-hidden="true">
    <div class="mk-bar"><span class="wc">●●●</span><span class="url">本站 / 用户中心 / 我的网络 / 公司网络</span></div>
    <div class="mk-main">
        <div class="mk-card">
            <div class="mk-row" style="justify-content: space-between"><h4>公司网络 <span class="mk-pill ok">正常</span></h4><span class="mk-hint">授权席位 4 / 10 台</span></div>
            <div class="mk-row"><span class="mk-hint">网络 ID</span><b class="mono">8bd5124fd6a3c7e1</b><span class="mk-btn ghost sm">复制 ID</span></div>
        </div>
        <div class="mk-card" style="padding: 0; gap: 0; overflow: hidden">
            <table class="mk-tbl">
                <thead><tr><th>名称</th><th>成员 ID</th><th>授权</th><th class="hide-sm">IP</th><th>状态</th></tr></thead>
                <tbody>
                    <tr><td>办公室打印机电脑</td><td class="mono">5d21e08b6c</td><td><span class="mk-sw on"></span></td><td class="hide-sm mono">10.147.20.11</td><td><span class="mk-pill ok" style="margin: 0">● 在线</span></td></tr>
                    <tr><td>项目库专机</td><td class="mono">9a3e44c1d0</td><td><span class="mk-sw on"></span></td><td class="hide-sm mono">10.147.20.5</td><td><span class="mk-pill ok" style="margin: 0">● 在线</span></td></tr>
                    <tr><td>张三笔记本</td><td class="mono">a07d2b9c41</td><td><span class="mk-sw on"></span></td><td class="hide-sm mono">10.147.20.35</td><td><span class="mk-pill ok" style="margin: 0">● 在线</span></td></tr>
                    <tr class="warn"><td>未命名设备</td><td class="mono">3f9c1e7a52</td><td><span class="mk-sw"></span></td><td class="hide-sm">—</td><td><span class="mk-pill warn" style="margin: 0">待授权</span></td></tr>
                </tbody>
            </table>
        </div>
    </div>
</div>
</div>
    <?php endif;
    return ob_get_clean();
};
