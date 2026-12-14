<?php
define('ROOT_DIR', dirname(__DIR__, 2));
define('APP_DIR', ROOT_DIR . '/app');
define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/monitor/services/MonitorChannels.php';

use App\Helpers\DesktopApiException;
use App\Services\MonitorChannels;

function check($value, string $message): void
{
    if (!$value) {
        throw new RuntimeException($message);
    }
}

function denied(callable $call, int $status): void
{
    try {
        $call();
        throw new RuntimeException('channel authorization unexpectedly succeeded');
    } catch (DesktopApiException $error) {
        check($error->httpStatus === $status, 'unexpected denial status');
    }
}

$db = new class {
    public PDO $pdo;
    public function __construct()
    {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->sqliteCreateFunction('NOW', fn() => date('Y-m-d H:i:s'));
        $this->pdo->exec("CREATE TABLE users(id INT,role TEXT);
            CREATE TABLE box_apps(id INT,app_key TEXT,is_active INT,access TEXT);
            CREATE TABLE networks(id INT,user_id INT,network_id TEXT,name TEXT,expiry_date TEXT,lifecycle_status TEXT);
            CREATE TABLE network_users(network_id INT,user_id INT);
            CREATE TABLE router_devices(id INT,user_id INT,config_json TEXT,status_json TEXT,revoked_at TEXT);
            CREATE TABLE router_network_access(router_id INT,network_id TEXT,authorized INT);
            CREATE TABLE router_site_routes(router_id INT,network_id TEXT,lan TEXT,target TEXT,gateway TEXT,published INT);
            CREATE TABLE monitor_channels(id TEXT PRIMARY KEY,user_id INT,router_id INT,network_id TEXT,address TEXT,port INT,
                UNIQUE(user_id,router_id,network_id,address,port));
            CREATE TABLE router_console_requests(id TEXT PRIMARY KEY,router_id INT,request_json TEXT,response_json TEXT,
                created_at TEXT DEFAULT CURRENT_TIMESTAMP);
            INSERT INTO users VALUES(7,'user'),(8,'user');
            INSERT INTO box_apps VALUES(1,'monitor',1,'public');");
    }
    public function execute($sql, $args = []) {
        $sql = str_replace([' FOR UPDATE','ON DUPLICATE KEY UPDATE id=id'], ['','ON CONFLICT DO NOTHING'], $sql);
        $q = $this->pdo->prepare($sql);
        $q->execute($args);
        return $q;
    }
    public function fetchOne($sql, $args = []) {
        if (str_starts_with($sql, 'SHOW COLUMNS FROM box_apps')) {
            return ['Field'=>'sso'];
        }
        return $this->execute($sql, $args)->fetch(PDO::FETCH_ASSOC);
    }
    public function fetchAll($sql, $args = []) { return $this->execute($sql, $args)->fetchAll(PDO::FETCH_ASSOC); }
    public function beginTransaction() { $this->pdo->beginTransaction(); }
    public function commit() { $this->pdo->commit(); }
    public function rollBack() { $this->pdo->rollBack(); }
};

$network = '1000000000000001';
$ip = '192.168.44.125';
$job = str_repeat('a', 32);
$router = 21;
$status = ['version'=>'1.1.15', 'networks'=>[['id'=>$network, 'status'=>'OK', 'ip'=>'192.168.42.12/24']]];
$db->execute('INSERT INTO networks VALUES(1,7,?,?,NULL,?)', [$network, 'new test site', 'active']);
$db->execute('INSERT INTO router_devices VALUES(?,7,?,?,NULL)',
    [$router,json_encode(['networks'=>[$network]]),json_encode($status)]);
$db->execute('INSERT INTO router_network_access VALUES(?,?,1)', [$router,$network]);
$db->execute('INSERT INTO router_site_routes VALUES(?,?,\'192.168.44.0/24\',\'10.224.2.0/24\',\'192.168.42.12\',1)', [$router,$network]);
$db->execute('INSERT INTO router_console_requests(id,router_id,request_json,response_json) VALUES (?,?,?,?)', [
    $job, $router, json_encode(['kind'=>'onvif_discovery','network_id'=>$network]),
    json_encode(['status'=>200,'body'=>base64_encode(json_encode([['reply_ip'=>$ip]]))])
]);

$secretFile = tempnam(sys_get_temp_dir(), 'xt-monitor-key-');
$secret = str_repeat('3', 64);
file_put_contents($secretFile, $secret);
putenv('XT_MONITOR_RELAY_KEY_FILE=' . $secretFile);
try {
    $account = new MonitorChannels($db, 7);
    $other = new MonitorChannels($db, 8);
    $camera = ['router_id'=>$router,'network_id'=>$network,'address'=>$ip,'job'=>$job,'port'=>554];
    denied(fn()=>$other->bind($camera),403);
    denied(fn()=>$account->bind(array_replace($camera,['address'=>'192.168.44.126'])),409);
    $bound = $account->bind($camera);
    check($account->bind($camera) === $bound, 'duplicate add created a second channel');
    denied(fn()=>$other->open($bound),403);
    $status['networks'][0]['status'] = 'PORT_ERROR';
    $db->execute('UPDATE router_devices SET status_json=? WHERE id=?', [json_encode($status),$router]);
    $viewer = $account->open($bound)['ticket'];
    [$id,$role,$expires] = explode('.', $viewer);
    check($role==='viewer' && $expires>time() && $expires<=time()+35, 'viewer ticket has wrong scope or TTL');
    check(hash_equals(MonitorChannels::ticket($secret,$id,'viewer',(int)$expires),$viewer),'viewer ticket signature mismatch');
    $task = json_decode($db->fetchOne('SELECT request_json FROM router_console_requests WHERE id=?',[$id])['request_json'],true);
    check($task['address']===$ip && $task['port']===554 && $task['network_id']===$network
        && $task['ticket']===MonitorChannels::ticket($secret,$id,'router',(int)$expires),'router job is not scoped to the discovered camera');
    $db->execute('UPDATE router_network_access SET authorized=0');
    denied(fn()=>$account->open($bound),403);
} finally {
    unlink($secretFile);
    putenv('XT_MONITOR_RELAY_KEY_FILE');
}
echo "camera channel authorization tests passed\n";
