<?php
$projectsNav = [
    'projects' => ['/projects', '介绍'],
    'projects-guide' => ['/projects-guide', '使用说明'],
    'download' => ['/download', '下载'],
    'projects-faq' => ['/projects-faq', '常见问题'],
    'projects-changelog' => ['/projects-changelog', '更新说明'],
];
$projectsHere = isset($homePage) ? (string) $homePage : '';
?>
<div class="subnav-bar">
    <nav class="subnav" aria-label="XT项目管理">
        <?php foreach ($projectsNav as $key => $item): ?>
        <a href="<?php echo $item[0]; ?>"<?php echo $projectsHere === $key ? ' class="on"' : ''; ?>><?php echo $item[1]; ?></a>
        <?php endforeach; ?>
    </nav>
</div>
