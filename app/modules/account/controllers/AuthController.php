<?php
// 认证控制器
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/account/services/AdminAccountService.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
require_once APP_DIR . '/modules/desktop/helpers/DesktopWebTicket.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once APP_DIR . '/modules/account/helpers/AccountFields.php';
require_once APP_DIR . '/modules/account/services/RegistrationEmailService.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\UserHierarchy;
use App\Helpers\DesktopWebTicket;
use App\Helpers\UserZerotier;
use App\Helpers\AccountFields;

class AuthController {
    public function login() {
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();
        // 显示登录页面
        include APP_DIR . '/modules/account/views/auth/login.php';
    }
    
    public function loginPost() {
        if (($_SERVER['REQUEST_METHOD'] ?? '') === 'GET') {
            header('Location: /login', true, 302);
            return;
        }

        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /login');
            exit;
        }
        
        // 处理登录请求
        $email = Security::sanitize($_POST['email'] ?? '');
        $password = (string) ($_POST['password'] ?? '');
        
        // 验证输入
        if (empty($email) || empty($password)) {
            $_SESSION['error'] = '请输入邮箱和密码';
            header('Location: /login');
            exit;
        }
        
        // 验证用户
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        
        $user = $db->fetchOne('SELECT * FROM users WHERE email = ?', [$email]);
        if (!$user || !\App\Services\AdminAccountService::verifyPassword($password, $user['password'])) {
            $_SESSION['error'] = '邮箱或密码错误';
            header('Location: /login');
            exit;
        }
        
        // 登录成功
        $db->execute('UPDATE users SET last_login_at = NOW() WHERE id = ?', [$user['id']]);
        $user['last_login_at'] = date('Y-m-d H:i:s');
        session_regenerate_id(true);
        $_SESSION['user'] = $user;
        Security::log('用户登录: ' . $email);
        
        if (isset($user['role']) && $user['role'] === 'admin') {
            header('Location: /admin/dashboard');
        } else {
            header('Location: /user/dashboard');
        }
        exit;
    }
    
    public function register() {
        // 生成CSRF令牌
        $csrfToken = Security::generateCsrfToken();

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        UserHierarchy::ensureSchema($db);

        $inviteRef = Security::sanitize($_GET['ref'] ?? $_SESSION['register_old']['invite_ref'] ?? '');
        $inviter = null;
        if ($inviteRef !== '') {
            $inviter = UserHierarchy::resolveInviter($db, $inviteRef);
            if (!$inviter) {
                $_SESSION['error'] = '邀请链接无效或已失效';
            }
        }

        // 显示注册页面
        include APP_DIR . '/modules/account/views/auth/register.php';
    }
    
    public function registerPost() {
        // 验证CSRF令牌
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /register');
            exit;
        }
        
        $_SESSION['register_old'] = [
            'username'=>trim((string)($_POST['username']??'')), 'email'=>trim((string)($_POST['email']??'')),
            'account_type'=>(string)($_POST['account_type']??'personal'), 'company_name'=>trim((string)($_POST['company_name']??'')),
            'invite_ref'=>(string)($_POST['invite_ref']??'')
        ];
        // 处理注册请求
        $username = Security::sanitize($_POST['username'] ?? '');
        $email = Security::sanitize($_POST['email'] ?? '');
        $password = Security::sanitize($_POST['password'] ?? '');
        $confirmPassword = Security::sanitize($_POST['confirm_password'] ?? '');
        $account = AccountFields::normalize($_POST['account_type'] ?? '', $_POST['company_name'] ?? '', true);

        if ($username === '' || $email === '' || $password === '' || $confirmPassword === '') {
            $_SESSION['error'] = '请填写用户名、邮箱和密码';
            header('Location: /register');
            exit;
        }
        if ($account['error'] !== '') {
            $_SESSION['error'] = $account['error'];
            header('Location: /register');
            exit;
        }
        if (!filter_var($email, FILTER_VALIDATE_EMAIL)) {
            $_SESSION['error'] = '邮箱格式不正确';
            header('Location: /register');
            exit;
        }
        if (strlen($password) < 6) {
            $_SESSION['error'] = '密码至少6位字符';
            header('Location: /register');
            exit;
        }
        if ($password !== $confirmPassword) {
            $_SESSION['error'] = '两次密码输入不一致';
            header('Location: /register');
            exit;
        }

        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);
        UserHierarchy::ensureSchema($db);

        $inviteRef = Security::sanitize($_POST['invite_ref'] ?? '');
        $parentId = null;
        if ($inviteRef !== '') {
            $inviter = UserHierarchy::resolveInviter($db, $inviteRef);
            if (!$inviter) {
                $_SESSION['error'] = '邀请链接无效，请通过子管理员分享的链接注册';
                header('Location: /register');
                exit;
            }
            $parentId = (int) $inviter['id'];
        }
        
        $existingUser = $db->fetchOne('SELECT * FROM users WHERE email = ?', [$email]);
        if ($existingUser) {
            $_SESSION['error'] = '该邮箱已被注册';
            header('Location: /register');
            exit;
        }

        try {
            $service=new \App\Services\RegistrationEmailService($db);
            $user=$service->complete($email,$_POST['email_code']??'',$_SESSION['register_email_binding']??'',function($verifiedEmail)use($db,$username,$password,$parentId,$account){
                $db->execute(
                    'INSERT INTO users (username, zerotier_id, email, password, parent_id, role, account_type, company_name) VALUES (?, NULL, ?, ?, ?, ?, ?, ?)',
                    [$username,$verifiedEmail,Security::hashPassword($password),$parentId,'user',$account['account_type'],$account['company_name']]
                );
                return $db->fetchOne('SELECT * FROM users WHERE id=?',[(int)$db->lastInsertId()]);
            });
        } catch (\App\Services\RegistrationEmailException $e) {
            $_SESSION['error']=$e->getMessage();header('Location: /register');exit;
        } catch (\Throwable $e) {
            Security::log('邮箱验证注册失败: '.get_class($e),'error');
            $_SESSION['error']='注册失败，请稍后重试';header('Location: /register');exit;
        }
        session_regenerate_id(true);
        $_SESSION['user']=$user;
        unset($_SESSION['register_old'],$_SESSION['register_email_binding']);
        Security::log('用户注册: ' . $email);
        
        header('Location: /user/dashboard');
        exit;
    }
    
    /** 发送网站注册验证码：CSRF + 服务端邮箱/IP 限流。 */
    public function registerEmailCode() {
        header('Content-Type: application/json; charset=utf-8');header('Cache-Control: no-store');
        $status=200;
        try {
            if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){throw new \App\Services\RegistrationEmailException('页面已过期，请刷新后重试',403);}
            require_once DB_DIR.'/Connection.php';$db=Connection::getInstance();
            if(empty($_SESSION['register_email_binding'])){$_SESSION['register_email_binding']=bin2hex(random_bytes(32));}
            $result=(new \App\Services\RegistrationEmailService($db))->send($_POST['email']??'',$_SESSION['register_email_binding'],$_SERVER['REMOTE_ADDR']??'');
            $body=['ok'=>true]+$result;
        } catch (\App\Services\RegistrationEmailException $e) {$status=$e->status;$body=['ok'=>false,'message'=>$e->getMessage(),'retry_after'=>$e->retryAfter];}
        catch (\Throwable $e) {Security::log('注册验证码请求失败: '.get_class($e),'error');$status=503;$body=['ok'=>false,'message'=>'验证码发送暂不可用，请稍后重试'];}
        http_response_code($status);echo json_encode($body,JSON_UNESCAPED_UNICODE);exit;
    }

    public function forgotPassword() {
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/account/views/auth/forgot_password.php';
    }

    /** 忘记密码：向已注册邮箱发送重置验证码。 */
    public function forgotPasswordCode() {
        $this->passwordCodeResponse(function () { return $_POST['email'] ?? ''; });
    }

    public function forgotPasswordPost() {
        $_SESSION['forgot_old_email'] = trim((string) ($_POST['email'] ?? ''));
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '页面已过期，请刷新后重试';
            header('Location: /forgot-password');
            exit;
        }
        try {
            $this->resetPasswordWithCode($_POST['email'] ?? '');
        } catch (\App\Services\RegistrationEmailException $e) {
            $_SESSION['error'] = $e->getMessage();header('Location: /forgot-password');exit;
        } catch (\InvalidArgumentException $e) {
            $_SESSION['error'] = $e->getMessage();header('Location: /forgot-password');exit;
        } catch (\Throwable $e) {
            Security::log('忘记密码重置失败: '.get_class($e),'error');
            $_SESSION['error'] = '重置密码失败，请稍后重试';header('Location: /forgot-password');exit;
        }
        unset($_SESSION['forgot_old_email'], $_SESSION['reset_email_binding']);
        $_SESSION['success'] = '密码已重置，请使用新密码登录';
        header('Location: /login');
        exit;
    }

    /** 个人资料修改密码：验证码只发往当前账号邮箱。 */
    public function profilePasswordCode() {
        $this->passwordCodeResponse(function () { return $this->currentEmail(); });
    }

    public function profilePasswordPost() {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $_SESSION['error'] = '无效的请求';
            header('Location: /user/profile');
            exit;
        }
        try {
            $hash = $this->resetPasswordWithCode($this->currentEmail());
            session_regenerate_id(true);
            $_SESSION['user']['password'] = $hash;
            unset($_SESSION['reset_email_binding'], $_SESSION['csrf_token']);
            if (($_SESSION['user']['role'] ?? '') === 'admin') {
                \App\Helpers\WebLoginSession::validate(Connection::getInstance(), $_SESSION, session_id(), $_SERVER);
            }
            Security::log('用户通过邮箱验证修改密码 user_id=' . (int) $_SESSION['user']['id']);
            $_SESSION['success'] = '密码已修改，当前浏览器保留登录，桌面软件需要重新登录';
        } catch (\App\Services\RegistrationEmailException $e) {
            $_SESSION['error'] = $e->getMessage();
        } catch (\InvalidArgumentException $e) {
            $_SESSION['error'] = $e->getMessage();
        } catch (\Throwable $e) {
            Security::log('修改密码失败: '.get_class($e),'error');
            $_SESSION['error'] = '修改密码失败，请稍后重试';
        }
        header('Location: /user/profile');
        exit;
    }

    private function currentEmail() {
        require_once DB_DIR . '/Connection.php';
        $u = Connection::getInstance()->fetchOne('SELECT email FROM users WHERE id=?', [(int) ($_SESSION['user']['id'] ?? 0)]);
        if (!$u) {throw new \App\Services\RegistrationEmailException('账号不存在，请重新登录', 403);}
        return (string) $u['email'];
    }

    private function passwordCodeResponse(callable $email) {
        header('Content-Type: application/json; charset=utf-8');header('Cache-Control: no-store');
        $status=200;
        try {
            if(!Security::verifyCsrfToken($_POST['csrf_token']??'')){throw new \App\Services\RegistrationEmailException('页面已过期，请刷新后重试',403);}
            require_once DB_DIR.'/Connection.php';$db=Connection::getInstance();
            if(empty($_SESSION['reset_email_binding'])){$_SESSION['reset_email_binding']=bin2hex(random_bytes(32));}
            $result=(new \App\Services\RegistrationEmailService($db,null,null,'reset-password'))->send($email(),$_SESSION['reset_email_binding'],$_SERVER['REMOTE_ADDR']??'');
            $body=['ok'=>true]+$result;
        } catch (\App\Services\RegistrationEmailException $e) {$status=$e->status;$body=['ok'=>false,'message'=>$e->getMessage(),'retry_after'=>$e->retryAfter];}
        catch (\Throwable $e) {Security::log('重置密码验证码请求失败: '.get_class($e),'error');$status=503;$body=['ok'=>false,'message'=>'验证码发送暂不可用，请稍后重试'];}
        http_response_code($status);echo json_encode($body,JSON_UNESCAPED_UNICODE);exit;
    }

    /** 核销重置验证码并写入新密码，同一事务内完成；返回新密码哈希。 */
    private function resetPasswordWithCode($email) {
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        $new = (string) ($_POST['new_password'] ?? '');
        $confirm = (string) ($_POST['confirm_password'] ?? '');
        if (strlen($new) < 8 || strlen($new) > 72) {throw new \InvalidArgumentException('新密码须为 8 至 72 字节');}
        if ($new !== $confirm) {throw new \InvalidArgumentException('两次新密码输入不一致');}
        $service = new \App\Services\RegistrationEmailService($db, null, null, 'reset-password');
        return $service->complete($email, $_POST['email_code'] ?? '', $_SESSION['reset_email_binding'] ?? '', function ($verifiedEmail) use ($db, $new, $confirm) {
            $u = $db->fetchOne('SELECT id FROM users WHERE email=?', [$verifiedEmail]);
            return (new \App\Services\AdminAccountService($db))->resetPassword((int) $u['id'], $new, $confirm);
        });
    }

    /**
     * 桌面端打开网站：核销一次性票并写入网页 Session。
     */
    public function webSso() {
        header('Cache-Control: no-store, no-cache, must-revalidate');
        header('Pragma: no-cache');

        $ticket = isset($_GET['ticket']) ? (string) $_GET['ticket'] : '';
        require_once DB_DIR . '/Connection.php';
        $db = Connection::getInstance();
        Schema::ensure($db);

        $userId = DesktopWebTicket::consume($db, $ticket);
        if ($userId < 1) {
            $_SESSION['error'] = '登录链接已失效，请回到软件重新点「打开网站」';
            header('Location: /login');
            exit;
        }

        $user = $db->fetchOne('SELECT * FROM users WHERE id = ?', [$userId]);
        if (!$user) {
            $_SESSION['error'] = '账号不存在';
            header('Location: /login');
            exit;
        }

        $db->execute('UPDATE users SET last_login_at = NOW() WHERE id = ?', [$user['id']]);
        $user['last_login_at'] = date('Y-m-d H:i:s');
        if (session_status() === PHP_SESSION_ACTIVE) {
            session_regenerate_id(true);
        }
        $_SESSION['user'] = $user;
        Security::log('桌面一次性票登录: user_id=' . $userId);

        $next = (string) ($_GET['next'] ?? '');
        $allowed = ['/user/dashboard', '/user/platform-mall', '/user/storaged-license', '/user/recharge-code', '/user/orders', '/user/networks', '/user/profile', '/user/membership', '/membership'];
        // 只认站内这几个页面；查询串只允许 t= / need= / app= 这类简单参数（XT盒子打开商城分类、会员页弹窗）
        $nextPath = (string) parse_url($next, PHP_URL_PATH);
        $nextQuery = (string) parse_url($next, PHP_URL_QUERY);
        $nextOk = $next !== '' && $next[0] === '/' && strpos($next, '//') === false && in_array($nextPath, $allowed, true)
            && ($nextQuery === '' || preg_match('/^(?:(?:t|need|app)=[a-z0-9_-]{1,32}&?)+$/', $nextQuery));
        if ($nextOk && (($user['role'] ?? '') !== 'admin')) {
            header('Location: ' . $next);
            exit;
        }
        if (isset($user['role']) && $user['role'] === 'admin') {
            header('Location: /admin/dashboard');
        } else {
            header('Location: /user/dashboard');
        }
        exit;
    }

    public function logout() {
        // 退出登录
        if (isset($_SESSION['user'])) {
            Security::log('用户退出: ' . $_SESSION['user']['email']);
        }
        if (isset($_SESSION['user']) && ($_SESSION['user']['role'] ?? '') === 'admin') {
            require_once DB_DIR . '/Connection.php';
            \App\Helpers\WebLoginSession::revoke(Connection::getInstance(), (int) $_SESSION['user']['id'], \App\Helpers\WebLoginSession::hash(session_id()));
        }
        \App\Helpers\WebLoginSession::clear();
        header('Location: /');
        exit;
    }
}
