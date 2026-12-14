<?php
/**
 * 从路由器取调试快照（插件 1.0.7 起）：路由、防火墙、nft/iptables 规则和出口状态。
 * 走插件已有的「检测连接」通道，插件只执行内置的固定只读命令，不接收任意命令。
 * 用法：php -n -d extension=pdo_mysql scripts/router-debug.php <路由器编号> [输出文件]
 */
define('ROOT_DIR', dirname(__DIR__));
define('CONFIG_DIR', ROOT_DIR . '/config');
define('DB_DIR', ROOT_DIR . '/db');
define('APP_DIR', ROOT_DIR . '/app');
require ROOT_DIR . '/vendor/autoload.php';
require DB_DIR . '/Connection.php';

$routerId = (int) ($argv[1] ?? 0);
if ($routerId <= 0) { fwrite(STDERR, "用法：router-debug.php <路由器编号> [输出文件]\n"); exit(2); }
$db = Connection::getInstance();
$router = $db->fetchOne('SELECT id, name, last_seen_at, status_json FROM router_devices WHERE id = ? AND revoked_at IS NULL', [$routerId]);
if (!$router) { fwrite(STDERR, "路由器不存在或已解除绑定\n"); exit(1); }
if (strtotime($router['last_seen_at'] ?? '') < time() - 90) { fwrite(STDERR, "路由器离线\n"); exit(1); }

$key = bin2hex(random_bytes(16));
$db->execute('INSERT INTO router_console_requests(id, router_id, request_json) VALUES (?, ?, ?)',
    [$key, $routerId, json_encode(['kind' => 'diagnostic', 'target_ip' => '', 'detail' => 'exit'])]);
$response = null;
$deadline = microtime(true) + 30;
do {
    $row = $db->fetchOne('SELECT response_json FROM router_console_requests WHERE id = ?', [$key]);
    if (!empty($row['response_json'])) { $response = json_decode($row['response_json'], true); break; }
    usleep(300000);
} while (microtime(true) < $deadline);
$db->execute('DELETE FROM router_console_requests WHERE id = ?', [$key]);
if (!$response) { fwrite(STDERR, "路由器 30 秒内没有回应\n"); exit(1); }

$report = json_decode(base64_decode($response['body'] ?? ''), true);
$text = json_encode($report, JSON_UNESCAPED_UNICODE | JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES) . "\n";
if (!empty($argv[2])) { file_put_contents($argv[2], $text); echo "已写入 {$argv[2]}\n"; } else { echo $text; }
if (empty($report['exit'])) { fwrite(STDERR, "没有出口调试数据：插件可能还不是 1.0.7\n"); }
