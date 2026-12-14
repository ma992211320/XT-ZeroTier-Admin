<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/modules/assist/services/AssistAccessService.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/account/helpers/LoginAttempts.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
use App\Services\AssistAccessService;
use App\Helpers\Security;
use App\Helpers\LoginAttempts;
use App\Helpers\AssistToken;
use App\Helpers\DesktopApiException;
class AssistAccessController {
    private $db;
    private $service;
    public function __construct() { $this->db=Connection::getInstance(); $this->service=new AssistAccessService($this->db); }
    private function json($code,$body) {
        http_response_code($code);header('Content-Type: application/json; charset=utf-8');header('Cache-Control: no-store');
        echo json_encode($body,JSON_UNESCAPED_UNICODE);exit;
    }
    private function run($fn) {
        try {
            $this->service->settings();
            if (!AssistToken::assertRateLimit('assist-access',600)) {throw new DesktopApiException('RATE_LIMIT','操作过于频繁，请稍后再试',429);}
            $this->json(200,['ok'=>true,'data'=>$fn()]);
        } catch (DesktopApiException $e) { $this->json($e->httpStatus,['ok'=>false,'code'=>$e->errorCode,'message'=>$e->getMessage()]); }
        catch (\Throwable $e) { error_log('assist access: '.$e->getMessage()); $this->json(503,['ok'=>false,'code'=>'UNAVAILABLE','message'=>'服务暂不可用，请稍后重试或联系管理员']); }
    }
    private function body() {
        $b=json_decode(file_get_contents('php://input'),true);
        if (!is_array($b)) {throw new DesktopApiException('INVALID_INPUT','请求格式不正确',400);}return $b;
    }
    private function user() {
        $token=preg_replace('/^Bearer\s+/i','',$_SERVER['HTTP_AUTHORIZATION'] ?? $_SERVER['REDIRECT_HTTP_AUTHORIZATION'] ?? '');
        if (!preg_match('/^[a-f0-9]{64}$/D',$token)) {throw new DesktopApiException('LOGIN_REQUIRED','请先登录',401);}
        $r=$this->db->fetchOne('SELECT user_id FROM assist_sessions WHERE token_hash=? AND expires_at>NOW()',[hash('sha256',$token)]);
        if (!$r) {throw new DesktopApiException('LOGIN_REQUIRED','登录已过期，请重新登录',401);}return (int)$r['user_id'];
    }
    public function bootstrap() { $this->run(function(){return $this->service->settings();}); }
    public function login() { $this->run(function(){
        $b=$this->body();$email=trim((string)($b['email'] ?? ''));$password=(string)($b['password'] ?? '');
        if ($email==='' || $password==='') {throw new DesktopApiException('INVALID_INPUT','请输入邮箱和密码',400);}
        LoginAttempts::assertNotLocked($this->db,$email);
        $u=$this->db->fetchOne('SELECT id,password,username FROM users WHERE email=?',[$email]);
        if (!$u || !Security::verifyPassword($password,$u['password'])) {LoginAttempts::recordFailure($this->db,$email);throw new DesktopApiException('BAD_CREDENTIALS','邮箱或密码错误',400);}
        LoginAttempts::clear($this->db,$email);
        $plain=bin2hex(random_bytes(32));
        $this->db->execute('INSERT INTO assist_sessions(token_hash,user_id,expires_at) VALUES (?,?,DATE_ADD(NOW(),INTERVAL 30 DAY))',[hash('sha256',$plain),$u['id']]);
        return ['token'=>$plain,'username'=>$u['username']];
    }); }
    public function logout() { $this->run(function(){
        $this->user();$token=preg_replace('/^Bearer\s+/i','',$_SERVER['HTTP_AUTHORIZATION'] ?? $_SERVER['REDIRECT_HTTP_AUTHORIZATION'] ?? '');
        $this->db->execute('DELETE FROM assist_sessions WHERE token_hash=?',[hash('sha256',$token)]);return ['logged_out'=>true];
    }); }
    public function status() { $this->run(function(){return $this->service->status($this->user(),$this->body());}); }
    public function activate() { $this->run(function(){
        if (!AssistToken::assertRateLimit('assist-redeem',20)) {throw new DesktopApiException('RATE_LIMIT','激活尝试过多，请稍后再试',429);}
        return $this->service->activate($this->user(),$this->body());
    }); }
    public function admin() {
        $this->service->settings();
        $flash='';$error='';
        if ($_SERVER['REQUEST_METHOD']==='POST') {
            try {
                if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {throw new \RuntimeException('页面已过期，请刷新重试');}
                $action=$_POST['action'] ?? '';
                if ($action==='issue') {
                    $days=filter_var($_POST['days'] ?? '',FILTER_VALIDATE_INT,['options'=>['min_range'=>1,'max_range'=>3650]]);
                    if (!$days) {throw new \RuntimeException('期限应为 1 至 3650 天');}
                    $cfg=$this->service->settings();$plain=strtoupper(bin2hex(random_bytes(16)));
                    $this->db->execute('INSERT INTO assist_activation_codes(code_hash,code_plain,network_id,duration_days,note) VALUES (?,?,?,?,?)',
                        [hash('sha256',$plain),$plain,$cfg['network_id'],$days,mb_substr(trim($_POST['note'] ?? ''),0,150)]);
                    $flash='激活码已生成，请在下方复制激活链接和激活码。';
                } elseif ($action==='node-type') {
                    $this->service->setNodeType($_POST['node_id'] ?? '',$_POST['node_type'] ?? '');
                    $flash='节点身份已保存，按 ZeroTier ID 生效，与注册账号角色无关。';
                } elseif ($action==='employee') {
                    $id=(int)($_POST['device_id'] ?? 0);$d=$this->db->fetchOne('SELECT * FROM assist_devices WHERE id=?',[$id]);
                    if (!$d) {throw new \RuntimeException('设备不存在');}
                    $this->service->setNodeType($d['node_id'],'employee');
                    $flash='该 ZeroTier 节点已标记为员工；保留原网络授权，不需要设置账号类型。';
                } elseif ($action==='unbind') {
                    $id=(int)($_POST['device_id'] ?? 0);$d=$this->db->fetchOne('SELECT * FROM assist_devices WHERE id=?',[$id]);
                    if (!$d) {throw new \RuntimeException('设备不存在');}
                    if ($d['access_type']==='customer' && $d['state']!=='expired') {throw new \RuntimeException('客户设备请先停用，等待撤权成功后解绑；新电脑需要新码');}
                    $this->service->locked($d['network_id'],function()use($d){$this->db->execute('DELETE FROM assist_devices WHERE id=?',[$d['id']]);});
                    $flash='绑定记录已移除；已停用客户设备可在新电脑使用新激活码，原手动网络授权未修改。';
                } elseif ($action==='disable') {
                    $id=(int)($_POST['device_id'] ?? 0);$d=$this->db->fetchOne('SELECT * FROM assist_devices WHERE id=?',[$id]);
                    if (!$d || $d['access_type']!=='customer') {throw new \RuntimeException('仅能停用客户激活设备');}
                    $this->service->locked($d['network_id'],function()use($d){$this->db->execute("UPDATE assist_devices SET state='revoking',expires_at=NOW() WHERE id=? AND access_type='customer'",[$d['id']]);});
                    $this->service->expire();$flash='已提交撤权，失败会由定时任务重试。';
                } elseif ($action==='revoke-code') {
                    $this->db->execute("UPDATE assist_activation_codes SET state='revoked',code_plain=NULL WHERE id=? AND state='unused'",[(int)($_POST['code_id'] ?? 0)]);$flash='未使用激活码已作废。';
                } elseif ($action==='settings') {
                    $nwid=strtolower(trim($_POST['network_id'] ?? ''));$host=trim($_POST['lock_host'] ?? '');$port=(int)($_POST['lock_port'] ?? 0);
                    if (!preg_match('/^[a-f0-9]{16}$/D',$nwid) || !filter_var($host,FILTER_VALIDATE_IP) || $port<1 || $port>65535 || !$this->db->fetchOne('SELECT id FROM networks WHERE network_id=?',[$nwid])) {throw new \RuntimeException('网络必须在本站管理，锁地址须为有效 IP，端口 1 至 65535');}
                    $this->db->execute('UPDATE assist_access_settings SET network_id=?,lock_host=?,lock_port=? WHERE id=1',[$nwid,$host,$port]);$flash='设置已保存。切换网络不会迁移已有设备及激活码。';
                } else {throw new \RuntimeException('未知操作');}
                Security::log('协助端授权后台操作 '.$action.' operator='.(int)$_SESSION['user']['id']);
            } catch (\Throwable $e) {$error=$e->getMessage();}
        }
        $cfg=$this->service->settings();
        $nodeTypes=$this->db->fetchAll('SELECT * FROM assist_node_types ORDER BY updated_at DESC,node_id ASC');
        $devices=$this->db->fetchAll("SELECT d.*,u.username,COALESCE(t.node_type,'customer') AS node_type FROM assist_devices d LEFT JOIN users u ON u.id=d.user_id LEFT JOIN assist_node_types t ON t.node_id=d.node_id ORDER BY d.id DESC LIMIT 200");
        $stats=$this->db->fetchOne("SELECT COUNT(*) AS total,SUM(CASE WHEN state='unused' THEN 1 ELSE 0 END) AS unused,SUM(CASE WHEN state='used' THEN 1 ELSE 0 END) AS used FROM assist_activation_codes") ?: [];
        $codes=$this->db->fetchAll('SELECT c.*,d.node_id AS redeemed_node FROM assist_activation_codes c LEFT JOIN assist_devices d ON d.id=c.device_id ORDER BY c.id DESC LIMIT 100');
        require_once APP_DIR . '/modules/cron/helpers/CronToken.php';
        $assistCronUrl='https://zero.kj1001.top/cron/run?job=assist&token='.\App\Helpers\CronToken::ensure($this->db);
        $csrf=Security::generateCsrfToken();include APP_DIR . '/modules/assist/views/admin/assist_access.php';
    }
    public function landing() {
        header('Referrer-Policy: no-referrer');header('Cache-Control: no-store');
        include APP_DIR . '/modules/assist/views/home/assist_activate.php';
    }
}
