<?php
define('APP_DIR',dirname(__DIR__, 2).'/app');require APP_DIR . '/modules/router/services/RouterConsole.php';
use App\Services\RouterConsole as Console;
function consoleAssert($ok,$message){if(!$ok){throw new RuntimeException($message);}}
$prefix='/router-access/'.str_repeat('a',64);
$asset='/luci-static/argon/css/cascade.css';$url=Console::assetUrl($asset,$prefix);
consoleAssert(!preg_match('/\.(css|js|png|woff2?)$/',$url),'Asset route still matches static extension');
consoleAssert(base64_decode(strtr(basename($url),'-_','+/'))===$asset,'Asset path did not round trip');
$html='<html><head><link href="/luci-static/argon/css/cascade.css?v=1"><script src="/luci-static/resources/luci.js"></script></head><body><form action="/cgi-bin/luci/admin/wizard"></form><script>var resource="/luci-static/resources";</script></body></html>';
$result=Console::rewrite($html,'text/html',$prefix,'/cgi-bin/luci/admin/wizard');
consoleAssert(str_contains($result,$url.'?v=1'),'Stylesheet was not routed through asset endpoint');
consoleAssert(str_contains($result,Console::assetUrl('/luci-static/resources/luci.js',$prefix)),'Script was not routed through asset endpoint');
consoleAssert(str_contains($result,'action="'.$prefix.'/cgi-bin/luci/admin/wizard"'),'Form action not prefixed');
consoleAssert(str_contains($result,'data-router-prefix="'.$prefix.'"'),'Browser URL mapper missing');
consoleAssert(str_contains($result,'window.WebSocket = RouterSocket'),'TTYD transport must be injected before terminal scripts');
consoleAssert(strpos($result,'data-router-prefix=')<strpos($result,'<link'),'Browser mapper must run before LuCI scripts');
consoleAssert(str_contains($result,'var resource="'.$prefix.'/luci-static/resources"'),'Dynamic resource base corrupted');
$css='@font-face{src:url("../fonts/icons.woff2?v=2")} .x{background:url(../images/logo.png)} @import "extra.css"; .y{background:url(data:image/png;base64,AAAA)}';
$render=Console::rewrite($css,'text/css',$prefix,$asset);
foreach(['/luci-static/argon/fonts/icons.woff2?v=2','/luci-static/argon/images/logo.png','/luci-static/argon/css/extra.css'] as $expected){consoleAssert(str_contains($render,Console::assetUrl($expected,$prefix)),'Relative CSS resource failed: '.$expected);}
consoleAssert(str_contains($render,'url(data:image/png;base64,AAAA)'),'Data URL changed');
$binary=random_bytes(100);consoleAssert(Console::rewrite($binary,'image/png',$prefix,$asset)===$binary,'Binary response modified');
foreach(['/cgi-bin/luci/admin/wizard','/luci-static/argon/css/cascade.css','/ubus'] as $path){consoleAssert(Console::validPath($path),'Valid path rejected');}
foreach(['/etc/passwd','/cgi-bin/luci/../../etc/passwd','/luci-static/%252e%252e/etc/passwd','/luci-static/%0afoo','//example.test/luci-static/a.css'] as $path){consoleAssert(!Console::validPath($path),'Unsafe relay path accepted');}
echo "PASS: extension-free assets, HTML/CSS/JS resource paths, relative fonts/images/imports, early runtime mapper, binary responses and traversal rejection\n";
