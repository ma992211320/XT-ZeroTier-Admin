<?php
// 路由入口。各模块的路由表在 app/modules/<模块>/routes.php，每个文件返回一个数组
// （文件里可以按条件追加路由），这里按文件名顺序合并后分发。
// 新增页面写进对应模块的 routes.php，不改本文件。

// 模块文件在顶层执行、可以给 $routes 赋值，所以累加器单独起名。
$routeTable = [];
foreach (glob(APP_DIR . '/modules/*/routes.php') ?: [] as $routeFile) {
    $routeTable += require $routeFile;
}
$routes = $routeTable;
unset($routeTable, $routeFile);
// 处理请求
$requestUri = $_SERVER['REQUEST_URI'];
$requestMethod = $_SERVER['REQUEST_METHOD'];

// 移除查询字符串
$requestUri = strtok($requestUri, '?');

// 匹配路由
$matched = false;
foreach ($routes as $route => $config) {
    // 处理带参数的路由
    $routePattern = preg_replace('/\{([^}]+)\}/', '([^/]+)', $route);
    $routePattern = '#^' . $routePattern . '$#';
    
    if (preg_match($routePattern, $requestUri, $matches) && (is_array($config['method']) ? in_array($requestMethod, $config['method']) : $config['method'] === $requestMethod)) {
        // 检查中间件
        if (isset($config['middleware'])) {
            require APP_DIR . '/common/middlewares/' . ucfirst($config['middleware']) . 'Middleware.php';
            $middlewareClass = ucfirst($config['middleware']) . 'Middleware';
            $middleware = new $middlewareClass();
            if (!$middleware->handle()) {
                exit;
            }
        }
        
        // 调用控制器
        $controllerClass = $config['controller'];
        $action = $config['action'];
        $controller = new $controllerClass();
        
        // 提取参数
        array_shift($matches); // 移除完整匹配
        if (!empty($matches)) {
            $controller->$action(...$matches);
        } else {
            $controller->$action();
        }
        
        $matched = true;
        break;
    }
}

// 404处理
if (!$matched) {
    require APP_DIR . '/modules/site/controllers/ErrorController.php';
    $controller = new ErrorController();
    $controller->notFound();
}
