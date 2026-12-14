<?php
// 真实模板 + 内存夹具，无真实数据库连接。
$stub=sys_get_temp_dir().'/print-views-'.bin2hex(random_bytes(4));mkdir($stub);file_put_contents($stub.'/Connection.php','<?php');
register_shutdown_function(function()use($stub){@unlink($stub.'/Connection.php');@rmdir($stub);});
define('ROOT_DIR',dirname(__DIR__, 2));define('APP_DIR',ROOT_DIR.'/app');define('DB_DIR',$stub);
require APP_DIR . '/common/helpers/Security.php';require APP_DIR . '/modules/print/services/PrintBillingService.php';
class Connection { static function getInstance(){return new self;}function fetchOne($q,$p=[]){return strpos($q,'SELECT balance')!==false?['balance'=>'0.18','invite_code'=>'']:null;}function fetchAll($q,$p=[]){return [];} }
function check($v,$m){if(!$v)throw new RuntimeException($m);}
function dom($h){libxml_use_internal_errors(true);$d=new DOMDocument();$d->loadHTML('<?xml encoding="UTF-8">'.$h);return new DOMXPath($d);}
$_SESSION=['user'=>['id'=>1,'role'=>'admin','username'=>'测试管理员','balance'=>0]];$_SERVER['REQUEST_URI']='/admin/print-billing';
$csrfToken='fee-csrf';$settings=['enabled'=>true,'bps'=>600,'percent'=>'6.00'];$summary=['count'=>1,'gross_cents'=>20,'fee_units'=>12000,'income_units'=>188000];
$j=['id'=>str_repeat('a',32),'created_at'=>'2026-10-27 12:00:00','payer_name'=>'打印者','owner_name'=>'共享方','payer_id'=>2,'owner_id'=>1,'printer_name'=>'HP <script>','document_name'=>'<img src=x onerror=alert(1)>','pages'=>1,'unit_cents'=>20,'gross_cents'=>20,'fee_bps'=>600,'fee_units'=>12000,'income_units'=>188000,'status'=>'succeeded','resolution_note'=>''];
$pending=$j;$pending['id']=str_repeat('b',32);$pending['status']='review';$jobs=[$j,$pending];
ob_start();include APP_DIR . '/modules/print/views/admin/print_billing.php';$html=ob_get_clean();$x=dom($html);
check(strpos($html,'平台手续费 ¥0.012000')!==false&&strpos($html,'¥0.188000')!==false,'exact platform and owner amounts');
check($x->query('//form[@action="/admin/print-billing/settings"]//input[@name="csrf_token" and @value="fee-csrf"]')->length===1,'fee settings CSRF');
check($x->query('//form[@action="/admin/print-billing/resolve"]')->length===1,'only uncertain task can resolve');
check($x->query('//form[@action="/admin/print-billing/resolve"]//input[@name="note" and @required]')->length===1,'mandatory resolution note');
check(strpos($html,'&lt;img')!==false&&$x->query('//img[@onerror]')->length===0,'document title escaping');
$_SESSION['user']['role']='user';$_SERVER['REQUEST_URI']='/user/print-billing';$uid=1;$wallet=['balance'=>'0.18','remainder'=>'0.008000','total'=>'0.188000'];$jobs=[$j];
ob_start();include APP_DIR . '/modules/print/views/user/print_billing.php';$html=ob_get_clean();$x=dom($html);
check(strpos($html,'¥0.008000')!==false&&strpos($html,'¥0.188000')!==false,'user subcent balance visible');
check(strpos($html,'打印收入')!==false&&$x->query('//a[@href="/user/print-billing"]')->length>0,'user account entry and income');
echo "PASS: admin fee totals, precision, CSRF, safe task resolution, escaping, user income/remainder visibility\n";
