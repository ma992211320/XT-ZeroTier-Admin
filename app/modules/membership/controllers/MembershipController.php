<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
require_once APP_DIR . '/modules/membership/services/LockLeaseService.php';
require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
use App\Services\MembershipService;
use App\Services\LockLeaseService;
use App\Services\NetworkExitService;
use App\Helpers\DesktopApiException;
use App\Helpers\Security;
use App\Helpers\Schema;

/**
 * 会员：前台介绍与购买（/membership）、用户中心（/user/membership）、后台（/admin/membership）。
 */
class MembershipController {
    private $db;
    private $service;

    /** 会员页弹窗里按软件说明「单独购买」能买什么 */
    const APPS = [
        'lockhelper' => ['XT网络锁助手', '单独购买网络锁时长：下载后在助手里用余额或品茗激活码购买'],
        'meshhelper' => ['XT组网助手', '单独购买出口流量套餐：在平台商城购买后即可下载'],
        'storaged' => ['XT项目管理 储存端', '单独购买储存端使用权：在平台商城购买后即可下载'],
        'printer-paid' => ['XT远程打印收费版服务端', '单独购买收费打印共享端使用权：在平台商城购买后即可下载和开启收款共享'],
    ];

    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
        $this->service = new MembershipService($this->db);
    }

    private function sessionUser() {
        $u = $_SESSION['user'] ?? null;
        return is_array($u) && !empty($u['id']) ? $u : null;
    }

    private function login($admin = false) {
        $u = $this->sessionUser();
        if (!$u) { header('Location: /login'); exit; }
        if ($admin && ($u['role'] ?? '') !== 'admin') { http_response_code(403); exit('无权访问'); }
        return $u;
    }

    /** 前台会员页。?app=&need= 时弹出「开通会员 / 单独购买」。 */
    public function page() {
        $user = $this->sessionUser();
        $tiers = $this->service->tiers();
        $status = $user ? $this->service->status((int) $user['id']) : null;
        $appKey = (string) ($_GET['app'] ?? '');
        $needTier = (string) ($_GET['need'] ?? '');
        $popupApp = self::APPS[$appKey] ?? null;
        if (!isset(MembershipService::TIERS[$needTier])) { $needTier = 'pro'; }
        $buyPath = MembershipService::buyPath($appKey);
        $lockDirect = '';
        if ($appKey === 'lockhelper') {
            // 网络锁时长只能在助手里买，「单独购买」直接下载助手
            require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';
            $pkg = \App\Helpers\HomeDownloads::packages()['lockHelper'] ?? null;
            $lockDirect = $pkg ? '/downloads/' . rawurlencode(basename($pkg['file'])) : '';
        }
        $csrfToken = Security::generateCsrfToken();
        $feedback = $_SESSION['membership_feedback'] ?? '';
        unset($_SESSION['membership_feedback']);
        include APP_DIR . '/modules/membership/views/home/membership.php';
    }

    public function buy() {
        $u = $this->login();
        $this->post('/membership', function () use ($u) {
            $r = $this->service->purchase((int) $u['id'], (string) ($_POST['tier'] ?? ''), (string) ($_POST['period'] ?? ''), (int) ($_POST['quantity'] ?? 1));
            Security::log('会员购买 user_id=' . $u['id'] . ' tier=' . $r['tier'] . ' action=' . $r['action'] . ' amount=' . $r['amount']);
            return ($r['action'] === 'upgrade' ? '已升级' : ($r['action'] === 'renew' ? '已续费' : '已开通')) . ' ' . $this->service->tierName($r['tier']) . ' 会员，有效期至 ' . $r['expires_at'];
        }, '/user/membership');
    }

    public function user() {
        $u = $this->login();
        $uid = (int) $u['id'];
        $status = $this->service->status($uid);
        $tiers = $this->service->tiers();
        $orders = $this->service->orders($uid, 50);
        $network = $this->service->memberNetwork($uid);
        $lockWindow = $status['active'] ? $this->service->lockWindow($uid, false) : null;
        $lockDevices = $this->service->lockDevices($uid);
        $lockActive = $this->service->lockActive($uid);
        $exits = new NetworkExitService($this->db);
        $allowance = $exits->allowance($uid);
        $exitDevices = $allowance['device_limit'] > 0 ? $this->service->exitSlots($uid, $allowance['device_limit']) : [];
        $userBalance = $this->db->fetchOne('SELECT balance FROM users WHERE id = ?', [$uid])['balance'] ?? '0.00';
        $csrfToken = Security::generateCsrfToken();
        $feedback = $_SESSION['membership_feedback'] ?? '';
        unset($_SESSION['membership_feedback']);
        include APP_DIR . '/modules/membership/views/user/membership.php';
    }

    public function claimNetwork() {
        $u = $this->login();
        $this->post('/user/membership', function () use ($u) {
            $p = $this->service->claimNetwork((int) $u['id'], (string) ($_POST['name'] ?? ''));
            return '会员网络已开通，Network ID：' . $p['network_id'];
        });
    }

    public function lockUnbind() {
        $u = $this->login();
        $this->post('/user/membership', function () use ($u) {
            (new LockLeaseService($this->db))->memberUnbind((int) $u['id'], (int) ($_POST['device_id'] ?? 0));
            return '已解绑这台电脑';
        });
    }

    public function exitKick() {
        $u = $this->login();
        $this->post('/user/membership', function () use ($u) {
            $this->service->kickExit((int) $u['id'], (string) ($_POST['member_id'] ?? ''));
            return '已把这台设备移出出口，它在本机重新选择出口即可恢复';
        });
    }

    public function admin() {
        $this->login(true);
        $tiers = $this->service->tiers();
        $search = trim((string) ($_GET['q'] ?? ''));
        $members = $this->service->members($search);
        $orders = $this->service->orders(null, 100);
        $stats = $this->service->stats();
        $view = ($_GET['view'] ?? '') === 'records' ? 'records' : 'members';
        // 保存失败的那张套餐卡保持展开
        $openTier = (string) ($_SESSION['membership_open'] ?? '');
        unset($_SESSION['membership_open']);
        $servers = $this->db->fetchAll("SELECT id, name, ip FROM servers WHERE (role IS NULL OR role = 'controller') ORDER BY id") ?: [];
        $csrfToken = Security::generateCsrfToken();
        $feedback = $_SESSION['membership_feedback'] ?? '';
        unset($_SESSION['membership_feedback']);
        include APP_DIR . '/modules/membership/views/admin/membership.php';
    }

    public function adminTier() {
        $u = $this->login(true);
        $this->post('/admin/membership', function () use ($u) {
            $tier = (string) ($_POST['tier'] ?? '');
            $_SESSION['membership_open'] = $tier;
            $this->service->saveTier($tier, $_POST);
            unset($_SESSION['membership_open']);
            Security::log('管理员修改会员设置 tier=' . $tier . ' by=' . $u['id']);
            return '已保存 ' . $this->service->tierName($tier) . ' 设置';
        });
    }

    public function adminGrant() {
        $u = $this->login(true);
        $this->post('/admin/membership', function () use ($u) {
            $target = $this->findUser((string) ($_POST['user'] ?? ''));
            $r = $this->service->adminGrant((int) $u['id'], (int) $target['id'], (string) ($_POST['tier'] ?? ''), (int) ($_POST['days'] ?? 0), (string) ($_POST['note'] ?? ''));
            Security::log('管理员开通会员 user_id=' . $target['id'] . ' tier=' . $r['tier'] . ' by=' . $u['id']);
            return '已给 ' . $target['username'] . ' 开通 ' . $this->service->tierName($r['tier']) . '，有效期至 ' . $r['expires_at'];
        });
    }

    public function adminRevoke() {
        $u = $this->login(true);
        $this->post('/admin/membership', function () use ($u) {
            $uid = (int) ($_POST['user_id'] ?? 0);
            $this->service->adminRevoke((int) $u['id'], $uid, (string) ($_POST['note'] ?? ''));
            Security::log('管理员取消会员 user_id=' . $uid . ' by=' . $u['id']);
            return '已取消该用户的会员';
        });
    }

    private function findUser($q) {
        $q = trim($q);
        $row = $q === '' ? null : $this->db->fetchOne('SELECT id, username FROM users WHERE username = ? OR email = ? OR id = ? LIMIT 1', [$q, $q, ctype_digit($q) ? (int) $q : 0]);
        if (!$row) { throw new DesktopApiException('NOT_FOUND', '找不到用户「' . $q . '」'); }
        return $row;
    }

    private function post($back, $fn, $okBack = null) {
        try {
            if ($_SERVER['REQUEST_METHOD'] !== 'POST' || !Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new DesktopApiException('CSRF_INVALID', '页面已过期，请刷新重试');
            }
            $_SESSION['membership_feedback'] = $fn();
            $back = $okBack ?: $back;
        } catch (DesktopApiException $e) {
            $_SESSION['membership_feedback'] = $e->getMessage();
        } catch (Throwable $e) {
            $_SESSION['membership_feedback'] = '操作失败：' . $e->getMessage();
            Security::log('会员操作失败: ' . get_class($e) . ' ' . $e->getMessage(), 'error');
        }
        header('Location: ' . $back);
        exit;
    }
}
