<?php
// 使用临时日志目录和模拟异常验证实际控制器，不连接生产数据库。
$site = dirname(__DIR__, 2);
$childMode = $argv[1] ?? '';
$temporaryRoot = $argv[2] ?? sys_get_temp_dir() . '/xt-router-failure-log-' . bin2hex(random_bytes(6));
define('ROOT_DIR', $temporaryRoot);
define('APP_DIR', $site . '/app');
define('DB_DIR', $site . '/db');
require APP_DIR . '/modules/router/controllers/RouterController.php';

if (in_array($childMode, ['--api-failure', '--init-failure'], true)) {
    $_SERVER['REQUEST_URI'] = '/api/router/authorize?token=QUERY_CANARY';
    register_shutdown_function(function () use ($temporaryRoot) {
        file_put_contents($temporaryRoot . '/http-status', (string) http_response_code());
    });
    if ($childMode === '--init-failure') {
        // 跳过真实连接，仅使实际构造函数中的 ensure() 抛出异常。
        $instance = new ReflectionProperty(Connection::class, 'instance');
        $instance->setValue(null, new class {
            public function fetchOne($sql) {
                throw new RuntimeException('initialization password=INIT_CANARY');
            }
        });
        new RouterController();
    } else {
        $controller = (new ReflectionClass(RouterController::class))->newInstanceWithoutConstructor();
        (new ReflectionMethod(RouterController::class, 'run'))->invoke($controller, function () {
            $error = new PDOException('API failed {"api_key":"RESPONSE_CANARY"}');
            $error->errorInfo = ['23000', 1062, 'fake driver error'];
            throw $error;
        });
    }
    throw new RuntimeException('Failure handler did not terminate the response');
}

function checkRouterLog($condition, $message) {
    if (!$condition) {
        throw new RuntimeException($message);
    }
}

mkdir($temporaryRoot, 0700);
$logFile = $temporaryRoot . '/logs/' . date('Y-m-d') . '.log';
$logger = new ReflectionMethod(RouterController::class, 'logFailure');
$log = function ($message, array $hidden = [], $path = '/api/router/authorize?token=QUERY_CANARY', $stage = 'api') use ($logger, $logFile) {
    if (is_file($logFile)) {
        unlink($logFile);
    }
    $_SERVER['REQUEST_URI'] = $path;
    $error = new PDOException($message, 23000);
    $error->errorInfo = ['23000', 1062, 'fake driver error'];
    $logger->invoke(null, $stage, $error);
    $line = file_get_contents($logFile);
    foreach (array_merge($hidden, ['QUERY_CANARY']) as $canary) {
        checkRouterLog(!str_contains($line, $canary), 'Sensitive value leaked from test case');
    }
    checkRouterLog(substr_count($line, "\n") === 1, 'Exception created multiple log lines');
    checkRouterLog(str_contains($line, '驱动码1062'), 'Driver code lost');
    checkRouterLog(str_contains($line, 'SQLSTATE[23000]'), 'SQLSTATE lost');
    checkRouterLog(str_contains($line, 'PDOException'), 'Exception type lost');
    checkRouterLog(str_contains($line, '路由器接口失败[' . $stage . ']'), 'Stage lost');
    checkRouterLog(str_contains($line, '@router_failure_log_test.php:'), 'Source location lost');
    return $line;
};

try {
    $longValue = str_repeat('CANARY-user@example.test,', 20);
    $line = $log("Duplicate entry '" . $longValue . "' for key 'uk_code'", ['CANARY-user@example.test']);
    checkRouterLog(str_contains($line, "Duplicate entry '***' for key 'uk_code'"), 'Duplicate-key diagnostic lost');
    $log("Duplicate entry 'o'neill@example.test' for key 'uk_email'", ['neill@example.test']);
    $log('API failed {"api_key":"SHORT_FAKE_KEY"}', ['SHORT_FAKE_KEY']);
    $log('API failed {"api_key":"' . str_repeat('LARGE_CANARY.', 20000) . '"}', ['LARGE_CANARY']);
    $log(str_repeat('safe ', 36) . 'api_key="BOUNDARY_CANARY_' . str_repeat('1234567890', 3) . '"', ['BOUNDARY_CANARY']);
    foreach (['api_key', 'api-key', 'apiToken', 'access_token', 'refresh_token', 'auth_token', 'admin_token', 'client_secret', 'token', 'password', 'passwd', 'pwd', 'secret', 'Authorization', 'X-ZT1-Auth'] as $field) {
        $log($field . '=SHORT_CANARY', ['SHORT_CANARY']);
    }
    $log('API failed {"password":"FAKE \\"quoted\\" value"}', ['FAKE', 'quoted', 'value']);
    $log("password='SPACE CANARY'", ['SPACE', 'CANARY']);
    $log('URL https://example.test/api?token=URL_CANARY&mode=test', ['URL_CANARY']);
    $log("first\r\nsecond\tAuthorization: Bearer BEARER_CANARY", ['BEARER_CANARY']);
    $log('initialization failure', [str_repeat('a', 64)], '/router-access/' . str_repeat('a', 64) . '/cgi-bin/luci/', 'init');
    $line = $log("Unknown column 'c.id' network=111111111144e6a9 member=aabbcc0011");
    foreach (["Unknown column 'c.id'", '111111111144e6a9', 'aabbcc0011'] as $identifier) {
        checkRouterLog(str_contains($line, $identifier), 'Diagnostic identifier lost');
    }
    $line = $log(str_repeat('readable text ', 100));
    checkRouterLog(strlen($line) < 900, 'Message truncation lost');

    foreach (['--api-failure' => 'api', '--init-failure' => 'init'] as $mode => $stage) {
        unlink($logFile);
        $process = proc_open([PHP_BINARY, '-n', __FILE__, $mode, $temporaryRoot], [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
        $response = stream_get_contents($pipes[1]);
        $errors = stream_get_contents($pipes[2]);
        fclose($pipes[1]);
        fclose($pipes[2]);
        checkRouterLog(proc_close($process) === 0 && $errors === '', 'Failure-handler child failed');
        checkRouterLog(json_decode($response, true) === ['ok' => false, 'message' => '操作失败，请稍后重试'], 'Public error response changed');
        checkRouterLog(file_get_contents($temporaryRoot . '/http-status') === '503', 'Failure handler status changed');
        $line = file_get_contents($logFile);
        checkRouterLog(str_contains($line, '路由器接口失败[' . $stage . ']'), 'Failure handler did not log its stage');
        foreach (['QUERY_CANARY', 'RESPONSE_CANARY', 'INIT_CANARY'] as $canary) {
            checkRouterLog(!str_contains($line, $canary), 'Failure handler leaked a simulated credential');
        }
    }
    echo "PASS router failure logs: redact before truncation, short named credentials, single-line output, identifiers, API/init handlers and generic 503 responses\n";
} finally {
    foreach (glob($temporaryRoot . '/logs/*') ?: [] as $file) {
        unlink($file);
    }
    if (is_dir($temporaryRoot . '/logs')) {
        rmdir($temporaryRoot . '/logs');
    }
    if (is_file($temporaryRoot . '/http-status')) {
        unlink($temporaryRoot . '/http-status');
    }
    rmdir($temporaryRoot);
}
