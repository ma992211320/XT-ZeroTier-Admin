<?php
// Render the signed-in router page without a production database connection.
$stubDir=sys_get_temp_dir().'/kjrouter-view-'.bin2hex(random_bytes(5));
mkdir($stubDir);file_put_contents($stubDir.'/Connection.php','<?php');
define('APP_DIR',dirname(__DIR__, 2).'/app');define('DB_DIR',$stubDir);
require APP_DIR . '/modules/router/services/RouterService.php';
class Connection {
    public static function getInstance(){return new self;}
    public function fetchOne($query,$params=[]){return ['balance'=>0,'invite_code'=>''];}
    public function fetchAll($query,$params=[]){return [];}
}
$_SESSION=['user'=>['id'=>4,'role'=>'user','username'=>'测试用户']];
$_SERVER['REQUEST_URI']='/user/routers';
$csrfToken=App\Helpers\Security::generateCsrfToken();
$devices=[['id'=>7,'user_id'=>4,'name'=>'京东云 <测试>','address'=>'abcdef1234',
    'config_json'=>'{"mode":"main","networks":["111111111144e6a9"]}',
    'status_json'=>'{"version":"1.1.12","ai_health":{"summary":"<script>AI-test</script>"},"networks":[{"id":"111111111144e6a9","status":"OK","ip":"192.168.43.13/24"}]}',
    'revoked_at'=>null,'last_seen_at'=>date('Y-m-d H:i:s'),'applied_rev'=>2,'config_rev'=>2]];
$networks=[7=>[['name'=>'测试网络','network_id'=>'111111111144e6a9','expiry_date'=>null,'lifecycle_status'=>'active']]];
ob_start();include APP_DIR . '/modules/router/views/user/routers.php';$html=ob_get_clean();
unlink($stubDir.'/Connection.php');rmdir($stubDir);
if(str_contains($html,'京东云 <测试>')||!str_contains($html,'京东云 &lt;测试&gt;')){throw new RuntimeException('router name not escaped');}
if(str_contains($html,'<script>AI-test</script>')||!str_contains($html,'&lt;script&gt;AI-test&lt;/script&gt;')){throw new RuntimeException('AI summary escaping failed');}
libxml_use_internal_errors(true);$dom=new DOMDocument();$dom->loadHTML('<?xml encoding="UTF-8">'.$html);$xpath=new DOMXPath($dom);
if($xpath->query('//input[@name="device_name" and @value="京东云 <测试>"]')->length!==1){throw new RuntimeException('rename input missing');}
if($xpath->query('//button[@name="action" and @value="rename"]')->length!==1){throw new RuntimeException('rename button missing');}
if($xpath->query('//button[contains(@class,"kr-diagnose")]')->length!==1){throw new RuntimeException('diagnostic button missing');}
if($xpath->query('//input[@name="target_ip"]')->length!==1){throw new RuntimeException('diagnostic target missing');}
echo "PASS: router user page renders rename and diagnostic controls with escaped values\n";

if($xpath->query('//button[@name="action" and @value="ai_check"]')->length!==1){throw new RuntimeException('AI check button missing');}
