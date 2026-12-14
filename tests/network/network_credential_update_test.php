<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
$project = dirname(__DIR__, 2);
$temporary = sys_get_temp_dir() . '/network-credentials-' . bin2hex(random_bytes(5));
mkdir($temporary, 0700);
define('ROOT_DIR', $temporary);
define('APP_DIR', $project . '/app');
define('DB_DIR', $project . '/db');
require APP_DIR . '/modules/network/helpers/NetworkCredentialUpdate.php';
require APP_DIR . '/modules/network/controllers/NetworkAdminController.php';

use App\Helpers\NetworkCredentialUpdate;

function credentialCheck($ok, $message) {
    if (!$ok) { throw new RuntimeException($message); }
}

class CredentialTestDb {
    public $network;
    public $servers;
    public $writes = 0;
    public $transactions = 0;
    public function fetchOne($sql, $params) {
        if (str_contains($sql, 'FROM networks')) { return $this->network; }
        return $this->servers[(int) $params[0]] ?? null;
    }
    public function beginTransaction() { $this->transactions++; }
    public function execute($sql, $params) {
        $this->writes++;
        throw new LogicException('Unexpected database mutation in rejected edit');
    }
    public function getPdo() { return $this; }
    public function inTransaction() { return false; }
}

class CredentialEditRedirect extends RuntimeException {
    public $target;
    public function __construct($target, $message) {
        parent::__construct($message);
        $this->target = $target;
    }
}

class CredentialTestController extends NetworkAdminController {
    public function __construct($db) { $this->db = $db; }
    protected function redirect($url, $message = '', $type = 'success') {
        throw new CredentialEditRedirect($url, $message);
    }
}

$db = new CredentialTestDb();
$db->network = ['id' => 7, 'network_id' => '111111111183b5c1', 'server_id' => 2, 'api_url' => 'http://127.0.0.1:9993', 'api_key' => 'preserved-original'];
$db->servers = [2 => ['ip' => '127.0.0.1', 'port' => 9993, 'api_token' => 'server-original'], 3 => ['ip' => '127.0.0.2', 'port' => 9993, 'api_token' => 'new-server-token']];
$calls = [];
$verify = static function ($credentials, $networkId) use (&$calls) {
    $calls[] = $credentials;
    return ['nwid' => $networkId];
};

$same = NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], '', 2, $verify);
credentialCheck($same['api_key'] === 'preserved-original' && !$calls, 'blank edit must preserve the key without requiring an online controller');
$same = NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], 'replacement-token', 2, $verify);
credentialCheck($same['api_key'] === 'replacement-token' && count($calls) === 1, 'new token was not verified');
$moved = NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], '', 3, $verify);
credentialCheck($moved['api_key'] === 'new-server-token' && $moved['api_url'] === 'http://127.0.0.2:9993', 'server change retained the previous server credential');
$inherited = $db->network;
$inherited['api_key'] = '';
$same = NetworkCredentialUpdate::prepare($db, $inherited, '', '', 2, $verify);
credentialCheck($same['api_key'] === 'server-original', 'legacy inherited credential was not preserved');
$unconfigured = ['network_id' => '111111111183b5c1', 'server_id' => null, 'api_url' => '', 'api_key' => ''];
$before = count($calls);
$same = NetworkCredentialUpdate::prepare($db, $unconfigured, '', '', 0, $verify);
credentialCheck($same === ['api_url' => '', 'api_key' => ''] && count($calls) === $before, 'ordinary edits of an unconfigured legacy record were blocked');

foreach ([401, 403, 0] as $code) {
    try {
        NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], 'invalid-secret', 2, static function () use ($code) {
            throw new RuntimeException('sensitive upstream body invalid-secret', $code);
        });
        throw new LogicException('invalid replacement accepted');
    } catch (RuntimeException $error) {
        credentialCheck(!($error instanceof LogicException) && !str_contains($error->getMessage(), 'invalid-secret'), 'invalid token accepted or included in error');
    }
}
try {
    NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], 'replacement-token', 2, static fn() => ['nwid' => 'different-network']);
    throw new LogicException('wrong network accepted');
} catch (RuntimeException $error) {
    credentialCheck(!($error instanceof LogicException), 'controller response was not checked');
}
foreach ([[], "bad\r\nheader", "bad\0header"] as $bad) {
    try {
        NetworkCredentialUpdate::prepare($db, $db->network, $db->network['api_url'], $bad, 2, $verify);
        throw new LogicException('invalid field accepted');
    } catch (InvalidArgumentException $error) {}
}

// Exercise the actual admin POST path against a local 401 fixture. The fake
// database throws on every write, so this test can never alter a real network.
$socket = stream_socket_server('tcp://127.0.0.1:0', $number, $message);
credentialCheck($socket !== false, 'cannot reserve fixture endpoint');
$address = stream_socket_get_name($socket, false);
fclose($socket);
$router = $temporary . '/router.php';
file_put_contents($router, '<?php http_response_code(401); header("Content-Type: application/json"); echo "{}";');
$process = proc_open([PHP_BINARY, '-n', '-S', $address, $router], [0 => ['pipe', 'r'], 1 => ['file', $temporary . '/server.log', 'a'], 2 => ['file', $temporary . '/server.log', 'a']], $pipes);
credentialCheck(is_resource($process), 'cannot launch fixture controller');
try {
    $ready = false;
    for ($i = 0; $i < 100; $i++) {
        $connection = @stream_socket_client('tcp://' . $address, $number, $message, 0.05);
        if ($connection) { fclose($connection); $ready = true; break; }
        usleep(20000);
    }
    credentialCheck($ready, 'fixture controller did not start');
    $db->network['api_url'] = 'http://' . $address;
    $_SESSION = ['csrf_token' => 'fixture-csrf'];
    $_POST = ['csrf_token' => 'fixture-csrf', 'network_id' => '7', 'user_id' => ['1'], 'name' => 'fixture', 'moon_id' => '', 'api_key' => 'invalid-secret', 'api_url' => $db->network['api_url'], 'server_id' => '2'];
    try {
        (new CredentialTestController($db))->editNetworkPost();
        throw new LogicException('rejected edit did not redirect');
    } catch (CredentialEditRedirect $redirect) {
        credentialCheck($redirect->target === '/admin/edit-network/7' && str_contains($redirect->getMessage(), '认证失败'), 'wrong edit result');
        credentialCheck($db->writes === 0 && $db->transactions === 0, 'invalid credentials reached database mutation');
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
echo "PASS: blank key preservation, server changes, inherited credentials, rejected replacements, sanitized errors, network identity and admin rejection before database writes\n";
