<?php
// CosClient::fetch()（网页端打包下载一次取一批文件）：对着本机的 PHP 内置服务器走一遍真的 curl 多并发，
// 不连 COS。CosClient 的签名地址指向 COS 域名，这里用子类把地址改到本机。
// 运行：php -n tests/projects/cos_fetch_test.php
define('APP_DIR', dirname(__DIR__, 2) . '/app');
require APP_DIR . '/modules/projects/services/CosClient.php';
use App\Services\CosClient;

class LocalCos extends CosClient {
    public static $port = 0;
    public function presign($method, $key, array $params = [], $ttl = 900, $scheme = 'https') {
        return 'http://127.0.0.1:' . self::$port . '/' . ltrim($key, '/') . ($params ? '?x=1' : '');
    }
}

function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
function fails(callable $fn, $needle) {
    try { $fn(); } catch (RuntimeException $e) { check(strpos($e->getMessage(), $needle) !== false, "want「{$needle}」got「{$e->getMessage()}」"); return; }
    throw new RuntimeException("want failure containing $needle");
}

$root = sys_get_temp_dir() . '/cos-fetch-' . bin2hex(random_bytes(4));
mkdir($root . '/pm/1', 0700, true);
register_shutdown_function(function () use ($root) {
    foreach (new RecursiveIteratorIterator(new RecursiveDirectoryIterator($root, FilesystemIterator::SKIP_DOTS), RecursiveIteratorIterator::CHILD_FIRST) as $f) { $f->isDir() ? rmdir($f->getPathname()) : unlink($f->getPathname()); }
    rmdir($root);
});
// 借一个空闲端口，起内置服务器
$probe = stream_socket_server('tcp://127.0.0.1:0');
LocalCos::$port = (int) explode(':', stream_socket_get_name($probe, false))[1];
fclose($probe);
$server = proc_open([PHP_BINARY, '-n', '-S', '127.0.0.1:' . LocalCos::$port, '-t', $root], [1 => ['file', '/dev/null', 'w'], 2 => ['file', '/dev/null', 'w']], $pipes);
register_shutdown_function(function () use ($server) { proc_terminate($server); proc_close($server); });
$up = false;
for ($i = 0; $i < 100 && !$up; $i++) {
    $c = @fsockopen('127.0.0.1', LocalCos::$port);
    if ($c) { fclose($c); $up = true; }
    else { usleep(50000); }
}
check($up, '内置服务器没起来');

$objects = ['pm/1/a' => random_bytes(1024), 'pm/1/b' => random_bytes(100 * 1024), 'pm/1/c' => random_bytes(1048576), 'pm/1/empty' => ''];
foreach ($objects as $k => $d) { file_put_contents("$root/$k", $d); }
$job = function ($k, $file = null, $sha = null, $size = null) use ($objects) {
    $d = $objects[$k] ?? '';   // 不在 $objects 里的键服务器上没有，用来测取不到的情况
    return ['key' => $k, 'size' => $size ?? strlen($d), 'sha256' => $sha ?? hash('sha256', $d), 'file' => $file];
};
$cos = new LocalCos('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret');

// 任务的键可以不连续（一批是清单的一个片段），返回按同样的键排；落盘的内容不回内存，字节要对
$jobs = [9 => $job('pm/1/a'), 4 => $job('pm/1/b', "$root/out-b.part"), 7 => $job('pm/1/c'), 11 => $job('pm/1/empty')];
$got = $cos->fetch($jobs, 3);
check(array_keys($got) === [4, 7, 9, 11], '返回的键不对：' . json_encode(array_keys($got)));
check($got[9]['data'] === $objects['pm/1/a'] && $got[7]['data'] === $objects['pm/1/c'] && $got[11]['data'] === '', '内存里的内容不对');
check($got[4]['data'] === null && file_get_contents("$root/out-b.part") === $objects['pm/1/b'] && $got[4]['bytes'] === strlen($objects['pm/1/b']), '落盘的内容不对');
check(array_sum(array_column($got, 'bytes')) === strlen($objects['pm/1/a']) + strlen($objects['pm/1/b']) + strlen($objects['pm/1/c']), '字节数不对');

// 取不到、长度或校验值和记录不符：都要报错
fails(fn() => $cos->fetch([$job('pm/1/gone')]), 'HTTP 404');
fails(fn() => $cos->fetch([$job('pm/1/a', null, str_repeat('0', 64))]), '不一致');
fails(fn() => $cos->fetch([$job('pm/1/a', null, null, 5)]), '不一致');
// 一批里有一个不对，整批报错，后面的不再取
fails(fn() => $cos->fetch([$job('pm/1/a'), $job('pm/1/gone'), $job('pm/1/b')]), 'HTTP 404');
// 落盘文件已经存在（xb）不能覆盖别人的
file_put_contents("$root/taken.part", 'x');
fails(fn() => $cos->fetch([$job('pm/1/a', "$root/taken.part")]), '临时文件');
check(file_get_contents("$root/taken.part") === 'x', '不能覆盖已有文件');

echo "cos_fetch_test OK\n";
