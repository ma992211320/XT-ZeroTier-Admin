<?php
require dirname(__DIR__, 2).'/app/modules/network/services/NetworkRouteService.php';
use App\Services\NetworkRouteService;
class RouteTestApi {
 public $routes;public $payload;public $reads=[];public $ignore=false;
 public function __construct($routes){$this->routes=$routes;}
 public function getNetworkInfo($id,$fresh=false){$this->reads[]=$fresh;return ['routes'=>$this->routes,'name'=>'unchanged'];}
 public function updateNetwork($id,$payload){$this->payload=$payload;if(!$this->ignore){$this->routes=$payload['routes'];}return ['routes'=>$this->routes];}
}
function routeCheck($ok,$message){if(!$ok){throw new RuntimeException($message);}}
$routes=[['target'=>'192.168.42.0/24','via'=>null],['target'=>'192.168.44.0/24','via'=>'192.168.42.151'],['target'=>'192.168.8.0/24','via'=>'192.168.42.170'],['target'=>'192.168.9.0/24','via'=>'192.168.42.209']];
foreach([0,1,2,3] as $remove){
 $api=new RouteTestApi($routes);$remaining=NetworkRouteService::remove($api,'test',$routes[$remove]['target']);
 routeCheck(count($remaining)===3&&array_is_list($api->payload['routes']),'deleted route left object-shaped JSON');
 routeCheck(array_keys($api->payload)===['routes'],'unrelated network fields sent');
 routeCheck($api->reads===[true,true],'read or verification used stale cache');
 foreach($remaining as $r){routeCheck($r['target']!==$routes[$remove]['target'],'target retained');}
 routeCheck(array_values(array_filter($routes,fn($r)=>$r['target']!==$routes[$remove]['target']))===$remaining,'other routes modified');
}
$api=new RouteTestApi([$routes[0]]);routeCheck(NetworkRouteService::remove($api,'test',$routes[0]['target'])===[],'last route not an empty array');
$api=new RouteTestApi($routes);$api->ignore=true;
try{NetworkRouteService::remove($api,'test','192.168.8.0/24');throw new LogicException('ignored update reported success');}catch(RuntimeException $e){routeCheck(!($e instanceof LogicException),'missing controller confirmation');}
foreach(['192.168.8.0','192.168.8.0/99',[]] as $bad){try{NetworkRouteService::remove(new RouteTestApi($routes),'test',$bad);throw new LogicException('bad input accepted');}catch(InvalidArgumentException $e){}}
echo "PASS: first/middle/last deletion, contiguous JSON arrays, empty route list, fresh reads, route-only patch, unchanged peers and controller confirmation; no real controller accessed\n";
