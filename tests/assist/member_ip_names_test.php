<?php
// Isolated SQLite fixtures and a synthetic controller member list.
require_once __DIR__ . '/../../app/modules/assist/services/MemberIpNameService.php';

use App\Helpers\Schema;
use App\Services\MemberIpNameService;

class MemberIpNamesTestDb {
    private $pdo;

    public function __construct() {
        $this->pdo = new PDO('sqlite::memory:');
        $this->pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $this->pdo->exec("
            CREATE TABLE networks(network_id TEXT PRIMARY KEY, api_url TEXT, api_key TEXT);
            CREATE TABLE network_members(network_id TEXT, member_id TEXT, member_name TEXT);
            CREATE TABLE user_zerotier_nodes(address TEXT, user_id INTEGER);
            CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT, zerotier_id TEXT);
            INSERT INTO networks VALUES ('1234567890abcdef', 'http://fixture.local', 'test');
            INSERT INTO network_members VALUES
                ('1234567890abcdef', 'abcd000001', '分公司电脑'),
                ('1234567890abcdef', 'abcd000003', ''),
                ('1234567890abcdef', '1234567890', '数字节点'),
                ('1234567890abcdee', 'abcd000004', '另一张网的备注');
            INSERT INTO user_zerotier_nodes VALUES ('abcd000001', 1);
            INSERT INTO users VALUES (1, '网站账号姓名', 'abcd000001');
        ");
    }

    public function fetchOne($sql, $params) {
        return $this->fetchAll($sql, $params)[0] ?? null;
    }

    public function fetchAll($sql, $params) {
        $query = $this->pdo->prepare($sql);
        $query->execute($params);
        return $query->fetchAll(PDO::FETCH_ASSOC);
    }
}

class MemberIpNamesTestService extends MemberIpNameService {
    protected function members($network, $nwid) {
        if ($nwid !== '1234567890abcdef' || $network['api_key'] !== 'test') {
            throw new RuntimeException('wrong controller selected');
        }
        return [
            [
                'nodeId' => 'ABCD000001',
                'name' => '控制器旧备注',
                'ipAssignments' => ['10.90.2.7', '10.90.2.8', '2001:0DB8::0002', '2001:db8::2', 'not-an-ip'],
            ],
            ['nodeId' => 'abcd000002', 'ipAssignments' => ['::ffff:10.90.2.7']],
            ['nodeId' => 'abcd000003', 'name' => '已在面板清除的备注', 'ipAssignments' => ['10.90.2.9']],
            ['nodeId' => 'abcd000004', 'name' => '控制器成员', 'ipAssignments' => ['10.90.2.10']],
            ['nodeId' => 'abcd000005', 'name' => 'ABCD000005', 'ipAssignments' => ['10.90.2.11']],
            ['nodeId' => '1234567890', 'ipAssignments' => []],
        ];
    }
}

function check($value, $message) {
    if (!$value) {
        throw new RuntimeException($message);
    }
}

$ensured = new ReflectionProperty(Schema::class, 'ensured');
$ensured->setValue(null, true);
$service = new MemberIpNamesTestService(new MemberIpNamesTestDb());
$legacy = $service->ipNames('1234567890abcdef');
$maps = $service->nameMaps('1234567890ABCDEF', true);
check($legacy === $maps['ip_names'], 'opt-in altered the existing IP name map');
check($legacy['10.90.2.8'] === '网站账号姓名', 'legacy account-name precedence changed');
check(!isset($legacy['10.90.2.10']), 'controller fallback entered the legacy map');
check($service->nameMaps('1234567890abcdef', false)['device_names'] === [], 'non-opt-in built device data');

$devices = $maps['device_names'];
check($devices['abcd000001'] === ['name' => '分公司电脑', 'ips' => ['10.90.2.8', '2001:db8::2']],
    'panel alias precedence, IP validation, or duplicate ownership not preserved');
check(!isset($devices['abcd000003']), 'an explicitly cleared panel alias was restored from the controller');
check($devices['abcd000004'] === ['name' => '控制器成员', 'ips' => ['10.90.2.10']],
    'controller fallback or network scoping failed');
check(!isset($devices['abcd000005']), 'bare node ID was treated as an alias');
check($devices['1234567890'] === ['name' => '数字节点', 'ips' => []], 'node with no assigned address is missing');
$jsonNames = json_decode(json_encode((object) $devices));
check(isset($jsonNames->{'1234567890'}), 'numeric node ID did not stay a JSON object key');

echo "PASS: legacy account names, network-scoped node aliases, duplicate and invalid addresses, controller fallback, explicit clear and JSON key shape\n";
