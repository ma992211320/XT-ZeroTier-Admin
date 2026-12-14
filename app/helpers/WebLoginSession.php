<?php
namespace App\Helpers;

/** 网页登录登记：只存会话 ID 哈希，撤销后在下一次网站请求时失效。 */
class WebLoginSession {
    public static function ensure($db) {
        try { $db->fetchOne('SELECT session_hash FROM web_login_sessions LIMIT 1'); }
        catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') {throw $e;}
            $db->execute(file_get_contents(DB_DIR.'/migrations/20261021_web_sessions.sql'));
        }
    }
    public static function hash($id) {return hash('sha256',(string)$id);}
    public static function validate($db, array &$session, $sessionId, array $request) {
        self::ensure($db);
        $uid=(int)($session['user']['id']??0);
        $fresh=$db->fetchOne('SELECT * FROM users WHERE id=?',[$uid]);
        if (!$fresh || !isset($session['user']['password']) || !hash_equals((string)$fresh['password'],(string)$session['user']['password'])) {return false;}
        $hash=self::hash($sessionId);
        $row=$db->fetchOne('SELECT user_id,last_seen_at,revoked_at FROM web_login_sessions WHERE session_hash=?',[$hash]);
        if ($row && ((int)$row['user_id']!==$uid || !empty($row['revoked_at']))) {return false;}
        if (!$row) {
            $db->execute('INSERT INTO web_login_sessions(session_hash,user_id,ip_address,user_agent) VALUES (?,?,?,?)',
                [$hash,$uid,substr((string)($request['REMOTE_ADDR']??''),0,45),mb_substr((string)($request['HTTP_USER_AGENT']??''),0,255)]);
        } elseif (time()-(strtotime($row['last_seen_at'])?:0)>=60) {
            $db->execute('UPDATE web_login_sessions SET last_seen_at=NOW() WHERE session_hash=? AND revoked_at IS NULL',[$hash]);
        }
        foreach (['username','email','name','role'] as $key) {if(array_key_exists($key,$fresh)){$session['user'][$key]=$fresh[$key];}}
        return true;
    }
    public static function revoke($db,$uid,$hash) {
        return $db->execute('UPDATE web_login_sessions SET revoked_at=NOW() WHERE session_hash=? AND user_id=? AND revoked_at IS NULL',[$hash,(int)$uid])>0;
    }
    public static function clear() {
        $_SESSION=[];
        if (ini_get('session.use_cookies')) {
            $p=session_get_cookie_params();setcookie(session_name(),'',time()-3600,$p['path'],$p['domain'],$p['secure'],$p['httponly']);
        }
        if(session_status()===PHP_SESSION_ACTIVE){session_destroy();}
    }
}
