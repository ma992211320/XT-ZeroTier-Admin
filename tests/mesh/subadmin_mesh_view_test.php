<?php
ob_start();
require __DIR__ . '/mesh_devices_view_test.php';
require APP_DIR . '/common/middlewares/SubadminMiddleware.php';
$middleware = new SubadminMiddleware();
$_SESSION['user'] = ['id' => 10, 'role' => 'user', 'username' => 'ordinary'];
ob_start(); $allowed = $middleware->handle(); ob_end_clean();
check(!$allowed && http_response_code() === 403, 'ordinary user allowed on subadmin routes');
$_SESSION['user'] = ['id' => 10, 'role' => 'subadmin', 'username' => 'owner'];
check($middleware->handle(), 'subadmin blocked');
http_response_code(200);
$_SERVER['REQUEST_URI'] = '/user/mesh-devices';
$meshUserView = true;
$csrfToken = 'scoped-csrf';
foreach ($devices as $index => &$device) {
    $device['user_id'] = $index === 0 ? 10 : 11;
    $device['account'] = $index === 0 ? 'owner' : 'child';
}
unset($device);
$router = $devices[1];
$router['node_id'] = 'eeee000001'; $router['os'] = 'router'; $router['can_cmd'] = false;
$devices[] = $router;
ob_start(); include APP_DIR . '/modules/mesh/views/admin/mesh_devices.php'; $scopedHtml = ob_get_clean();
$dom = new DOMDocument(); $dom->loadHTML('<?xml encoding="UTF-8">' . $scopedHtml); $xpath = new DOMXPath($dom);
check($xpath->query('//*[@id="userSidebar"]//a[@href="/user/mesh-devices" and @aria-current="page"]')->length === 1, 'subadmin mesh navigation missing');
check($xpath->query('//a[starts-with(@href,"/admin/")]')->length === 0, 'admin-only link exposed');
check($xpath->query('//link[contains(@href,"user-mesh.css")]')->length === 1, 'user styles missing');
check($xpath->query('//nav[contains(@class,"u-tabbar")]//a[@href="/user/networks" and @aria-current="page"]')->length === 1, 'mobile navigation not active');
check($xpath->query('//button[@data-cmd="test" and not(@disabled)]')->length === 1, 'remote operations missing');
check($xpath->query('//a[@data-traffic-link and not(@hidden)]')->length === 0, 'admin traffic link visible');
check($xpath->query('//article[@data-device="eeee000001"]//a[contains(@href,"routers")]')->length === 0, 'foreign router settings link exposed');
foreach (['/user/mesh-devices/live-status', '/user/mesh-devices/command', '/user/mesh-devices/command-status'] as $endpoint) {
    check(str_contains($scopedHtml, $endpoint), 'wrong user endpoint: ' . $endpoint);
}
$routes = '';
foreach (glob(ROOT_DIR . '/app/modules/*/routes.php') ?: [] as $routeFile) { $routes .= file_get_contents($routeFile) . "\n"; }
foreach (['/user/mesh-devices', '/user/mesh-devices/live-status', '/user/mesh-devices/command', '/user/mesh-devices/command-status'] as $endpoint) {
    check(preg_match("#'" . preg_quote($endpoint, '#') . "'[^\n]+middleware'\s*=>\s*'subadmin'#", $routes) === 1, 'route is not role protected: ' . $endpoint);
}
ob_end_clean();
if (in_array('--html', $argv, true)) { echo $scopedHtml; }
else { echo "PASS: subadmin role guard, menu, user layout, mobile navigation, scoped endpoints and hidden admin controls\n"; }
