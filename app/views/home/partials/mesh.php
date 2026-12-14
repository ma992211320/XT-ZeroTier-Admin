<?php
// 网络节点图：左边一组节点，中间是网络，右边一组节点，连线上光点流动。样式在 site.css 的 .mesh-*。
// 节点：[名称, 小字, 图标 SVG 路径, 色调(''|teal|violet|amber|more), 链接(可空)]；网络：[标题, 小字, 色调]。

$meshIcons = [
    'pc' => '<rect x="3" y="4" width="18" height="12" rx="2"></rect><path d="M8 20h8M12 16v4"></path>',
    'laptop' => '<rect x="4" y="5" width="16" height="11" rx="1.5"></rect><path d="M2 19h20"></path>',
    'phone' => '<rect x="7" y="2.5" width="10" height="19" rx="2.5"></rect><path d="M11 18h2"></path>',
    'printer' => '<path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path>',
    'db' => '<ellipse cx="12" cy="6" rx="8" ry="3"></ellipse><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"></path><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"></path>',
    'key' => '<circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path>',
    'globe' => '<circle cx="12" cy="12" r="9"></circle><path d="M3 12h18M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z"></path>',
    'lock' => '<rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 0 1 8 0v4"></path>',
    'tool' => '<path d="M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18l3 3 6.3-6.3a4 4 0 0 0 5.4-5.4l-2.6 2.6-2.4-.6-.6-2.4z"></path>',
];

$renderMesh = function (array $left, array $right, array $hub, $label, $caption = '') use ($meshIcons) {
    // 高度按节点多的一边算，两三个节点时不留大片空白
    $h = max(320, max(count($left), count($right)) * 112 + 16);
    $mid = $h / 2;
    $tops = function ($n) use ($h) {
        $gap = ($h - $n * 58) / ($n + 1);
        $out = [];
        for ($i = 0; $i < $n; $i++) {
            $out[] = (int) round($gap * ($i + 1) + 58 * $i);
        }
        return $out;
    };
    $ico = function ($key) use ($meshIcons) {
        return '<span class="mk"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' . ($meshIcons[$key] ?? $key) . '</svg></span>';
    };
    $lt = $tops(count($left));
    $rt = $tops(count($right));
    $hubTone = isset($hub[2]) && $hub[2] !== '' ? ' ' . $hub[2] : '';

    $svg = '<svg class="mesh-lines" viewBox="0 0 580 ' . $h . '" aria-hidden="true">';
    foreach ($lt as $i => $top) {
        $y = $top + 29;
        $ey = round($mid + ($y - $mid) * 0.12);
        $d = "M172 {$y}C225 {$y} 215 {$ey} 250 {$ey}";
        $svg .= '<path class="ln" d="' . $d . '"></path><path class="fl' . ($i % 2 ? ' r' : '') . '" d="' . $d . '"></path>';
    }
    foreach ($rt as $i => $top) {
        $y = $top + 29;
        $ey = round($mid + ($y - $mid) * 0.12);
        $d = "M330 {$ey}C365 {$ey} 360 {$y} 408 {$y}";
        $more = ($right[$i][3] ?? '') === 'more';
        $svg .= '<path class="ln' . ($more ? ' dash' : '') . '" d="' . $d . '"></path>';
        if (!$more) {
            $svg .= '<path class="fl' . ($i % 2 ? '' : ' r') . '" d="' . $d . '"></path>';
        }
    }
    $svg .= '</svg>';

    $node = function ($n, $side, $top) use ($ico) {
        $tone = isset($n[3]) && $n[3] !== '' ? ' ' . $n[3] : '';
        $inner = $ico($n[2]) . '<span><b>' . htmlspecialchars($n[0]) . (!empty($n[4]) ? ' →' : '') . '</b><small>' . htmlspecialchars($n[1]) . '</small></span>';
        if (!empty($n[4])) {
            return '<a class="mesh-node ' . $side . $tone . '" href="' . htmlspecialchars($n[4]) . '" style="top: ' . $top . 'px">' . $inner . '</a>';
        }
        return '<div class="mesh-node ' . $side . $tone . '" style="top: ' . $top . 'px">' . $inner . '</div>';
    };

    $html = '<div class="hero-mesh' . $hubTone . '"><div class="mesh" style="--mesh-h: ' . $h . 'px" role="img" aria-label="' . htmlspecialchars($label) . '">' . $svg;
    foreach ($left as $i => $n) {
        $html .= $node($n, 'l', $lt[$i]);
    }
    $html .= '<div class="mesh-hub"><svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">' . $meshIcons['globe'] . '</svg><b>' . htmlspecialchars($hub[0]) . '</b><span>' . htmlspecialchars($hub[1]) . '</span></div>';
    foreach ($right as $i => $n) {
        $html .= $node($n, 'r', $rt[$i]);
    }
    $html .= '</div>';
    if ($caption !== '') {
        $html .= '<p class="mesh-cap">' . htmlspecialchars($caption) . '</p>';
    }
    return $html . '</div>';
};

// 三个工具各自的节点图，产品介绍页和使用说明页顶部共用
$productMesh = function ($kind) use ($renderMesh) {
    if ($kind === 'printer') {
        return $renderMesh(
            [['家里电脑', 'Windows · 使用端', 'pc', ''], ['出差笔记本', 'Windows / Mac', 'laptop', ''], ['工地电脑', '手机热点也行', 'laptop', '']],
            [['打印机电脑', '共享端 · 保持开机', 'pc', 'teal'], ['打印机', 'USB 接在共享端', 'printer', 'teal']],
            ['ZeroTier', '私有网络', 'teal'],
            '原理：在家、出差、工地的电脑和办公室接打印机的电脑加入同一张 ZeroTier 私有网络，打印数据经私有网络送到办公室打印机',
            'Word、WPS、PDF、CAD 里点打印 → 办公室马上出纸'
        );
    }
    if ($kind === 'projects') {
        return $renderMesh(
            [['公司电脑', '用户端', 'pc', ''], ['家里电脑', '用户端', 'pc', ''], ['工地笔记本', '用户端', 'laptop', '']],
            [['储存端专机', '项目库 · 共享 · 权限', 'db', 'violet'], ['网页控制台', '不在专机旁也能批', 'globe', '']],
            ['ZeroTier', '私有网络', 'violet'],
            '原理：各地成员电脑上的用户端和储存端专机加入同一张 ZeroTier 私有网络，资料集中在专机上，人不在专机旁也能在网页上批准成员',
            '用户端免费不限人数 · 同一路由器下自动走局域网直连'
        );
    }
    if ($kind === 'lock') {
        return $renderMesh(
            [['你的电脑', 'XT网络锁助手', 'pc', ''], ['品茗软件', '计价、算量等', 'laptop', '']],
            [['锁主机', '平台提供', 'pc', 'violet'], ['品茗加密锁', '插在锁主机上', 'lock', 'violet']],
            ['品茗网络锁', 'ZeroTier', 'violet'],
            '原理：你的电脑加入平台的品茗网络锁网络并开通使用权后，品茗软件通过这张网连到锁主机上的加密锁',
            '登录 → 开通使用权 → 自动改锁主机 → 打开品茗软件'
        );
    }
    return $renderMesh(
        [['技术支持电脑', '协助端 · 一键体检', 'tool', ''], ['用锁的电脑', '打开品茗软件', 'pc', '']],
        [['锁主机', 'Agent · TCP 7810', 'pc', 'amber'], ['加密锁', '插在锁主机上', 'key', 'amber']],
        ['品茗网络', 'ZeroTier', 'amber'],
        '原理：协助端、用锁的电脑和插加密锁的锁主机在同一张品茗 ZeroTier 网络里，远程用锁并检测每一环',
        '检测：服务 · 网卡 · 授权 · 到锁主机的连通'
    );
};
