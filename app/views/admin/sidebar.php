<header>
    <h1>ZeroTier Web管理平台 - 管理员控制台</h1>
</header>
<?php
// 获取当前URL路径
$currentPath = $_SERVER['REQUEST_URI'];

// 定义导航项
$navItems = [
    ['url' => '/admin/dashboard', 'text' => '仪表盘'],
    ['url' => '/admin/users', 'text' => '用户管理'],
    ['url' => '/admin/networks', 'text' => '网络管理'],
    ['url' => '/admin/servers', 'text' => '服务器管理'],
    ['url' => '/admin/unassigned-networks', 'text' => '未分配网络'],
    ['url' => '/admin/settings', 'text' => '系统设置'],
    ['url' => '/logout', 'text' => '退出登录']
];
?>
<nav>
    <?php foreach ($navItems as $item): ?>
        <a href="<?php echo $item['url']; ?>" class="<?php echo strpos($currentPath, $item['url']) === 0 ? 'active' : ''; ?>">
            <?php echo $item['text']; ?>
        </a>
    <?php endforeach; ?>
</nav>
<style>
    :root {
        --bg-primary: #f8f9fa;
        --bg-secondary: #ffffff;
        --text-primary: #333333;
        --text-secondary: #666666;
        --accent-primary: #315b80;
        --accent-secondary: #4a7fb5;
        --status-active: #198754;
        --status-inactive: #dc3545;
        --border-radius: 12px;
        --box-shadow: 0 4px 6px -1px rgba(0, 0, 0, 0.1), 0 2px 4px -1px rgba(0, 0, 0, 0.06);
        --transition: all 0.3s ease;
    }
    
    [data-theme="dark"] {
        --bg-primary: #1a1a1a;
        --bg-secondary: #2d2d2d;
        --text-primary: #e0e0e0;
        --text-secondary: #b0b0b0;
        --accent-primary: #4a7fb5;
        --accent-secondary: #6b9dd1;
        --status-active: #28a745;
        --status-inactive: #dc3545;
        --box-shadow: 0 4px 6px -1px rgba(0, 0, 0, 0.3), 0 2px 4px -1px rgba(0, 0, 0, 0.2);
    }

    /* 基础样式 */
    body {
        font-family: 'Inter', -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
        margin: 0;
        padding: 0;
        background-color: var(--bg-primary);
        color: var(--text-primary);
        transition: var(--transition);
    }

    .container {
        max-width: 1200px;
        margin: 0 auto;
        padding: 20px;
    }

    header {
        background-color: var(--accent-primary);
        color: white;
        padding: 20px 0;
        text-align: center;
        border-radius: var(--border-radius);
        margin-bottom: 30px;
        box-shadow: var(--box-shadow);
    }

    header h1 {
        margin: 0;
        font-size: 1.5rem;
        font-weight: 600;
    }

    nav {
        background-color: var(--bg-secondary);
        padding: 15px 0;
        text-align: center;
        border-radius: var(--border-radius);
        margin-bottom: 30px;
        box-shadow: var(--box-shadow);
    }

    nav a {
        color: var(--text-primary);
        text-decoration: none;
        margin: 0 15px;
        padding: 8px 16px;
        border-radius: 8px;
        transition: var(--transition);
        font-weight: 500;
        position: relative;
    }

    nav a:hover {
        color: var(--accent-primary);
        background-color: rgba(49, 91, 128, 0.1);
        transform: translateY(-1px);
    }

    nav a.active {
        background-color: var(--accent-primary);
        color: white;
    }

    nav a.active:hover {
        background-color: var(--accent-secondary);
        color: white;
    }

    .content {
        background-color: var(--bg-secondary);
        padding: 30px;
        border-radius: var(--border-radius);
        box-shadow: var(--box-shadow);
        margin: 20px 0;
        transition: var(--transition);
    }

    h2 {
        color: var(--text-primary);
        margin-bottom: 30px;
        font-size: 1.8rem;
        font-weight: 600;
    }

    /* 响应式设计 */
    @media (max-width: 768px) {
        header h1 {
            font-size: 1.25rem;
        }

        nav {
            padding: 10px 0;
        }

        nav a {
            margin: 0 8px;
            padding: 6px 12px;
            font-size: 0.875rem;
        }

        .content {
            padding: 20px;
        }

        h2 {
            font-size: 1.5rem;
        }
    }
</style>