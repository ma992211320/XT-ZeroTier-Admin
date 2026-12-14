<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/modules/print/services/PrintBillingService.php';
use App\Services\PrintBillingService;
use App\Helpers\DesktopToken;
use App\Helpers\DesktopApiException;
use App\Helpers\Security;
use App\Helpers\Schema;

class PrintBillingController {
    private $db;
    private $service;
    public function __construct() {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
        $this->service = new PrintBillingService($this->db);
    }
    private function login($admin = false) {
        $u = $_SESSION['user'] ?? null;
        if (!$u || ($admin && ($u['role'] ?? '') !== 'admin')) { http_response_code(403); exit('无权访问'); }
        return (int)$u['id'];
    }
    public function api() {
        try {
            $t = DesktopToken::requireValid($this->db);
            $uid = (int)$t['user_id'];
            if (!$this->db->fetchOne('SELECT id FROM users WHERE id = ?', [$uid])) throw new DesktopApiException('TOKEN_INVALID', '账户不存在', 401);
            $raw = file_get_contents('php://input', false, null, 0, 32769);
            if (strlen($raw) > 32768) throw new DesktopApiException('INVALID_INPUT', '请求过大');
            $b = $raw === '' ? [] : json_decode($raw, true);
            if (!is_array($b)) throw new DesktopApiException('INVALID_INPUT', '请求必须为 JSON');
            $op = basename(parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH));
            switch ($op) {
                case 'register': $out = $this->service->register($uid, $b); break;
                case 'access': $out = $this->service->access($uid, $b['printer_id'] ?? ''); break;
                case 'authorize': $out = $this->service->authorize($uid, (int)$t['id'], $b); break;
                case 'reserve': $out = $this->service->reserve($uid, $b); break;
                case 'start': $out = $this->service->start($uid, $b['id'] ?? ''); break;
                case 'finish':
                    if (!isset($b['success']) || !is_bool($b['success'])) throw new DesktopApiException('INVALID_INPUT', '缺少打印结果');
                    $out = $this->service->finish($uid, $b['id'] ?? '', $b['success']); break;
                case 'account': $out = $this->service->account($uid); break;
                case 'share_access':
                    // 共享端（收款）权限：Ultra 会员或买了共享端使用权；软件登录后据此决定能不能开共享
                    require_once APP_DIR . '/modules/membership/services/MembershipService.php';
                    $a = (new \App\Services\MembershipService($this->db))->shareAccess($uid);
                    $out = ['allowed' => $a['allowed'], 'source' => $a['source'], 'expires_at' => $a['expires_at'], 'message' => $a['message'],
                        'buy_url' => '/user/platform-mall?t=print_share', 'member_url' => '/membership?need=ultra&app=printer-paid'];
                    break;
                case 'owner_users': $out = $this->service->ownerUsers($uid); break;
                case 'owner_jobs': $out = $this->service->ownerJobs($uid, (int)($b['user_id'] ?? 0), (int)($b['page'] ?? 1)); break;
                default: throw new DesktopApiException('NOT_FOUND', '接口不存在', 404);
            }
            $this->json(200, ['ok' => true, 'data' => $out]);
        } catch (DesktopApiException $e) {
            $this->json($e->httpStatus, ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()]);
        } catch (Throwable $e) {
            Security::log('收费打印接口异常: ' . get_class($e) . ' ' . $e->getMessage() . ' @' . basename($e->getFile()) . ':' . $e->getLine(), 'error');
            $this->json(500, ['ok' => false, 'code' => 'SERVER_ERROR', 'message' => '打印账务服务暂时不可用，请稍后重试']);
        }
    }
    private function json($status, $data) {
        http_response_code($status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($data, JSON_UNESCAPED_UNICODE); exit;
    }
    public function admin() {
        $this->login(true);
        $settings = $this->service->settings();
        $summary = $this->service->summary();
        $page = max(1, min(100000, (int)($_GET['page'] ?? 1)));
        $status = (string)($_GET['status'] ?? '');
        $jobs = $this->service->jobs(null, $page, $status);
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/print/views/admin/print_billing.php';
    }
    public function save() {
        $this->login(true);
        $this->post(function () { $this->service->saveSettings($_POST); Security::log('管理员更新打印手续费'); });
    }
    public function resolve() {
        $uid = $this->login(true);
        $this->post(function () use ($uid) {
            $id = (string)($_POST['id'] ?? '');
            $this->service->resolve($uid, $id, $_POST['action'] ?? '', $_POST['note'] ?? '');
            Security::log('管理员核对打印任务 ' . $id . ' action=' . ($_POST['action'] ?? ''));
        });
    }
    private function post($fn) {
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) throw new DesktopApiException('CSRF_INVALID', '页面已过期，请刷新重试');
            $fn(); $_SESSION['print_feedback'] = '已保存';
        } catch (DesktopApiException $e) { $_SESSION['print_feedback'] = $e->getMessage(); }
        catch (Throwable $e) { $_SESSION['print_feedback'] = '保存失败，请稍后重试'; Security::log('打印账务保存失败: ' . get_class($e), 'error'); }
        header('Location: /admin/print-billing'); exit;
    }
    public function user() {
        $uid = $this->login();
        $wallet = $this->service->account($uid);
        $page = max(1, min(100000, (int)($_GET['page'] ?? 1)));
        // 共享方：添加过自己收费打印机的用户；?payer= 只看某个用户在自己打印机上的打印
        $printUsers = $this->service->ownerUsers($uid);
        $payer = max(0, (int)($_GET['payer'] ?? 0));
        $payerName = '';
        foreach ($printUsers as $pu) { if ($pu['user_id'] === $payer) $payerName = $pu['username']; }
        if ($payerName === '') $payer = 0;
        $jobs = $this->service->jobs($uid, $page, '', $payer);
        $userBalance = $wallet['balance'];
        include APP_DIR . '/modules/print/views/user/print_billing.php';
    }
}
