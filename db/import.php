<?php
// 仅允许部署人员在命令行初始化数据库。
if (PHP_SAPI !== 'cli') {
    http_response_code(404);
    exit;
}

require_once __DIR__ . '/Connection.php';

try {
    $sql = file_get_contents(__DIR__ . '/init.sql');
    if ($sql === false) {
        throw new RuntimeException('无法读取 db/init.sql。');
    }

    $pdo = Connection::getInstance()->getPdo();
    // 同一数据库的初始化进程串行执行。CLI 进程退出、连接关闭时自动释放锁。
    $lock = $pdo->query("SELECT GET_LOCK(CONCAT('xt-init:', LEFT(DATABASE(), 56)), 15)");
    if ((int) $lock->fetchColumn() !== 1) {
        throw new RuntimeException('无法取得数据库初始化锁，请稍后重试。');
    }
    $pdo->exec($sql);

    if ($pdo->query('SELECT 1 FROM users LIMIT 1')->fetchColumn()) {
        echo "数据库导入成功，已保留现有账号。\n";
        exit(0);
    }

    $email = trim((string) getenv('XT_INITIAL_ADMIN_EMAIL'));
    $password = (string) getenv('XT_INITIAL_ADMIN_PASSWORD');
    if (strlen($email) > 100 || !filter_var($email, FILTER_VALIDATE_EMAIL)
        || $email !== htmlspecialchars(stripslashes($email))) {
        throw new RuntimeException('请设置有效的 XT_INITIAL_ADMIN_EMAIL 登录邮箱，最长 100 字节。');
    }
    if (strlen($password) < 8 || strlen($password) > 72 || trim($password) === '') {
        throw new RuntimeException('请设置 XT_INITIAL_ADMIN_PASSWORD，密码须为 8 至 72 字节。');
    }

    $insert = $pdo->prepare("INSERT INTO users (username, email, password, role) VALUES (?, ?, ?, 'admin')");
    $insert->execute(['管理员', $email, password_hash($password, PASSWORD_DEFAULT)]);
    echo "数据库导入成功，已创建首个管理员。\n";
} catch (PDOException $e) {
    fwrite(STDERR, "数据库初始化失败，请检查连接配置、表结构和数据库权限。\n");
    exit(1);
} catch (RuntimeException $e) {
    fwrite(STDERR, $e->getMessage() . PHP_EOL);
    exit(1);
}
