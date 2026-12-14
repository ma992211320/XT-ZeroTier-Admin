<?php
// 路由表检查：按线上的方式加载全部模块路由（app/modules/*/routes.php），确认
//   1) 每条路由的控制器类和方法存在、是 public、必填参数不超过路径能提供的个数
//   2) 没有两条路由能匹配同一个请求（合并顺序无关，先匹配谁不会影响结果）
// 开关控制的 /api/box/remote/* 两种状态都检查。
// 用法: php -n tests/common/route_table_test.php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }   // tests 目录可以被网页访问，这里只允许命令行运行
$root = dirname(__DIR__, 2);
define('ROOT_DIR', $root);
define('APP_DIR', $root . '/app');
define('DB_DIR', $root . '/db');
define('CONFIG_DIR', $root . '/config');
function routeCheck($ok, $message) { if (!$ok) { throw new RuntimeException($message); } }
function routePattern($path) { return '#^' . preg_replace('/\{([^}]+)\}/', '([^/]+)', $path) . '$#'; }
function routeMethods($route) { return array_map('strtoupper', (array)($route['method'] ?? [])); }
function routeCandidateUri($a, $b) {
    foreach ([$a, $b] as $p) {
        $plain = preg_replace('/\{[^}]*\}/', '{}', $p);
        if (preg_match('/[()*+?|]/', $plain)) {                     // 带正则语法的路由：按字面前缀判断
            $prefix = '';
            foreach (explode('/', trim($plain, '/')) as $s) { if (preg_match('/[()*+?|]/', $s)) break; $prefix .= '/' . $s; }
            $other = $p === $a ? $b : $a; $parts = [];
            foreach (explode('/', trim($prefix, '/')) as $s) { $parts[] = preg_match('/^\{[^}]*\}$/', $s) ? '[^/]+' : preg_quote($s, '#'); }
            if (!@preg_match('#^/' . implode('/', $parts) . '/#', $other)) return null;
            $uri = preg_replace('/\{[^}]*\}/', '1', $other);
            return @preg_match(routePattern($p), $uri) ? $uri : $uri . '/x';
        }
    }
    $sa = explode('/', trim($a, '/')); $sb = explode('/', trim($b, '/'));
    if (count($sa) !== count($sb)) return null;
    $wild = fn($s) => (bool)preg_match('/[{}()*+?|\[\]\\\\^\$]/', $s);
    $uri = '';
    foreach ($sa as $i => $x) {
        $y = $sb[$i];
        if (!$wild($x) && !$wild($y)) { if ($x !== $y) return null; $uri .= '/' . $x; }
        else $uri .= '/' . (!$wild($x) ? $x : (!$wild($y) ? $y : '1'));
    }
    return $uri;
}

$total = 0;
foreach (['0', '1'] as $flag) {
    putenv('XT_REMOTE_ACCOUNTS_ENABLED=' . $flag);
    $routeTable = [];   // 模块路由文件在顶层执行，可能给 $routes 赋值，累加器必须另起名字（与 routes/web.php 相同）
    foreach (glob(APP_DIR . '/modules/*/routes.php') ?: [] as $file) { $routeTable += require $file; }
    $routes = $routeTable;
    routeCheck(count($routes) > 300, '路由表几乎为空，模块路由文件没有被加载');
    foreach ($routes as $path => $route) {
        $controller = $route['controller'] ?? ''; $action = $route['action'] ?? '';
        routeCheck(class_exists($controller), "$path: 控制器类 $controller 不存在");
        routeCheck(method_exists($controller, $action), "$path: 方法 $controller::$action 不存在");
        $method = new ReflectionMethod($controller, $action);
        routeCheck($method->isPublic(), "$path: $controller::$action 不是 public");
        $params = preg_match_all('/\{[^}]+\}/', $path) + preg_match_all('/(?<!\\\\)\((?!\?)/', preg_replace('/\{[^}]+\}/', '', $path));
        routeCheck($method->getNumberOfRequiredParameters() <= $params, "$path: 需要 {$method->getNumberOfRequiredParameters()} 个参数，路径只能提供 $params 个");
    }
    $keys = array_keys($routes);
    for ($i = 0; $i < count($keys); $i++) {
        for ($j = $i + 1; $j < count($keys); $j++) {
            $left = $routes[$keys[$i]];
            $right = $routes[$keys[$j]];
            if (!array_intersect(routeMethods($left), routeMethods($right))) { continue; }
            $uri = routeCandidateUri($keys[$i], $keys[$j]);
            if ($uri !== null && @preg_match(routePattern($keys[$i]), $uri) && @preg_match(routePattern($keys[$j]), $uri)) {
                throw new RuntimeException("路由 {$keys[$i]} 和 {$keys[$j]} 都能匹配 $uri，结果取决于合并顺序");
            }
        }
    }
    $total = max($total, count($routes));
}
echo "PASS route table: $total 条路由的控制器和方法齐全，没有互相重叠的路由\n";
