<?php
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/router/services/RouterService.php';
require APP_DIR . '/modules/router/services/RouterSiteRoutes.php';

use App\Helpers\DesktopApiException;
use App\Services\RouterSiteRoutes;

function expect($condition, $message): void
{
    if (!$condition) {
        throw new RuntimeException($message);
    }
}

class SiteDb
{
    private PDO $pdo;

    public function __construct()
    {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->sqliteCreateFunction('GET_LOCK', fn() => 1);
        $this->pdo->sqliteCreateFunction('RELEASE_LOCK', fn() => 1);
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE networks(id INT, network_id TEXT, user_id INT, expiry_date TEXT, lifecycle_status TEXT);
            CREATE TABLE router_devices(id INT, user_id INT, address TEXT, revoked_at TEXT, config_json TEXT);
            CREATE TABLE router_network_access(router_id INT, network_id TEXT, authorized INT);
            CREATE TABLE router_site_routes(router_id INT,network_id TEXT,lan TEXT,target TEXT,gateway TEXT,
            managed INT,published INT,PRIMARY KEY(router_id,network_id), UNIQUE(network_id,target));");
    }

    private function query($sql, $args)
    {
        $query = $this->pdo->prepare($sql);
        $query->execute($args);
        return $query;
    }
    public function fetchOne($sql, $args = []) { return $this->query($sql, $args)->fetch(PDO::FETCH_ASSOC); }
    public function fetchAll($sql, $args = []) { return $this->query($sql, $args)->fetchAll(PDO::FETCH_ASSOC); }
    public function execute($sql, $args = []) { return $this->query($sql, $args)->rowCount(); }
}

class SiteController
{
    public $writes = 0;
    public $routes = [
        ['target' => '192.168.42.0/24', 'via' => null],
        ['target' => '0.0.0.0/0', 'via' => '192.168.42.99'],
    ];
    public function getNetworkInfo($network, $fresh) { return ['private' => true, 'routes' => $this->routes]; }
    public function getMemberFresh($network, $id) {
        return ['authorized' => true, 'ipAssignments' => ['8.8.8.8', '192.168.42.' . substr($id, -2)]];
    }
    public function updateNetwork($network, $data) { ++$this->writes; $this->routes = $data['routes']; }
}

$db = new SiteDb();
$controller = new SiteController();
$service = new RouterSiteRoutes($db, fn() => $controller);
$network = '0011223344556677';
$lan = '192.168.44.0/24';
$db->execute('INSERT INTO networks VALUES(1,?,1,NULL,?)', [$network, 'active']);
foreach ([[1,1], [2,1], [3,2], [4,1]] as [$id,$user]) {
    $db->execute('INSERT INTO router_devices VALUES(?,?,?,NULL,?)',
        [$id, $user, '00112233' . (10+$id), json_encode(['networks' => [$network]])]);
    $db->execute('INSERT INTO router_network_access VALUES(?,?,1)', [$id, $network]);
}
$body = ['network_id' => $network, 'lan' => $lan];
$first = $service->sync(['id' => 1], $body);
expect($first['target'] === $lan && !$first['published'] && $controller->writes === 0, 'published before forwarding was applied');
$second = $service->sync(['id' => 2], $body);
expect($second['target'] !== $lan && str_starts_with($second['target'], '10.224.'), 'failed to reserve mapped range for new router');
expect(!$service->sync(['id' => 2], $body + ['applied' => $lan])['published'], 'accepted acknowledgement of another target');
expect($service->sync(['id' => 1], $body + ['applied' => $lan])['published'], 'failed to publish direct site route');
expect($service->sync(['id' => 2], $body + ['applied' => $second['target']])['published'], 'failed to publish mapped site route');
expect($controller->routes[2] === ['target'=>$lan,'via'=>'192.168.42.11'], 'did not use controller-assigned gateway');
expect($controller->writes === 2, 'extra controller changes');
expect($service->sync(['id' => 2], $body + ['applied' => $second['target']])['published'] && $controller->writes === 2,
    'retry was not idempotent');
try {
    $service->sync(['id'=>3], $body);
    throw new RuntimeException('published to another user network');
} catch (DesktopApiException $error) {
    expect($error->httpStatus === 403, 'incorrect denial for another user');
}
$controller->routes[] = ['target' => '192.168.11.0/24', 'via' => '192.168.42.14'];
$manual = ['network_id'=>$network,'lan'=>'192.168.11.0/24','applied'=>'192.168.11.0/24'];
expect($service->sync(['id'=>4], $manual)['published'], 'failed to retain exact existing manual route');
$service->revoke(4, $network);
expect($controller->writes === 2, 'removed an existing manual route');
$db->execute('UPDATE router_network_access SET authorized=0 WHERE router_id=1');
expect($service->reconcile() === 0, 'failed to withdraw expired route');
expect($controller->writes === 3 && !in_array($lan, array_column($controller->routes,'target'),true)
    && in_array($second['target'],array_column($controller->routes,'target'),true), 'withdrawal altered the other site');
expect(RouterSiteRoutes::lan('8.8.8.0/24') === null && RouterSiteRoutes::lan('0.0.0.0/0') === null, 'accepted a public prefix');
echo "site route tests passed\n";
