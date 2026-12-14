<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once __DIR__ . '/../../../common/helpers/Schema.php';
use App\Helpers\DesktopApiException;
class UsbBridgeService
{
    const ONLINE_SECONDS=60;
    private $db;
    public function __construct($db)
    {
        $this->db=$db;
        \App\Helpers\Schema::once($db,'usb_bridge',[__FILE__],function()use($db){self::createTables($db);});
    }
    private static function createTables($db)
    {
        $db->execute("CREATE TABLE IF NOT EXISTS usb_bridge_nodes (
            id INT NOT NULL AUTO_INCREMENT PRIMARY KEY, user_id INT NOT NULL, role VARCHAR(8) NOT NULL,
            fingerprint CHAR(64) NOT NULL, name VARCHAR(100) NOT NULL DEFAULT '', zt_ip VARCHAR(15) NOT NULL DEFAULT '',
            lock_present TINYINT NOT NULL DEFAULT 0, phase VARCHAR(16) NOT NULL DEFAULT '', in_use_by CHAR(64) NOT NULL DEFAULT '',
            version VARCHAR(20) NOT NULL DEFAULT '', seen_at DATETIME NOT NULL, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            UNIQUE KEY uk_fingerprint (fingerprint), KEY idx_user (user_id, role)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        $db->execute("CREATE TABLE IF NOT EXISTS usb_bridge_devices (
            host_pin CHAR(64) NOT NULL, device_id CHAR(64) NOT NULL, name VARCHAR(80) NOT NULL,
            present TINYINT NOT NULL DEFAULT 0, phase VARCHAR(16) NOT NULL DEFAULT '', in_use_by CHAR(64) NOT NULL DEFAULT '',
            PRIMARY KEY(host_pin,device_id)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
        $db->execute("CREATE TABLE IF NOT EXISTS usb_bridge_grants (
            host_pin CHAR(64) NOT NULL, device_id CHAR(64) NOT NULL, user_id INT NOT NULL,
            PRIMARY KEY(host_pin,device_id,user_id), KEY idx_grant_user(user_id,host_pin)
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }
    private static function pin($value,$required=false)
    {
        $v=strtoupper(trim((string)$value));
        if(preg_match('/^[0-9A-F]{64}$/',$v))return $v;
        if($required)throw new DesktopApiException('INVALID_INPUT','证书或设备标识格式不对',400);
        return '';
    }
    private static function text($value,$length){return mb_substr(preg_replace('/[\x00-\x1F\x7F]/u','',trim((string)$value)),0,$length);}
    public function report(array $user,array $in)
    {
        $role=(string)($in['role']??'');
        if(!in_array($role,['host','client'],true))throw new DesktopApiException('INVALID_INPUT','role 必须是 host 或 client',400);
        $pin=self::pin($in['fingerprint']??'',true);$ip=trim((string)($in['zt_ip']??''));
        if($ip!==''&&!filter_var($ip,FILTER_VALIDATE_IP,FILTER_FLAG_IPV4))throw new DesktopApiException('INVALID_INPUT','ZeroTier 地址格式不对',400);
        $devices=[];
        if($role==='host'){
            $input=$in['devices']??[];
            if(!is_array($input)||count($input)>64)throw new DesktopApiException('INVALID_INPUT','最多支持 64 把锁',400);
            foreach($input as $d){
                if(!is_array($d))throw new DesktopApiException('INVALID_INPUT','锁信息格式不对',400);
                $id=self::pin($d['id']??'',true);$name=self::text($d['name']??'',80);
                if($name===''||isset($devices[$id]))throw new DesktopApiException('INVALID_INPUT','锁名称为空或标识重复',400);
                $accounts=$d['allowed_accounts']??[];
                if(!is_array($accounts)||count($accounts)>30)throw new DesktopApiException('INVALID_INPUT','每把锁最多授权 30 个账号',400);
                $ids=[];
                foreach($accounts as $account){
                    $account=trim((string)$account);
                    if($account==='')continue;
                    $recipient=$this->db->fetchOne('SELECT id FROM users WHERE username = ?',[$account]);
                    if(!$recipient)throw new DesktopApiException('INVALID_INPUT','授权账号不存在：'.self::text($account,100),400);
                    $ids[(int)$recipient['id']]=true;
                }
                $devices[$id]=['name'=>$name,'present'=>empty($d['present'])?0:1,'phase'=>self::text($d['phase']??'',16),'use'=>self::pin($d['in_use_by']??''),'users'=>array_keys($ids)];
            }
        }
        $this->db->beginTransaction();
        try{
            $this->db->execute('INSERT INTO usb_bridge_nodes (user_id,role,fingerprint,name,zt_ip,lock_present,phase,in_use_by,version,seen_at)
                VALUES (?,?,?,?,?,?,?,?,?,NOW()) ON DUPLICATE KEY UPDATE user_id=VALUES(user_id),role=VALUES(role),name=VALUES(name),zt_ip=VALUES(zt_ip),lock_present=VALUES(lock_present),phase=VALUES(phase),in_use_by=VALUES(in_use_by),version=VALUES(version),seen_at=NOW()',
                [(int)$user['id'],$role,$pin,self::text($in['name']??'',100),$ip,empty($in['lock_present'])?0:1,self::text($in['phase']??'',16),self::pin($in['in_use_by']??''),self::text($in['version']??'',20)]);
            $this->db->execute('DELETE FROM usb_bridge_grants WHERE host_pin = ?',[$pin]);
            $this->db->execute('DELETE FROM usb_bridge_devices WHERE host_pin = ?',[$pin]);
            foreach($devices as $id=>$d){
                $this->db->execute('INSERT INTO usb_bridge_devices (host_pin,device_id,name,present,phase,in_use_by) VALUES (?,?,?,?,?,?)',[$pin,$id,$d['name'],$d['present'],$d['phase'],$d['use']]);
                foreach($d['users'] as $uid)$this->db->execute('INSERT INTO usb_bridge_grants (host_pin,device_id,user_id) VALUES (?,?,?)',[$pin,$id,$uid]);
            }
            $this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
        if($role==='client'){
            $where="n.role='host' AND (n.user_id = ? OR EXISTS (SELECT 1 FROM usb_bridge_grants g WHERE g.host_pin=n.fingerprint AND g.user_id = ?))";
            $params=[(int)$user['id'],(int)$user['id']];
        }else{
            $where="n.role='client' AND (n.user_id = ? OR EXISTS (SELECT 1 FROM usb_bridge_grants g WHERE g.host_pin = ? AND g.user_id=n.user_id))";
            $params=[(int)$user['id'],$pin];
        }
        $rows=$this->db->fetchAll("SELECT n.*, u.username AS account,TIMESTAMPDIFF(SECOND,n.seen_at,NOW()) AS age FROM usb_bridge_nodes n JOIN users u ON u.id=n.user_id WHERE $where ORDER BY n.name,n.id",$params);
        $peers=[];
        foreach($rows as $r){
            $visible=[];
            if($r['role']==='host'){
                foreach($this->db->fetchAll('SELECT d.* FROM usb_bridge_devices d WHERE d.host_pin = ? AND (? = ? OR EXISTS (SELECT 1 FROM usb_bridge_grants g WHERE g.host_pin=d.host_pin AND g.device_id=d.device_id AND g.user_id = ?))',[$r['fingerprint'],(int)$r['user_id'],(int)$user['id'],(int)$user['id']]) as $d){
                    $busy=$this->db->fetchOne('SELECT name FROM usb_bridge_nodes WHERE fingerprint = ?',[$d['in_use_by']]);
                    $visible[]=['id'=>$d['device_id'],'name'=>$d['name'],'present'=>(bool)$d['present'],'phase'=>$d['phase'],'in_use_by'=>$d['in_use_by'],'in_use_name'=>$busy['name']??''];
                }
            }
            if($r['role']==='host' && (int)$r['user_id']!==(int)$user['id']){
                $r['in_use_by']='';$r['lock_present']=0;$r['phase']='Idle';
                foreach($visible as $d){if($d['present'])$r['lock_present']=1;if($d['in_use_by']!==''){$r['in_use_by']=$d['in_use_by'];$r['phase']=$d['phase'];}}
            }
            $busy=$this->db->fetchOne('SELECT name FROM usb_bridge_nodes WHERE fingerprint = ?',[$r['in_use_by']]);
            $peers[]=['fingerprint'=>$r['fingerprint'],'name'=>$r['name'],'zt_ip'=>$r['zt_ip'],'online'=>(int)$r['age']<=self::ONLINE_SECONDS,
                'lock_present'=>(bool)$r['lock_present'],'phase'=>$r['phase'],'in_use_by'=>$r['in_use_by'],'in_use_name'=>$busy['name']??'',
                'account'=>$r['account'],'devices'=>$visible];
        }
        return ['username'=>$user['username'],'peers'=>$peers];
    }
    public function forget(array $user,$fingerprint)
    {
        $pin=strtoupper((string)$fingerprint);
        if(!$this->db->fetchOne('SELECT id FROM usb_bridge_nodes WHERE user_id = ? AND fingerprint = ?',[(int)$user['id'],$pin]))return;
        $this->db->beginTransaction();
        try{
            $this->db->execute('DELETE FROM usb_bridge_grants WHERE host_pin = ?',[$pin]);
            $this->db->execute('DELETE FROM usb_bridge_devices WHERE host_pin = ?',[$pin]);
            $this->db->execute('DELETE FROM usb_bridge_nodes WHERE user_id = ? AND fingerprint = ?',[(int)$user['id'],$pin]);$this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
    }
}
