<?php
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/box/services/BoxAppService.php';
use App\Services\BoxAppService;
use App\Helpers\DesktopApiException as BoxFault;
use App\Helpers\Security;

/** 后台「XT盒子」：盒子里列哪些软件、各自的下载门槛和本机安装识别方式。 */
class BoxAppAdminController {
    private $db;
    private $service;

    public function __construct() {
        $this->db = Connection::getInstance();
        $this->service = new BoxAppService($this->db);
    }

    public function index() {
        $apps = $this->service->all();
        $latest = [];
        foreach ($apps as $a) {
            $latest[$a['app_key']] = ['stable' => $this->service->latest($a, 'stable'), 'beta' => $this->service->latest($a, 'beta')];
        }
        $editId = (int) ($_GET['edit'] ?? 0);
        $editing = null;
        foreach ($apps as $a) {
            if ((int) $a['id'] === $editId) { $editing = $a; }
        }
        $isNew = isset($_GET['new']);
        $box = \App\Helpers\HomeDownloads::latest(ROOT_DIR . '/downloads', 'XT盒子-', true);
        $csrfToken = Security::generateCsrfToken();
        include APP_DIR . '/modules/box/views/admin/box_apps.php';
    }

    public function save() {
        $id = (int) ($_POST['id'] ?? 0);
        try {
            if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
                throw new BoxFault('CSRF', '页面已过期，请刷新后重试', 400);
            }
            $in = $_POST;
            $icon = $this->storeIcon((string) ($in['app_key'] ?? ''));
            if ($icon !== '') { $in['icon'] = $icon; }
            $id = $this->service->save($id, $in);
            Security::log('XT盒子软件保存: ' . ($in['app_key'] ?? ''), 'info');
            $_SESSION['success'] = '已保存，盒子下次刷新清单就会看到';
            header('Location: /admin/box-apps');
        } catch (BoxFault $e) {
            $_SESSION['error'] = htmlspecialchars($e->getMessage());
            header('Location: /admin/box-apps?' . ($id > 0 ? 'edit=' . $id : 'new=1'));
        }
        exit;
    }

    public function delete() {
        if (Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->service->delete((int) ($_POST['id'] ?? 0));
            Security::log('XT盒子软件删除: id=' . (int) ($_POST['id'] ?? 0), 'info');
            $_SESSION['success'] = '已从盒子里删除（已安装的电脑不受影响）';
        } else {
            $_SESSION['error'] = '页面已过期，请刷新后重试';
        }
        header('Location: /admin/box-apps');
        exit;
    }

    /** 上传图标：只收 PNG/JPG/WebP（SVG 能带脚本，不让传），存到 public/images/box/。返回网址路径，没传返回空串。 */
    private function storeIcon($key) {
        $f = $_FILES['icon_file'] ?? null;
        if (!$f || ($f['error'] ?? UPLOAD_ERR_NO_FILE) === UPLOAD_ERR_NO_FILE) { return ''; }
        if ($f['error'] !== UPLOAD_ERR_OK || $f['size'] > 300 * 1024) { throw new BoxFault('INVALID_INPUT', '图标上传失败（不超过 300KB）', 400); }
        if (!preg_match('/^[a-z][a-z0-9_-]{1,31}$/', strtolower($key))) { throw new BoxFault('INVALID_INPUT', '先填好标识再传图标', 400); }
        $info = @getimagesize($f['tmp_name']);
        $ext = ['image/png' => 'png', 'image/jpeg' => 'jpg', 'image/webp' => 'webp'][$info['mime'] ?? ''] ?? '';
        if ($ext === '') { throw new BoxFault('INVALID_INPUT', '图标只支持 PNG、JPG、WebP', 400); }
        $dir = ROOT_DIR . BoxAppService::ICON_DIR;
        if (!is_dir($dir)) { @mkdir($dir, 0755, true); }
        $name = strtolower($key) . '-' . substr(sha1_file($f['tmp_name']), 0, 8) . '.' . $ext;
        if (!move_uploaded_file($f['tmp_name'], $dir . '/' . $name)) { throw new BoxFault('INVALID_INPUT', '图标保存失败', 400); }
        @chmod($dir . '/' . $name, 0644);
        return BoxAppService::ICON_DIR . '/' . $name;
    }
}
