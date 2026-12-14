<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/account/helpers/WebLoginSession.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
use App\Helpers\Security;
use App\Helpers\WebLoginSession;

class AdminAccountService {
    private $db;
    public function __construct($db) {$this->db=$db;}
    public function user($uid) {
        $u=$this->db->fetchOne('SELECT * FROM users WHERE id=?',[(int)$uid]);
        if(!$u){throw new \InvalidArgumentException('账号不存在');}return $u;
    }
    public function profile($uid,$name,$zerotierId='') {
        $name=trim((string)$name);
        if($name===''||mb_strlen($name)>50||preg_match('/[\x00-\x1f\x7f]/u',$name)){throw new \InvalidArgumentException('显示名称须为 1 至 50 个字符');}
        $u=$this->user($uid);
        if(!array_key_exists('name',$u)){$this->db->execute('ALTER TABLE users ADD COLUMN name VARCHAR(255) DEFAULT NULL');}
        $address=\App\Helpers\UserZerotier::normalize($zerotierId);
        if($address===''){$this->db->execute('UPDATE users SET name=? WHERE id=?',[$name,(int)$uid]);return $this->user($uid);}
        if(!\App\Helpers\UserZerotier::valid($address)){throw new \InvalidArgumentException('ZeroTier 用户 ID 须为 10 位十六进制字符（0–9、a–f）');}
        \App\Helpers\Schema::ensure($this->db);
        $this->db->beginTransaction();
        try{
            $u=$this->db->fetchOne('SELECT * FROM users WHERE id=? FOR UPDATE',[(int)$uid]);
            if(!$u){throw new \InvalidArgumentException('账号不存在');}
            $primary=\App\Helpers\UserZerotier::normalize($u['zerotier_id']??'');
            if($primary!==''&&$primary!==$address){throw new \InvalidArgumentException('当前账号已绑定 ZeroTier ID，不能在个人资料中更换');}
            $owner=\App\Helpers\UserZerotier::ownerId($this->db,$address);
            if($owner!==null&&$owner!==(int)$uid){throw new \InvalidArgumentException('该 ZeroTier ID 已绑定其他账号');}
            \App\Helpers\UserZerotier::bind($this->db,(int)$uid,$address,'');
            $this->db->execute('UPDATE users SET name=? WHERE id=?',[$name,(int)$uid]);
            $this->db->commit();
        }catch(\Throwable $e){
            if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}
            if(($e instanceof \PDOException&&$e->getCode()==='23000')||$e->getMessage()==='ZT_ADDRESS_TAKEN'){throw new \InvalidArgumentException('该 ZeroTier ID 已绑定其他账号');}throw $e;
        }
        return $this->user($uid);
    }
    private function optional($sql,$params=[],$read=false) {
        try {return $read?$this->db->fetchAll($sql,$params):$this->db->execute($sql,$params);}
        catch(\PDOException $e){if($e->getCode()!=='42S02'){throw $e;}return $read?[]:0;}
    }
    public static function verifyPassword($plain,$hash) {
        // 兼容旧注册流程存储经过 sanitize 的密码；新密码始终按原文哈希。
        return Security::verifyPassword((string)$plain,$hash)||Security::verifyPassword(Security::sanitize((string)$plain),$hash);
    }
    public function password($uid,$old,$new,$confirm) {
        $old=(string)$old;$new=(string)$new;$confirm=(string)$confirm;
        if(strlen($new)<8||strlen($new)>72){throw new \InvalidArgumentException('新密码须为 8 至 72 字节');}
        if($new!==$confirm){throw new \InvalidArgumentException('两次新密码输入不一致');}
        WebLoginSession::ensure($this->db);
        $this->db->beginTransaction();
        try {
            $u=$this->db->fetchOne('SELECT * FROM users WHERE id=? FOR UPDATE',[(int)$uid]);
            if(!$u||!self::verifyPassword($old,$u['password'])){throw new \InvalidArgumentException('原密码不正确',1001);}
            if(self::verifyPassword($new,$u['password'])){throw new \InvalidArgumentException('新密码不能与原密码相同');}
            $hash=$this->storePassword($uid,$new);
            $this->db->commit();return $hash;
        }catch(\Throwable $e){if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}throw $e;}
    }
    /** 邮箱验证后设置新密码：调用方需已开启事务并核销验证码。 */
    public function resetPassword($uid,$new,$confirm) {
        $new=(string)$new;$confirm=(string)$confirm;
        if(strlen($new)<8||strlen($new)>72){throw new \InvalidArgumentException('新密码须为 8 至 72 字节');}
        if($new!==$confirm){throw new \InvalidArgumentException('两次新密码输入不一致');}
        $u=$this->db->fetchOne('SELECT id FROM users WHERE id=? FOR UPDATE',[(int)$uid]);
        if(!$u){throw new \InvalidArgumentException('账号不存在');}
        return $this->storePassword($uid,$new);
    }
    /** 写入新密码并撤销该账号全部网页、桌面登录。 */
    private function storePassword($uid,$new) {
        $hash=Security::hashPassword($new);
        $this->db->execute('UPDATE users SET password=? WHERE id=?',[$hash,(int)$uid]);
        $this->optional('UPDATE web_login_sessions SET revoked_at=NOW() WHERE user_id=? AND revoked_at IS NULL',[(int)$uid]);
        $this->optional('UPDATE desktop_tokens SET revoked_at=NOW() WHERE user_id=? AND revoked_at IS NULL',[(int)$uid]);
        $this->optional('DELETE FROM assist_sessions WHERE user_id=?',[(int)$uid]);
        $this->optional('UPDATE desktop_web_tickets SET used_at=NOW() WHERE user_id=? AND used_at IS NULL',[(int)$uid]);
        return $hash;
    }
    public function devices($uid,$sessionId) {
        WebLoginSession::ensure($this->db);
        $rows=[];
        foreach($this->db->fetchAll('SELECT * FROM web_login_sessions WHERE user_id=? AND revoked_at IS NULL ORDER BY last_seen_at DESC',[(int)$uid]) as $s){
            $rows[]=['kind'=>'web','key'=>$s['session_hash'],'name'=>self::browser($s['user_agent']),'detail'=>$s['ip_address'],'created'=>$s['created_at'],'seen'=>$s['last_seen_at'],'expires'=>null,'current'=>hash_equals(WebLoginSession::hash($sessionId),$s['session_hash'])];
        }
        foreach($this->optional('SELECT id,device_name,product,created_at,last_used_at,expires_at FROM desktop_tokens WHERE user_id=? AND revoked_at IS NULL AND expires_at>NOW() ORDER BY last_used_at DESC',[(int)$uid],true) as $s){
            $rows[]=['kind'=>'desktop','key'=>$s['id'],'name'=>$s['device_name']?:'未命名电脑','detail'=>$s['product']==='storaged'?'XT 储存端':'XT 用户端','created'=>$s['created_at'],'seen'=>$s['last_used_at'],'expires'=>$s['expires_at'],'current'=>false];
        }
        foreach($this->optional('SELECT token_hash,created_at,expires_at FROM assist_sessions WHERE user_id=? AND expires_at>NOW() ORDER BY created_at DESC',[(int)$uid],true) as $s){
            $rows[]=['kind'=>'assist','key'=>$s['token_hash'],'name'=>'XT远程修复助手','detail'=>'协助端登录','created'=>$s['created_at'],'seen'=>null,'expires'=>$s['expires_at'],'current'=>false];
        }
        return $rows;
    }
    public static function browser($agent) {
        $browser='浏览器';foreach(['Edg/'=>'Edge','Firefox/'=>'Firefox','Chrome/'=>'Chrome','Safari/'=>'Safari'] as $needle=>$label){if(strpos($agent,$needle)!==false){$browser=$label;break;}}
        $os='';foreach(['Windows'=>'Windows','Android'=>'Android','iPhone'=>'iPhone','iPad'=>'iPad','Macintosh'=>'macOS','Linux'=>'Linux'] as $needle=>$label){if(strpos($agent,$needle)!==false){$os=$label;break;}}
        return trim($browser.' '.$os);
    }
    public function revoke($uid,$kind,$key) {
        if($kind==='web'&&preg_match('/^[a-f0-9]{64}$/D',(string)$key)){return WebLoginSession::revoke($this->db,$uid,$key);}
        if($kind==='desktop'&&ctype_digit((string)$key)){
            $this->db->beginTransaction();try {
                $n=$this->db->execute('UPDATE desktop_tokens SET revoked_at=NOW() WHERE id=? AND user_id=? AND revoked_at IS NULL',[(int)$key,(int)$uid]);
                $this->optional('UPDATE desktop_web_tickets SET used_at=NOW() WHERE token_id=? AND user_id=? AND used_at IS NULL',[(int)$key,(int)$uid]);
                $this->db->commit();return $n>0;
            }catch(\Throwable $e){if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}throw $e;}
        }
        if($kind==='assist'&&preg_match('/^[a-f0-9]{64}$/D',(string)$key)){return $this->optional('DELETE FROM assist_sessions WHERE token_hash=? AND user_id=?',[$key,(int)$uid])>0;}
        throw new \InvalidArgumentException('设备参数不正确');
    }
}
