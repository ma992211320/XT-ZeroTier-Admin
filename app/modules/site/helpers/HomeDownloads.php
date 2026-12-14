<?php
namespace App\Helpers;

/**
 * 官网下载区：按 downloads/ 文件名取最新安装包，绿色版已停止发行。
 * 口径与 /api/assist/latest、/api/projects/latest 一致。
 */
class HomeDownloads {
    /** XT项目管理双端绿色版已停止发布，正式版和测试版均适用。 */
    public static function isRetiredProjectPortable($name) {
        return preg_match('/^(?:测试版-)?XT项目管理-(?:储存端|用户端)-(?:CS)?\d+\.\d+\.\d+\.exe$/uiD', basename((string) $name)) === 1;
    }

    /** 已停发的单文件或免安装整包；运行组件、维护补丁及源码包不属于绿色版。 */
    public static function isRetiredPortable($name) {
        $name = basename((string) $name);
        return self::isRetiredProjectPortable($name)
            || preg_match('/^(?:测试版-)?(?:XT远程修复助手|品茗远程协助诊断|XT远程打印|XT网络锁助手|XT组网助手|XT盒子)-(?:CS)?\d+\.\d+\.\d+\.exe$/uiD', $name) === 1
            || preg_match('/^(?:测试版-)?XT远程打印收费版(?:服务端|用户端)?-(?:CS)?\d+\.\d+\.\d+\.zip$/uiD', $name) === 1
            || $name === '品茗远程协助诊断-PowerShell版.zip';
    }

    /**
     * @param string $dir
     * @param string $prefix
     * @param bool $wantSetup
     * @return array|null
     */
    public static function latest($dir, $prefix, $wantSetup) {
        if (!$wantSetup) {
            return null;
        }
        $best = null;
        $bestVer = null;
        foreach ((array) glob($dir . '/' . $prefix . '*.exe') as $f) {
            if (self::isRetiredPortable(basename($f))) {
                continue;
            }
            $ver = self::fileVersion(basename($f), $wantSetup);
            if ($ver === null) {
                continue;
            }
            if ($bestVer === null || self::compareVersions($ver, $bestVer) > 0) {
                $best = $f;
                $bestVer = $ver;
            }
        }
        if ($best === null) {
            return null;
        }
        return array('file' => $best, 'version' => $bestVer);
    }

    /**
     * 从安装包文件名取版本号。测试版带 CS 前缀（如 CS1.0.12），正式版是纯数字。
     * 形态不符（要安装版却是绿色版，或反之）返回 null。
     *
     * @param string $name
     * @param bool   $wantSetup
     * @return string|null
     */
    public static function fileVersion($name, $wantSetup) {
        $ver = '(?:CS)?\d+\.\d+\.\d+';
        if ($wantSetup) {
            return preg_match('/-Setup-(' . $ver . ')\.exe$/ui', $name, $m) ? $m[1] : null;
        }
        if (preg_match('/-Setup-/u', $name)) {
            return null;
        }
        return preg_match('/-(' . $ver . ')\.exe$/ui', $name, $m) ? $m[1] : null;
    }

    /**
     * 比较版本号，去掉测试版的 CS 前缀后按数字比（CS1.0.11 > CS1.0.2）。
     *
     * @param string $a
     * @param string $b
     * @return int
     */
    public static function compareVersions($a, $b) {
        return version_compare(preg_replace('/^cs/i', '', $a), preg_replace('/^cs/i', '', $b));
    }

    /**
     * @return array
     */
    public static function packages() {
        $dir = (defined('ROOT_DIR') ? ROOT_DIR : dirname(__DIR__, 4)) . '/downloads';
        return array(
            'assistSetup' => self::latest($dir, 'XT远程修复助手-', true),
            'assistPortable' => null,
            // 测试版前缀以「测试版-」开头，自动更新清单与正式下载都不会取到
            'assistBeta' => self::latest($dir, '测试版-XT远程修复助手-', true),
            'lockHelper' => self::latest($dir, 'XT网络锁助手-', true),
            'meshHelper' => self::latest($dir, 'XT组网助手-', true),
            // Mac 包在子目录，文件名不含 Windows 安装包前缀，不进 Windows 自动更新
            'meshHelperMac' => self::latestMeshMac($dir),
            'xtBox' => self::latest($dir, 'XT盒子-', true),
            'xtBoxBeta' => self::latest($dir, '测试版-XT盒子-', true),
            'storageSetup' => self::latest($dir, 'XT项目管理-储存端-', true),
            'storagePortable' => null,
            // 储存端测试版同理：不以「XT项目管理-储存端-」开头，/api/projects/latest 不会推送
            'storageBetaSetup' => self::latest($dir, '测试版-XT项目管理-储存端-', true),
            'storageBetaPortable' => null,
            'clientSetup' => self::latest($dir, 'XT项目管理-用户端-', true),
            'clientPortable' => null,
            'clientBetaSetup' => self::latest($dir, '测试版-XT项目管理-用户端-', true),
            'clientBetaPortable' => null,
            // 收费版 1.1.0 起分服务端（接打印机的电脑）和用户端（要打印的电脑）
            'printerPaidSetup' => self::latest($dir, 'XT远程打印收费版服务端-', true),
            'printerPaidZip' => null,
            'printerPaidClientSetup' => self::latest($dir, 'XT远程打印收费版用户端-', true),
            'printerPaidClientZip' => null,
            'printerPaidBeta' => null,
            'printerPaidBetaSetup' => self::latest($dir, '测试版-XT远程打印收费版服务端-', true),
            'printerPaidClientBeta' => null,
            'printerPaidClientBetaSetup' => self::latest($dir, '测试版-XT远程打印收费版用户端-', true),
            'printerSetup' => self::latest($dir, 'XT远程打印-', true),
            'printerPortable' => null,
            'printerBetaSetup' => self::latest($dir, '测试版-XT远程打印-', true),
            'printerBetaPortable' => null,
            'printerMac' => self::latestMac($dir, 'XT远程打印-Mac-'),
            'printerMacBeta' => self::latestMac($dir, '测试版-XT远程打印-Mac-'),
            'zerotier' => self::latestZeroTier($dir),
            'zerotier7' => self::latestZeroTierWin7($dir),
        );
    }

    public static function latestZip($dir, $prefix) {
        $best = null;
        foreach ((array) glob($dir . '/' . $prefix . '*.zip') as $file) {
            if (self::isRetiredPortable(basename($file))) {
                continue;
            }
            $tail = substr(basename($file), strlen($prefix));
            if (!preg_match('/^((?:CS)?[0-9]+\.[0-9]+\.[0-9]+)\.zip$/D', $tail, $m)) continue;
            if ($best === null || self::compareVersions($m[1], $best['version']) > 0) $best = ['file' => $file, 'version' => $m[1]];
        }
        return $best;
    }

    /**
     * XT组网助手 Mac 测试版：downloads/xtmesh-mac/XTMeshHelper-Mac-版本-arm64.zip 取最高版本。
     * 只在下载页列出；客户端按 xtmesh-mac/update.json 检查更新，不走 Windows 自动更新。
     *
     * @param string $dir
     * @return array|null
     */
    public static function latestMeshMac($dir) {
        $best = null;
        foreach ((array) glob($dir . '/xtmesh-mac/XTMeshHelper-Mac-*-arm64.zip') as $f) {
            if (!preg_match('/^XTMeshHelper-Mac-((?:CS)?\d+\.\d+\.\d+)-arm64\.zip$/ui', basename($f), $m)) {
                continue;
            }
            if ($best === null || self::compareVersions($m[1], $best['version']) > 0) {
                $best = array('file' => $f, 'version' => $m[1]);
            }
        }
        return $best;
    }

    /**
     * XT远程打印 Mac 版：downloads/XT远程打印-Mac-x.y.z.pkg 取最高版本，测试版带 CS 前缀。
     * Mac 版不走自动更新，只在下载页列出。
     *
     * @param string $dir
     * @param string $prefix
     * @return array|null
     */
    public static function latestMac($dir, $prefix) {
        $best = null;
        foreach ((array) glob($dir . '/' . $prefix . '*.pkg') as $f) {
            if (!preg_match('/-((?:CS)?\d+\.\d+\.\d+)\.pkg$/ui', basename($f), $m)) {
                continue;
            }
            if ($best === null || self::compareVersions($m[1], $best['version']) > 0) {
                $best = array('file' => $f, 'version' => $m[1]);
            }
        }
        return $best;
    }

    /**
     * ZeroTier 官方 MSI 的国内镜像：downloads/ZeroTierOne-x.y.z.msi 取最高版本。
     *
     * @param string $dir
     * @return array|null
     */
    /**
     * Win7/8 能用的旧版 ZeroTier：downloads/ZeroTierOne-Win7-x.y.z.msi 取最高版本。
     *
     * @param string $dir
     * @return array|null
     */
    public static function latestZeroTierWin7($dir) {
        $best = null;
        foreach ((array) glob($dir . '/ZeroTierOne-Win7-*.msi') as $f) {
            if (!preg_match('/^ZeroTierOne-Win7-(\d+\.\d+\.\d+)\.msi$/', basename($f), $m)) {
                continue;
            }
            if ($best === null || version_compare($m[1], $best['version']) > 0) {
                $best = array('file' => $f, 'version' => $m[1]);
            }
        }
        return $best;
    }

    public static function latestZeroTier($dir) {
        $best = null;
        foreach ((array) glob($dir . '/ZeroTierOne-*.msi') as $f) {
            if (!preg_match('/^ZeroTierOne-(\d+\.\d+\.\d+)\.msi$/', basename($f), $m)) {
                continue;
            }
            if ($best === null || version_compare($m[1], $best['version']) > 0) {
                $best = array('file' => $f, 'version' => $m[1]);
            }
        }
        return $best;
    }

    /**
     * @param string $file
     * @return string
     */
    /**
     * 下载目录内的公开地址。子目录安装包保留相对路径。
     *
     * @param string $file
     * @return string
     */
    public static function publicHref($file) {
        $root = (defined('ROOT_DIR') ? ROOT_DIR : dirname(__DIR__, 4)) . '/downloads/';
        $rel = str_replace('\\', '/', $file);
        if (strpos($rel, $root) === 0) {
            $rel = substr($rel, strlen($root));
        } else {
            $rel = basename($file);
        }
        $parts = array();
        foreach (explode('/', $rel) as $part) {
            if ($part !== '') {
                $parts[] = rawurlencode($part);
            }
        }
        return '/downloads/' . implode('/', $parts);
    }

    public static function formatMeta($file) {
        $bytes = filesize($file);
        $mb = $bytes / 1048576;
        $size = $mb >= 1 ? number_format($mb, 1) . ' MB' : number_format($bytes / 1024) . ' KB';
        return $size . ' · 更新于 ' . date('Y-m-d', filemtime($file));
    }

    /**
     * 渲染一行下载。options.href 覆盖地址；locked 时按钮改为登录/购买提示；tag 在标题后加小标签（如「推荐」）。
     *
     * @param string     $title
     * @param string     $desc
     * @param array|null $pkg
     * @param string     $btnLabel
     * @param array      $options href、locked、lock_label、tag
     * @return void
     */
    public static function renderRow($title, $desc, $pkg, $btnLabel, array $options = []) {
        $tag = isset($options['tag']) && $options['tag'] !== '' ? ' <span class="tag">' . htmlspecialchars((string) $options['tag']) . '</span>' : '';
        if ($pkg) {
            $meta = htmlspecialchars(self::formatMeta($pkg['file']));
            $href = isset($options['href']) ? (string) $options['href'] : self::publicHref($pkg['file']);
            $locked = !empty($options['locked']);
            $label = $locked && isset($options['lock_label']) ? (string) $options['lock_label'] : $btnLabel;
            $verText = preg_match('/^cs/i', $pkg['version']) ? $pkg['version'] : 'v' . $pkg['version']; // 测试版 CS1.0.x 不加 v
            $icon = $locked
                ? '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 0 1 8 0v4"></path></svg>'
                : '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4v11M7 10l5 5 5-5M5 20h14"></path></svg>';
            echo '<div class="dl">';
            echo '<div class="meta"><b>' . htmlspecialchars($title) . $tag . '</b>';
            echo '<span>' . htmlspecialchars($verText) . ' · ' . htmlspecialchars($desc) . ' · ' . $meta . '</span></div>';
            echo '<a href="' . htmlspecialchars($href) . '" class="' . ($locked ? 'lock' : 'get') . '">' . $icon . htmlspecialchars($label) . '</a>';
            echo '</div>';
            return;
        }
        echo '<div class="dl is-off">';
        echo '<div class="meta"><b>' . htmlspecialchars($title) . $tag . '</b>';
        echo '<span>' . htmlspecialchars($desc) . ' · 新版打包中，敬请期待</span></div>';
        echo '<span class="wait">即将上线</span></div>';
    }

    /** 下载中心图标：键 => [颜色类, SVG 内容]。 */
    /**
     * 自带配色的程序图标（与程序本身的图标一致），整块替换图标框，不走单色描边。
     */
    private static $tileArt = array(
        'xtbox' => '<svg viewBox="0 0 256 256" width="60" height="60" aria-hidden="true"><defs><linearGradient id="xtBoxArt" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#2f7cf6"/><stop offset="1" stop-color="#1747c4"/></linearGradient></defs><rect x="8" y="8" width="240" height="240" rx="56" fill="url(#xtBoxArt)"/><g fill="none" stroke="#fff" stroke-width="14" stroke-linejoin="round" stroke-linecap="round"><path d="M128 50 204 92v82l-76 42-76-42V92z"/><path d="M52 92l76 42 76-42M128 134v82"/><path d="M90 71l76 42v30"/></g></svg>',
        'meshhelper' => '<svg viewBox="0 0 256 256" width="60" height="60" aria-hidden="true"><defs><linearGradient id="xtMeshArt" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#0faa96"></stop><stop offset="1" stop-color="#0f6cbd"></stop></linearGradient></defs><rect x="8" y="8" width="240" height="240" rx="56" fill="url(#xtMeshArt)"></rect><g fill="none" stroke="#fff" stroke-width="18"><circle cx="113" cy="118" r="69"></circle><ellipse cx="113" cy="118" rx="31" ry="69"></ellipse><line x1="44" y1="118" x2="182" y2="118"></line></g><g fill="#fff"><circle cx="113" cy="49" r="19"></circle><circle cx="53" cy="153" r="19"></circle><circle cx="173" cy="153" r="19"></circle><path d="M168 212l38-38h-26v-14h50v50h-14v-26l-38 38z"></path></g></svg>',
        'lockhelper' => '<svg viewBox="0 0 256 256" width="60" height="60" aria-hidden="true"><defs><linearGradient id="xtLockArt" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#4f7cf7"></stop><stop offset="1" stop-color="#6d3df2"></stop></linearGradient></defs><rect x="8" y="8" width="240" height="240" rx="56" fill="url(#xtLockArt)"></rect><path d="M84 122V94a44 44 0 0 1 88 0v28" fill="none" stroke="#fff" stroke-width="24" stroke-linecap="round"></path><rect x="56" y="110" width="144" height="108" rx="22" fill="#fff"></rect><g stroke="#5b4bf0" stroke-width="8" stroke-linecap="round"><line x1="98" y1="146" x2="158" y2="146"></line><line x1="98" y1="146" x2="128" y2="188"></line><line x1="158" y1="146" x2="128" y2="188"></line></g><g fill="#5b4bf0"><circle cx="98" cy="146" r="13"></circle><circle cx="158" cy="146" r="13"></circle><circle cx="128" cy="188" r="13"></circle></g></svg>',
    );

    private static $tileIcons = array(
        'zerotier' => array('', '<circle cx="12" cy="12" r="9"></circle><path d="M3 12h18M12 3c2.5 2.6 3.7 5.6 3.7 9s-1.2 6.4-3.7 9c-2.5-2.6-3.7-5.6-3.7-9S9.5 5.6 12 3z"></path>'),
        'storaged' => array('t-violet', '<ellipse cx="12" cy="6" rx="8" ry="3"></ellipse><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"></path><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"></path>'),
        'client' => array('t-violet', '<rect x="3" y="4" width="18" height="12" rx="2"></rect><path d="M8 20h8M12 16v4"></path>'),
        'printer' => array('t-teal', '<path d="M7 8V3h10v5"></path><rect x="3" y="8" width="18" height="9" rx="2"></rect><path d="M7 13h10v8H7z"></path><path d="M17.5 11h.01"></path>'),
        'mac' => array('t-teal', '<rect x="4" y="5" width="16" height="11" rx="1.5"></rect><path d="M2 19h20"></path><path d="M10 8.5h4v3h-4z"></path>'),
        'assist' => array('t-amber', '<circle cx="8" cy="15" r="4"></circle><path d="M11 12l9-9M16 7l3 3M14 9l2 2"></path>'),
    );

    /**
     * 渲染一个下载图标。点击直接下载；鼠标放上去弹出说明（版本、大小、日期）。
     * options 同 renderRow：href、locked、lock_label、tag；另有 icon（见 $tileIcons）、kind（安装版 / 绿色版等角标）。
     *
     * @param string     $title
     * @param string     $desc
     * @param array|null $pkg
     * @param array      $options
     * @return void
     */
    public static function renderTile($title, $desc, $pkg, array $options = []) {
        $iconKey = isset($options['icon'], self::$tileIcons[$options['icon']]) ? $options['icon'] : 'zerotier';
        list($tone, $paths) = self::$tileIcons[$iconKey];
        $kind = isset($options['kind']) ? (string) $options['kind'] : '';
        $tag = isset($options['tag']) ? (string) $options['tag'] : '';
        $locked = $pkg && !empty($options['locked']);

        $tip = '<span class="tip" role="tooltip"><b>' . htmlspecialchars($title) . '</b><span>' . htmlspecialchars($desc) . '</span>';
        if ($pkg) {
            $verText = preg_match('/^cs/i', $pkg['version']) ? $pkg['version'] : 'v' . $pkg['version'];
            $tip .= '<span class="tip-meta">' . htmlspecialchars($verText . ' · ' . self::formatMeta($pkg['file'])) . '</span>';
            $action = $locked && isset($options['lock_label']) ? (string) $options['lock_label'] : '点击下载';
        } else {
            $action = '新版打包中，敬请期待';
        }
        $tip .= '<span class="tip-act">' . htmlspecialchars($action) . '</span></span>';

        if (isset($options['icon'], self::$tileArt[$options['icon']])) {
            $inner = '<span class="tile-ico tile-art">' . self::$tileArt[$options['icon']];
        } else {
            $inner = '<span class="tile-ico ' . $tone . '"><svg width="30" height="30" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' . $paths . '</svg>';
        }
        if ($locked) {
            $inner .= '<i class="tile-lock" aria-hidden="true"><svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><rect x="5" y="11" width="14" height="10" rx="2"></rect><path d="M8 11V7a4 4 0 0 1 8 0v4"></path></svg></i>';
        }
        $inner .= '</span><span class="tile-name">' . htmlspecialchars($title) . '</span>';
        $sub = trim($kind . ($tag !== '' ? ' · ' . $tag : ''), ' ·');
        if ($sub !== '') {
            $inner .= '<span class="tile-kind">' . htmlspecialchars($sub) . '</span>';
        }
        $inner .= '<span class="tile-desc">' . htmlspecialchars($pkg ? $desc : '即将上线') . '</span>' . $tip;

        if (!$pkg) {
            echo '<span class="tile is-off" tabindex="0">' . $inner . '</span>';
            return;
        }
        $href = isset($options['href']) ? (string) $options['href'] : self::publicHref($pkg['file']);
        echo '<a class="tile" href="' . htmlspecialchars($href) . '"' . ($locked ? '' : ' download') . '>' . $inner . '</a>';
    }
}
