<?php
$printerNav = [
    'printer' => ['/printer', '介绍'],
    'printer-guide' => ['/printer-guide', '使用说明'],
    'download' => ['/download#printer', '下载'],
];
$printerHere = isset($homePage) ? (string) $homePage : '';
?>
<div class="subnav-bar">
    <nav class="subnav" aria-label="XT远程打印">
        <?php foreach ($printerNav as $key => $item): ?>
        <a href="<?php echo $item[0]; ?>"<?php echo $printerHere === $key ? ' class="on"' : ''; ?>><?php echo $item[1]; ?></a>
        <?php endforeach; ?>
    </nav>
</div>
