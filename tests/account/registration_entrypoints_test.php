<?php
// Source inventory complements the OTP service tests: a new account-creation path must be audited.
$root=dirname(__DIR__, 2);
function check($value,$message) { if(!$value)throw new RuntimeException($message); }
$writers=[];
foreach(new RecursiveIteratorIterator(new RecursiveDirectoryIterator($root.'/app',FilesystemIterator::SKIP_DOTS)) as $file) {
    if($file->getExtension()!=='php'||str_contains($file->getPathname(),'/cache/'))continue;
    foreach(token_get_all(file_get_contents($file->getPathname())) as $token) {
        if(is_array($token)&&in_array($token[0],[T_CONSTANT_ENCAPSED_STRING,T_ENCAPSED_AND_WHITESPACE],true)
            &&preg_match('/\bINSERT\s+(?:IGNORE\s+)?INTO\s+`?users`?\s*\(/i',$token[1])) {
            $writers[substr($file->getPathname(),strlen($root)+1)]=true;
        }
    }
}
$found=array_keys($writers);sort($found);
$expected=['app/modules/account/controllers/AuthController.php','app/modules/desktop/controllers/DesktopApiController.php','app/modules/account/controllers/UserAdminController.php'];sort($expected);
check($found===$expected,'Account-creation entry points changed; audit email verification before updating this inventory: '.json_encode($found));
$web=file_get_contents($root.'/app/modules/account/controllers/AuthController.php');
$desktop=file_get_contents($root.'/app/modules/desktop/controllers/DesktopApiController.php');
$web=substr($web,strpos($web,'public function registerPost()'),strpos($web,'public function registerEmailCode()')-strpos($web,'public function registerPost()'));
$desktop=substr($desktop,strpos($desktop,'public function register()'),strpos($desktop,'public function registerEmailCode()')-strpos($desktop,'public function register()'));
foreach(['website'=>$web,'desktop'=>$desktop] as $entry=>$code) {
    $verifiedAt=strpos($code,'->complete(');$insertAt=strpos($code,'INSERT INTO users');
    check(str_contains($code,'RegistrationEmailService')&&$verifiedAt!==false&&$insertAt!==false&&$verifiedAt<$insertAt,'Unverified public signup path: '.$entry);
    check(str_contains($code,'email_code'),'OTP missing in '.$entry);
}
check(str_contains($desktop,'verification_token')&&str_contains($desktop,'EMAIL_VERIFICATION_REQUIRED'),'Desktop verification binding/fallback guard missing');
$routes='';foreach(glob($root.'/app/modules/*/routes.php') ?: [] as $routeFile)$routes.=file_get_contents($routeFile)."\n";
function routeBody($routes,$path) {
    $pattern="~['\"]".preg_quote($path,'~')."['\"]\\s*=>\\s*\\[(.*?)\\]~s";
    check(preg_match($pattern,$routes,$match)===1,'Registration route missing: '.$path);
    return $match[1];
}
foreach(['/register/post','/api/desktop/register','/register/send-code','/api/desktop/register-code'] as $route) {
    check(preg_match("/['\"]method['\"]\\s*=>\\s*['\"]POST['\"]/",routeBody($routes,$route))===1,'Registration route must be POST: '.$route);
}
check(preg_match("/['\"]middleware['\"]\\s*=>\\s*['\"]admin['\"]/",routeBody($routes,'/admin/add-user/post'))===1,'Administrator account provisioning must not become a public signup endpoint');
echo "PASS registration inventory: website and desktop signup verify email; invitation/company variants share these paths; administrator provisioning remains restricted\n";
