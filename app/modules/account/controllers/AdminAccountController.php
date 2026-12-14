<?php
require_once DB_DIR.'/Connection.php';
require_once APP_DIR . '/modules/account/services/AdminAccountService.php';
require_once APP_DIR . '/modules/account/helpers/LoginAttempts.php';
require_once APP_DIR . '/modules/account/services/RegistrationEmailService.php';
use App\Services\AdminAccountService;
use App\Helpers\Security;
use App\Helpers\WebLoginSession;
use App\Helpers\LoginAttempts;

class AdminAccountController {
    private $db;
    private $service;
    public function __construct() {$this->db=Connection::getInstance();$this->service=new AdminAccountService($this->db);}
    public function profile() {$this->render('profile');}
    private function emailVerification() {
        return new \App\Services\RegistrationEmailService($this->db,null,null,'change-email:'.(int)$_SESSION['user']['id']);
    }
    public function emailCode() {
        header('Content-Type: application/json; charset=UTF-8');
        if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){http_response_code(403);echo json_encode(['ok'=>false,'message'=>'页面已过期，请刷新后重试']);exit;}
        try {
            if(empty($_SESSION['change_email_binding'])){$_SESSION['change_email_binding']=bin2hex(random_bytes(32));}
            $result=$this->emailVerification()->send($_POST['new_email']??'',$_SESSION['change_email_binding'],$_SERVER['REMOTE_ADDR']??'');
            echo json_encode(['ok'=>true]+$result,JSON_UNESCAPED_UNICODE);
        }catch(\App\Services\RegistrationEmailException $e){http_response_code($e->status);echo json_encode(['ok'=>false,'message'=>$e->getMessage(),'retry_after'=>$e->retryAfter],JSON_UNESCAPED_UNICODE);}
        catch(\Throwable $e){http_response_code(500);echo json_encode(['ok'=>false,'message'=>'验证码发送失败，请稍后重试'],JSON_UNESCAPED_UNICODE);}
        exit;
    }
    public function emailPost() {
        $this->csrf('/admin/account/profile');
        try {
            $uid=(int)$_SESSION['user']['id'];
            $email=$this->emailVerification()->complete($_POST['new_email']??'',$_POST['email_code']??'',$_SESSION['change_email_binding']??'',function($email) use($uid){
                $this->db->execute('UPDATE users SET email=? WHERE id=?',[$email,$uid]);return $email;
            });
            $_SESSION['user']['email']=$email;unset($_SESSION['change_email_binding']);
            $_SESSION['success']='邮箱已修改，新邮箱可用于登录';
        }catch(\App\Services\RegistrationEmailException $e){$_SESSION['error']=$e->getMessage();}
        catch(\PDOException $e){if($e->getCode()==='23000'){$_SESSION['error']='该邮箱已被使用，请更换邮箱';}else{$this->failure($e);}}
        catch(\Throwable $e){$this->failure($e);}
        header('Location: /admin/account/profile');exit;
    }
    public function password() {$this->render('password');}
    public function devices() {$this->render('devices');}
    private function render($tab) {
        $user=$this->service->user((int)$_SESSION['user']['id']);
        $devices=$tab==='devices'?$this->service->devices($user['id'],session_id()):[];
        $csrfToken=Security::generateCsrfToken();include APP_DIR . '/modules/account/views/admin/account.php';
    }
    private function csrf($target) {
        if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){$_SESSION['error']='页面已过期，请刷新后重试';header('Location: '.$target);exit;}
    }
    private function failure($e) {
        if($e instanceof \InvalidArgumentException || $e instanceof \App\Helpers\DesktopApiException){$_SESSION['error']=$e->getMessage();}
        else{Security::log('管理员账号操作失败: '.$e->getMessage(),'error');$_SESSION['error']='操作失败，请稍后重试';}
    }
    public function profilePost() {
        $this->csrf('/admin/account/profile');
        try{$u=$this->service->profile((int)$_SESSION['user']['id'],$_POST['name']??'',$_POST['zerotier_id']??'');$_SESSION['user']['name']=$u['name'];$_SESSION['user']['zerotier_id']=$u['zerotier_id']??null;if(!empty($u['zerotier_id'])){unset($_SESSION['needs_zerotier_id']);}$_SESSION['success']='个人资料已保存';}
        catch(\Throwable $e){$this->failure($e);}
        header('Location: /admin/account/profile');exit;
    }
    public function passwordPost() {
        $this->csrf('/admin/account/password');
        try {
            LoginAttempts::assertNotLocked($this->db,$_SESSION['user']['email']);
            $hash=$this->service->password((int)$_SESSION['user']['id'],$_POST['old_password']??'',$_POST['new_password']??'',$_POST['confirm_password']??'');
            session_regenerate_id(true);$_SESSION['user']['password']=$hash;unset($_SESSION['csrf_token']);
            WebLoginSession::validate($this->db,$_SESSION,session_id(),$_SERVER);
            Security::log('管理员修改本人密码 user_id='.(int)$_SESSION['user']['id']);
            $_SESSION['success']='密码已修改，当前浏览器保留登录，其他网页登录和桌面登录已撤销';
        }catch(\Throwable $e){
            if($e instanceof \InvalidArgumentException && $e->getCode()===1001){try{LoginAttempts::recordFailure($this->db,$_SESSION['user']['email']);}catch(\Throwable $lock){$e=$lock;}}
            $this->failure($e);
        }
        header('Location: /admin/account/password');exit;
    }
    public function revoke() {
        $this->csrf('/admin/account/devices');$kind=(string)($_POST['kind']??'');$key=(string)($_POST['key']??'');
        try {
            $ok=$this->service->revoke((int)$_SESSION['user']['id'],$kind,$key);
            if($ok&&$kind==='web'&&hash_equals(WebLoginSession::hash(session_id()),$key)){WebLoginSession::clear();header('Location: /login');exit;}
            $_SESSION[$ok?'success':'error']=$ok?'该设备登录已退出，将在下次请求时要求重新登录':'该登录已失效或不属于当前账号';
        }catch(\Throwable $e){$this->failure($e);}
        header('Location: /admin/account/devices');exit;
    }
    public function logout() {
        $this->csrf('/admin/account/profile');
        WebLoginSession::revoke($this->db,(int)$_SESSION['user']['id'],WebLoginSession::hash(session_id()));
        WebLoginSession::clear();header('Location: /');exit;
    }
}
