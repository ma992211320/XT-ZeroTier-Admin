<?php
// All identities are freshly generated and all SQL state is in memory.
namespace App\Helpers {
    class ZeroTierApi {
        public static array $network;
        public static array $member;
        public function __construct($url, $token) {}
        public function getMemberFresh($net, $node) {return self::$member;}
        public function getNetworkInfo($net, $fresh) {return $fresh ? self::$network : null;}
    }
}
namespace {
    use App\Helpers\DesktopApiException;
    use App\Helpers\ZeroTierApi;
    use App\Services\BoxRelayDirectory as Directory;
    define('APP_DIR',dirname(__DIR__,2).'/app');
    define('CONFIG_DIR', sys_get_temp_dir().'/xtbox-directory-test-'.bin2hex(random_bytes(8)));
    mkdir(CONFIG_DIR,0700);
    register_shutdown_function(static function() {
        $file = CONFIG_DIR.'/box-server-relay.php';
        if (is_file($file)) { unlink($file); }
        rmdir(CONFIG_DIR);
    });
    require_once APP_DIR.'/modules/network/services/BoxRelayDirectory.php';

    function checkDirectory(bool $ok,string $what): void {
        if (!$ok) {throw new \RuntimeException($what);}
    }
    function rejectDirectory(callable $fn,int $http): void {
        try { $fn(); } catch (DesktopApiException $e) {checkDirectory($e->httpStatus===$http,'unexpected code '.$e->errorCode);return;}
        throw new \RuntimeException('expected rejection');
    }
    final class DirectoryDb {
        public PDO $p;
        function __construct() {
            $this->p=new PDO('sqlite::memory:',null,null,[PDO::ATTR_ERRMODE=>PDO::ERRMODE_EXCEPTION,PDO::ATTR_DEFAULT_FETCH_MODE=>PDO::FETCH_ASSOC]);
            $this->p->sqliteCreateFunction('NOW',fn()=>time());
            $this->p->sqliteCreateFunction('UNIX_TIMESTAMP',fn($t)=>$t);
            $this->p->exec('CREATE TABLE networks(network_id TEXT, server_id INT, api_url TEXT, api_key TEXT, expiry_date INT, lifecycle_status TEXT, deleted_at INT);
                CREATE TABLE network_members(network_id TEXT,member_id TEXT,authorization_status INT,expiry_at INT);
                CREATE TABLE box_relay_devices(network_id TEXT,node_id TEXT,ip TEXT,public_key TEXT,token_hash TEXT,previous_hash TEXT,issued_at INT DEFAULT 0,expires_at INT DEFAULT 0,previous_expiry INT, PRIMARY KEY(network_id,node_id));');
        }
        function query($sql,$args=[]){
            $sql=str_replace([' FOR UPDATE','ON DUPLICATE KEY UPDATE node_id=VALUES(node_id)'],['','ON CONFLICT DO NOTHING'],$sql);
            $q=$this->p->prepare($sql);$q->execute($args);return $q;
        }
        function execute($sql,$args=[]) {return $this->query($sql,$args)->rowCount();}
        function fetchOne($sql,$args=[]) {return $this->query($sql,$args)->fetch();}
        function fetchAll($sql,$args=[]) {return $this->query($sql,$args)->fetchAll();}
        function beginTransaction() {$this->p->beginTransaction();}
        function commit() {$this->p->commit();}
        function rollBack() {$this->p->rollBack();}
    }
    $db=new DirectoryDb;
    $net='abcdef1234000001';$node='12aabbccdd';$ip='10.43.21.8';$key=bin2hex(random_bytes(32));
    $db->execute("INSERT INTO networks VALUES(?,1,'stub','development-only',NULL,'active',NULL)",[$net]);
    $kp=sodium_crypto_sign_keypair();
    $identity=$node.':0:'.bin2hex(random_bytes(32).sodium_crypto_sign_publickey($kp));
    ZeroTierApi::$network=['nwid'=>$net,'private'=>true,'rules'=>[['type'=>'ACTION_ACCEPT']]];
    ZeroTierApi::$member=['nwid'=>$net,'identity'=>$identity,'authorized'=>true,'ipAssignments'=>[$ip]];
    $body=['network_id'=>$net,'node_id'=>$node,'ip'=>$ip,'public_key'=>$key];
    $body+=Directory::challenge($db,$body);
    $msg=implode("\n",['XTBOX-RELAY-1',$net,$node,$ip,$key,$body['challenge']]);
    $digest=substr(hash('sha512',$msg,true),0,32);
    $body['signature']=bin2hex(sodium_crypto_sign_detached($digest,sodium_crypto_sign_secretkey($kp)).$digest);
    rejectDirectory(fn()=>Directory::exchange($db,array_merge($body,['ip'=>'10.43.21.9'])),403);
    rejectDirectory(fn()=>Directory::exchange($db,array_merge($body,['public_key'=>bin2hex(random_bytes(32))])),403);
    ZeroTierApi::$network['rules'][]=['type'=>'ACTION_DROP'];
    rejectDirectory(fn()=>Directory::exchange($db,$body),403);
    array_pop(ZeroTierApi::$network['rules']);
    ZeroTierApi::$network['ssoEnabled']=true;
    rejectDirectory(fn()=>Directory::exchange($db,$body),403);
    unset(ZeroTierApi::$network['ssoEnabled']);
    ZeroTierApi::$member['authorized']=false;
    rejectDirectory(fn()=>Directory::exchange($db,$body),403);
    ZeroTierApi::$member['authorized']=true;
    $db->execute('INSERT INTO network_members VALUES(?,?,0,NULL)',[$net,$node]);
    rejectDirectory(fn()=>Directory::exchange($db,$body),403);
    $expiry=time()+47;
    $db->execute('UPDATE network_members SET authorization_status=1,expiry_at=?',[$expiry]);
    $grant=Directory::exchange($db,$body);
    checkDirectory($grant['expires_at']===$expiry && $grant['members'][0]['public_key']===$key,'lease or directory incorrect');
    checkDirectory($grant['server_relay'] === false,'missing config enabled the TCP relay');
    checkDirectory(Directory::authenticate($db,$grant['token'])['node_id']===$node,'token lost device identity');
    rejectDirectory(fn()=>Directory::exchange($db,$body),409);
    rejectDirectory(fn()=>Directory::authenticate($db,str_repeat('0',64)),401);
    $nextToken=bin2hex(random_bytes(32));
    $db->execute('UPDATE box_relay_devices SET previous_hash=token_hash,previous_expiry=?,token_hash=?,expires_at=?',
        [$expiry,hash('sha256',$nextToken),$expiry+20]);
    checkDirectory((int)Directory::authenticate($db,$grant['token'])['expires_at']===$expiry,'rotation extended the previous bearer');
    checkDirectory((int)Directory::authenticate($db,$nextToken)['expires_at']===$expiry+20,'new bearer lost its own lease');
    $db->execute('UPDATE box_relay_devices SET expires_at=?',[$expiry-10]);
    checkDirectory((int)Directory::authenticate($db,$grant['token'])['expires_at']===$expiry-10,'rotation ignored a shorter current grant');
    $db->execute('UPDATE box_relay_devices SET expires_at=0');
    rejectDirectory(fn()=>Directory::authenticate($db,$grant['token']),401);
    $pilotNetwork='abcdef1234000002';
    $pilotNode='12aabbcc01';
    $db->execute("INSERT INTO networks VALUES(?,1,'stub','development-only',NULL,'active',NULL)",[$pilotNetwork]);
    file_put_contents(CONFIG_DIR.'/box-server-relay.php', '<?php return '.var_export(['network_id'=>$pilotNetwork,'node_id'=>$pilotNode],true).';');
    $freshExchange = static function(string $network, string $device) use ($db,$kp,$ip,$key): array {
        ZeroTierApi::$network['nwid']=$network;
        ZeroTierApi::$member['nwid']=$network;
        ZeroTierApi::$member['identity']=$device.':0:'.bin2hex(random_bytes(32).sodium_crypto_sign_publickey($kp));
        $request=['network_id'=>$network,'node_id'=>$device,'ip'=>$ip,'public_key'=>$key];
        $request+=Directory::challenge($db,$request);
        $digest=substr(hash('sha512',implode("\n",['XTBOX-RELAY-1',$network,$device,$ip,$key,$request['challenge']]),true),0,32);
        $request['signature']=bin2hex(sodium_crypto_sign_detached($digest,sodium_crypto_sign_secretkey($kp)).$digest);
        return Directory::exchange($db,$request);
    };
    checkDirectory($freshExchange($pilotNetwork,$pilotNode)['server_relay']===true,'pilot not advertised');
    checkDirectory($freshExchange($pilotNetwork,'12aabbcc02')['server_relay']===false,'capability advertised to another node');
    checkDirectory($freshExchange($net,$pilotNode)['server_relay']===false,'capability advertised in another network');
    file_put_contents(CONFIG_DIR.'/box-server-relay.php', '<?php return true;');
    checkDirectory($freshExchange($net,'12aabbcc03')['server_relay']===true,'global opt-in lost compatibility');
    echo "PASS directory proof, policy, expiry, replay, membership, bearer identity and scoped TCP capability\n";
}
