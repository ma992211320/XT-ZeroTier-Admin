<?php
/**
 * XT盒子接口：软件清单、按权限下载安装包、帮别的 XT 软件登录。
 * 登录沿用桌面端 /api/desktop/login 的 Bearer 令牌；不带令牌也能看清单、下免登录的软件。
 */
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/box/services/BoxAppService.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\DesktopToken;
use App\Helpers\DesktopApiException;
use App\Services\BoxAppService;

class BoxApiController
{
    private $db;
    private $service;

    public function __construct()
    {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
        $this->service = new BoxAppService($this->db);
    }

    /** GET /api/box/catalog */
    public function catalog()
    {
        $this->run(function () {
            $user = $this->optionalUser();
            $this->ok([
                'logged_in' => $user !== null,
                'user' => $user ? ['username' => $user['username'], 'email' => $user['email'], 'role' => $user['role'] ?? 'user'] : null,
                'apps' => $this->service->catalog($user),
                'managed_apps' => $this->service->catalog($user, true),
            ]);
        });
    }

    /** GET /api/box/profile：个人中心 */
    public function profile()
    {
        $this->run(function () {
            $user = $this->optionalUser();
            if (!$user) {
                throw new DesktopApiException('TOKEN_INVALID', '盒子未登录', 401);
            }
            $this->ok($this->service->profile($user));
        });
    }

    /** GET /api/box/download?app=&channel=stable|beta */
    public function download()
    {
        $this->run(function () {
            $user = $this->optionalUser();
            $path = $this->service->packageFor((string) ($_GET['app'] ?? ''), (string) ($_GET['channel'] ?? ''), $user, trim((string) ($_GET['version'] ?? '')));
            if (session_status() === PHP_SESSION_ACTIVE) { session_write_close(); }
            $name = basename($path);
            header('Content-Type: application/octet-stream');
            header('Content-Disposition: attachment; filename="' . rawurlencode($name) . '"; filename*=UTF-8\'\'' . rawurlencode($name));
            header('Content-Length: ' . (string) filesize($path));
            header('X-Content-Type-Options: nosniff');
            header('Cache-Control: no-store');
            while (ob_get_level() > 0) { ob_end_clean(); }
            readfile($path);
            exit;
        });
    }

    /** POST /api/box/handoff {app, device_name}：用盒子的令牌给该软件换一份它自己的令牌 */
    public function handoff()
    {
        $this->run(function () {
            $user = $this->optionalUser();
            if (!$user) {
                throw new DesktopApiException('TOKEN_INVALID', '盒子未登录', 401);
            }
            $raw = file_get_contents('php://input');
            $body = is_string($raw) && trim($raw) !== '' ? json_decode($raw, true) : $_POST;
            if (!is_array($body)) {
                throw new DesktopApiException('INVALID_INPUT', '请求体必须是 JSON', 400);
            }
            $key = (string) ($body['app'] ?? '');
            $issued = $this->service->handoff($key, $user, Security::sanitize($body['device_name'] ?? ''));
            Security::log('XT盒子代登录: user_id=' . $user['id'] . ' app=' . $key);
            $this->ok([
                'token' => $issued['plain'],
                'expires_at' => $issued['expires_at'],
                'user' => ['id' => (int) $user['id'], 'username' => $user['username'], 'email' => $user['email'], 'role' => $user['role'] ?? 'user'],
            ]);
        });
    }

    /**
     * POST /api/box/membership/buy {tier: pro|ultra, period: month|year}：盒子里用余额开通 / 续费 / 升级会员。
     */
    public function membershipBuy()
    {
        $this->run(function () {
            $user = $this->optionalUser();
            if (!$user) {
                throw new DesktopApiException('TOKEN_INVALID', '请先登录 XT盒子', 401);
            }
            if (!in_array($user['role'] ?? 'user', ['user', 'subadmin'], true)) {
                throw new DesktopApiException('ROLE_NOT_ALLOWED', '管理员账号不用开通会员', 403);
            }
            $raw = file_get_contents('php://input', false, null, 0, 4097);
            $body = is_string($raw) && trim($raw) !== '' ? json_decode($raw, true) : $_POST;
            if (!is_array($body)) {
                throw new DesktopApiException('INVALID_INPUT', '请求体必须是 JSON', 400);
            }
            require_once APP_DIR . '/modules/membership/services/MembershipService.php';
            $r = (new \App\Services\MembershipService($this->db))->purchase((int) $user['id'], (string) ($body['tier'] ?? ''), (string) ($body['period'] ?? ''), 1);
            Security::log('XT盒子购买会员: user_id=' . $user['id'] . ' tier=' . $r['tier'] . ' action=' . $r['action'] . ' amount=' . $r['amount']);
            $fresh = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $user['id']]);
            $this->ok(['result' => $r, 'profile' => $this->service->profile($fresh ?: $user)]);
        });
    }

    /** 带了令牌就必须有效（过期让盒子回到未登录），没带就是游客。 */
    private function optionalUser()
    {
        if (DesktopToken::readBearer() === '') {
            return null;
        }
        $token = DesktopToken::requireValid($this->db);
        $user = $this->db->fetchOne('SELECT * FROM users WHERE id = ?', [(int) $token['user_id']]);
        if (!$user) {
            throw new DesktopApiException('TOKEN_INVALID', '未登录或令牌无效', 401);
        }
        return $user;
    }

    private function run($fn)
    {
        try {
            $fn();
        } catch (DesktopApiException $e) {
            $payload = ['ok' => false, 'code' => $e->errorCode, 'message' => $e->getMessage()];
            $this->json($e->httpStatus, $payload);
        } catch (\Exception $e) {
            Security::log('XT盒子接口失败: ' . $e->getMessage(), 'error');
            $this->json(500, ['ok' => false, 'code' => 'INVALID_INPUT', 'message' => '服务暂时不可用']);
        }
    }

    private function ok(array $data)
    {
        $this->json(200, ['ok' => true, 'data' => $data]);
    }

    private function json($status, array $payload)
    {
        http_response_code((int) $status);
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        echo json_encode($payload, JSON_UNESCAPED_UNICODE);
        exit;
    }
}
