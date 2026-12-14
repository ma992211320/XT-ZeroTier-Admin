<?php
// Render fixture without a production database connection.
define('APP_DIR',dirname(__DIR__, 2).'/app');define('DB_DIR',dirname(__DIR__, 2).'/db');
require APP_DIR . '/modules/router/services/RouterService.php';
class Connection {public static function getInstance(){return new self;}public function fetchOne($q,$p=[]){return ['c'=>0];}}
$_SESSION=['user'=>['id'=>1,'role'=>'admin','username'=>'测试管理员','name'=>'测试管理员']];
$_SERVER['REQUEST_URI']='/admin/routers';$isAdmin=true;$base='/admin/routers';$csrfToken=App\Helpers\Security::generateCsrfToken();
$devices=[['id'=>7,'user_id'=>1,'name'=>'京东云 <测试>','address'=>'abcdef1234','config_json'=>'{"mode":"bypass","networks":["1234567890123456"]}','status_json'=>'{"version":"0.1.0-beta1","model":"JDCloud AX1800 Pro","message":"连接正常","networks":[{"id":"1234567890123456","status":"OK","ip":"10.33.0.2"}]}','revoked_at'=>null,'last_seen_at'=>date('Y-m-d H:i:s'),'applied_rev'=>2,'config_rev'=>2]];
$networks=[7=>[['name'=>'测试网络','network_id'=>'1234567890123456','expiry_date'=>'2099-01-01','lifecycle_status'=>'active']]];
ob_start();include APP_DIR . '/modules/router/views/router_devices.php';$html=ob_get_clean();
if(str_contains($html,'京东云 <测试>')||!str_contains($html,'京东云 &lt;测试&gt;')){throw new RuntimeException('router name escaping failed');}
libxml_use_internal_errors(true);$dom=new DOMDocument();$dom->loadHTML('<?xml encoding="UTF-8">'.$html);$xpath=new DOMXPath($dom);
if($xpath->query('//form[@action="/admin/routers/save"]')->length!==1||$xpath->query('//input[@name="networks[]" and @checked]')->length!==1||$xpath->query('//select/option[@value="bypass" and @selected]')->length!==1){throw new RuntimeException('router form fixture invalid');}
foreach($xpath->query('//form[@method="post"]') as $form){if($xpath->query('.//input[@name="csrf_token"]',$form)->length<1){throw new RuntimeException('missing form csrf');}}
echo "PASS: router management page render, escaping, selected mode/networks and CSRF fields; no production DB used\n";
