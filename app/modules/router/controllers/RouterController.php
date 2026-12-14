<?php
require_once DB_DIR.'/Connection.php';
require_once APP_DIR . '/modules/router/services/RouterService.php';
require_once APP_DIR . '/modules/router/services/RouterSiteRoutes.php';
require_once APP_DIR . '/modules/monitor/services/MonitorAccess.php';
require_once APP_DIR . '/modules/monitor/services/MonitorChannels.php';
require_once APP_DIR . '/modules/router/services/RouterConsole.php';
require_once APP_DIR . '/modules/router/services/RouterResourceCache.php';
require_once APP_DIR . '/modules/account/services/AdminAccountService.php';
require_once APP_DIR . '/modules/account/helpers/LoginAttempts.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
use App\Services\RouterService;
use App\Services\RouterDeviceUpdates;
use App\Services\MonitorAccess;
use App\Helpers\DesktopApiException as RouterFault;
use App\Helpers\Security;

class RouterController {
    private $db;
    private $service;
    public function __construct(){try{$this->db=Connection::getInstance();$this->service=new RouterService($this->db);$this->service->ensure();}catch(\Throwable $e){self::logFailure('init',$e);http_response_code(503);header('Content-Type: application/json; charset=UTF-8');echo json_encode(['ok'=>false,'message'=>'操作失败，请稍后重试'],JSON_UNESCAPED_UNICODE);exit;}}
    private function json($data,$status=200){http_response_code($status);header('Content-Type: application/json; charset=UTF-8');header('Cache-Control: no-store');echo json_encode($data,JSON_UNESCAPED_UNICODE|JSON_INVALID_UTF8_SUBSTITUTE);exit;}
    private function body(){if((int)($_SERVER['CONTENT_LENGTH']??0)>6500000){throw new RouterFault('TOO_LARGE','请求过大',413);}$b=json_decode(file_get_contents('php://input',false,null,0,6500001),true);if(!is_array($b)){throw new RouterFault('INVALID_INPUT','请求格式不正确',400);}return $b;}
    private function run($fn){try{$this->json(['ok'=>true,'data'=>$fn()]);}catch(RouterFault $e){$this->json(['ok'=>false,'message'=>$e->getMessage()],$e->httpStatus);}catch(\Throwable $e){self::logFailure('api',$e);$this->json(['ok'=>false,'message'=>'操作失败，请稍后重试'],503);}}
    /** 失败日志：阶段+接口路径+异常类+SQLSTATE/驱动错误码+脱敏截断的消息+抛出位置；不记录请求正文、SQL 参数或令牌。 */
    private static function logFailure($stage, \Throwable $e) {
        $path = parse_url($_SERVER['REQUEST_URI'] ?? '', PHP_URL_PATH) ?: '-';
        $path = preg_replace('/[\x00-\x1F\x7F]/', ' ', $path);
        $message = preg_replace('/[\x00-\x1F\x7F]/', ' ', $e->getMessage());
        // 先对完整消息脱敏，避免截断删除引号后使敏感值匹配失败。
        $message = self::maskSecrets($message);
        $message = function_exists('mb_substr')
            ? mb_substr($message, 0, 200, 'UTF-8')
            : substr($message, 0, 600);
        $state = ($e instanceof \PDOException && (string) $e->getCode() !== '')
            ? ' SQLSTATE[' . $e->getCode() . ']' : '';
        $driverCode = ($e instanceof \PDOException && !empty($e->errorInfo[1]))
            ? ' 驱动码' . $e->errorInfo[1] : '';
        $line = '路由器接口失败[' . $stage . '] ' . $path . ' ' . get_class($e)
            . $state . $driverCode . ' ' . $message
            . ' @' . basename($e->getFile()) . ':' . $e->getLine();
        Security::log(self::maskSecrets($line), 'error');
    }
    /** 按字段名隐藏短凭据，同时隐藏重复键值、Bearer 与路径中的长令牌。 */
    private static function maskSecrets($text) {
        $text = preg_replace("/Duplicate entry '.*'(?=\\s+for key\\b)/i", "Duplicate entry '***'", $text);
        $text = preg_replace('/Bearer\s+\S+/i', 'Bearer ***', $text);
        $secretAssignment = <<<'REGEX'
~(?<![A-Za-z0-9_-])
(
    ["']?
    (?:
        api[_-]?key | api[_-]?token | access[_-]?token | refresh[_-]?token |
        auth[_-]?token | admin[_-]?token | client[_-]?secret |
        token | password | passwd | pwd | secret | authorization | x-zt1-auth
    )
    ["']?\s*[:=]\s*
)
(?:
    "[^"\\]*(?:\\.[^"\\]*)*" |
    '[^'\\]*(?:\\.[^'\\]*)*' |
    [^\s,;&}\]]+
)
~ix
REGEX;
        $text = preg_replace($secretAssignment, '$1***', $text) ?? '[脱敏失败，消息已隐藏]';
        $text = preg_replace('/\b[0-9a-fA-F]{32,}\b/', '***', $text);
        $text = preg_replace('/[A-Za-z0-9+\/_-]{40,}/', '***', $text);
        return $text;
    }
    private function device(){return $this->service->authenticate(\App\Helpers\DesktopToken::readBearer());}
    public function login(){$this->run(function(){
        $b=$this->body();$email=strtolower(trim((string)($b['email']??'')));$password=$b['password']??'';
        if(!filter_var($email,FILTER_VALIDATE_EMAIL)||!is_string($password)||strlen($password)>255){throw new RouterFault('INVALID_INPUT','请输入邮箱和密码',400);}
        \App\Helpers\LoginAttempts::assertNotLocked($this->db,$email);
        $u=$this->db->fetchOne('SELECT * FROM users WHERE email=?',[$email]);
        if(!$u||!\App\Services\AdminAccountService::verifyPassword($password,$u['password'])){\App\Helpers\LoginAttempts::recordFailure($this->db,$email);throw new RouterFault('BAD_CREDENTIALS','邮箱或密码错误',401);}
        \App\Helpers\LoginAttempts::clear($this->db,$email);
        return $this->service->enroll($u['id'],$b['address']??'',$b['name']??'QWRT 路由器');
    });}
    public function heartbeat(){$this->run(function(){$r=$this->device();return $this->service->heartbeat($r,$this->body());});}
    public function aiCheck() {$this->run(function(){
        $r=$this->device();require_once APP_DIR . '/modules/router/services/RouterAiService.php';
        return (new \App\Services\RouterAiService($this->db))->check($r,$this->body());
    });}
    public function aiResult() {$this->run(function(){
        $r=$this->device();require_once APP_DIR . '/modules/router/services/RouterAiService.php';
        return (new \App\Services\RouterAiService($this->db))->record($r,$this->body());
    });}
    public function configure(){$this->run(function(){$r=$this->device();$this->service->saveDevice($r,$this->body());return ['saved'=>true];});}
    public function authorize(){$this->run(function(){$r=$this->device();$b=$this->body();$id=$b['network_id']??'';return $this->service->authorize($r,is_string($id)?$id:'');});}
    public function siteRoutes(){$this->run(function(){
        return (new \App\Services\RouterSiteRoutes($this->db))->sync($this->device(),$this->body());
    });}
    public function logout(){$this->run(function(){$r=$this->device();$this->service->revoke($r);return ['revoked'=>true];});}
    /** 智能分流列表：中国大陆 IP 段（直连）和国外域名（交给出口解析），插件按版本号缓存。 */
    public function routeLists(){$this->run(function(){
        $this->device();
        $dir=ROOT_DIR.'/downloads/router/lists';
        $version=\App\Services\RouterService::routeListsVersion();
        if($version===''){throw new RouterFault('NO_LISTS','分流列表还没生成',503);}
        return ['version'=>$version,'chnroute'=>(string)file_get_contents($dir.'/chnroute.txt'),'domains'=>(string)file_get_contents($dir.'/domains.txt')];
    });}
    public function release(){
        $manifest=ROOT_DIR.'/downloads/router/manifest.json';$signature=$manifest.'.sig';
        if(!is_file($manifest)||!is_file($signature)){$this->json(['ok'=>false,'message'=>'暂无已签名正式版本'],404);}
        $this->json(['ok'=>true,'data'=>['manifest'=>base64_encode(file_get_contents($manifest)),'signature'=>base64_encode(file_get_contents($signature))]]);
    }
    private function deviceUpdateRequestId(): string {
        $id = $_GET['request_id'] ?? '';
        if (!is_string($id) || !preg_match('/^[a-f0-9]{32}$/D', $id)) {
            throw new RouterFault('INVALID_INPUT', '定向更新任务编号不正确', 400);
        }
        return $id;
    }
    public function deviceRelease() {
        $this->run(fn() => (new RouterDeviceUpdates($this->db))->release($this->device(), $this->deviceUpdateRequestId()));
    }
    public function deviceUpdatePackage() {
        $this->run(function () {
            $package = (new RouterDeviceUpdates($this->db))->package($this->device(), $this->deviceUpdateRequestId());
            session_write_close();
            header('Cache-Control: private, no-store');
            header('Content-Type: application/octet-stream');
            header('X-Content-Type-Options: nosniff');
            header('Content-Length: ' . $package['size']);
            header('Content-Disposition: attachment; filename="luci-app-kjrouter_' . $package['version'] . '_all.ipk"');
            readfile($package['path']);
            exit;
        });
    }
    public function page(){
        $isAdmin=($_SESSION['user']['role']??'')==='admin';$base=$isAdmin?'/admin/routers':'/user/routers';
        $devices=$isAdmin
            ?($this->db->fetchAll('SELECT d.*,u.username AS owner_name,u.email AS owner_email,u.role AS owner_role FROM router_devices d LEFT JOIN users u ON u.id=d.user_id ORDER BY d.id DESC')?:[])
            :($this->db->fetchAll('SELECT * FROM router_devices WHERE user_id=? ORDER BY id DESC',[(int)$_SESSION['user']['id']])?:[]);
        $updater = new RouterDeviceUpdates($this->db);
        $deviceUpdateReleases = $isAdmin ? $updater->releases() : [];
        $deviceUpdates = [];
        $networks=[];foreach($devices as $r){
            $networks[$r['id']]=$this->service->networks($r['user_id']);
            $assignment = $updater->assignment($r);
            if ($assignment !== null) { $deviceUpdates[(int) $r['id']] = $assignment; }
        }
        $routerExits=[];
        if($isAdmin){
            (new \App\Services\NetworkExitService($this->db))->ensure();
            foreach($this->db->fetchAll("SELECT e.*,n.id AS network_db_id,n.name AS network_name FROM network_exits e LEFT JOIN networks n ON n.network_id=e.network_id WHERE e.kind='router'")?:[] as $exit){
                $routerExits[(int)$exit['ref_id']][$exit['network_id']]=$exit;
            }
        }
        $csrfToken=Security::generateCsrfToken();include APP_DIR.($isAdmin?'/modules/router/views/admin/routers.php':'/modules/router/views/user/routers.php');
    }
    public function save(){
        $isAdmin=($_SESSION['user']['role']??'')==='admin';$base=$isAdmin?'/admin/routers':'/user/routers';
        try{
            if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){throw new RouterFault('CSRF','页面已过期，请刷新',403);}
            $r=$this->service->owned($_SESSION['user']['id'],$_POST['id']??0,$isAdmin);
            $action=$_POST['action']??'save';
            // 用户页的解除按钮要先解锁，没带解锁标记的（回车误提交、绕过页面）不执行；管理员页不受影响
            if($action==='revoke'&&!$isAdmin&&($_POST['revoke_unlocked']??'')!=='1'){throw new RouterFault('LOCKED','请先点「解锁」再解除设备登录',400);}
            if($action==='revoke'){$this->service->revoke($r);$_SESSION['success']='已解除设备登录，连接将在同步时断开';}
            elseif($action==='ai_check'){
                $status=json_decode($r['status_json']??'{}',true)?:[];
                if(!empty($r['revoked_at'])||strtotime($r['last_seen_at']??'')<time()-90){throw new RouterFault('ROUTER_OFFLINE','请确认路由器在线且未解除绑定',409);}
                if(version_compare((string)($status['version']??'0.0.0'),'1.1.12','<')){throw new RouterFault('PLUGIN_OLD','AI 自检需要 1.1.12 或更新版本的插件',409);}
                $pending=$this->db->fetchOne('SELECT id FROM router_console_requests WHERE router_id=? AND response_json IS NULL AND created_at>? LIMIT 1',[$r['id'],date('Y-m-d H:i:s',time()-25)]);
                if($pending){throw new RouterFault('BUSY','设备已有待处理请求，请稍后重试',409);}
                $this->db->execute('INSERT INTO router_console_requests(id,router_id,request_json) VALUES (?,?,?)',[bin2hex(random_bytes(16)),$r['id'],json_encode(['kind'=>'ai_diagnostic'])]);
                $_SESSION['success']='AI 自检请求已下发；执行后刷新此页面查看分析与修复结果';
            }
            elseif($action==='rename'){$this->service->rename($r,$_POST['device_name']??'');$_SESSION['success']='路由器名称已更新';}
            elseif ($action === 'device_update' || $action === 'device_update_cancel') {
                if (!$isAdmin) { throw new RouterFault('FORBIDDEN', '只有管理员可以管理定向更新', 403); }
                $updater = new RouterDeviceUpdates($this->db);
                if ($action === 'device_update_cancel') {
                    $updater->cancel($r);
                    Security::log('取消路由器定向更新 router_id=' . (int) $r['id']);
                    $_SESSION['success'] = '该设备的定向任务已取消';
                } else {
                    $version = $_POST['version'] ?? '';
                    $task = $updater->queue($r, is_string($version) ? $version : '');
                    Security::log('安排路由器定向更新 router_id=' . (int) $r['id'] . ' version=' . $task['version']);
                    $status = json_decode($r['status_json'] ?? '{}', true) ?: [];
                    $_SESSION['success'] = ($status['device_updates'] ?? false) === true
                        ? '已为该设备安排更新到 ' . $task['version']
                        : '已为该设备登记 ' . $task['version'] . '，当前插件需先覆盖安装支持定向更新的版本';
                }
            }
            elseif($action==='update'){
                $status=json_decode($r['status_json'],true)?:[];
                if(str_contains((string)($status['version']??''),'-beta')){
                    $_SESSION['error']='旧测试版仅接受测试版更新；请点击“下载正式插件”，在路由器“系统 → 软件包”中上传安装正式版一次，之后即可在线升级。';
                }else{
                    $this->db->execute('UPDATE router_devices SET update_requested=GREATEST(update_requested+1,UNIX_TIMESTAMP()) WHERE id=?',[$r['id']]);$_SESSION['success']='升级检查已下发，设备上线后执行；没有兼容的新版本时不会安装';
                }
            }
            else{$this->service->save($r,$_POST);$_SESSION['success']='配置已保存，设备上线后自动应用';}
        }catch(RouterFault $e){$_SESSION['error']=$e->getMessage();}catch(\Throwable $e){$_SESSION['error']='操作未完成，请稍后重试；解除绑定失败时后台会继续重试撤销授权';}
        $anchor=(int)($_POST['id']??0);header('Location: '.$base.($anchor>0?'#router-'.$anchor:''));exit;
    }
    public function diagnose(){$this->run(function(){
        if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){throw new RouterFault('CSRF','页面已过期，请刷新',403);}
        $r=$this->service->owned($_SESSION['user']['id'],$_POST['id']??0,($_SESSION['user']['role']??'')==='admin');
        if(!empty($r['revoked_at'])||strtotime($r['last_seen_at']??'')<time()-90){throw new RouterFault('ROUTER_OFFLINE','路由器离线或已解除绑定',503);}
        $status=json_decode($r['status_json'],true)?:[];
        if(version_compare((string)($status['version']??'0.0.0'),'1.0.5','<')){throw new RouterFault('PLUGIN_OLD','请先将路由器插件升级到 1.0.5 或更新版本',409);}
        $target=trim((string)($_POST['target_ip']??''));
        if(strlen($target)>45||($target!==''&&!filter_var($target,FILTER_VALIDATE_IP,FILTER_FLAG_IPV4))){throw new RouterFault('INVALID_INPUT','目标 IP 格式不正确',400);}
        if($target!==''){
            $octets=unpack('C4',inet_pton($target));
            if($octets[1]!==10&&!($octets[1]===172&&$octets[2]>=16&&$octets[2]<=31)&&!($octets[1]===192&&$octets[2]===168)){
                throw new RouterFault('INVALID_INPUT','目标 IP 仅支持私有 IPv4 地址',400);
            }
        }
        if(session_status()===PHP_SESSION_ACTIVE){session_write_close();}
        $key=bin2hex(random_bytes(16));
        $request=['kind'=>'diagnostic','target_ip'=>$target];
        $this->db->execute('INSERT INTO router_console_requests(id,router_id,request_json) VALUES (?,?,?)',[$key,$r['id'],json_encode($request)]);
        try{
            $response=null;$deadline=microtime(true)+18;
            do{
                $row=$this->db->fetchOne('SELECT response_json FROM router_console_requests WHERE id=? AND router_id=?',[$key,$r['id']]);
                if(!empty($row['response_json'])){$response=json_decode($row['response_json'],true);break;}
                usleep(150000);
            }while(microtime(true)<$deadline);
        }finally{$this->db->execute('DELETE FROM router_console_requests WHERE id=? AND router_id=?',[$key,$r['id']]);}
        if(!is_array($response)){throw new RouterFault('DIAGNOSTIC_TIMEOUT','检测超时，请确认路由器插件在线',504);}
        $raw=base64_decode($response['body']??'',true);
        $report=$raw!==false?json_decode($raw,true):null;
        if((int)($response['status']??0)!==200||!is_array($report)){
            throw new RouterFault('DIAGNOSTIC_FAILED',is_array($report)&&is_string($report['error']??null)?$report['error']:'检测失败，请稍后重试',503);
        }
        return $report;
    });}
    public function monitorRouters(){$this->run(function(){
        $token=\App\Helpers\DesktopToken::requireValid($this->db);
        $access=new MonitorAccess($this->db,(int)$token['user_id']);
        $access->requireRemoteService();
        return $access->routers(MonitorAccess::connectedNetworks($_GET['connected_networks']??null));
    });}
    public function monitorDiscover(){$this->run(function(){
        $token=\App\Helpers\DesktopToken::requireValid($this->db);
        $body=$this->body();
        $id=$body['router_id']??null;
        $key=$body['job']??null;
        $network=$body['network_id']??null;
        if(!is_int($id)||$id<1||($key!==null&&(!is_string($key)||!preg_match('/^[a-f0-9]{32}$/D',$key)))||
           ($network!==null&&(!is_string($network)||!preg_match('/^[a-f0-9]{16}$/D',$network)))){
            throw new RouterFault('INVALID_INPUT','路由器或任务编号无效',400);
        }
        $access=new MonitorAccess($this->db,(int)$token['user_id']);
        $access->requireRemoteService();
        $request=json_encode($network===null?['kind'=>'onvif_discovery']:
            ['kind'=>'onvif_discovery','network_id'=>$network]);
        $this->db->beginTransaction();
        try{
            $router=$this->db->fetchOne('SELECT id,last_seen_at,config_json,status_json FROM router_devices WHERE id=? AND user_id=? AND revoked_at IS NULL FOR UPDATE',[$id,$token['user_id']]);
            if(!$router){throw new RouterFault('FORBIDDEN','无权管理该路由器',403);}
            if(!$access->routerNetworks($router,$network===null?null:[$network])){
                throw new RouterFault('NETWORK_UNAVAILABLE','该路由器未连接当前账号已授权的有效网络',403);
            }
            if($key!==null){
                $row=$this->db->fetchOne('SELECT created_at,response_json FROM router_console_requests WHERE id=? AND router_id=? AND request_json=?',[$key,$id,$request]);
                if(!$row){throw new RouterFault('JOB_EXPIRED','扫描任务已过期，请重新搜索',404);}
            }else{
                $status=json_decode($router['status_json']??'{}',true)?:[];
                if(strtotime($router['last_seen_at']??'')<time()-90){throw new RouterFault('ROUTER_OFFLINE','路由器当前离线',409);}
                if(version_compare((string)($status['version']??'0.0.0'),'1.1.13','<')){throw new RouterFault('PLUGIN_OLD','ONVIF 代搜需要路由器插件 1.1.13 或更新版本',409);}
                $pending=$this->db->fetchOne('SELECT id FROM router_console_requests WHERE router_id=? AND request_json=? AND created_at>? ORDER BY created_at DESC LIMIT 1',
                    [$id,$request,date('Y-m-d H:i:s',time()-20)]);
                $key=$pending['id']??bin2hex(random_bytes(16));
                if(!$pending){$this->db->execute('INSERT INTO router_console_requests(id,router_id,request_json) VALUES (?,?,?)',[$key,$id,$request]);}
            }
            $this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
        if(!isset($row)){return ['job'=>$key];}
        if(empty($row['response_json'])){
            if(strtotime($row['created_at'])<time()-25){throw new RouterFault('SCAN_TIMEOUT','路由器扫描超时，请重新搜索',504);}
            return ['pending'=>true];
        }
        $response=json_decode($row['response_json'],true);
        $encoded=$response['body']??null;
        $raw=is_string($encoded)&&strlen($encoded)<131072?base64_decode($encoded,true):false;
        $devices=$raw!==false?json_decode($raw,true):null;
        if(($response['status']??0)!==200||!is_array($devices)||!array_is_list($devices)){
            throw new RouterFault('SCAN_FAILED','路由器扫描失败，请检查现场 LAN 接口',503);
        }
        $data=['devices'=>array_slice($devices,0,64)];
        if($network!==null){
            $data['route']=\App\Services\MonitorChannels::route($this->db,$id,$network);
            $status=json_decode($router['status_json']??'{}',true)?:[];
            $data['channel_expected']=version_compare((string)($status['version']??'0'),'1.1.15','>=');
        }
        return $data;
    });}
    public function monitorChannel($action){$this->run(function() use($action){
        $token=\App\Helpers\DesktopToken::requireValid($this->db);
        if(!in_array($action,['bind','open'],true)){
            throw new RouterFault('INVALID_INPUT','摄像机通道操作无效',400);
        }
        $channels=new \App\Services\MonitorChannels($this->db,(int)$token['user_id']);
        return $action==='bind'?$channels->bind($this->body()):$channels->open($this->body());
    });}
    // 浏览器访问保留 LuCI 自身认证；只允许代理到该设备的本机 LuCI。
    public function console($id,$path=''){
        $r=$this->service->owned($_SESSION['user']['id'],$id,($_SESSION['user']['role']??'')==='admin');
        if(!empty($r['revoked_at'])){http_response_code(403);exit;}
        $grant=bin2hex(random_bytes(32));
        $this->db->execute('INSERT INTO router_console_sessions(token_hash,router_id,cookies_json,expires_at,used_at) VALUES (?,?,?,?,NOW())',[hash('sha256',$grant),$r['id'],'{}',date('Y-m-d H:i:s',time()+1200)]);
        header('Cache-Control: no-store');header('Referrer-Policy: no-referrer');
        header('Location: /router-access/'.$grant.'/cgi-bin/luci/');exit;
    }
    public function consoleResource($grant,$resource){
        if(!is_string($resource)||strlen($resource)>4096||!preg_match('/^[a-zA-Z0-9_-]+$/D',$resource)){http_response_code(400);exit;}
        $path=base64_decode(strtr($resource,'-_','+/'),true);
        if($path===false||!str_starts_with($path,'/luci-static/')||!\App\Services\RouterConsole::validPath($path)){http_response_code(400);exit;}
        $this->consoleAccess($grant,ltrim($path,'/'));
    }
    public function consoleAccess($grant,$path=''){
        if(!preg_match('/^[a-f0-9]{64}$/D',$grant)){http_response_code(403);exit;}
        $session=$this->db->fetchOne('SELECT * FROM router_console_sessions WHERE token_hash=? AND expires_at>?',[hash('sha256',$grant),date('Y-m-d H:i:s')]);
        if(!$session){http_response_code(403);echo '远程后台会话已过期，请从设备管理页重新进入';exit;}
        $r=$this->db->fetchOne('SELECT * FROM router_devices WHERE id=? AND revoked_at IS NULL',[$session['router_id']]);
        if(!$r||strtotime($r['last_seen_at']??'')<time()-90){http_response_code(503);echo '设备离线或已解除绑定';exit;}
        if(strtotime($session['used_at']??'')<time()-15){$this->db->execute('UPDATE router_console_sessions SET used_at=NOW() WHERE token_hash=?',[hash('sha256',$grant)]);}
        header('Access-Control-Allow-Origin: null');header('Access-Control-Allow-Methods: GET, POST, OPTIONS');header('Access-Control-Allow-Headers: Content-Type, X-Requested-With, Authorization');
        if($_SERVER['REQUEST_METHOD']==='OPTIONS'){http_response_code(204);exit;}
        $path='/'.ltrim($path,'/');
        if(!\App\Services\RouterConsole::validPath($path)){http_response_code(400);exit;}
        $method=$_SERVER['REQUEST_METHOD'];if(!in_array($method,['GET','POST'],true)){http_response_code(405);exit;}
        $prefix='/router-access/'.$grant;
        if($method==='POST'){
            $origin=$_SERVER['HTTP_ORIGIN']??'';
            if(!in_array($origin,['null','https://zero.kj1001.top'],true)){http_response_code(403);echo '请求来源不正确';exit;}
        }
        $body=file_get_contents('php://input',false,null,0,1048577);$contentType=$_SERVER['CONTENT_TYPE']??'';
        if($method==='POST'&&$body===''&&stripos($contentType,'multipart/form-data')===0){[$body,$contentType]=\App\Services\RouterConsole::multipartBody($_POST,$_FILES);}
        if(strlen($body)>1048576){http_response_code(413);exit;}
        $cookieJar=json_decode($session['cookies_json'],true)?:[];$cookies=[];foreach($cookieJar as $key=>$value){$cookies[]=$key.'='.$value;}
        $query=$_SERVER['QUERY_STRING']??'';$target=$path.($query!==''?'?'.$query:'');
        $request=['method'=>$method,'path'=>$target,'body'=>base64_encode($body),'content_type'=>substr($contentType,0,100),'cookie'=>implode('; ',$cookies)];
        if(str_starts_with($path,'/cgi-bin/luci/__kj_ttyd/')){
            $request['scope']=hash('sha256',$grant);
            $request['expires']=strtotime($session['expires_at']);
        }
        session_write_close();
        $isAsset=$method==='GET'&&str_starts_with($path,'/luci-static/');
        $cache=new \App\Services\RouterResourceCache();
        $deviceStatus=json_decode($r['status_json'],true)?:[];
        $cacheVersion=($deviceStatus['version']??'').'|'.($deviceStatus['firmware']??'');
        $response=$isAsset?$cache->get($r['id'],$cacheVersion,$target):null;
        $cacheHit=$response!==null;
        if(!$response){
            $key=bin2hex(random_bytes(16));
            $this->db->execute('INSERT INTO router_console_requests(id,router_id,request_json) VALUES (?,?,?)',[$key,$r['id'],json_encode($request)]);
            for($i=0;$i<200;$i++){$row=$this->db->fetchOne('SELECT response_json FROM router_console_requests WHERE id=?',[$key]);if(!empty($row['response_json'])){$response=json_decode($row['response_json'],true);break;}usleep(100000);}
            $this->db->execute('DELETE FROM router_console_requests WHERE id=?',[$key]);
            if($isAsset&&is_array($response)){$cache->put($r['id'],$cacheVersion,$target,$response);}
        }
        if(!$response){http_response_code(504);echo '路由器后台响应超时，请稍后重试';exit;}
        http_response_code(max(200,min(599,(int)($response['status']??502))));
        header('Cache-Control: '.($isAsset&&(int)($response['status']??0)===200?'private, max-age=300':'no-store'));
        header('X-Router-Resource-Cache: '.($isAsset?($cacheHit?'HIT':'MISS'):'BYPASS'));
        header('X-Content-Type-Options: nosniff');header('Referrer-Policy: no-referrer');
        // The ttyd iframe has an opaque (sandboxed) LuCI ancestor. Keep its own
        // sandbox, but do not require that opaque ancestor to match 'self'.
        $terminalPage=str_starts_with($path,'/cgi-bin/luci/__kj_ttyd/');
        header("Content-Security-Policy: sandbox allow-scripts allow-forms allow-modals".($terminalPage?'':"; frame-ancestors 'self'"));
        $type=$response['content_type']??'application/octet-stream';if(preg_match('/[\r\n]/',$type)){$type='application/octet-stream';}header('Content-Type: '.$type);
        $cookiesChanged=false;foreach($response['cookies']??[] as $cookie){if(!is_string($cookie)||!preg_match('/^(sysauth(?:_http|_https)?)=([^;\r\n]*)(.*)$/D',$cookie,$m)){continue;}$cookieJar[$m[1]]=$m[2];$cookiesChanged=true;}
        if($cookiesChanged){$this->db->execute('UPDATE router_console_sessions SET cookies_json=? WHERE token_hash=?',[json_encode($cookieJar),hash('sha256',$grant)]);}
        $location=$response['location']??'';if(is_string($location)&&preg_match('#^/(cgi-bin/|luci-static/)#',$location)&&!preg_match('/[\r\n]/',$location)){header('Location: '.$prefix.$location);}
        $data=base64_decode($response['body']??'',true);if($data===false){http_response_code(502);exit;}
        if($terminalPage&&(int)($response['status']??0)>=400&&str_starts_with($type,'text/plain')){
            $version=$deviceStatus['version']??'未知';
            if(!is_string($version)||!preg_match('/^[a-zA-Z0-9._-]{1,50}$/D',$version)){$version='未知';}
            $data.="\n设备上报插件版本：".$version;
        }
        $data=\App\Services\RouterConsole::rewrite($data,$type,$prefix,$path);
        echo $data;exit;
    }
    public function relayPoll(){$this->run(function(){
        $r=$this->device();
        if(strtotime($r['last_seen_at']??'')<time()-30){$this->db->execute('UPDATE router_devices SET last_seen_at=NOW() WHERE id=?',[$r['id']]);}
        // 只看最近 2 分钟真正访问过的会话；打开后没再用的页面不占着路由器（否则升级会被当成远程后台正在使用）
        $active=$this->db->fetchOne('SELECT token_hash FROM router_console_sessions WHERE router_id=? AND expires_at>? AND used_at>? LIMIT 1',[$r['id'],date('Y-m-d H:i:s'),date('Y-m-d H:i:s',time()-120)]);
        session_write_close();
        $deadline=microtime(true)+($active?10:0);
        do {
            $requests=$this->db->fetchAll('SELECT id,request_json FROM router_console_requests WHERE router_id=? AND response_json IS NULL AND created_at>? ORDER BY created_at LIMIT 8',[$r['id'],date('Y-m-d H:i:s',time()-25)])?:[];
            if($requests||!$active){break;}
            usleep(150000);
        }while(microtime(true)<$deadline);
        return ['active'=>(bool)$active,'poll_after'=>$active?0.25:10,'requests'=>array_map(static function($q){return ['id'=>$q['id'],'request'=>json_decode($q['request_json'],true)];},$requests)];
    });}
    public function relayResult(){$this->run(function(){
        $r=$this->device();$b=$this->body();if(!preg_match('/^[a-f0-9]{32}$/D',$b['id']??'')||!is_array($b['response']??null)){throw new RouterFault('INVALID_INPUT','响应不正确',400);}
        $this->db->execute('UPDATE router_console_requests SET response_json=? WHERE id=? AND router_id=? AND response_json IS NULL',[json_encode($b['response']),$b['id'],$r['id']]);return ['saved'=>true];
    });}
}
