<?php
namespace App\Helpers;

/**
 * 受下载门槛管的安装包：按文件名前缀认是哪个软件（XT盒子 box_apps 的 app_key）。
 *
 * - 网站下载走 /download-pkg（会话），软件自动更新走 /api/pkg/{文件名}（登录令牌或储存端授权），
 *   直接访问 /downloads/ 下这些文件由 nginx 拒绝（规则见 docs/membership-design.md「直接地址」）。
 * - 新版软件查更新时带 auth=1，清单里这些文件的地址换成 /api/pkg/；旧版拿到的仍是 /downloads/ 地址。
 */
class GatedPackages
{
    /** 前缀 => app_key。长的在前，先匹配更具体的（测试版、服务端）。 */
    const PREFIXES = [
        '测试版-XT远程打印收费版服务端-' => 'printer-paid',
        'XT远程打印收费版服务端-' => 'printer-paid',
        '测试版-XT项目管理-储存端-' => 'storaged',
        'XT项目管理-储存端-' => 'storaged',
        'XT网络锁助手-' => 'lockhelper',
        '测试版-XT组网助手-' => 'meshhelper',
        'XT组网助手-' => 'meshhelper',
    ];

    /** 这个文件名受哪个软件的门槛管；不受管返回 null。 */
    public static function appFor($name)
    {
        $name = basename((string) $name);
        foreach (self::PREFIXES as $prefix => $app) {
            if (strpos($name, $prefix) === 0) {
                return $app;
            }
        }
        return null;
    }

    /** 清单里给新版软件的下载地址：受管的走 /api/pkg/，其余仍是 /downloads/。 */
    public static function url($base, $file, $auth)
    {
        $name = basename((string) $file);
        if ($auth && self::appFor($name) !== null) {
            return $base . '/api/pkg/' . rawurlencode($name);
        }
        return $base . '/downloads/' . rawurlencode($name);
    }
}
