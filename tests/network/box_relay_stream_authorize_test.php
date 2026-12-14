<?php
// Exercise the controller without production configuration, credentials or DB access.
declare(strict_types=1);

$root = sys_get_temp_dir().'/xtbox-stream-auth-'.bin2hex(random_bytes(8));
mkdir($root, 0700);
define('ROOT_DIR', $root);
define('APP_DIR', $root.'/app');
define('DB_DIR', $root.'/db');
mkdir(DB_DIR, 0700);
mkdir($root.'/config', 0700);
symlink(dirname(__DIR__,2).'/app', APP_DIR);
file_put_contents(DB_DIR.'/Connection.php', '<?php /* test stub defined by the harness */');

class Connection {
    public static PDO $pdo;
    public static int $reads = 0;
    public static function getInstance(): self { return new self; }
    public function fetchOne($sql,$args) {
        ++self::$reads;
        $q=self::$pdo->prepare($sql);
        $q->execute($args);
        return $q->fetch(PDO::FETCH_ASSOC);
    }
    public function fetchAll($sql,$args) {
        $q=self::$pdo->prepare($sql);
        $q->execute($args);
        return $q->fetchAll(PDO::FETCH_ASSOC);
    }
}

class IsolatedRelayApi {
    public static array $network;
    public static array $bulk;
    public static bool $supported = true;
    public function __construct($url,$key) {}
    public function getRelayNetworkFresh($net) { return self::$network; }
    public function getRelayMembersFresh($net) {
        if (!self::$supported) { throw new RuntimeException('bulk endpoint unavailable'); }
        return self::$bulk;
    }
}
class_alias(IsolatedRelayApi::class, 'App\\Helpers\\ZeroTierApi');
require APP_DIR.'/modules/network/controllers/BoxRelayDirectoryController.php';

function attempt(array $overrides, int $expectedStatus, array $expectedBody): void
{
    global $token;
    $_SERVER = $overrides + ['REMOTE_ADDR'=>'127.0.0.1', 'HTTP_AUTHORIZATION'=>'Bearer '.$token, 'CONTENT_LENGTH'=>'0'];
    ob_start();
    (new BoxRelayDirectoryController)->streamAuthorize();
    $body=json_decode(ob_get_clean(),true,4,JSON_THROW_ON_ERROR);
    if (http_response_code() !== $expectedStatus || $body !== $expectedBody) {
        throw new RuntimeException('Unexpected stream authorization response (HTTP '.http_response_code().', expected '.$expectedStatus.')');
    }
}

try {
    $config = $root.'/config/box-server-relay.php';
    $token = bin2hex(random_bytes(32));
    $until = time()+70;
    Connection::$pdo = new PDO('sqlite::memory:');
    Connection::$pdo->exec('CREATE TABLE box_relay_devices (network_id TEXT,node_id TEXT,token_hash TEXT,previous_hash TEXT,expires_at INT,previous_expiry INT)');
    $claim=['network_id'=>'a123456789abcdef','node_id'=>'b123456789','expires_at'=>$until];
    Connection::$pdo->prepare('INSERT INTO box_relay_devices VALUES(?,?,?,NULL,?,0)')->execute(
        [$claim['network_id'],$claim['node_id'],hash('sha256',$token),$until]);
    attempt([],503,['code'=>'UNAVAILABLE']);
    file_put_contents($config, '<?php return 1;');
    attempt([],503,['code'=>'UNAVAILABLE']);
    file_put_contents($config, '<?php return true;');
    attempt(['REMOTE_ADDR'=>'192.0.2.5','HTTP_X_FORWARDED_FOR'=>'127.0.0.1'],403,['code'=>'DENIED']);
    attempt(['HTTP_AUTHORIZATION'=>''],401,['code'=>'DENIED']);
    attempt(['HTTP_AUTHORIZATION'=>'Bearer bogus'],401,['code'=>'DENIED']);
    attempt(['QUERY_STRING'=>'node_id=b123456789'],400,['code'=>'INVALID_INPUT']);
    attempt(['CONTENT_LENGTH'=>'1'],400,['code'=>'INVALID_INPUT']);
    if (Connection::$reads !== 0) { throw new RuntimeException('Early rejection performed a DB lookup'); }
    attempt(['REMOTE_ADDR'=>'::1','CONTENT_LENGTH'=>''],200,$claim);
    attempt(['HTTP_AUTHORIZATION'=>'Bearer '.bin2hex(random_bytes(32))],401,['code'=>'DENIED']);
    foreach ([
        ['network_id'=>'*','node_id'=>$claim['node_id']],
        ['network_id'=>$claim['network_id']],
        ['network_id'=>$claim['network_id'],'node_id'=>$claim['node_id'],'all'=>true],
    ] as $invalid) {
        file_put_contents($config, '<?php return '.var_export($invalid,true).';');
        attempt([],503,['code'=>'UNAVAILABLE']);
    }
    $pilot = ['network_id'=>$claim['network_id'],'node_id'=>$claim['node_id']];
    file_put_contents($config, '<?php return '.var_export($pilot,true).';');
    attempt([],200,$claim);
    foreach ([['eeeeeeeeeeeeeeee',$claim['node_id']],[$claim['network_id'],'dddddddddd']] as [$net,$node]) {
        $other = bin2hex(random_bytes(32));
        Connection::$pdo->prepare('INSERT INTO box_relay_devices VALUES(?,?,?,NULL,?,0)')->execute(
            [$net,$node,hash('sha256',$other),$until]);
        attempt(['HTTP_AUTHORIZATION'=>'Bearer '.$other],403,['code'=>'DENIED']);
    }
    $bucket=$root.'/logs/box-relay-rate/'.hash('sha256','stream-authorize').'.json';
    file_put_contents($bucket,json_encode(array_fill(0,600,time())));
    attempt([],429,['code'=>'RATE_LIMIT']);
    if (Connection::$reads !== 5) { throw new RuntimeException('Unexpected number of token lookups'); }
    file_put_contents($bucket,'[]');
    Connection::$pdo->sqliteCreateFunction('NOW',fn()=>time());
    Connection::$pdo->sqliteCreateFunction('UNIX_TIMESTAMP',fn($value)=>$value);
    Connection::$pdo->exec('CREATE TABLE networks(network_id TEXT,server_id INT,api_url TEXT,api_key TEXT,expiry_date INT,lifecycle_status TEXT,deleted_at INT);
        CREATE TABLE network_members(network_id TEXT, member_id TEXT, authorization_status INT, expiry_at INT)');
    Connection::$pdo->prepare("INSERT INTO networks VALUES(?,1,'stub','test-only',NULL,'active',NULL)")->execute([$claim['network_id']]);
    $network = ['nwid'=>$claim['network_id'],'private'=>true,'rules'=>[['type'=>'ACTION_ACCEPT']]];
    $source = ['nwid'=>$claim['network_id'],'id'=>$claim['node_id'],'authorized'=>true,'ipAssignments'=>['10.11.12.1']];
    $destination = ['nwid'=>$claim['network_id'],'id'=>'dd11111111','authorized'=>true,'ipAssignments'=>['10.11.12.2']];
    $bulk = ['data'=>[$source,$destination],'meta'=>['totalCount'=>2,'authorizedCount'=>2]];
    IsolatedRelayApi::$network = $network;
    IsolatedRelayApi::$bulk = $bulk;
    $header = ['HTTP_X_XT_RELAY_TARGET'=>'10.11.12.2:54321'];
    $bound = $claim + ['target'=>$header['HTTP_X_XT_RELAY_TARGET'],'target_node_id'=>$destination['id']];
    attempt($header,200,$bound); // B never registered with the box directory.
    foreach (['','10.11.12.02:80','10.11.12.2:080','10.11.12.2:0','10.11.12.2:65536','example.test:80','10.11.12.2:80,10.11.12.3:80'] as $bad) {
        attempt(['HTTP_X_XT_RELAY_TARGET'=>$bad],400,['code'=>'INVALID_INPUT']);
    }
    foreach (['127.0.0.1:443','169.254.169.254:80','224.0.0.1:443','10.11.12.1:80','10.11.12.10:80'] as $bad) {
        attempt(['HTTP_X_XT_RELAY_TARGET'=>$bad],403,['code'=>'DENIED']);
    }
    IsolatedRelayApi::$network['rules'][] = ['type'=>'ACTION_DROP'];
    attempt($header,403,['code'=>'POLICY']);
    IsolatedRelayApi::$network = $network;
    IsolatedRelayApi::$network['private'] = false;
    attempt($header,403,['code'=>'POLICY']);
    IsolatedRelayApi::$network = $network;
    foreach ([0,1] as $index) {
        IsolatedRelayApi::$bulk = $bulk;
        IsolatedRelayApi::$bulk['data'][$index]['authorized'] = false;
        IsolatedRelayApi::$bulk['meta']['authorizedCount'] = 1;
        attempt($header,403,['code'=>'DENIED']);
        IsolatedRelayApi::$bulk = $bulk;
        IsolatedRelayApi::$bulk['data'][$index]['authenticationExpiryTime'] = (time()-10)*1000;
        attempt($header,403,['code'=>'DENIED']);
    }
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$network['ssoEnabled'] = true;
    attempt($header,403,['code'=>'DENIED']);
    IsolatedRelayApi::$network = $network;
    IsolatedRelayApi::$bulk['data'][0]['ipAssignments'][] = '10.11.12.2';
    attempt($header,403,['code'=>'DENIED']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['meta']['totalCount'] = 3;
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['meta']['authorizedCount'] = 1;
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['data']=array_fill(0,257,$source);
    IsolatedRelayApi::$bulk['meta']['totalCount']=257;
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['data'][1]['ipAssignments']=[['ip'=>'10.11.12.2']];
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['data'][1]['nwid'] = 'eeeeeeeeeeeeeeee';
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$supported = false;
    attempt($header,503,['code'=>'UNAVAILABLE']);
    IsolatedRelayApi::$supported = true;
    $early=time()+30;
    IsolatedRelayApi::$bulk['data'][1]['authenticationExpiryTime'] = $early*1000;
    attempt($header,200,array_replace($bound,['expires_at'=>$early]));
    IsolatedRelayApi::$bulk = $bulk;
    IsolatedRelayApi::$bulk['data'][1]['id'] = 'dd22222222';
    attempt($header,200,array_replace($bound,['target_node_id'=>'dd22222222']));
    IsolatedRelayApi::$bulk = $bulk;
    $account=Connection::$pdo->prepare('INSERT INTO network_members VALUES(?,?,?,?)');
    $account->execute([$claim['network_id'],$destination['id'],1,$early]);
    attempt($header,200,array_replace($bound,['expires_at'=>$early]));
    $account->execute([$claim['network_id'],$source['id'],0,null]);
    attempt($header,403,['code'=>'DENIED']);
    Connection::$pdo->exec('DELETE FROM network_members');
    $account->execute([$claim['network_id'],$destination['id'],0,null]);
    attempt($header,403,['code'=>'DENIED']);
    Connection::$pdo->exec('DELETE FROM network_members');
    Connection::$pdo->exec("UPDATE networks SET lifecycle_status='expired'");
    attempt($header,403,['code'=>'DENIED']);
    $busy=[];
    for ($i=0;$i<2;++$i) {
        $busy[$i]=fopen($root.'/logs/box-relay-rate/dynamic-slot-'.$i,'c');
        flock($busy[$i],LOCK_EX);
    }
    attempt($header,429,['code'=>'RATE_LIMIT']);
    foreach ($busy as $handle) { fclose($handle); }
    echo "PASS static and dynamic stream auth, bound destination, TCP address validation, full snapshot, revocation, policy, expiry, pilot and concurrency limits\n";
} finally {
    if (isset($bucket) && is_file($bucket)) { unlink($bucket); }
    foreach (glob($root.'/logs/box-relay-rate/dynamic-slot-*') ?: [] as $file) { unlink($file); }
    if (is_dir($root.'/logs/box-relay-rate')) { rmdir($root.'/logs/box-relay-rate'); }
    if (is_dir($root.'/logs')) { rmdir($root.'/logs'); }
    if (isset($config) && is_file($config)) { unlink($config); }
    unlink(APP_DIR);
    unlink(DB_DIR.'/Connection.php');
    rmdir(DB_DIR);
    rmdir($root.'/config');
    rmdir($root);
}
