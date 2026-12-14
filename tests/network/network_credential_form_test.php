<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
$stub = sys_get_temp_dir() . '/network-form-' . bin2hex(random_bytes(5));
mkdir($stub, 0700);
file_put_contents($stub . '/Connection.php', '<?php');
register_shutdown_function(static function () use ($stub) { unlink($stub . '/Connection.php'); rmdir($stub); });
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', $stub);
require APP_DIR . '/common/helpers/Security.php';

class Connection {
    public static function getInstance() { return new self(); }
    public function fetchOne($sql, $params = []) { return ['balance' => 0, 'invite_code' => '']; }
}

$_SESSION = ['user' => ['id' => 1, 'role' => 'admin', 'username' => 'fixture', 'balance' => 0]];
$_SERVER['REQUEST_URI'] = '/admin/edit-network/7';
$network = ['id' => 7, 'name' => 'fixture', 'network_id' => '111111111183b5c1', 'server_id' => 2, 'api_key' => 'saved-secret-must-not-be-rendered', 'api_url' => 'http://localhost:9993', 'moon_id' => '1111111111', 'expiry_date' => null];
$csrfToken = 'fixture-csrf';
$servers = [['id' => 2, 'name' => 'fixture', 'ip' => 'localhost', 'port' => 9993]];
$users = [['id' => 1, 'username' => 'fixture', 'email' => 'fixture@example.test']];
$networkUserIds = [1];
$ipAssignmentPools = [];
$v4AssignMode = ['zt' => true];

foreach (['admin', 'user'] as $role) {
    ob_start();
    include APP_DIR . '/modules/network/views/' . $role . '/edit_network.php';
    $html = ob_get_clean();
    $document = new DOMDocument();
    libxml_use_internal_errors(true);
    $document->loadHTML('<?xml encoding="UTF-8">' . $html);
    $xpath = new DOMXPath($document);
    $input = $xpath->query('//input[@name="api_key"]')->item(0);
    if (!$input || $input->getAttribute('value') !== '' || $input->getAttribute('type') !== 'password' || $input->getAttribute('autocomplete') !== 'new-password') {
        throw new RuntimeException($role . ' credential field can overwrite the existing key accidentally');
    }
    if (str_contains($html, $network['api_key']) || !str_contains($html, '留空保留当前密钥')) {
        throw new RuntimeException($role . ' form exposes the saved secret or omits blank-field behavior');
    }
}
echo "PASS: admin and user forms preserve blank secrets, avoid stored-secret prefills and show replacement instructions\n";
