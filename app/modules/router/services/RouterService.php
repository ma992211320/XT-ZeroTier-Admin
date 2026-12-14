<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once APP_DIR . '/modules/network/helpers/NetworkSeatLimit.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
require_once APP_DIR . '/modules/router/services/RouterDeviceUpdates.php';
use App\Helpers\DesktopApiException as Fault;
use App\Helpers\UserZerotier;
use App\Helpers\NetworkLifecycle;
use App\Helpers\NetworkSeatLimit;
use App\Helpers\ZeroTierApi;

/** 路由器独立设备凭据、期望配置和控制器授权；不向设备下发控制器密钥。 */
class RouterService {
    private $db;
    private $apiFactory;
    private $logger;
    private $pendingRevocations=0;
    private $selectedMoons=[];
    public function __construct($db,$apiFactory=null,$logger=null){$this->db=$db;$this->apiFactory=$apiFactory;$this->logger=$logger;}
    public function ensure(){
        try{$this->db->fetchOne('SELECT id FROM router_devices LIMIT 1');$this->db->fetchOne('SELECT router_id FROM router_network_access LIMIT 1');$this->db->fetchOne('SELECT id FROM router_console_requests LIMIT 1');$this->db->fetchOne('SELECT token_hash FROM router_console_sessions LIMIT 1');$this->db->fetchOne('SELECT router_id FROM router_traffic_streams LIMIT 1');}
        catch(\PDOException $e){if($e->getCode()!=='42S02'){throw $e;}\App\Helpers\Schema::ensure($this->db);foreach(explode(';',file_get_contents(DB_DIR.'/migrations/20261021_router_devices.sql')) as $sql){if(trim($sql)!==''){$this->db->execute($sql);}}}
    }
    public static function address($value){$v=strtolower(trim(is_string($value)?$value:''));if(!preg_match('/^[a-f0-9]{10}$/D',$v)){throw new Fault('INVALID_INPUT','ZeroTier ID 应为 10 位十六进制字符',400);}return $v;}
    public static function config($input){
        $mode=$input['mode']??'main';if(!in_array($mode,['main','bypass'],true)){throw new Fault('INVALID_INPUT','请选择主路由或旁路由模式',400);}
        $ids=$input['networks']??[];if(!is_array($ids)||count($ids)>16){throw new Fault('INVALID_INPUT','最多连接 16 个网络',400);}
        $out=[];foreach($ids as $id){$id=strtolower(trim(is_string($id)?$id:''));if(!preg_match('/^[a-f0-9]{16}$/D',$id)){throw new Fault('INVALID_INPUT','网络 ID 格式不正确',400);}$out[]=$id;}
        // 走出口方式：smart 中国 IP 直连、其余走出口（默认）；all 全部走出口
        $exitMode=($input['exit_mode']??'smart')==='all'?'all':'smart';
        return ['mode'=>$mode,'networks'=>array_values(array_unique($out)),'exit_mode'=>$exitMode];
    }
    public function enroll($uid,$address,$name){
        $this->ensure();$address=self::address($address);$uid=(int)$uid;
        $owner=UserZerotier::ownerId($this->db,$address);
        if($owner!==null&&$owner!==$uid){throw new Fault('ADDRESS_TAKEN','该 ZeroTier ID 已绑定其他账号',409);}
        $plain=bin2hex(random_bytes(32));$name=mb_substr(trim((string)$name),0,100)?:'QWRT 路由器';
        $this->db->beginTransaction();
        try{
            $old=$this->db->fetchOne('SELECT * FROM router_devices WHERE address=? FOR UPDATE',[$address]);
            if($old&&(int)$old['user_id']!==$uid){throw new Fault('ADDRESS_TAKEN','该路由器已绑定其他账号',409);}
            UserZerotier::bind($this->db,$uid,$address,$name);
            if($old){$this->db->execute('UPDATE router_devices SET name=?,token_hash=?,revoked_at=NULL WHERE id=?',[$name,hash('sha256',$plain),$old['id']]);$id=(int)$old['id'];}
            else{$this->db->execute('INSERT INTO router_devices(user_id,address,name,token_hash,config_json,status_json) VALUES (?,?,?,?,?,?)',[$uid,$address,$name,hash('sha256',$plain),json_encode(self::config([])),'{}']);$id=(int)$this->db->lastInsertId();}
            $this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
        return ['token'=>$plain,'router_id'=>$id];
    }
    public function authenticate($plain){
        $this->ensure();if(!is_string($plain)||!preg_match('/^[a-f0-9]{64}$/D',$plain)){throw new Fault('TOKEN_INVALID','设备未登录或已解除绑定',401);}
        $r=$this->db->fetchOne('SELECT * FROM router_devices WHERE token_hash=? AND revoked_at IS NULL',[hash('sha256',$plain)]);
        if(!$r){throw new Fault('TOKEN_INVALID','设备未登录或已解除绑定',401);}return $r;
    }
    public function owned($uid,$id,$admin=false){
        $this->ensure();$r=$this->db->fetchOne('SELECT * FROM router_devices WHERE id=?',[(int)$id]);
        if(!$r||(!$admin&&(int)$r['user_id']!==(int)$uid)){throw new Fault('FORBIDDEN','无权管理该路由器',403);}return $r;
    }
    public function networks($uid){
        return $this->db->fetchAll("SELECT n.id,n.network_id,n.name,n.expiry_date,n.lifecycle_status FROM networks n
            WHERE (n.user_id=? OR EXISTS (SELECT 1 FROM network_users nu WHERE nu.network_id=n.id AND nu.user_id=?))
            AND (n.lifecycle_status IS NULL OR n.lifecycle_status<>'deleted') ORDER BY n.id DESC",[(int)$uid,(int)$uid])?:[];
    }
    private function canAccess($uid,$network){
        if(!$network){return false;}
        if((int)$network['user_id']===(int)$uid){return true;}
        return (bool)$this->db->fetchOne('SELECT user_id FROM network_users WHERE network_id=? AND user_id=? LIMIT 1',[(int)$network['id'],(int)$uid]);
    }
    public static function active($n){return $n&&in_array($n['lifecycle_status']??'active',['active',null],true)&& (empty($n['expiry_date'])||strtotime($n['expiry_date'])>time());}
    public function save($r,$input){
        $cfg=self::config($input);
        foreach($cfg['networks'] as $id){$n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=?',[$id]);if(!$this->canAccess($r['user_id'],$n)||!self::active($n)){throw new Fault('NETWORK_UNAVAILABLE','只能连接本账号拥有或获分配且有效的网络',409);}}
        $this->db->execute('UPDATE router_devices SET config_json=?,config_rev=config_rev+1 WHERE id=?',[json_encode($cfg),(int)$r['id']]);
    }
    /** Local device API: only this router and accessible selected networks. */
    public function saveDevice($r,$input){
        $cfg=self::config($input);
        if(!array_key_exists('exit_settings',$input)){$this->save($r,$input);return;}
        $settings=$input['exit_settings'];
        if(!is_array($settings)||!is_array($settings['serving']??null)||count($settings['serving'])>16){throw new Fault('INVALID_INPUT','出口设置格式不正确',400);}
        $networks=[];
        foreach($cfg['networks'] as $id){$n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=?',[$id]);if(!$this->canAccess($r['user_id'],$n)||!self::active($n)){throw new Fault('NETWORK_UNAVAILABLE','只能设置本账号可用的网络',403);}$networks[$id]=$n;}
        foreach($settings['serving'] as $id=>$enabled){if(!isset($networks[$id])||!is_bool($enabled)){throw new Fault('INVALID_INPUT','只能设置已选择网络的出口',400);}}
        $exits=new NetworkExitService($this->db,$this->apiFactory);$exits->ensure();
        $choice=$settings['choice']??null;$chosenNetwork=null;
        if($choice!==null){
            if(!is_array($choice)||!is_string($choice['network_id']??null)||!isset($networks[$choice['network_id']])||!is_int($choice['exit_id']??null)||$choice['exit_id']<1){throw new Fault('INVALID_INPUT','请选择有效出口',400);}
            $chosenNetwork=$networks[$choice['network_id']];
            $exit=$this->db->fetchOne('SELECT * FROM network_exits WHERE id=? AND network_id=?',[$choice['exit_id'],$choice['network_id']]);
            if(!$exit||$exit['member_id']===$r['address']){throw new Fault('INVALID_INPUT','出口不存在或选择了本机',400);}
            foreach($settings['serving'] as $enabled){if($enabled){throw new Fault('INVALID_INPUT','作为出口时请先关闭使用其他出口',400);}}
            foreach($this->db->fetchAll('SELECT network_id FROM network_exits WHERE member_id=?',[$r['address']])?:[] as $own){if(in_array($own['network_id'],$cfg['networks'],true)&&(!array_key_exists($own['network_id'],$settings['serving'])||$settings['serving'][$own['network_id']])){throw new Fault('INVALID_INPUT','请先关闭本机所有网络的出口',400);}}
            // Choosing an exit can update the membership slot. Run schema checks before starting the save transaction.
            require_once APP_DIR . '/modules/membership/services/MembershipService.php';
            (new MembershipService($this->db))->ensure();
        }
        $this->db->beginTransaction();
        try{
        foreach($this->db->fetchAll('SELECT network_id FROM network_exits WHERE member_id=?',[$r['address']])?:[] as $own){if(!in_array($own['network_id'],$cfg['networks'],true)){$n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=?',[$own['network_id']]);if($n){$exits->unmarkExit($n,$r['address']);}}}
        foreach($settings['serving'] as $id=>$enabled){
            $existing=$this->db->fetchOne('SELECT id FROM network_exits WHERE network_id=? AND member_id=?',[$id,$r['address']]);
            if($enabled&&!$existing){$exits->markExit($networks[$id],$r['address']);}
            elseif(!$enabled&&$existing){$exits->unmarkExit($networks[$id],$r['address']);}
        }
        if($chosenNetwork){$exits->choose($chosenNetwork,$r['address'],$choice['exit_id']);if(($settings['routing_mode']??'')!=='list'){$exits->setMode($chosenNetwork,$r['address'],$cfg['exit_mode']==='all'?'global':'smart');}}
        else{$this->db->execute('DELETE FROM network_exit_choices WHERE member_id=?',[$r['address']]);}
        $this->save($r,$input);
        $this->db->commit();
        }catch(\Throwable $e){
            if($this->db->getPdo()->inTransaction()){$this->db->rollBack();}
            throw $e;
        }
    }
    private function deviceExitSettings($r,$cfg){
        $service=new NetworkExitService($this->db);$service->ensure();$options=[];$serving=[];
        foreach($cfg['networks'] as $id){foreach($service->exits($id) as $exit){
            if($exit['member_id']===$r['address']){$serving[$id]=true;continue;}
            $options[]=['network_id'=>$id,'exit_id'=>(int)$exit['id'],'label'=>$exit['label']?:$exit['member_id'],'state'=>$exit['state'],
                'gateway'=>filter_var($exit['zt_ip']??'',FILTER_VALIDATE_IP,FILTER_FLAG_IPV4)?:''];
        }if(!isset($serving[$id])){$serving[$id]=false;}}
        $chosen=$this->db->fetchOne('SELECT network_id,exit_id,mode FROM network_exit_choices WHERE member_id=? ORDER BY fallback,network_id LIMIT 1',[$r['address']]);
        return ['options'=>$options,'serving'=>$serving,'choice'=>$chosen?['network_id'=>$chosen['network_id'],'exit_id'=>(int)$chosen['exit_id']]:null,'mode'=>$chosen&&$chosen['mode']!==''?($chosen['mode']==='global'?'all':$chosen['mode']):$cfg['exit_mode']];
    }
    public function rename($r,$value){
        if(!empty($r['revoked_at'])){throw new Fault('ROUTER_REVOKED','设备已解除绑定',409);}
        if(!is_string($value)){$value='';}
        $name=trim($value);
        if($name===''||mb_strlen($name)>100){throw new Fault('INVALID_INPUT','路由器名称须为 1 至 100 个字符',400);}
        $this->db->beginTransaction();
        try{
            $this->db->execute('UPDATE router_devices SET name=? WHERE id=?',[$name,(int)$r['id']]);
            $this->db->execute('UPDATE user_zerotier_nodes SET device_name=? WHERE user_id=? AND address=?',[$name,(int)$r['user_id'],$r['address']]);
            $this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
    }
    private function api($n){if($this->apiFactory){return ($this->apiFactory)($n);}$c=NetworkLifecycle::resolveApiCredentials($this->db,$n);if(!$c){throw new Fault('CONTROLLER_UNAVAILABLE','网络控制器暂不可用',503);}return new ZeroTierApi($c['api_url'],$c['api_key']);}
    public function desired($r){
        $this->pendingRevocations=0;
        $this->selectedMoons=[];
        $cfg=self::config(json_decode($r['config_json'],true)?:[]);$allowed=[];
        if(empty($r['revoked_at'])){foreach($cfg['networks'] as $id){$n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=?',[$id]);if($this->canAccess($r['user_id'],$n)&&self::active($n)){
            $allowed[]=$id;
            $mid=strtolower(trim((string)($n['moon_id']??'')));
            $this->selectedMoons[$id]=preg_match('/^[a-f0-9]{10}$/D',$mid)?$mid:substr($id,0,10);
        }}}
        foreach($this->db->fetchAll('SELECT network_id FROM router_network_access WHERE router_id=? AND authorized=1',[$r['id']])?:[] as $access){
            if(in_array($access['network_id'],$allowed,true)){continue;}
            $n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=?',[$access['network_id']]);
            if($n){
                try{$this->api($n)->deauthorizeMember($access['network_id'],$r['address']);}
                catch(\Throwable $e){
                    // Keep authorized=1 as pending work; the next heartbeat/cron retries it.
                    // The expired network is already excluded from the returned configuration.
                    $this->pendingRevocations++;
                    $message='路由器撤权等待重试 router_id='.(int)$r['id'].' network_id='.$access['network_id'].' error='.get_class($e);
                    try{if($this->logger){($this->logger)($message,'warning');}else{\App\Helpers\Security::log($message,'warning');}}catch(\Throwable $ignored){}
                    continue;
                }
            }
            $this->db->execute('UPDATE router_network_access SET authorized=0 WHERE router_id=? AND network_id=?',[$r['id'],$access['network_id']]);
            $this->db->execute('UPDATE network_members SET authorization_status=0 WHERE network_id=? AND member_id=?',[$access['network_id'],$r['address']]);
        }
        $cfg['networks']=$allowed;return $cfg;
    }
    public function authorize($r,$id){
        $this->db->beginTransaction();$didAuthorize=false;$wasAuthorized=false;$api=null;
        try{
            $r=$this->db->fetchOne('SELECT * FROM router_devices WHERE id=? FOR UPDATE',[$r['id']]);
            $cfg=$this->desired($r);if(!in_array($id,$cfg['networks'],true)){throw new Fault('NETWORK_UNAVAILABLE','该网络未选择或已失效',403);}
            $n=$this->db->fetchOne('SELECT * FROM networks WHERE network_id=? FOR UPDATE',[$id]);
            if(!$this->canAccess($r['user_id'],$n)||!self::active($n)){throw new Fault('NETWORK_UNAVAILABLE','该网络已失效',409);}
            if(ZeroTierApi::isControllerNode($r['address'],$id)){throw new Fault('INVALID_INPUT','不能将控制器节点作为客户路由器授权',403);}
            $api=$this->api($n);$member=$api->getMemberFresh($id,$r['address']);
            if(!$member||strtolower($member['id']??$member['address']??$member['nodeId']??'')!==$r['address']){throw new Fault('NOT_JOINED','等待路由器加入网络后再授权',409);}
            NetworkSeatLimit::assertCanAuthorize($this->db,$n,$r['address']);
            $wasAuthorized=!empty($member['authorized']);
            // 记录插件管理的授权，离网、到期和设备撤销时对账。
            $existing=$this->db->fetchOne('SELECT router_id FROM router_network_access WHERE router_id=? AND network_id=?',[$r['id'],$id]);
            if(!$existing){$this->db->execute('INSERT INTO router_network_access(router_id,network_id,authorized) VALUES (?,?,1)',[$r['id'],$id]);}
            else{$this->db->execute('UPDATE router_network_access SET authorized=1 WHERE router_id=? AND network_id=?',[$r['id'],$id]);}
            $expiry=$n['expiry_date']?:null;
            $api->authorizeMember($id,$r['address'],true,$expiry?date('c',strtotime($expiry)):null);$didAuthorize=true;
            $m=$this->db->fetchOne('SELECT id FROM network_members WHERE network_id=? AND member_id=?',[$id,$r['address']]);
            if($m){$this->db->execute('UPDATE network_members SET authorization_status=1,expiry_at=?,member_name=?,updated_at=NOW() WHERE id=?',[$expiry,'路由器：'.$r['name'],$m['id']]);}
            else{$this->db->execute('INSERT INTO network_members(network_id,member_id,member_name,authorized_at,expiry_at,authorization_status,created_at,updated_at) VALUES (?,?,?,NOW(),?,1,NOW(),NOW())',[$id,$r['address'],'路由器：'.$r['name'],$expiry]);}
            $this->db->commit();return ['authorized'=>true];
        }catch(\Throwable $e){$this->db->rollBack();if($didAuthorize&&!$wasAuthorized&&$api){try{$api->deauthorizeMember($id,$r['address']);}catch(\Throwable $ignored){\App\Helpers\Security::log('路由器授权补偿失败 router_id='.(int)$r['id'],'error');}}throw $e;}
    }
    public function heartbeat($r,$body){
        $status=[];foreach(['version','model','board','firmware','architecture','message','update_state','exit_text'] as $k){$status[$k]=mb_substr(is_string($body[$k]??null)?$body[$k]:'',0,250);}
        if (($body['device_updates'] ?? false) === true) {
            $status['device_updates'] = true;
            $attempt = $body['device_update'] ?? null;
            if (is_array($attempt) && is_string($attempt['id'] ?? null) && preg_match('/^[a-f0-9]{32}$/D', $attempt['id'])
                    && in_array($attempt['state'] ?? '', ['installing', 'failed'], true)) {
                $status['device_update'] = ['id' => $attempt['id'], 'state' => $attempt['state'],
                    'message' => mb_substr(is_string($attempt['message'] ?? null) ? $attempt['message'] : '', 0, 250)];
            }
        }
        if(is_array($body['ai_health']??null)){$ai=$body['ai_health'];$status['ai_health']=['state'=>mb_substr(is_string($ai['state']??null)?$ai['state']:'',0,24),'summary'=>mb_substr(is_string($ai['summary']??null)?$ai['summary']:'',0,600),'checked_at'=>max(0,(int)($ai['checked_at']??0))];}
        $status['networks']=[];foreach(array_slice(is_array($body['networks']??null)?$body['networks']:[],0,16) as $n){if(!is_array($n)||!preg_match('/^[a-f0-9]{16}$/D',$n['id']??'')){continue;}$status['networks'][]=['id'=>$n['id'],'status'=>mb_substr((string)($n['status']??''),0,30),'ip'=>mb_substr((string)($n['ip']??''),0,200),'forwarding'=>in_array($n['forwarding']??'',['active','paused','error','pending','partial'],true)?$n['forwarding']:'pending','reason'=>mb_substr(is_string($n['reason']??null)?$n['reason']:'',0,500)];}
        $mem=is_array($body['memory']??null)?$body['memory']:[];
        if((int)($mem['total_kb']??0)>0){$status['memory']=['total_kb'=>(int)$mem['total_kb'],'available_kb'=>max(0,min((int)($mem['available_kb']??0),(int)$mem['total_kb']))];}
        $this->db->execute('UPDATE router_devices SET status_json=?,applied_rev=?,last_seen_at=NOW() WHERE id=?',[json_encode($status,JSON_UNESCAPED_UNICODE),max(0,(int)($body['applied_rev']??0)),$r['id']]);
        $config=$this->desired($r);
        $trafficAck=$this->recordTrafficReport($r,$body);
        try{require_once APP_DIR . '/modules/server/helpers/ServerRelay.php';\App\Helpers\ServerRelay::recordReports($this->db,'router:'.(int)$r['id'],$body['routes']??null,$_SERVER['REMOTE_ADDR']??'');}catch(\Throwable $e){}
        $moonIds=$this->selectedMoons;
        return ['router_id'=>(int)$r['id'],'config_rev'=>(int)$r['config_rev'],'config'=>$config,'exit_settings'=>$this->deviceExitSettings($r,$config),'lease_seconds'=>300,'update_requested'=>(int)$r['update_requested'],'networks'=>$this->networks($r['user_id']),'exits'=>$this->exitTasks($r,$body,$status['version']),
            'device_update'=>(new RouterDeviceUpdates($this->db))->offer($r,$status),
            'exit_route'=>($routes=$this->exitRoutes($r,$body,$config))[0]??null,'exit_routes'=>$routes,'route_lists'=>self::routeListsVersion(),'latency_targets'=>$this->latencyTargets($r,$body,$config),
            'traffic_ack'=>$trafficAck,'moon_ids'=>(object)$moonIds,'moons'=>$this->moonFiles($moonIds),'api_relays'=>$this->apiRelays()];
    }
    /** 网站中转地址（1.1.7 起插件直连不通时改走这些服务器）；出错不影响心跳。 */
    private function apiRelays(){
        try{require_once APP_DIR . '/modules/server/helpers/ServerRelay.php';return \App\Helpers\ServerRelay::apiRelays($this->db);}catch(\Throwable $e){return [];}
    }
    /**
     * 控制器的 Moon 文件随心跳下发：控制器换 IP 或中转入口变化后，插件按时间戳替换缓存的旧 Moon（1.1.6 起）。
     * 优先用控制器代理上传的版本，没有时读本机文件。
     */
    private function moonFiles($moonIds){
        $out=[];
        foreach(array_unique($moonIds) as $mid){
            if(!preg_match('/^[a-f0-9]{10}$/D',$mid)){continue;}
            $data=null;
            try{require_once APP_DIR . '/modules/server/helpers/ServerRelay.php';$data=\App\Helpers\ServerRelay::moonWorld($this->db,$mid);}catch(\Throwable $e){}
            if($data===null){$data=@file_get_contents('/var/lib/zerotier-one/moons.d/000000'.$mid.'.moon',false,null,0,4097);}
            if(!is_string($data)||strlen($data)<81||strlen($data)>4096||$data[0]!=="\x7f"){continue;}
            $out[]=['id'=>$mid,'world'=>base64_encode($data)];
        }
        return $out;
    }
    /** 出口测速：收下插件测的延迟；后台「组网助手」页面开着时才让插件测。测速出错不影响心跳。 */
    private function latencyTargets($r,$body,$config){
        if(!empty($r['revoked_at'])){return [];}
        try{
            require_once APP_DIR . '/modules/mesh/services/MeshLatencyService.php';
            return (new MeshLatencyService($this->db))->routerHeartbeat($r['address'],$config['networks'],$body['exit_latency']??null);
        }catch(\Throwable $e){return [];}
    }
    /**
     * 路由器走出口（作为使用者）：在网站上给这台路由器选了出口后，插件按 exit_mode 自动分流。
     * 只取第一个可用的出口；流量记在路由器所属账号上（服务器出口按账号额度放行）。
     */
    /** 主线路在前、备用线路在后（同一台出口在路由器其他网络里的地址）；旧插件只认 exit_route 即第一条。 */
    private function exitRoutes($r,$body,$config){
        if(!empty($r['revoked_at'])){return [];}
        $exits=new NetworkExitService($this->db);
        $exits->bindAccount($r['address'],(int)$r['user_id']);
        $report=is_array($body['exit_client']??null)?$body['exit_client']:null;
        if($report&&preg_match('/^[a-f0-9]{16}$/D',(string)($report['network_id']??''))){
            $exits->reportChoice($r['address'],$report['network_id'],!empty($report['ok']),is_string($report['message']??null)?$report['message']:'',is_string($report['ip']??null)?$report['ip']:'');
        }
        $out=[];
        foreach($exits->configFor($r['address']) as $route){
            if(in_array($route['network_id'],$config['networks'],true)){
                // 网站上给这台设了全局 / 智能分流就用网站的；路由器插件不支持「指定网站」，那时和没设一样用路由器自己的设置
                $site=['global'=>'all','smart'=>'smart'][$route['mode']??'']??null;
                $route['mode']=$site??$config['exit_mode'];
                unset($route['items']);
                $out[]=$route;
            }
        }
        return $out;
    }
    /** 智能分流列表的版本号（scripts/update-route-lists.sh 生成），没有列表时为空。 */
    public static function routeListsVersion(){
        $v=trim((string)@file_get_contents(ROOT_DIR.'/downloads/router/lists/version'));
        return preg_match('/^[a-f0-9]{16}$/D',$v)?$v:'';
    }
    /** 出口转发：收下插件上次执行的结果，返回本路由器要做出口的网络和放行的成员 IP。 */
    private function exitTasks($r,$body,$version){
        $exits=new NetworkExitService($this->db);
        $results=[];
        foreach(array_slice(is_array($body['exit_results']??null)?$body['exit_results']:[],0,16) as $x){
            if(is_array($x)&&(int)($x['exit_id']??0)>0){$results[(int)$x['exit_id']]=['ok'=>!empty($x['ok']),'message'=>is_string($x['message']??null)?$x['message']:''];}
        }
        $tasks=$exits->tasksFor('router',$r['id']);
        // 旧插件不认识出口任务，直接在网页上提示升级
        if($tasks&&version_compare(preg_match('/^\d+\.\d+\.\d+$/D',$version)?$version:'0.0.0','1.0.7','<')){
            foreach($tasks as $t){$results[$t['exit_id']]=['ok'=>false,'message'=>'路由器插件需升级到 1.0.7 或更新版本才能做出口'];}
        }
        if($results){$exits->reportExits('router',$r['id'],$results);}
        return $tasks;
    }
    /** Serialize each device's reports and commit the counter with the traffic, so lost responses are safe to retry. */
    private function recordTrafficReport($r,$body){
        $report=$body['traffic_report']??null;
        if($report!==null&&(!is_array($report)||!is_string($report['stream']??null)||!preg_match('/^[a-f0-9]{32}$/D',$report['stream'])||
            !is_int($report['sequence']??null)||$report['sequence']<1||!is_array($report['rows']??null)||count($report['rows'])>500)){
            throw new Fault('INVALID_INPUT','流量报告格式不正确',400);
        }
        $traffic=[];
        $rows=$report['rows']??($body['exit_traffic']??[]);
        foreach(array_slice(is_array($rows)?$rows:[],0,500) as $x){
            if(is_array($x)){$traffic[]=[(int)($x['exit_id']??0),is_string($x['ip']??null)?$x['ip']:'',(int)($x['up']??0),(int)($x['down']??0)];}
        }
        $exits=new NetworkExitService($this->db);
        // Old plugins retain their original protocol until upgraded.
        if($report===null){if($traffic){$exits->recordTraffic('router',$r['id'],$traffic);}return null;}
        $exits->ensure();
        $this->db->beginTransaction();
        try{
            $this->db->fetchOne('SELECT id FROM router_devices WHERE id=? FOR UPDATE',[$r['id']]);
            $stream=$this->db->fetchOne('SELECT last_sequence FROM router_traffic_streams WHERE router_id=? AND stream_id=?',[$r['id'],$report['stream']]);
            $previous=(int)($stream['last_sequence']??0);
            if($report['sequence']>$previous){
                if($report['sequence']!==$previous+1){throw new Fault('INVALID_INPUT','流量报告序号不连续',409);}
                if($traffic){$exits->recordTraffic('router',$r['id'],$traffic);}
                if($stream){$this->db->execute('UPDATE router_traffic_streams SET last_sequence=? WHERE router_id=? AND stream_id=?',[$report['sequence'],$r['id'],$report['stream']]);}
                else{$this->db->execute('INSERT INTO router_traffic_streams(router_id,stream_id,last_sequence) VALUES (?,?,?)',[$r['id'],$report['stream'],$report['sequence']]);}
            }
            $this->db->commit();
        }catch(\Throwable $e){$this->db->rollBack();throw $e;}
        return ['stream'=>$report['stream'],'sequence'=>$report['sequence']];
    }
    public function revoke($r){$this->db->execute('UPDATE router_devices SET revoked_at=NOW(),config_rev=config_rev+1 WHERE id=?',[$r['id']]);$r['revoked_at']=date('Y-m-d H:i:s');$this->desired($r);}
    public function reconcile(){
        $this->ensure();$errors=0;
        foreach($this->db->fetchAll('SELECT * FROM router_devices')?:[] as $r){try{$this->desired($r);$errors+=$this->pendingRevocations;}catch(\Throwable $e){$errors++;}}
        $this->db->execute('DELETE FROM router_console_requests WHERE created_at < ? AND
            (created_at < ? OR request_json NOT LIKE ?)',
            [date('Y-m-d H:i:s',time()-120),date('Y-m-d H:i:s',time()-900),'{"kind":"onvif_discovery"%']);
        $this->db->execute('DELETE FROM router_console_sessions WHERE expires_at < ?', [date('Y-m-d H:i:s')]);
        require_once APP_DIR . '/modules/router/services/RouterSiteRoutes.php';
        $errors+=(new RouterSiteRoutes($this->db, $this->apiFactory))->reconcile();
        return ['errors'=>$errors];
    }
}
