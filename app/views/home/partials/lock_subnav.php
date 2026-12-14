<?php
$lockNav = [
    'lock' => ['/lock', '介绍'],
    'lock-guide' => ['/lock-guide', '使用说明'],
    'download' => ['/download#lock', '下载'],
];
$lockHere = isset($homePage) ? (string) $homePage : '';
?>
<div class="subnav-bar">
    <nav class="subnav" aria-label="XT网络锁助手">
        <?php foreach ($lockNav as $key => $item): ?>
        <a href="<?php echo $item[0]; ?>"<?php echo $lockHere === $key ? ' class="on"' : ''; ?>><?php echo $item[1]; ?></a>
        <?php endforeach; ?>
    </nav>
</div>
