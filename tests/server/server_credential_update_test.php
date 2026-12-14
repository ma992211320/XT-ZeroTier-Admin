<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
$project = dirname(__DIR__, 2);
$temporary = sys_get_temp_dir() . '/server-credentials-' . bin2hex(random_bytes(5));
mkdir($temporary, 0700);
define('ROOT_DIR', $temporary);
define('APP_DIR', $project . '/app');
require APP_DIR . '/modules/server/controllers/ServerAdminController.php';

use App\Helpers\Schema;
use App\Helpers\ServerCredentialUpdate;
use App\Helpers\ServerEnroll;
use App\Helpers\ZeroTierApi;

function checkServerCredential($ok, $message) {
    if (!$ok) { throw new RuntimeException($message); }
}

// Only fixture data is returned. Mutations are recorded in memory.
class ServerCredentialTestDb {
    public $server;
    public $networks;
    public $writes = [];
    public $transaction = false;
    public $commits = 0;
    public $rollbacks = 0;
    public $syncTransactions = [];
    public function fetchOne($sql, $params) {
        if (str_contains($sql, 'FROM server_enroll_tokens')) {
            return ['id' => 1, 'name' => 'fixture', 'exit_networks' => ''];
        }
        if (str_contains($sql, 'FROM servers')) { return $this->server; }
        throw new LogicException('Unexpected fixture query');
    }
    public function fetchAll($sql, $params) {
        checkServerCredential(str_contains($sql, 'BINARY api_key = BINARY ?'), 'token comparisons must be case-sensitive');
        checkServerCredential($params === [$this->server['id'], $this->server['api_token'], ServerCredentialUpdate::endpoint($this->server)], 'wrong dependency lookup');
        return $this->networks;
    }
    public function beginTransaction() { $this->transaction = true; }
    public function commit() { $this->transaction = false; $this->commits++; }
    public function rollBack() { $this->transaction = false; $this->rollbacks++; }
    public function getPdo() { return $this; }
    public function inTransaction() { return $this->transaction; }
    public function execute($sql, $params) {
        if (str_contains($sql, 'UPDATE networks')) { $this->syncTransactions[] = $this->transaction; }
        $this->writes[] = [$sql, $params];
        return 2;
    }
}

class ServerCredentialRedirect extends Error {
    public $target;
    public function __construct($target, $message) { parent::__construct($message); $this->target = $target; }
}

class ServerCredentialTestController extends ServerAdminController {
    public function __construct($db) { $this->db = $db; }
    protected function redirect($url, $message = '', $type = 'success') { throw new ServerCredentialRedirect($url, $message); }
}

$db = new ServerCredentialTestDb();
$db->server = ['id' => 2, 'ip' => '127.0.0.1', 'port' => 9993, 'api_token' => 'fixture-old', 'role' => 'controller'];
$db->networks = [['id' => 7, 'network_id' => '111111111183b5c1']];
$calls = [];
$verify = static function ($url, $token) use (&$calls) {
    $calls[] = [$url, $token];
    return ['address' => '1111111111'];
};
$same = ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.1', 9993, '', $verify);
checkServerCredential($same['api_token'] === 'fixture-old' && !$calls, 'blank field must preserve the saved token during outages');
$next = ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.2', 9994, 'fixture-new', $verify);
checkServerCredential($calls === [['http://127.0.0.2:9994', 'fixture-new']], 'replacement endpoint and token must be verified');
ServerCredentialUpdate::synchronizeCopiedNetworks($db, $db->server, $next);
[$sql, $params] = $db->writes[0];
checkServerCredential(str_contains($sql, 'BINARY api_key = BINARY ?') && $params === ['http://127.0.0.2:9994', 'fixture-new', 2, 'fixture-old', 'http://127.0.0.1:9993'], 'synchronization must match previous credentials and server');
checkServerCredential(ServerCredentialUpdate::synchronizeCopiedNetworks($db, $db->server, $same) === 0, 'unchanged configuration must not rewrite networks');

foreach ([401, 403, 0] as $code) {
    try {
        ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.1', 9993, 'invalid-secret', static function () use ($code) {
            throw new RuntimeException('sensitive upstream invalid-secret', $code);
        });
        throw new LogicException('invalid replacement accepted');
    } catch (RuntimeException $error) {
        checkServerCredential(!($error instanceof LogicException) && !str_contains($error->getMessage(), 'invalid-secret'), 'invalid token accepted or leaked');
    }
}
foreach ([['address' => '2222222222'], [], null] as $status) {
    try {
        ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.1', 9993, 'fixture-new', static fn() => $status);
        throw new LogicException('wrong controller accepted');
    } catch (RuntimeException $error) {
        checkServerCredential(!($error instanceof LogicException), 'controller identity must match dependent networks');
    }
}
foreach ([[], "bad\r\nheader", "bad\0header"] as $bad) {
    try {
        ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.1', 9993, $bad, $verify);
        throw new LogicException('malformed token accepted');
    } catch (InvalidArgumentException $error) {}
}

// Test both normal save paths against a local HTTP 401 controller.
$socket = stream_socket_server('tcp://127.0.0.1:0', $number, $message);
checkServerCredential($socket !== false, 'cannot reserve fixture endpoint');
$address = stream_socket_get_name($socket, false);
fclose($socket);
$router = $temporary . '/router.php';
file_put_contents($router, '<?php
header("Content-Type: application/json");
if (($_SERVER["HTTP_X_ZT1_AUTH"] ?? "") !== "fixture-new" || file_exists(__DIR__ . "/revoked")) {
    http_response_code(401); echo "{}"; return;
}
echo json_encode(["address" => "1111111111"]);');
$process = proc_open([PHP_BINARY, '-n', '-S', $address, $router], [0 => ['pipe', 'r'], 1 => ['file', $temporary . '/server.log', 'a'], 2 => ['file', $temporary . '/server.log', 'a']], $pipes);
checkServerCredential(is_resource($process), 'cannot launch fixture controller');
try {
    $ready = false;
    for ($i = 0; $i < 100; $i++) {
        $connection = @stream_socket_client('tcp://' . $address, $number, $message, 0.05);
        if ($connection) { fclose($connection); $ready = true; break; }
        usleep(20000);
    }
    checkServerCredential($ready, 'fixture controller did not start');
    (new ReflectionProperty(Schema::class, 'ensured'))->setValue(null, true);
    $db->server['port'] = (int) substr(strrchr($address, ':'), 1);
    $db->writes = [];
    $_SESSION = ['csrf_token' => 'fixture-csrf'];
    $_POST = ['csrf_token' => 'fixture-csrf', 'server_id' => '2', 'name' => 'fixture', 'ip' => '127.0.0.1', 'port' => (string) $db->server['port'], 'api_token' => 'invalid-secret'];
    try {
        (new ServerCredentialTestController($db))->editServerPost();
        throw new LogicException('invalid server edit did not redirect');
    } catch (ServerCredentialRedirect $redirect) {
        checkServerCredential($redirect->target === '/admin/edit-server/2' && str_contains($redirect->getMessage(), '验证失败'), 'server edit must reject failed authentication');
        checkServerCredential(!$db->writes && $db->rollbacks === 1, 'failed server edit reached database mutation');
    }
    $result = ServerEnroll::enroll($db, ['k' => str_repeat('a', 64), 'name' => 'fixture', 'ip' => '127.0.0.1', 'port' => $db->server['port'], 'api_token' => 'invalid-secret', 'node_id' => '1111111111']);
    checkServerCredential(!$result['ok'] && $result['http'] === 502 && !$db->writes && $db->rollbacks === 2, 'failed re-enrollment must preserve server, networks and enrollment token');
    $_POST['api_token'] = '';
    try {
        (new ServerCredentialTestController($db))->editServerPost();
        throw new LogicException('blank-token save did not redirect');
    } catch (ServerCredentialRedirect $redirect) {
        checkServerCredential($redirect->target === '/admin/servers' && $db->commits === 1, 'blank token must allow ordinary edits during outage');
        checkServerCredential(count($db->writes) === 1 && $db->writes[0][1][3] === 'fixture-old', 'ordinary edit replaced the saved token');
    }
    $db->writes = [];
    $db->syncTransactions = [];
    $_POST['api_token'] = 'fixture-new';
    try {
        (new ServerCredentialTestController($db))->editServerPost();
        throw new LogicException('valid server edit did not redirect');
    } catch (ServerCredentialRedirect $redirect) {
        checkServerCredential($redirect->target === '/admin/servers' && $db->commits === 2, 'valid server edit failed');
        checkServerCredential(count($db->writes) === 2 && $db->writes[0][1][3] === 'fixture-new' && $db->syncTransactions === [true], 'server save did not synchronize networks in its transaction');
    }
    $db->writes = [];
    $result = ServerEnroll::enroll($db, ['k' => str_repeat('a', 64), 'name' => 'fixture', 'ip' => '127.0.0.1', 'port' => $db->server['port'], 'api_token' => 'fixture-new', 'node_id' => '1111111111']);
    checkServerCredential($result['ok'] && $result['status'] === 'active' && $db->commits === 3 && $db->syncTransactions === [true, true], 'valid re-enrollment did not atomically synchronize networks');
    (new ZeroTierApi('http://' . $address, 'fixture-new'))->getStatus();
    file_put_contents($temporary . '/revoked', '1');
    try {
        ServerCredentialUpdate::prepare($db, $db->server, '127.0.0.1', $db->server['port'], 'fixture-new');
        throw new LogicException('cached status bypassed authentication');
    } catch (RuntimeException $error) {
        checkServerCredential(!($error instanceof LogicException), 'replacement must use a fresh authentication request');
    }
} finally {
    fclose($pipes[0]);
    proc_terminate($process);
    proc_close($process);
    foreach (glob($temporary . '/logs/*') ?: [] as $file) { unlink($file); }
    @rmdir($temporary . '/logs');
    foreach (glob($temporary . '/*') ?: [] as $file) { unlink($file); }
    rmdir($temporary);
}
echo "PASS: blank token preservation, replacement verification, controller identity, synchronization matching, rejected admin save and re-enrollment\n";
