<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/DesktopApiException.php';
require_once APP_DIR . '/modules/site/helpers/HomeDownloads.php';
require_once APP_DIR . '/modules/site/helpers/DownloadManifest.php';
require_once APP_DIR . '/modules/box/helpers/DownloadKeep.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedLicense.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedAcl.php';
require_once APP_DIR . '/modules/projects/helpers/StoragedNetworkStatus.php';
require_once APP_DIR . '/modules/membership/services/MembershipService.php';
use App\Helpers\DesktopApiException as Fault;
use App\Helpers\HomeDownloads;
use App\Helpers\DownloadManifest;
use App\Helpers\StoragedLicense;
use App\Helpers\StoragedAcl;
use App\Helpers\StoragedNetworkStatus;

/**
 * XT盒子的软件清单：后台配置每个软件的安装包前缀、下载门槛、本机识别和打开方式，
 * 盒子按这里装、更新、打开、卸载。版本号直接看 downloads/ 里的文件名，发新版不用改这里。
 */
class BoxAppService {
    /** 下载门槛：免登录 / 登录即可 / 买了储存端使用权 / 仅管理员 */
    const ACCESS = ['public' => '免登录', 'login' => '登录后可下载', 'pro' => 'Pro 会员或单独购买', 'ultra' => 'Ultra 会员或单独购买', 'storaged' => '需购买储存端使用权', 'admin' => '仅管理员'];
    /** 安装包形态：Inno 安装向导 xxx-Setup-1.2.3.exe / MSI xxx1.2.3.msi */
    const KINDS = ['setup' => '安装向导（xxx-Setup-版本.exe）', 'msi' => 'MSI（前缀+版本.msi）'];
    /** 软件中心分类（盒子按这个顺序分组显示） */
    const CATEGORIES = ['common' => '通用 · 两边都装', 'server' => '服务端 · 专机上装', 'client' => '用户端 · 自己电脑装'];
    /** 静默安装默认参数（Inno） */
    const SETUP_ARGS = '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-';
    const ICON_DIR = '/public/images/box';

    private $db;
    private $dir;
    private static $ensured = false;

    public function __construct($db, $downloadsDir = null) {
        $this->db = $db;
        $this->dir = $downloadsDir ?: ROOT_DIR . '/downloads';
    }

    public function ensure() {
        if (self::$ensured) { return; }
        try {
            $this->db->fetchOne('SELECT id FROM box_apps LIMIT 1');
        } catch (\PDOException $e) {
            if ($e->getCode() !== '42S02') { throw $e; }
            foreach (explode(";\n", file_get_contents(DB_DIR . '/migrations/20261026_box_apps.sql')) as $sql) {
                if (trim($sql) !== '') { $this->db->execute($sql); }
            }
        }
        // 软件中心分类（2026-10-27 加）
        if (!$this->db->fetchOne("SHOW COLUMNS FROM box_apps LIKE 'category'")) {
            $this->db->execute("ALTER TABLE box_apps ADD COLUMN category VARCHAR(16) NOT NULL DEFAULT 'client' AFTER os_note");
            $this->db->execute("UPDATE box_apps SET category = 'common' WHERE app_key IN ('zerotier', 'printer')");
            $this->db->execute("UPDATE box_apps SET category = 'server' WHERE app_key IN ('storaged', 'printer-paid')");
        }
        self::$ensured = true;
    }

    public function all() {
        $this->ensure();
        return $this->db->fetchAll('SELECT * FROM box_apps ORDER BY sort_order, id') ?: [];
    }

    public function find($key) {
        $this->ensure();
        $row = $this->db->fetchOne('SELECT * FROM box_apps WHERE app_key = ?', [(string) $key]);
        return $row ?: null;
    }

    /** 最新安装包：['file','version'] 或 null。channel=beta 用测试版前缀，没配测试版前缀返回 null。 */
    public function latest(array $app, $channel = 'stable') {
        $prefix = $channel === 'beta' ? (string) $app['beta_prefix'] : (string) $app['file_prefix'];
        if ($prefix === '' || strpbrk($prefix, "/\\*?[") !== false) { return null; }
        if ($app['file_kind'] === 'msi') {
            $best = null;
            foreach ((array) glob($this->dir . '/' . $prefix . '*.msi') as $f) {
                $name = basename($f);
                if (strpos($name, $prefix) !== 0 || !preg_match('/^((?:CS)?\d+\.\d+\.\d+)\.msi$/u', substr($name, strlen($prefix)), $m)) { continue; }
                if ($best === null || HomeDownloads::compareVersions($m[1], $best['version']) > 0) {
                    $best = ['file' => $f, 'version' => $m[1]];
                }
            }
            return $best;
        }
        // HomeDownloads::latest 用的是前缀通配，测试版文件也以「XT…」之外的前缀开头，不会混进正式版
        $pkg = HomeDownloads::latest($this->dir, $prefix, true);
        if ($pkg && strpos(basename($pkg['file']), $prefix) !== 0) { return null; }
        return $pkg;
    }

    /**
     * 下载目录里还留着的各版本（新的在前，最多 DownloadKeep::KEEP 个）：[['file','version'], …]。
     * 下载目录每个渠道只留最近几版，更早的已删，盒子里的「历史版本」就是这些。
     */
    public function versions(array $app, $channel = 'stable') {
        $prefix = $channel === 'beta' ? (string) $app['beta_prefix'] : (string) $app['file_prefix'];
        if ($prefix === '' || strpbrk($prefix, "/\\*?[") !== false) { return []; }
        $out = [];
        $msi = $app['file_kind'] === 'msi';
        foreach ((array) glob($this->dir . '/' . $prefix . ($msi ? '*.msi' : '*.exe')) as $f) {
            $name = basename($f);
            if (strpos($name, $prefix) !== 0) { continue; }
            if ($msi) {
                if (!preg_match('/^((?:CS)?\d+\.\d+\.\d+)\.msi$/u', substr($name, strlen($prefix)), $m)) { continue; }
                $ver = $m[1];
            } else {
                $ver = HomeDownloads::fileVersion($name, true);
                if ($ver === null) { continue; }
            }
            $out[] = ['file' => $f, 'version' => $ver];
        }
        usort($out, function ($a, $b) { return HomeDownloads::compareVersions($b['version'], $a['version']); });
        return array_slice($out, 0, \App\Helpers\DownloadKeep::KEEP);
    }

    /**
     * 当前用户能不能下载。返回 ''（可以）、'login'（要登录）、'purchase'（要购买）、'denied'（无权）。
     *
     * @param array      $app
     * @param array|null $user users 行，未登录为 null
     */
    public function blockReason(array $app, $user) {
        $access = (string) $app['access'];
        // 收费打印的用户端面向所有用户；收费服务端仍按会员或独立授权校验。
        if (($app['app_key'] ?? '') === 'printer-paid-client') { return ''; }
        if ($access === 'public') { return ''; }
        if (!$user) { return 'login'; }
        if (($user['role'] ?? '') === 'admin') { return ''; }
        if ($access === 'login') { return ''; }
        if ($access === 'storaged') {
            $st = StoragedLicense::publicStatus($this->db, StoragedLicense::findByUser($this->db, (int) $user['id']));
            return !empty($st['purchased']) && !empty($st['usable']) ? '' : 'purchase';
        }
        if ($access === 'pro' || $access === 'ultra') {
            // 会员等级够，或单独买过这个软件对应的服务（网络锁时长、出口流量、储存端使用权）
            $members = $this->members();
            if (MembershipService::atLeast($members->tierOf($user), $access) || $members->purchasedAccess($app['app_key'], (int) $user['id'])) {
                return '';
            }
            return 'purchase';
        }
        return 'denied';
    }

    private function members() {
        require_once APP_DIR . '/modules/membership/services/MembershipService.php';
        return new MembershipService($this->db);
    }

    /**
     * 盒子显示的会员信息：当前等级、到期、本月权益用量，以及可购买的等级和价格（升级界面用）。
     */
    private function membershipProfile(array $user) {
        $m = $this->members();
        $uid = (int) $user['id'];
        $st = $m->status($uid);
        $isAdmin = ($user['role'] ?? '') === 'admin';
        $out = [
            'tier' => $isAdmin ? 'admin' : $st['tier'], 'name' => $isAdmin ? '管理员' : $st['name'],
            'active' => $st['active'], 'expires_at' => $st['active'] ? $st['expires_at'] : null,
            'expired_at' => !$st['active'] && $st['expires_at'] ? $st['expires_at'] : null,
            'days_left' => $st['active'] ? max(0, (int) ceil((strtotime($st['expires_at']) - time()) / 86400)) : 0,
            'benefits' => null, 'tiers' => [], 'can_buy' => !$isAdmin,
        ];
        if ($st['active']) {
            $c = $st['conf'];
            $w = $m->lockWindow($uid, false);
            $net = $m->memberNetwork($uid);
            $out['benefits'] = [
                'network' => $net ? '已领取 · ' . $net['name'] . '（' . (int) $c['network_seats'] . ' 人）' : '可领取 ' . (int) $c['network_seats'] . ' 人网络',
                'lock' => '每月 ' . (int) $c['lock_days'] . ' 天 · 最多 ' . (int) $c['lock_devices'] . ' 台电脑'
                    . ($w && $w['ends_at'] ? (strtotime($w['ends_at']) > time() ? ' · 本月到 ' . substr($w['ends_at'], 0, 16) : ' · 本月已用完') : ' · 本月未开始'),
                'exit' => '每月 ' . (int) $c['exit_gb'] . ' GB · 最多 ' . (int) $c['exit_devices'] . ' 台同时在线',
            ];
        }
        if ($st['active'] && $out['benefits']) {
            try {
                $usedDevices = count($m->lockDevices($uid));
                $limitDevices = (int) $st['conf']['lock_devices'];
                $out['benefits']['lock'] .= ' · 已绑定 ' . $usedDevices . ' 台，剩余 ' . max(0, $limitDevices - $usedDevices) . ' 台';
                $days = (int) $st['conf']['lock_days'];
                $remainingDays = !empty($w['ends_at']) ? max(0, min($days, (int) ceil((strtotime($w['ends_at']) - time()) / 86400))) : $days;
                $out['benefits']['lock'] .= ' · 本期剩余 ' . $remainingDays . ' 天';
            } catch (\Throwable $e) {
                // 单项用量不可读时仍返回等级、到期时间和套餐权限。
            }
        }
        foreach ($m->tiers() as $key => $t) {
            $open = (int) $t['is_active'] && ((float) $t['month_price'] > 0 || (float) $t['year_price'] > 0);
            $out['tiers'][] = [
                'tier' => $key, 'name' => $t['name'], 'open' => $open,
                'month_price' => (float) $t['month_price'] > 0 ? number_format((float) $t['month_price'], 2, '.', '') : null,
                'year_price' => (float) $t['year_price'] > 0 ? number_format((float) $t['year_price'], 2, '.', '') : null,
                'perks' => array_values(array_filter([
                    '赠送 ' . (int) $t['network_seats'] . ' 人 ZeroTier 网络',
                    '品茗网络锁每月 ' . (int) $t['lock_days'] . ' 天（最多 ' . (int) $t['lock_devices'] . ' 台电脑）',
                    '组网助手出口每月 ' . (int) $t['exit_gb'] . ' GB（' . (int) $t['exit_devices'] . ' 台同时在线）',
                    '可下载 XT组网助手、XT网络锁助手',
                    $key === 'ultra' ? '含 XT项目管理 储存端、收费打印共享端（收款）' : '',
                ])),
                'action' => $isAdmin ? '' : (!$st['active'] ? 'new' : ($st['tier'] === $key ? 'renew' : (MembershipService::atLeast($st['tier'], $key) ? '' : 'upgrade'))),
            ];
        }
        return $out;
    }

    /** 下载被拦时给用户看的原因。 */
    public static function blockText(array $app) {
        $what = ['lockhelper' => '网络锁时长', 'meshhelper' => '出口流量', 'storaged' => '储存端使用权', 'printer-paid' => '收费打印共享端使用权'][$app['app_key']] ?? '对应服务';
        if ($app['access'] === 'pro') { return '需要 Pro 会员，或单独购买' . $what . '后才能下载'; }
        if ($app['access'] === 'ultra') { return '需要 Ultra 会员，或单独购买' . $what . '后才能下载'; }
        return '需要购买' . $what . '后才能下载';
    }

    /** 下载被拦时的购买页：会员页带上软件标识，页面弹窗给「开通会员」和「单独购买」。 */
    public static function buyPathFor(array $app) {
        if ($app['access'] === 'pro' || $app['access'] === 'ultra') {
            return '/membership?need=' . $app['access'] . '&app=' . rawurlencode($app['app_key']);
        }
        return '/user/platform-mall';
    }

    /** 盒子用的清单：正式版/测试版各自的版本、大小、校验值；锁住的不给下载地址。 */
    public function catalog($user, $management = false) {
        $out = [];
        foreach ($this->all() as $app) {
            if (empty($app['is_active'])) { continue; }
            $block = $this->blockReason($app, $user);
            if ($management && $app['access'] === 'admin' && (!$user || ($user['role'] ?? '') !== 'admin')) { continue; }
            if ($block === 'denied') { continue; }
            if ($management && $block === '') { continue; }
            if (!$management && ($block === 'purchase' || ($block === 'login' && (($app['category'] ?? '') === 'server' || in_array($app['access'], ['storaged', 'pro', 'ultra', 'admin'], true))))) { continue; }
            $channels = [];
            foreach (['stable', 'beta'] as $ch) {
                $pkg = $this->latest($app, $ch);
                if (!$pkg) { continue; }
                $item = ['version' => $pkg['version'], 'size' => filesize($pkg['file']), 'published_at' => date('Y-m-d', filemtime($pkg['file']))];
                if ($block === '') {
                    $item['sha256'] = DownloadManifest::sha256Cached($pkg['file']);
                    $item['url'] = '/api/box/download?app=' . rawurlencode($app['app_key']) . '&channel=' . $ch;
                }
                // 历史版本：下载目录里还留着的旧版（不含最新）
                $item['history'] = [];
                foreach ($this->versions($app, $ch) as $old) {
                    if ($old['version'] === $pkg['version']) { continue; }
                    $h = ['version' => $old['version'], 'size' => filesize($old['file']), 'published_at' => date('Y-m-d', filemtime($old['file']))];
                    if ($block === '') {
                        $h['sha256'] = DownloadManifest::sha256Cached($old['file']);
                        $h['url'] = $item['url'] . '&version=' . rawurlencode($old['version']);
                    }
                    $item['history'][] = $h;
                }
                $channels[$ch] = $item;
            }
            $out[] = [
                'management_only' => (bool) $management,
                'key' => $app['app_key'],
                'name' => $app['name'],
                'summary' => $app['summary'],
                'icon' => $app['icon'],
                'os_note' => $app['os_note'],
                'category' => $app['category'],
                'kind' => $app['file_kind'],
                'access' => $app['access'],
                'blocked' => $block,
                // 盒子「单独购买」：商城对应分类；网络锁时长只能在助手里买，走会员页弹窗（那里给出直接下载）
                'buy_path' => $block === 'purchase' ? (in_array($app['app_key'], ['meshhelper', 'storaged', 'printer-paid'], true) ? MembershipService::buyPath($app['app_key']) : self::buyPathFor($app)) : '',
                'need_tier' => in_array($app['access'], ['pro', 'ultra'], true) ? $app['access'] : '',
                'block_text' => $block === 'purchase' ? self::blockText($app) : ($block === 'login' ? '登录后才能下载' : ''),
                'member_path' => $block === 'purchase' && in_array($app['access'], ['pro', 'ultra'], true) ? '/membership?need=' . $app['access'] . '&app=' . rawurlencode($app['app_key']) : '',
                'stable' => $channels['stable'] ?? null,
                'beta' => $channels['beta'] ?? null,
                'reg_key' => $app['reg_key'],
                'reg_name' => $app['reg_name'],
                'exe_name' => $app['exe_name'],
                'beta_reg_key' => $app['beta_reg_key'],
                'beta_exe_name' => $app['beta_exe_name'],
                'install_args' => $app['install_args'] !== '' ? $app['install_args'] : ($app['file_kind'] === 'msi' ? '/qn /norestart' : self::SETUP_ARGS),
                'uninstall_args' => $app['uninstall_args'] !== '' ? $app['uninstall_args'] : ($app['file_kind'] === 'msi' ? '/qn /norestart' : '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART'),
                'sso' => (bool) $app['sso'],
            ];
        }
        return $out;
    }

    /** 下载前校验：返回安装包路径，不让下载时抛出对应错误。 */
    public function packageFor($key, $channel, $user, $version = '') {
        $app = $this->find($key);
        if (!$app || empty($app['is_active'])) { throw new Fault('NOT_FOUND', '没有这个软件', 400); }
        $block = $this->blockReason($app, $user);
        if ($block === 'login') { throw new Fault('TOKEN_INVALID', '请先登录 XT盒子 再下载', 401); }
        if ($block === 'purchase') {
            $need = ['pro' => 'Pro', 'ultra' => 'Ultra'][$app['access']] ?? '';
            throw new Fault('PURCHASE_REQUIRED', $need !== '' ? '需要 ' . $need . ' 会员或单独购买后下载' : '请先购买使用权再下载', 403);
        }
        if ($block !== '') { throw new Fault('ROLE_NOT_ALLOWED', '没有下载权限', 403); }
        $ch = $channel === 'beta' ? 'beta' : 'stable';
        if ($version !== '') {
            foreach ($this->versions($app, $ch) as $old) {
                if ($old['version'] === $version && is_file($old['file'])) { return $old['file']; }
            }
            throw new Fault('NOT_FOUND', '这个版本已经不提供下载了', 400);
        }
        $pkg = $this->latest($app, $ch);
        if (!$pkg || !is_file($pkg['file'])) { throw new Fault('NOT_FOUND', '暂无可用版本', 400); }
        return $pkg['file'];
    }

    /** 后台保存。$id=0 新增。返回 id。 */
    public function save($id, array $in) {
        $this->ensure();
        $key = strtolower(trim((string) ($in['app_key'] ?? '')));
        if (!preg_match('/^[a-z][a-z0-9_-]{1,31}$/', $key)) { throw new Fault('INVALID_INPUT', '标识只能用小写字母、数字、- 和 _，字母开头', 400); }
        $name = trim((string) ($in['name'] ?? ''));
        if ($name === '' || mb_strlen($name) > 60) { throw new Fault('INVALID_INPUT', '请填写名称（60 字以内）', 400); }
        $access = (string) ($in['access'] ?? 'public');
        $kind = (string) ($in['file_kind'] ?? 'setup');
        if (!isset(self::ACCESS[$access]) || !isset(self::KINDS[$kind])) { throw new Fault('INVALID_INPUT', '下载门槛或安装包形态不对', 400); }
        foreach (['file_prefix', 'beta_prefix'] as $f) {
            if (strpbrk((string) ($in[$f] ?? ''), "/\\*?[") !== false) { throw new Fault('INVALID_INPUT', '安装包前缀不能带 / \\ * ? [', 400); }
        }
        if (trim((string) ($in['file_prefix'] ?? '')) === '') { throw new Fault('INVALID_INPUT', '请填写安装包前缀', 400); }
        $dup = $this->db->fetchOne('SELECT id FROM box_apps WHERE app_key = ? AND id <> ?', [$key, (int) $id]);
        if ($dup) { throw new Fault('INVALID_INPUT', '标识已被别的软件用了', 400); }
        $category = (string) ($in['category'] ?? 'client');
        if (!isset(self::CATEGORIES[$category])) { throw new Fault('INVALID_INPUT', '分类不对', 400); }
        $cols = ['app_key' => $key, 'name' => $name, 'access' => $access, 'file_kind' => $kind, 'category' => $category];
        $limits = ['summary' => 200, 'icon' => 255, 'os_note' => 60, 'file_prefix' => 100, 'beta_prefix' => 100, 'reg_key' => 100, 'reg_name' => 100,
            'exe_name' => 255, 'beta_reg_key' => 100, 'beta_exe_name' => 255, 'install_args' => 200, 'uninstall_args' => 200];
        foreach ($limits as $f => $n) { $cols[$f] = mb_substr(trim((string) ($in[$f] ?? '')), 0, $n); }
        $cols['sso'] = empty($in['sso']) ? 0 : 1;
        $cols['is_active'] = empty($in['is_active']) ? 0 : 1;
        $cols['sort_order'] = (int) ($in['sort_order'] ?? 0);
        if ($id > 0) {
            $set = implode(', ', array_map(function ($c) { return $c . ' = ?'; }, array_keys($cols)));
            $this->db->execute('UPDATE box_apps SET ' . $set . ', updated_at = NOW() WHERE id = ?', array_merge(array_values($cols), [(int) $id]));
            return (int) $id;
        }
        $this->db->execute('INSERT INTO box_apps (' . implode(', ', array_keys($cols)) . ') VALUES (' . implode(', ', array_fill(0, count($cols), '?')) . ')', array_values($cols));
        return (int) $this->db->lastInsertId();
    }

    public function delete($id) {
        $this->ensure();
        $this->db->execute('DELETE FROM box_apps WHERE id = ?', [(int) $id]);
    }

    /**
     * 盒子「个人中心」：账号、余额和名下各项服务的到期情况。每项单独取，某项出错不影响别的。
     *
     * @param array $user users 行
     */
    /** 仅返回当前账号的真实设备；登记或授权不等同于在线。 */
    public function devices(array $user) {
        $uid = (int) $user['id'];
        $items = []; $unavailable = [];
        try {
            $license = StoragedLicense::findByUser($this->db, $uid);
            if ($license && !empty($license['install_id'])) {
                // ACL snapshots are authenticated service heartbeats. License renewal and binding alone do not prove the service is online.
                $lastSeen = $license['acl_synced_at'] ?? null;
                $seen = is_string($lastSeen) && $lastSeen !== '' ? strtotime($lastSeen) : false;
                $now = time();
                $online = $seen !== false && $seen > 0 && $seen <= $now + 30
                    ? $seen > $now - StoragedAcl::OFFLINE_SECONDS : null;
                $items[] = ['key' => 'storage', 'kind' => 'storage', 'name' => $license['machine_name'] ?: '项目储存端',
                    'description' => '文件共享专机', 'status' => $online === true ? '在线' : ($online === false ? '离线' : '已绑定'),
                    'online' => $online, 'ips' => $online === true ? StoragedNetworkStatus::addresses($license, $now) : [], 'connection' => 'XT项目管理',
                    'last_seen_at' => $seen !== false && $seen > 0 && $seen <= $now + 30 ? $lastSeen : null];
            }
        } catch (\Throwable $e) { $unavailable[] = '储存端'; }
        try {
            foreach ($this->db->fetchAll('SELECT id, name, address, status_json, last_seen_at FROM router_devices WHERE user_id = ? AND revoked_at IS NULL ORDER BY id DESC', [$uid]) ?: [] as $r) {
                $status = json_decode($r['status_json'] ?? '{}', true); $ips = [];
                foreach (is_array($status['networks'] ?? null) ? $status['networks'] : [] as $net) { if (is_array($net) && is_string($net['ip'] ?? null) && $net['ip'] !== '') { $ips[] = $net['ip']; } }
                $online = strtotime($r['last_seen_at'] ?? '') > time() - 90;
                $items[] = ['key' => 'router-' . $r['id'], 'kind' => 'router', 'name' => $r['name'] ?: '路由器',
                    'description' => $status['model'] ?? 'XT路由器', 'status' => $online ? '在线' : '离线', 'online' => $online,
                    'ips' => array_values(array_unique($ips)), 'connection' => 'XT网络管理', 'last_seen_at' => $r['last_seen_at']];
            }
        } catch (\Throwable $e) { $unavailable[] = '路由器'; }
        try {
            foreach ($this->db->fetchAll('SELECT id, printer_name, active FROM print_printers WHERE owner_id = ? ORDER BY printer_name', [$uid]) ?: [] as $r) {
                $items[] = ['key' => 'printer-' . $r['id'], 'kind' => 'printer', 'name' => $r['printer_name'], 'description' => '账号登记的打印机',
                    'disabled' => empty($r['active']), 'status' => !empty($r['active']) ? '已登记' : '已停用', 'online' => null, 'ips' => [], 'connection' => 'XT收费远程打印'];
            }
        } catch (\Throwable $e) { $unavailable[] = '打印机'; }
        return ['items' => $items, 'unavailable' => $unavailable];
    }

    public function profile(array $user) {
        $uid = (int) $user['id'];
        $isAdmin = ($user['role'] ?? '') === 'admin';
        $services = [];
        try {
            $st = StoragedLicense::publicStatus($this->db, StoragedLicense::findByUser($this->db, $uid));
            $services[] = ['key' => 'storaged', 'name' => '储存端使用权', 'ok' => $isAdmin || (!empty($st['purchased']) && !empty($st['usable'])),
                'status' => $isAdmin ? '管理员不限' : (empty($st['purchased']) ? '未购买' : (!empty($st['usable']) ? '使用中' : (!empty($st['expired']) ? '已过期' : '已停用'))),
                'expires_at' => $isAdmin ? null : ($st['expires_at'] ?? null), 'path' => '/user/storaged-license'];
        } catch (\Throwable $e) {
        }
        try {
            $lease = $this->db->fetchOne('SELECT expires_at, device_name FROM lock_leases WHERE user_id = ?', [$uid]);
            if ($lease && !empty($lease['expires_at'])) {
                $ok = strtotime($lease['expires_at']) > time();
                $services[] = ['key' => 'lock', 'name' => '网络锁租期', 'ok' => $ok, 'status' => $ok ? '使用中' . ($lease['device_name'] ? '（' . $lease['device_name'] . '）' : '') : '已到期',
                    'expires_at' => $lease['expires_at'], 'path' => '/user/platform-mall'];
            }
        } catch (\Throwable $e) {
        }
        try {
            require_once APP_DIR . '/modules/exit/services/NetworkExitService.php';
            $a = (new NetworkExitService($this->db))->allowance($uid);
            if ($a['unlimited'] || $a['quota'] > 0) {
                $gb = function ($b) { return round($b / 1073741824, 1); };
                $services[] = ['key' => 'exit', 'name' => '出口流量', 'ok' => $a['allowed'],
                    'status' => $a['unlimited'] ? '管理员不限' : '本月已用 ' . $gb($a['used']) . ' / ' . $gb($a['quota']) . ' GB',
                    'expires_at' => $a['unlimited'] ? null : $a['expires_at'], 'path' => '/user/platform-mall',
                    'quota_bytes' => (int) $a['quota'], 'used_bytes' => (int) $a['used'], 'remaining_bytes' => max(0, (int) $a['quota'] - (int) $a['used']),
                    'unlimited' => (bool) $a['unlimited'], 'period' => date('Y-m'), 'reset_at' => date('Y-m-01 00:00:00', strtotime('first day of next month'))];
            }
        } catch (\Throwable $e) {
        }
        $membership = null;
        try {
            $membership = $this->membershipProfile($user);
            $ps = $this->members()->shareAccess($user);
            $lic = $this->members()->printShareLicense($uid);
            if ($lic || $ps['allowed']) {
                $services[] = ['key' => 'print_share', 'name' => '收费打印共享端', 'ok' => $ps['allowed'],
                    'status' => ['admin' => '管理员不限', 'ultra' => 'Ultra 会员已包含', 'license' => '使用中'][$ps['source']] ?? '已到期',
                    'expires_at' => $ps['source'] === 'admin' ? null : ($ps['expires_at'] ?? ($lic['expires_at'] ?? null)), 'path' => '/user/platform-mall?t=print_share'];
            }
        } catch (\Throwable $e) {
        }
        return [
            'devices' => $this->devices($user),
            'membership' => $membership,
            'user' => [
                'username' => $user['username'], 'email' => $user['email'], 'role' => $user['role'] ?? 'user',
                'balance' => number_format((float) ($user['balance'] ?? 0), 2, '.', ''),
                'account_type' => ($user['account_type'] ?? '') === 'company' ? 'company' : 'personal',
                'company_name' => (string) ($user['company_name'] ?? ''),
                'created_at' => $user['created_at'] ?? null,
            ],
            'services' => $services,
        ];
    }

    /** 盒子帮别的软件登录：用盒子的令牌换一份该软件自己的令牌（各自可单独退出）。 */
    public function handoff($key, array $user, $deviceName) {
        $app = $this->find($key);
        if (!$app || empty($app['is_active']) || empty($app['sso'])) { throw new Fault('NOT_FOUND', '这个软件不支持用盒子登录', 400); }
        $product = $key === 'storaged' ? 'storaged' : 'client';
        $name = trim('XT盒子·' . $app['name'] . ' ' . mb_substr((string) $deviceName, 0, 60));
        return \App\Helpers\DesktopToken::issue($this->db, (int) $user['id'], $name, $product);
    }
}
