<?php
$stub = sys_get_temp_dir() . '/clashctl-view-' . bin2hex(random_bytes(5));
mkdir($stub); file_put_contents($stub . '/Connection.php', '<?php');
register_shutdown_function(function () use ($stub) { @unlink($stub . '/Connection.php'); @rmdir($stub); });
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', $stub);
require APP_DIR . '/common/helpers/Security.php';
class Connection {
    public static function getInstance() { return new self; }
    public function fetchOne($q, $p = []) { return ['c'=>0, 'balance'=>0, 'invite_code'=>'']; }
    public function fetchAll($q, $p = []) { return []; }
}
$_SESSION = ['user'=>['id'=>1,'role'=>'admin','username'=>'管理员','name'=>'管理员','balance'=>0]];
$_SERVER['REQUEST_URI'] = '/admin/servers/3/clashctl';
$server=['id'=>3,'name'=>'测试 <img src=x>']; $csrfToken='tok';
ob_start(); include APP_DIR . '/modules/exit/views/admin/server_clashctl.php'; $html=ob_get_clean();
if (str_contains($html,'测试 <img') || !str_contains($html,'测试 &lt;img')) throw new RuntimeException('server name escaping');
$out = $argv[1] ?? '/tmp/server-clashctl-view.html'; file_put_contents($out, $html);
echo "PASS: proxy page renders safely: $out\n";
