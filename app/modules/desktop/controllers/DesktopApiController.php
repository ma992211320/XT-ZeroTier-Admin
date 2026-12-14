<?php
/**
 * 储存端 / 用户端桌面 JSON API：登录注册、商品、购买、绑定节点、授权本机。
 * 模块：桌面认证与网络商城。不依赖 Session / CSRF，使用 Bearer 令牌。
 */
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/account/services/AdminAccountService.php';
require_once APP_DIR . '/modules/account/helpers/UserHierarchy.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/common/helpers/UserZerotier.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/modules/desktop/helpers/DesktopWebTicket.php';
require_once APP_DIR . '/modules/account/helpers/LoginAttempts.php';
require_once APP_DIR . '/modules/network/helpers/NetworkLifecycle.php';
require_once APP_DIR . '/common/helpers/ZeroTierApi.php';
require_once APP_DIR . '/modules/mall/services/PlatformMallService.php';
require_once APP_DIR . '/modules/network/services/NetworkProvisionService.php';
require_once APP_DIR . '/modules/account/helpers/AccountFields.php';
require_once APP_DIR . '/modules/network/helpers/NetworkSeatLimit.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedStartupStatus.php';
require_once APP_DIR . '/modules/assist/helpers/AssistToken.php';
require_once APP_DIR . '/modules/account/services/RegistrationEmailService.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCode.php';
require_once APP_DIR . '/modules/assist/services/AssistAccessService.php';
require_once APP_DIR . '/modules/membership/services/LockLeaseService.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
require_once APP_DIR . '/modules/mesh/services/MeshDeviceService.php';
require_once APP_DIR . '/modules/mesh/services/MeshLatencyService.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCodeException.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\UserHierarchy;
use App\Helpers\DesktopApiException;
use App\Helpers\UserZerotier;
use App\Helpers\DesktopToken;
use App\Helpers\DesktopWebTicket;
use App\Helpers\LoginAttempts;
use App\Helpers\NetworkLifecycle;
use App\Helpers\ZeroTierApi;
use App\Services\PlatformMallService;
use App\Services\NetworkProvisionService;
use App\Helpers\AccountFields;
use App\Helpers\NetworkSeatLimit;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;
use App\Helpers\StoragedStartupStatus;
use App\Helpers\AssistToken;
use App\Helpers\RechargeCode;
use App\Services\AssistAccessService;
use App\Services\LockLeaseService;
use App\Services\NetworkExitService;
use App\Services\MeshDeviceService;
use App\Helpers\RechargeCodeException;

class DesktopApiController
{
    /** XT网络锁助手租用的品茗网络锁网络与锁主机地址 */
    const LOCK_NETWORK = '1111111111000001';
    const LOCK_HOST = '192.168.42.41';

    private $db;

    public function __construct()
    {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    /**
     * POST /api/desktop/login
     */
    public function login()
    {
        $this->run(function () {
        $body = $this->jsonBody();
        $email = Security::sanitize($body['email'] ?? '');
        $password = (string) ($body['password'] ?? '');
        $deviceName = Security::sanitize($body['device_name'] ?? '');
        $product = $this->normalizeProduct($body['product'] ?? 'storaged');

        if ($email === '' || $password === '') {
            throw new DesktopApiException('INVALID_INPUT', '请输入邮箱和密码', 400);
        }

        LoginAttempts::assertNotLocked($this->db, $email);

        $user = $this->db->fetchOne('SELECT * FROM users WHERE email = ?', [$email]);
        if (!$user || !\App\Services\AdminAccountService::verifyPassword($password, $user['password'])) {
            try {
                LoginAttempts::recordFailure($this->db, $email);
            } catch (DesktopApiException $lock) {
                $this->fail($lock);
            }
            throw new DesktopApiException('BAD_CREDENTIALS', '邮箱或密码错误', 400);
        }

        LoginAttempts::clear($this->db, $email);
        $this->db->execute('UPDATE users SET last_login_at = NOW() WHERE id = ?', [$user['id']]);
        $issued = DesktopToken::issue($this->db, (int) $user['id'], $deviceName, $product);
        Security::log('桌面登录: ' . $email . ' product=' . $product);
        $this->ok([
            'token' => $issued['plain'],
            'expires_at' => $issued['expires_at'],
            'user' => $this->publicUser($this->freshUser((int) $user['id'])),
        ]);
        });
    }

    /**
     * POST /api/desktop/register
     */
    public function register()
    {
        $this->run(function () {
        $body = $this->jsonBody();
        $username = Security::sanitize($body['username'] ?? '');
        $email = Security::sanitize($body['email'] ?? '');
        $password = Security::sanitize($body['password'] ?? '');
        $confirm = Security::sanitize($body['confirm_password'] ?? '');
        $inviteRef = Security::sanitize($body['invite_ref'] ?? '');
        $deviceName = Security::sanitize($body['device_name'] ?? '');
        $product = $this->normalizeProduct($body['product'] ?? 'storaged');
        $account = AccountFields::normalize($body['account_type'] ?? '', $body['company_name'] ?? '', false);
        if ($account['error'] !== '') {
            throw new DesktopApiException('INVALID_INPUT', $account['error'], 400);
        }

        if ($username === '' || $email === '' || $password === '' || $confirm === '') {
            throw new DesktopApiException('INVALID_INPUT', '请填写姓名、邮箱和密码', 400);
        }
        $nameLen = function_exists('mb_strlen') ? mb_strlen($username) : strlen($username);
        if ($nameLen < 2 || $nameLen > 32) {
            throw new DesktopApiException('INVALID_INPUT', '姓名请填 2～32 个字', 400);
        }
        if (!filter_var($email, FILTER_VALIDATE_EMAIL)) {
            throw new DesktopApiException('INVALID_INPUT', '邮箱格式不正确', 400);
        }
        if (strlen($password) < 8) {
            throw new DesktopApiException('INVALID_INPUT', '密码至少 8 位', 400);
        }
        if ($password !== $confirm) {
            throw new DesktopApiException('INVALID_INPUT', '两次密码输入不一致', 400);
        }

        LoginAttempts::assertNotLocked($this->db, $email);

        UserHierarchy::ensureSchema($this->db);
        $parentId = null;
        if ($inviteRef !== '') {
            $inviter = UserHierarchy::resolveInviter($this->db, $inviteRef);
            if (!$inviter) {
                throw new DesktopApiException('INVITE_INVALID', '邀请链接无效或已失效', 400);
            }
            $parentId = (int) $inviter['id'];
        }

        $existing = $this->db->fetchOne('SELECT id FROM users WHERE email = ?', [$email]);
        if ($existing) {
            LoginAttempts::recordFailure($this->db, $email);
            throw new DesktopApiException('EMAIL_TAKEN', '该邮箱已被注册', 409);
        }

        $binding=(string)($body['verification_token']??'');
        if(!preg_match('/^[a-f0-9]{64}$/D',$binding)) {
            throw new DesktopApiException('EMAIL_VERIFICATION_REQUIRED','请先在网站完成邮箱验证码注册，再返回软件登录',400,['register_url'=>'https://zero.kj1001.top/register']);
        }
        try {
            $created=(new \App\Services\RegistrationEmailService($this->db))->complete($email,$body['email_code']??'',$binding,function($verifiedEmail)use($username,$password,$parentId,$account,$deviceName,$product){
                $this->db->execute(
                    'INSERT INTO users (username, zerotier_id, email, password, parent_id, role, account_type, company_name) VALUES (?, NULL, ?, ?, ?, ?, ?, ?)',
                    [$username,$verifiedEmail,Security::hashPassword($password),$parentId,'user',$account['account_type'],$account['company_name']]
                );
                $id=(int)$this->db->lastInsertId();
                LoginAttempts::clear($this->db,$verifiedEmail);
                return ['user_id'=>$id,'issued'=>DesktopToken::issue($this->db,$id,$deviceName,$product)];
            });
        }catch(\App\Services\RegistrationEmailException $e){throw new DesktopApiException('EMAIL_VERIFICATION_REQUIRED',$e->getMessage(),$e->status);}
        $userId=$created['user_id'];$issued=$created['issued'];
        Security::log('桌面注册: ' . $email);
        $this->ok([
            'token' => $issued['plain'],
            'expires_at' => $issued['expires_at'],
            'user' => $this->publicUser($this->freshUser($userId)),
        ]);
        });
    }

    /** 供支持验证码的新客户端使用；旧客户端可直接到网站完成注册。 */
    public function registerEmailCode() {
        $this->run(function(){
            $body=$this->jsonBody();$binding=(string)($body['verification_token']??'');
            if($binding===''){$binding=bin2hex(random_bytes(32));}
            try {
                $result=(new \App\Services\RegistrationEmailService($this->db))->send($body['email']??'',$binding,$_SERVER['REMOTE_ADDR']??'');
            }catch(\App\Services\RegistrationEmailException $e){throw new DesktopApiException('EMAIL_VERIFICATION_REQUIRED',$e->getMessage(),$e->status,['retry_after'=>$e->retryAfter]);}
            $this->ok($result+['verification_token'=>$binding]);
        });
    }

    /**
     * POST /api/desktop/web-ticket
     * 已登录桌面端换一张 90 秒一次性网页登录票。
     */
    public function webTicket()
    {
        $this->run(function () {
            $token = DesktopToken::requireValid($this->db);
            $user = $this->freshUser((int) $token['user_id']);
            if (!$user) {
                throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
            }
            $issued = DesktopWebTicket::issue($this->db, (int) $user['id'], (int) $token['id']);
            $this->ok([
                'ticket' => $issued['plain'],
                'expires_in' => $issued['expires_in'],
                'path' => '/sso/web?ticket=' . $issued['plain'],
            ]);
        });
    }

    /**
     * GET /api/desktop/me
     */
    public function me()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $this->ok(['user' => $this->publicUser($user)]);
        });
    }

    /** 已登录的 XT 项目管理用户端上传连接诊断。 */
    public function projectConnectionDiagnostics()
    {
        $this->run(function () {
            require_once APP_DIR . '/modules/projects/services/ProjectConnectionDiagnostics.php';
            $token = DesktopToken::requireValid($this->db);
            if (($token['product'] ?? null) !== 'client' || !$this->freshUser((int) $token['user_id'])) {
                throw new DesktopApiException('TOKEN_INVALID', '需要 XT项目管理用户端登录', 401);
            }
            $limit = \App\Services\ProjectConnectionDiagnostics::MAX_BODY_BYTES;
            $raw = file_get_contents('php://input', false, null, 0, $limit + 1);
            if ($raw === false || strlen($raw) > $limit) {
                throw new DesktopApiException('INVALID_INPUT', '连接诊断数据过大', 413);
            }
            $body = json_decode($raw, true, 16);
            if (!is_array($body)) {
                throw new DesktopApiException('INVALID_INPUT', '连接诊断记录格式无效', 400);
            }
            $this->ok(\App\Services\ProjectConnectionDiagnostics::submit($this->db, $token, $body));
        });
    }

    /**
     * 当前桌面会话上报本机 ZeroTier 节点地址与已加入网络。
     *
     * @return void
     */
    public function sessionZerotier()
    {
        $this->run(function () {
            $token = DesktopToken::requireValid($this->db);
            $body = $this->jsonBody();
            DesktopToken::updateZeroTier(
                $this->db,
                (int) $token['id'],
                (string) ($body['zerotier_address'] ?? ''),
                $body['zerotier_nwids'] ?? []
            );
            try {
                UserZerotier::autoBind($this->db, (int) $token['user_id'], (string) ($body['zerotier_address'] ?? ''), (string) ($token['device_name'] ?? ''));
            } catch (\Exception $e) {
                Security::log('自动绑定节点失败: ' . $e->getMessage(), 'error');
            }
            $this->ok([]);
        });
    }

    /**
     * POST /api/desktop/logout
     */
    public function logout()
    {
        $this->run(function () {
        $token = DesktopToken::requireValid($this->db);
        DesktopToken::revoke($this->db, (int) $token['id']);
        Security::log('桌面退出: user_id=' . $token['user_id']);
        $this->ok([]);
        });
    }

    /**
     * GET /api/desktop/products
     * 仅返回网络套餐。节点授权走网页商城，储存端不出售。
     */
    public function products()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $role = $user['role'] ?? 'user';
        if ($role === 'admin') {
            throw new DesktopApiException('ROLE_NOT_ALLOWED', '请用普通账号购买', 403);
        }
        $mall = new PlatformMallService($this->db);
        $rows = $mall->listProductsForBuyer($role, (int) $user['id']);
        $out = [];
        foreach ($rows as $row) {
            if (($row['product_type'] ?? '') !== 'network') {
                continue;
            }
            $tiers = [];
            foreach ($row['tiers'] ?? [] as $tier) {
                $tiers[] = [
                    'id' => (int) $tier['id'],
                    'seats' => (int) $tier['seats'],
                    'price' => number_format((float) $tier['price'], 2, '.', ''),
                ];
            }
            $out[] = [
                'id' => (int) $row['id'],
                'product_type' => $row['product_type'],
                'name' => $row['name'],
                'description' => $row['description'] ?? '',
                'price' => number_format((float) $row['price'], 2, '.', ''),
                'duration_days' => (int) $row['duration_days'],
                'server_name' => $row['server_name'] ?? '',
                'target_network_id' => isset($row['zt_network_id']) ? strtolower((string) $row['zt_network_id']) : '',
                'target_network_name' => $row['target_network_name'] ?? '',
                'tiers' => $tiers,
            ];
        }
        $this->ok(['products' => $out]);
        });
    }

    /**
     * POST /api/desktop/networks/check-name
     */
    public function checkName()
    {
        $this->run(function () {
        $this->requireUser();
        $body = $this->jsonBody();
        $productId = (int) ($body['product_id'] ?? 0);
        $name = Security::sanitize($body['network_name'] ?? '');
        $mall = new PlatformMallService($this->db);
        $product = $mall->getProduct($productId);
        if (!$product || $product['product_type'] !== 'network') {
            throw new DesktopApiException('PRODUCT_UNAVAILABLE', '商品不存在或不是网络套餐', 400);
        }
        $provisioner = new NetworkProvisionService($this->db);
        $result = $provisioner->isNameAvailable((int) $product['server_id'], $name);
        $this->ok([
            'available' => !empty($result['available']),
            'message' => $result['message'] ?? '',
        ]);
        });
    }

    /**
     * POST /api/desktop/purchase
     */
    public function purchase()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $role = $user['role'] ?? 'user';
        if ($role === 'admin') {
            throw new DesktopApiException('ROLE_NOT_ALLOWED', '请用普通账号购买', 403);
        }
        $body = $this->jsonBody();
        $requestId = trim((string) ($body['client_request_id'] ?? ''));
        if (!$this->isRequestId($requestId)) {
            throw new DesktopApiException('INVALID_INPUT', '缺少有效的 client_request_id', 400);
        }
        $productId = (int) ($body['product_id'] ?? 0);
        if ($productId <= 0) {
            throw new DesktopApiException('INVALID_INPUT', '请选择商品', 400);
        }

        $mall = new PlatformMallService($this->db);
        $existing = $mall->findOrderByClientRequestId((int) $user['id'], $requestId);
        if ($existing) {
            throw new DesktopApiException(
                'DUPLICATE_REQUEST',
                '该请求已处理',
                409,
                $mall->describeOrder($existing)
            );
        }

        $payload = [
            'client_request_id' => $requestId,
            'network_name' => Security::sanitize($body['network_name'] ?? ''),
            'member_address' => strtolower(trim((string) ($body['member_address'] ?? ''))),
            'tier_id' => (int) ($body['tier_id'] ?? 0),
            'seats' => (int) ($body['seats'] ?? 0),
        ];
        $product = $mall->getProduct($productId);
        if (!$product || ($product['product_type'] ?? '') !== 'network') {
            throw new DesktopApiException('PRODUCT_UNAVAILABLE', '储存端只支持开通网络，节点授权请到网页购买', 400);
        }

        try {
            $result = $mall->purchase((int) $user['id'], $role, $productId, $payload);
        } catch (\Exception $e) {
            if ($this->isDuplicateKey($e)) {
                $again = $mall->findOrderByClientRequestId((int) $user['id'], $requestId);
                if ($again) {
                    throw new DesktopApiException('DUPLICATE_REQUEST', '该请求已处理', 409, $mall->describeOrder($again));
                }
            }
            $this->throwMappedPurchase($e, $user, $product);
        }

        Security::log('桌面购买: user_id=' . $user['id'] . ' product=' . $productId . ' request=' . $requestId);
        $this->ok($result);
        });
    }

    /**
     * GET /api/desktop/networks
     */
    public function networks()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $rows = $this->db->fetchAll(
            "SELECT n.*,
                    (SELECT COUNT(*) FROM network_members nm WHERE nm.network_id = n.network_id) AS member_count
             FROM networks n
             WHERE n.user_id = ?
               AND (n.lifecycle_status IS NULL OR n.lifecycle_status <> 'deleted')
             ORDER BY n.id DESC",
            [(int) $user['id']]
        ) ?: [];

        $myAddrs = UserZerotier::listAddresses($this->db, (int) $user['id']);
        $out = [];
        foreach ($rows as $row) {
            $nwid = strtolower((string) $row['network_id']);
            $member = null;
            foreach ($myAddrs as $myAddr) {
                $hit = $this->db->fetchOne(
                    'SELECT authorization_status, expiry_at FROM network_members WHERE network_id = ? AND member_id = ?',
                    [$nwid, $myAddr]
                );
                if (!$hit) {
                    continue;
                }
                $member = $hit;
                if ((int) ($hit['authorization_status'] ?? 0) === 1) {
                    break;
                }
            }
            $out[] = [
                'db_id' => (int) $row['id'],
                'network_id' => $nwid,
                'name' => $row['name'],
                'lifecycle_status' => $row['lifecycle_status'] ?? 'active',
                'expiry_date' => $row['expiry_date'] ?? null,
                'member_count' => (int) ($row['member_count'] ?? 0),
                'my_member' => $member ? [
                    'authorized' => (int) ($member['authorization_status'] ?? 0) === 1,
                    'expiry_at' => $member['expiry_at'] ?? null,
                ] : null,
            ];
        }
        $this->ok(['networks' => $out]);
        });
    }

    public function networkMoon($nwid)
    {
        $this->run(function () use ($nwid) {
            $user = $this->requireUser();
            if (!preg_match('/^[a-f0-9]{16}$/D', $nwid)) {
                throw new DesktopApiException('INVALID_INPUT', '网络 ID 应为 16 位十六进制', 400);
            }
            $uid = (int) $user['id'];
            $network = $this->db->fetchOne(
                "SELECT n.moon_id FROM networks n WHERE n.network_id = ?
                 AND (n.lifecycle_status IS NULL OR n.lifecycle_status = 'active')
                 AND (n.expiry_date IS NULL OR n.expiry_date > NOW())
                 AND (n.user_id = ? OR EXISTS (
                    SELECT 1 FROM network_users nu WHERE nu.network_id = n.id AND nu.user_id = ?
                 ))",
                [$nwid, $uid, $uid]
            );
            $moon = strtolower(trim((string) ($network['moon_id'] ?? '')));
            $this->ok(['moon_id' => !$network ? null : (preg_match('/^[a-f0-9]{10}$/D', $moon) ? $moon : substr($nwid, 0, 10))]);
        });
    }

    /**
     * POST /api/desktop/nodes/bind
     */
    public function bindNode()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $body = $this->jsonBody();
        $address = UserZerotier::normalize((string) ($body['address'] ?? ''));
        $deviceName = Security::sanitize($body['device_name'] ?? '');
        if (!UserZerotier::valid($address)) {
            throw new DesktopApiException('INVALID_INPUT', 'ZeroTier 地址必须是 10 位十六进制', 400);
        }
        $owner = UserZerotier::ownerId($this->db, $address);
        if ($owner !== null && $owner !== (int) $user['id']) {
            throw new DesktopApiException('ZT_ADDRESS_TAKEN', '该 ZeroTier 地址已被其他账号占用', 409);
        }
        try {
            UserZerotier::bind($this->db, (int) $user['id'], $address, $deviceName);
        } catch (\RuntimeException $e) {
            throw new DesktopApiException('ZT_ADDRESS_TAKEN', '该 ZeroTier 地址已被其他账号占用', 409);
        }
        Security::log('桌面绑定节点: user_id=' . $user['id'] . ' address=' . $address);
        $fresh = $this->freshUser((int) $user['id']);
        $this->ok($this->nodeBindPayload($fresh, true));
        });
    }

    /**
     * POST /api/desktop/nodes/unbind
     */
    public function unbindNode()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $body = $this->jsonBody();
        $address = UserZerotier::normalize((string) ($body['address'] ?? ''));
        if (!UserZerotier::valid($address)) {
            throw new DesktopApiException('INVALID_INPUT', 'ZeroTier 地址必须是 10 位十六进制', 400);
        }
        if (!UserZerotier::unbind($this->db, (int) $user['id'], $address)) {
            throw new DesktopApiException('INVALID_INPUT', '该地址未绑定在本账号下', 400);
        }
        Security::log('桌面解绑节点: user_id=' . $user['id'] . ' address=' . $address);
        $fresh = $this->freshUser((int) $user['id']);
        $this->ok($this->nodeBindPayload($fresh, false));
        });
    }

    /**
     * 查询本账号储存端授权摘要（是否已买、是否已绑、今日对码、到期）。
     *
     * @return void
     */
    public function softwareLicense()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $row = StoragedLicense::findByUser($this->db, (int) $user['id']);
            $this->ok(StoragedLicense::publicStatus($this->db, $row));
        });
    }

    /**
     * 绑定本机安装 ID，返回续票令牌（只此一次）和 24 小时票。
     *
     * @return void
     */
    public function softwareActivate()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $body = $this->jsonBody();
            $got = StoragedLicense::activate(
                $this->db,
                (int) $user['id'],
                (string) ($body['install_id'] ?? ''),
                (string) ($body['machine_name'] ?? '')
            );
            $this->ok([
                'refresh_token' => $got['refresh_token'],
                'ticket' => $got['ticket'],
                'license' => StoragedLicense::publicStatus($this->db, $got['license']),
            ]);
        });
    }

    /**
     * 服务用续票令牌换 24 小时票，不依赖用户登录会话。
     *
     * @return void
     */
    public function softwareTicket()
    {
        $this->run(function () {
            $body = $this->jsonBody();
            $ticket = StoragedLicense::renewTicket(
                $this->db,
                (string) ($body['install_id'] ?? ''),
                (string) ($body['refresh_token'] ?? '')
            );
            $this->ok(['ticket' => $ticket]);
        });
    }

    /** 项目库打不开时仍可上报的独立服务启动结果，不覆盖授权快照。 */
    public function softwareStartupStatus()
    {
        $this->run(function () {
            if (!AssistToken::assertRateLimit('storaged-startup-status', StoragedStartupStatus::RATE_LIMIT)) {
                throw new DesktopApiException('RATE_LIMITED', '请求过于频繁，请稍后再试', 429);
            }
            $this->ok(StoragedStartupStatus::receive($this->db, $this->jsonBody()));
        });
    }

    /**
     * 储存端上报设备/共享快照并拉取网站待执行授权指令。
     *
     * @return void
     */
    public function softwareAclSync()
    {
        $this->run(function () {
            if (!AssistToken::assertRateLimit('storaged-acl-sync', StoragedAcl::RATE_LIMIT)) {
                throw new DesktopApiException('RATE_LIMITED', '请求过于频繁，请稍后再试', 429);
            }
            $body = $this->jsonBody();
            $license = StoragedLicense::findBoundByRefresh(
                $this->db,
                (string) ($body['install_id'] ?? ''),
                (string) ($body['refresh_token'] ?? '')
            );
            $shares = $body['shares'] ?? [];
            $devices = $body['devices'] ?? [];
            $applied = $body['applied_command_ids'] ?? [];
            $rejected = $body['rejected'] ?? [];
            if (!is_array($shares) || !is_array($devices) || !is_array($applied) || !is_array($rejected)) {
                throw new DesktopApiException('INVALID_INPUT', '同步数据格式无效', 400);
            }
            $this->ok(StoragedAcl::syncFromStorage($this->db, $license, $shares, $devices, $applied, $rejected, $body));
        });
    }

    /**
     * 储存端长连接：网站上有新指令时立即返回，储存端随即同步，做到秒级生效。
     *
     * @return void
     */
    public function softwareAclWait()
    {
        $this->run(function () {
            if (!AssistToken::assertRateLimit('storaged-acl-wait', 900)) {
                throw new DesktopApiException('RATE_LIMITED', '请求过于频繁，请稍后再试', 429);
            }
            $body = $this->jsonBody();
            $license = StoragedLicense::findBoundByRefresh(
                $this->db,
                (string) ($body['install_id'] ?? ''),
                (string) ($body['refresh_token'] ?? '')
            );
            if (session_status() === PHP_SESSION_ACTIVE) {
                session_write_close();
            }
            @set_time_limit(StoragedAcl::WAIT_SECONDS + 15);
            $this->ok(StoragedAcl::waitForWake($this->db, $license, (int) ($body['cursor'] ?? -1)));
        });
    }

    /**
     * 用户端为某台储存端换身份票，储存端凭网站公钥验签后才认账号。
     *
     * @return void
     */
    public function softwareIdentity()
    {
        $this->run(function () {
            if (!AssistToken::assertRateLimit('storaged-identity', StoragedLicense::IDENTITY_RATE_LIMIT)) {
                throw new DesktopApiException('RATE_LIMITED', '请求过于频繁，请稍后再试', 429);
            }
            $user = $this->requireUser();
            $body = $this->jsonBody();
            $ticket = StoragedLicense::issueIdentity($this->db, (string) ($body['install_id'] ?? ''), $user);
            $this->ok(['ticket' => $ticket]);
        });
    }

    /**
     * 解绑本机，购买有效期保留。
     *
     * @return void
     */
    public function softwareUnbind()
    {
        $this->run(function () {
            $user = $this->requireUser();
            StoragedLicense::unbind($this->db, (int) $user['id']);
            $this->ok([]);
        });
    }

    /**
     * POST /api/desktop/networks/{nwid}/authorize-self
     *
     * @param string $nwid
     */
    public function authorizeSelf($nwid)
    {
        $this->run(function () use ($nwid) {
        $user = $this->requireUser();
        $nwid = strtolower(trim((string) $nwid));
        if (!preg_match('/^[0-9a-f]{16}$/', $nwid)) {
            throw new DesktopApiException('INVALID_INPUT', '网络 ID 应为 16 位十六进制', 400);
        }
        $body = $this->jsonBody();
        $address = strtolower(trim((string) ($body['address'] ?? '')));
        $memberName = Security::sanitize($body['member_name'] ?? '');
        if (!preg_match('/^[0-9a-f]{10}$/', $address)) {
            throw new DesktopApiException('INVALID_INPUT', 'ZeroTier 地址必须是 10 位十六进制', 400);
        }
        if ($memberName === '') {
            $memberName = $user['username'] ?? '储存端';
        }

        $network = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [$nwid]);
        if (!$network || (int) $network['user_id'] !== (int) $user['id']) {
            throw new DesktopApiException('NETWORK_NOT_OWNED', '只能授权您自己的网络', 403);
        }
        $life = $network['lifecycle_status'] ?? 'active';
        if ($life !== 'active') {
            throw new DesktopApiException('NETWORK_INACTIVE', '网络已过期或已注销', 409);
        }
        try {
            NetworkSeatLimit::assertCanAuthorize($this->db, $network, $address);
        } catch (\Exception $e) {
            throw new DesktopApiException('SEAT_LIMIT', $e->getMessage(), 409);
        }

        $credentials = NetworkLifecycle::resolveApiCredentials($this->db, $network);
        if (!$credentials) {
            throw new DesktopApiException('INVALID_INPUT', '网络 API 未配置', 400);
        }

        $expiryAt = $network['expiry_date'] ?: date('Y-m-d H:i:s', strtotime('+30 days'));
        $api = new ZeroTierApi($credentials['api_url'], $credentials['api_key']);
        $api->authorizeMember($nwid, $address, true, date('c', strtotime($expiryAt)));

        $authorizedAt = date('Y-m-d H:i:s');
        $existing = $this->db->fetchOne(
            'SELECT id FROM network_members WHERE network_id = ? AND member_id = ?',
            [$nwid, $address]
        );
        if ($existing) {
            $this->db->execute(
                'UPDATE network_members SET member_name = ?, authorized_at = ?, expiry_at = ?, authorization_status = 1, updated_at = NOW()
                 WHERE id = ?',
                [$memberName, $authorizedAt, $expiryAt, $existing['id']]
            );
        } else {
            $this->db->execute(
                'INSERT INTO network_members (network_id, member_id, member_name, authorized_at, expiry_at, authorization_status, created_at, updated_at)
                 VALUES (?, ?, ?, ?, ?, 1, NOW(), NOW())',
                [$nwid, $address, $memberName, $authorizedAt, $expiryAt]
            );
        }

        Security::log('桌面授权本机: user_id=' . $user['id'] . ' nwid=' . $nwid . ' address=' . $address);
        $this->ok(['authorized' => true, 'expiry_at' => $expiryAt]);
        });
    }

    /**
     * 把业务异常转成 JSON，避免落到网站 HTML 错误页。
     *
     * @param callable $fn
     * @return void
     */
    /**
     * XT网络锁助手：本机节点在品茗网络锁网络里的租用状态、在售节点商品与余额。
     * GET /api/desktop/lock/status?member=<10 位 ZeroTier 地址>
     */
    public function lockStatus()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $member = strtolower(trim((string) ($_GET['member'] ?? '')));
            if ($member !== '' && !preg_match('/^[0-9a-f]{10}$/', $member)) {
                throw new DesktopApiException('INVALID_INPUT', 'ZeroTier 地址必须是 10 位十六进制', 400);
            }
            $product = $this->lockProduct($user);
            $state = null;
            if ($member !== '') {
                $row = $this->db->fetchOne(
                    'SELECT authorization_status, expiry_at FROM network_members WHERE network_id = ? AND member_id = ?',
                    [self::LOCK_NETWORK, $member]
                );
                // 两种来源取较晚的到期：余额购买写 network_members.expiry_at，激活码写 assist_devices.expires_at
                $act = $this->db->fetchOne(
                    "SELECT expires_at FROM assist_devices WHERE network_id = ? AND node_id = ? AND access_type = 'customer' AND state = 'active'",
                    [self::LOCK_NETWORK, $member]
                );
                $expiry = $row['expiry_at'] ?? null;
                $via = 'purchase';
                if ($act && $act['expires_at'] && (!$expiry || strtotime($act['expires_at']) > strtotime($expiry))) {
                    $expiry = $act['expires_at'];
                    $via = 'activation';
                }
                if ($row || $act) {
                    $left = $expiry ? strtotime($expiry) - time() : 0;
                    $state = [
                        'authorized' => $row ? (int) $row['authorization_status'] === 1 : false,
                        'expiry_at' => $expiry,
                        'seconds_left' => max(0, (int) $left),
                        'via' => $via,
                    ];
                }
            }
            $this->ok([
                'network_id' => self::LOCK_NETWORK,
                'lock_host' => self::LOCK_HOST,
                'balance' => number_format((float) ($user['balance'] ?? 0), 2, '.', ''),
                'product' => $product ? [
                    'id' => (int) $product['id'],
                    'name' => $product['name'],
                    'price' => number_format((float) $product['price'], 2, '.', ''),
                    'duration_days' => (int) $product['duration_days'],
                ] : null,
                'member' => $state,
            ]);
        });
    }

    /**
     * XT网络锁助手：用余额为本机节点购买/续费品茗网络锁网络授权。
     * POST /api/desktop/lock/purchase {member_address, client_request_id}
     */
    public function lockPurchase()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $role = $user['role'] ?? 'user';
            if (!in_array($role, ['user', 'subadmin'], true)) {
                throw new DesktopApiException('ROLE_NOT_ALLOWED', '请用普通账号购买', 403);
            }
            $body = $this->jsonBody();
            $requestId = trim((string) ($body['client_request_id'] ?? ''));
            if (!$this->isRequestId($requestId)) {
                throw new DesktopApiException('INVALID_INPUT', '缺少有效的 client_request_id', 400);
            }
            // 时间加在账号上，授权给账号绑定的那台电脑（换绑规则见 LockLeaseService）
            $dev = LockLeaseService::device($body);
            $leases = new LockLeaseService($this->db);
            $leases->view((int) $user['id'], $dev);
            $member = $leases->boundNode((int) $user['id']);
            if (!$member) {
                throw new DesktopApiException('NOT_JOINED', '请先安装 ZeroTier 并加入网络后再购买', 409);
            }
            $product = $this->lockProduct($user);
            if (!$product) {
                throw new DesktopApiException('PRODUCT_UNAVAILABLE', '网络锁租用暂未开放购买', 400);
            }

            $mall = new PlatformMallService($this->db);
            $existing = $mall->findOrderByClientRequestId((int) $user['id'], $requestId);
            if ($existing) {
                throw new DesktopApiException('DUPLICATE_REQUEST', '该请求已处理', 409, $mall->describeOrder($existing));
            }
            try {
                $result = $mall->purchase((int) $user['id'], $role, (int) $product['id'], [
                    'client_request_id' => $requestId,
                    'member_address' => $member,
                ]);
            } catch (\Exception $e) {
                if ($this->isDuplicateKey($e)) {
                    $again = $mall->findOrderByClientRequestId((int) $user['id'], $requestId);
                    if ($again) {
                        throw new DesktopApiException('DUPLICATE_REQUEST', '该请求已处理', 409, $mall->describeOrder($again));
                    }
                }
                $this->throwMappedPurchase($e, $user, $product);
            }
            $lease = $leases->extend((int) $user['id'], (int) $product['duration_days'] * 86400, 'purchase');
            $result['expiry_at'] = $lease['expires_at'];
            $fresh = $this->freshUser((int) $user['id']);
            $result['balance'] = number_format((float) ($fresh['balance'] ?? 0), 2, '.', '');
            Security::log('网络锁助手购买: user_id=' . $user['id'] . ' member=' . $member . ' request=' . $requestId);
            $this->ok($result);
        });
    }

    /**
     * XT网络锁助手：用后台发放的品茗激活码为本机节点开通网络锁授权。
     * 与 XT远程修复助手的激活码同一套（AssistAccessService），设备按 device_secret 绑定账号。
     * POST /api/desktop/lock/activate {code, node_id, device_secret, device_name}
     */
    public function lockActivate()
    {
        $this->run(function () {
            $user = $this->requireUser();
            if (!AssistToken::assertRateLimit('assist-redeem', 20)) {
                throw new DesktopApiException('RATE_LIMIT', '激活尝试过多，请稍后再试', 429);
            }
            $body = $this->jsonBody();
            $dev = LockLeaseService::device($body);
            $plain = strtoupper(preg_replace('/[\s-]+/', '', (string) ($body['code'] ?? '')));
            if (!preg_match('/^[A-F0-9]{32}$/D', $plain)) {
                throw new DesktopApiException('INVALID_CODE', '激活码不正确', 400);
            }
            $leases = new LockLeaseService($this->db);
            $leases->view((int) $user['id'], $dev);
            // 激活码与 XT远程修复助手共用一套码；在网络锁助手里用，时间加到账号上
            $this->db->beginTransaction();
            try {
                $c = $this->db->fetchOne('SELECT * FROM assist_activation_codes WHERE code_hash = ? FOR UPDATE', [hash('sha256', $plain)]);
                if (!$c || $c['state'] === 'revoked' || $c['network_id'] !== self::LOCK_NETWORK) {
                    throw new DesktopApiException('INVALID_CODE', '激活码无效或不适用于网络锁', 400);
                }
                if ($c['state'] === 'used') {
                    if ((int) $c['used_by'] !== (int) $user['id'] || $c['device_id'] !== null) {
                        throw new DesktopApiException('CODE_USED', '激活码已被使用', 409);
                    }
                    $this->db->commit();
                    $this->ok(['activated' => true]); // 同一账号重复提交不重复加时间
                    return;
                }
                $this->db->execute(
                    "UPDATE assist_activation_codes SET state = 'used', code_plain = NULL, used_by = ?, device_id = NULL, used_at = NOW() WHERE id = ?",
                    [$user['id'], $c['id']]
                );
                $this->db->commit();
            } catch (\Throwable $e) {
                if ($this->db->getPdo()->inTransaction()) {
                    $this->db->rollBack();
                }
                throw $e;
            }
            $lease = $leases->extend((int) $user['id'], (int) $c['duration_days'] * 86400, 'activate');
            Security::log('网络锁助手激活: user_id=' . $user['id'] . ' code_id=' . $c['id']);
            $this->ok(['activated' => true, 'expiry_at' => $lease['expires_at']]);
        });
    }

    /**
     * XT网络锁助手：账号租期与本机绑定情况（第一次使用自动绑定本机，不扣时间）。
     * POST /api/desktop/lock/lease {node_id, device_secret, device_name, peek}
     * peek=1：后台检查只查不绑。
     */
    public function lockLease()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $body = $this->jsonBody();
            $dev = LockLeaseService::device($body);
            $lease = (new LockLeaseService($this->db))->view((int) $user['id'], $dev, empty($body['peek']));
            $product = $this->lockProduct($user);
            $this->ok([
                'network_id' => self::LOCK_NETWORK,
                'lock_host' => self::LOCK_HOST,
                'balance' => number_format((float) ($user['balance'] ?? 0), 2, '.', ''),
                'product' => $product ? [
                    'id' => (int) $product['id'],
                    'name' => $product['name'],
                    'price' => number_format((float) $product['price'], 2, '.', ''),
                    'duration_days' => (int) $product['duration_days'],
                ] : null,
                'lease' => $lease,
            ]);
        });
    }

    /**
     * XT网络锁助手：用户确认后把账号换到本机使用，扣 3 天，旧电脑撤权。
     * POST /api/desktop/lock/switch {node_id, device_secret, device_name}
     */
    public function lockSwitch()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $dev = LockLeaseService::device($this->jsonBody());
            $lease = (new LockLeaseService($this->db))->switchHere((int) $user['id'], $dev);
            $this->ok(['lease' => $lease]);
        });
    }

    /**
     * 会员解绑一台网络锁电脑（最多 3 台，第 4 台要先解绑），返回本机最新状态。
     * POST /api/desktop/lock/unbind {device_id, device_secret, member_address, device_name}
     */
    public function lockUnbind()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $body = $this->jsonBody();
            $leases = new LockLeaseService($this->db);
            $leases->memberUnbind((int) $user['id'], (int) ($body['device_id'] ?? 0));
            $this->ok(['lease' => $leases->view((int) $user['id'], LockLeaseService::device($body))]);
        });
    }

    /**
     * 桌面端兑换充值码。管理员不在这里充值。
     * POST /api/desktop/recharge-code {code}
     */
    /**
     * USB锁远程两端后台服务上报并取同账号的配对名单。
     * POST /api/desktop/usb/report {role, fingerprint, name, zt_ip, lock_present, phase, in_use_by, version}
     */
    public function usbReport()
    {
        $this->run(function () {
            $user = $this->requireUser();
            require_once APP_DIR . '/modules/usb/services/UsbBridgeService.php';
            $this->ok((new \App\Services\UsbBridgeService($this->db))->report($user, $this->jsonBody()));
        });
    }

    /** POST /api/desktop/usb/forget {fingerprint}：退出登录时从配对名单去掉本机。 */
    public function usbForget()
    {
        $this->run(function () {
            $user = $this->requireUser();
            require_once APP_DIR . '/modules/usb/services/UsbBridgeService.php';
            (new \App\Services\UsbBridgeService($this->db))->forget($user, (string) ($this->jsonBody()['fingerprint'] ?? ''));
            $this->ok(['forgotten' => true]);
        });
    }

    public function redeemCode()
    {
        $this->run(function () {
            $user = $this->requireUser();
            if (!in_array($user['role'] ?? 'user', ['user', 'subadmin'], true)) {
                throw new DesktopApiException('ROLE_NOT_ALLOWED', '管理员请在后台充值', 403);
            }
            $body = $this->jsonBody();
            try {
                $result = RechargeCode::redeem($this->db, (int) $user['id'], (string) ($body['code'] ?? ''));
            } catch (RechargeCodeException $e) {
                throw new DesktopApiException('RECHARGE_' . $e->errorCode, $e->getMessage(), 400);
            }
            Security::log('桌面兑换卡密 id=' . $result['id'] . ' user=' . $user['id'] . ' amount=' . $result['amount']);
            $this->ok(['amount' => $result['amount'], 'balance' => $result['balance']]);
        });
    }

    /**
     * 品茗网络锁网络的官方在售节点商品（该用户可见的第一个）。
     *
     * @param array $user
     * @return array|null
     */
    private function lockProduct(array $user)
    {
        $mall = new PlatformMallService($this->db);
        foreach ($mall->listProductsForBuyer($user['role'] ?? 'user', (int) $user['id']) as $row) {
            if (($row['product_type'] ?? '') === 'node'
                && strtolower((string) ($row['zt_network_id'] ?? '')) === self::LOCK_NETWORK
                && $mall->isOfficialProduct($row)) {
                return $row;
            }
        }
        return null;
    }

    /**
     * GET /api/desktop/mesh/config?node=<本机节点>&networks=<本机已加入的网络,逗号分隔>
     * XT组网助手：本机要走的出口（routes）和各网络可选出口（networks）。
     */
    public function meshConfig()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $node = strtolower(trim((string) ($_GET['node'] ?? '')));
        if (!preg_match('/^[a-f0-9]{10}$/D', $node)) {
            throw new DesktopApiException('INVALID_INPUT', '本机 ZeroTier 地址不正确', 400);
        }
        $nwids = [];
        foreach (explode(',', (string) ($_GET['networks'] ?? '')) as $id) {
            $id = strtolower(trim($id));
            if (preg_match('/^[a-f0-9]{16}$/D', $id)) {
                $nwids[$id] = true;
            }
        }
        $networks = [];
        foreach (array_slice(array_keys($nwids), 0, 20) as $nwid) {
            $row = $this->db->fetchOne('SELECT id, network_id, name, user_id FROM networks WHERE network_id = ?', [$nwid]);
            if ($row) {
                $row['can_choose'] = $this->canManageNetwork($user, $row);
                $networks[] = $row;
            }
        }
        $service = new NetworkExitService($this->db);
        // 服务器出口的流量记在本机登录的账号上
        $service->bindAccount($node, (int) $user['id']);
        try {
            UserZerotier::autoBind($this->db, (int) $user['id'], $node, (string) ($_GET['host'] ?? ''));
        } catch (\Exception $e) {
            Security::log('自动绑定节点失败: ' . $e->getMessage(), 'error');
        }
        // 后台「组网助手」清单登记，并带上后台发给这台的指令（旧客户端不领指令）
        $commands = [];
        try {
            $commands = (new MeshDeviceService($this->db))->checkIn($node, (int) $user['id'], (string) ($_SERVER['HTTP_USER_AGENT'] ?? ''), array_keys($nwids), $_GET);
        } catch (\Throwable $e) {
            Security::log('组网助手设备登记失败: ' . $e->getMessage(), 'error');
        }
        $this->ok(['routes' => $service->configFor($node), 'networks' => $service->clientOverview($node, $networks),
            'quota' => $service->allowance((int) $user['id']), 'commands' => $commands,
            'latency_watch_seconds' => (new \App\Services\MeshLatencyService($this->db))->watchSeconds()]);
        });
    }

    /**
     * POST /api/desktop/mesh/latency {node, samples}：设备实测的各出口延迟。
     */
    public function meshLatency()
    {
        $this->run(function () {
            $user = $this->requireUser();
            $body = $this->jsonBody();
            if (!isset($body['samples']) || !is_array($body['samples'])) {
                throw new DesktopApiException('INVALID_INPUT', '测速数据不正确', 400);
            }
            $this->ok((new \App\Services\MeshLatencyService($this->db))->report(
                strtolower(trim((string) ($body['node'] ?? ''))), (int) $user['id'], $body['samples']));
        });
    }

    /** POST /api/desktop/mesh/command-result：后台远程指令的执行结果。 */
    public function meshCommandResult()
    {
        $this->run(function () {
        $this->requireUser();
        $body = $this->jsonBody();
        $node = strtolower(trim((string) ($body['node'] ?? '')));
        if (!preg_match('/^[a-f0-9]{10}$/D', $node)) {
            throw new DesktopApiException('INVALID_INPUT', '本机 ZeroTier 地址不正确', 400);
        }
        (new MeshDeviceService($this->db))->result($node, (int) ($body['id'] ?? 0), !empty($body['ok']), (string) ($body['output'] ?? ''));
        $this->ok([]);
        });
    }

    /**
     * POST /api/desktop/mesh/choose {node, network_id, exit_id}；exit_id 为 0 表示不走出口。
     * 只有网络的管理员/所属用户能替成员选择，和网站上一致。
     */
    public function meshChoose()
    {
        $this->run(function () {
        $user = $this->requireUser();
        $body = $this->jsonBody();
        $row = $this->db->fetchOne('SELECT * FROM networks WHERE network_id = ?', [strtolower(trim((string) ($body['network_id'] ?? '')))]);
        if (!$row || !$this->canManageNetwork($user, $row)) {
            throw new DesktopApiException('FORBIDDEN', '没有这个网络的管理权限，请让网络管理员在网站上设置', 403);
        }
        $exitId = (int) ($body['exit_id'] ?? 0);
        $id = (new NetworkExitService($this->db))->choose($row, (string) ($body['node'] ?? ''), $exitId > 0 ? $exitId : null);
        Security::log('桌面端选择出口: 网络=' . $row['network_id'] . ', 成员=' . ($body['node'] ?? '') . ', 出口=' . ($id ?? '直连'), 'info');
        $this->ok(['exit_id' => $id]);
        });
    }

    /**
     * POST /api/desktop/mesh/report {node, network_id, ok, message, ip}：本机出口路由是否已生效；ip 是本机在该网络的 ZeroTier IP。
     */
    public function meshReport()
    {
        $this->run(function () {
        $this->requireUser();
        $body = $this->jsonBody();
        (new NetworkExitService($this->db))->reportChoice(
            (string) ($body['node'] ?? ''),
            strtolower(trim((string) ($body['network_id'] ?? ''))),
            !empty($body['ok']),
            (string) ($body['message'] ?? ''),
            (string) ($body['ip'] ?? '')
        );
        $this->ok([]);
        });
    }

    /** 网站管理员，或网络的创建者 / 被加入的用户。 */
    private function canManageNetwork(array $user, array $network)
    {
        if (($user['role'] ?? '') === 'admin' || (int) $network['user_id'] === (int) $user['id']) {
            return true;
        }
        return (bool) $this->db->fetchOne('SELECT 1 AS ok FROM network_users WHERE network_id = ? AND user_id = ?', [(int) $network['id'], (int) $user['id']]);
    }

    private function run($fn)
    {
        try {
            $fn();
        } catch (DesktopApiException $e) {
            $this->fail($e);
        } catch (\Exception $e) {
            Security::log('桌面 API 失败: ' . $e->getMessage(), 'error');
            $this->fail(new DesktopApiException('INVALID_INPUT', '服务暂时不可用', 500));
        }
    }

    /**
     * @return array
     */
    private function requireUser()
    {
        $token = DesktopToken::requireValid($this->db);
        $user = $this->freshUser((int) $token['user_id']);
        if (!$user) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }
        return $user;
    }

    /**
     * @param int $userId
     * @return array|null
     */
    private function freshUser($userId)
    {
        return $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $userId]);
    }

    /**
     * @param array $user
     * @return array
     */
    private function publicUser(array $user)
    {
        $ids = UserZerotier::listAddresses($this->db, (int) $user['id']);
        $primary = $ids[0] ?? trim((string) ($user['zerotier_id'] ?? ''));
        return [
            'id' => (int) $user['id'],
            'username' => $user['username'],
            'email' => $user['email'],
            'role' => $user['role'] ?? 'user',
            'balance' => number_format((float) ($user['balance'] ?? 0), 2, '.', ''),
            'zerotier_id' => $primary !== '' ? $primary : null,
            'zerotier_ids' => $ids,
            'account_type' => ($user['account_type'] ?? '') === 'company' ? 'company' : 'personal',
            'company_name' => $user['company_name'] ?? null,
            'membership' => $this->membershipBrief($user),
        ];
    }

    /** 软件右上角账号弹窗显示的会员等级和到期；查不到时返回 null，不影响登录。 */
    private function membershipBrief(array $user)
    {
        try {
            require_once APP_DIR . '/modules/membership/services/MembershipService.php';
            $st = (new \App\Services\MembershipService($this->db))->status((int) $user['id']);
        } catch (\Throwable $e) {
            return null;
        }
        if (($user['role'] ?? '') === 'admin') {
            return ['tier' => 'admin', 'name' => '管理员', 'active' => true, 'expires_at' => null, 'days_left' => 0];
        }
        return [
            'tier' => $st['tier'],
            'name' => $st['name'],
            'active' => (bool) $st['active'],
            'expires_at' => $st['active'] ? $st['expires_at'] : null,
            'days_left' => $st['active'] ? max(0, (int) ceil((strtotime($st['expires_at']) - time()) / 86400)) : 0,
        ];
    }

    /**
     * @param array $user
     * @param bool $bound
     * @return array
     */
    private function nodeBindPayload(array $user, $bound)
    {
        $pub = $this->publicUser($user);
        return [
            'bound' => (bool) $bound,
            'zerotier_id' => $pub['zerotier_id'],
            'zerotier_ids' => $pub['zerotier_ids'],
        ];
    }

    /**
     * @param string $product
     * @return string
     */
    private function normalizeProduct($product)
    {
        return $product === 'client' ? 'client' : 'storaged';
    }

    /**
     * @param string $id
     * @return bool
     */
    private function isRequestId($id)
    {
        return (bool) preg_match('/^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/', $id);
    }

    /**
     * @param \Exception $e
     * @return bool
     */
    private function isDuplicateKey(\Exception $e)
    {
        $msg = $e->getMessage();
        return stripos($msg, 'Duplicate') !== false || stripos($msg, 'uk_client_request_id') !== false;
    }

    /**
     * @param \Exception  $e
     * @param array       $user
     * @param array|null  $product
     * @return void
     */
    private function throwMappedPurchase(\Exception $e, array $user, $product)
    {
        if ($e instanceof DesktopApiException) {
            throw $e;
        }
        $msg = $e->getMessage();
        if (strpos($msg, '余额不足') !== false) {
            $fresh = $this->freshUser((int) $user['id']);
            throw new DesktopApiException('BALANCE_INSUFFICIENT', '余额不足，请先充值', 400, [
                'balance' => number_format((float) ($fresh['balance'] ?? 0), 2, '.', ''),
                'price' => $product ? number_format((float) $product['price'], 2, '.', '') : null,
            ]);
        }
        if (strpos($msg, '名称') !== false && (strpos($msg, '已') !== false || strpos($msg, '不可用') !== false)) {
            throw new DesktopApiException('NETWORK_NAME_TAKEN', $msg, 409);
        }
        if (strpos($msg, '授权已满') !== false) {
            throw new DesktopApiException('SEAT_LIMIT', $msg, 409);
        }
        if (strpos($msg, '授权档位') !== false) {
            throw new DesktopApiException('INVALID_INPUT', $msg, 400);
        }
        if (strpos($msg, '无权') !== false) {
            throw new DesktopApiException('ROLE_NOT_ALLOWED', $msg, 403);
        }
        if (strpos($msg, '下架') !== false || strpos($msg, '不存在') !== false) {
            throw new DesktopApiException('PRODUCT_UNAVAILABLE', $msg, 400);
        }
        throw new DesktopApiException('INVALID_INPUT', $msg, 400);
    }

    /**
     * @return array
     */
    private function jsonBody()
    {
        $raw = file_get_contents('php://input');
        if ($raw === false || trim($raw) === '') {
            return $_POST ?: [];
        }
        $data = json_decode($raw, true);
        if (!is_array($data)) {
            throw new DesktopApiException('INVALID_INPUT', '请求体必须是 JSON', 400);
        }
        return $data;
    }

    /**
     * @param array $data
     * @return void
     */
    private function ok(array $data)
    {
        $this->json(200, ['ok' => true, 'data' => $data]);
    }

    /**
     * @param DesktopApiException $e
     * @return void
     */
    private function fail(DesktopApiException $e)
    {
        $payload = [
            'ok' => false,
            'code' => $e->errorCode,
            'message' => $e->getMessage(),
        ];
        if ($e->data !== null) {
            $payload['data'] = $e->data;
        }
        $this->json($e->httpStatus, $payload);
    }

    /**
     * @param int   $status
     * @param array $payload
     * @return void
     */
    private function json($status, array $payload)
    {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
