<?php
namespace App\Helpers;

/**
 * 面板 downloads/ 安装包清单项：版本、公网地址、sha256。
 * 模块：自动更新。协助端与项目管理双端共用，避免两套扫描逻辑漂移。
 */
class DownloadManifest
{
    const BASE_URL = 'https://zero.kj1001.top';

    /**
     * 按 glob + 文件名正则取最高版本一条。没有匹配文件时返回 null。
     *
     * @param string $dir
     * @param string $glob
     * @param string $regex
     * @return array|null
     */
    public static function latestByPattern($dir, $glob, $regex)
    {
        $best = null;
        foreach ((array) glob($dir . '/' . $glob) as $f) {
            if (!preg_match($regex, basename($f), $m)) {
                continue;
            }
            if ($best === null || version_compare($m[1], $best['version'], '>')) {
                $best = ['version' => $m[1], 'file' => $f];
            }
        }
        if ($best === null) {
            return null;
        }
        return self::packFile($best['file'], $best['version']);
    }

    /**
     * ZeroTier MSI：downloads/ZeroTierOne-x.y.z.msi 里取最高版本。
     *
     * @param string $dir
     * @return array|null
     */
    public static function latestZeroTier($dir)
    {
        return self::latestByPattern($dir, 'ZeroTierOne-*.msi', '/^ZeroTierOne-(\d+\.\d+\.\d+)\.msi$/');
    }

    /**
     * Win7/8 能用的旧版 ZeroTier：downloads/ZeroTierOne-Win7-x.y.z.msi 里取最高版本。
     * 新版 ZeroTier 只支持 Win10 及以上，XT远程打印的 Win7 版装这个。
     *
     * @param string $dir
     * @return array|null
     */
    public static function latestZeroTierWin7($dir)
    {
        return self::latestByPattern($dir, 'ZeroTierOne-Win7-*.msi', '/^ZeroTierOne-Win7-(\d+\.\d+\.\d+)\.msi$/');
    }

    /**
     * 把已存在的文件收成清单项。
     *
     * @param string $file
     * @param string $version
     * @return array
     */
    public static function packFile($file, $version)
    {
        return [
            'version' => $version,
            'url' => self::BASE_URL . '/downloads/' . rawurlencode(basename($file)),
            'sha256' => self::sha256Cached($file),
            'size' => filesize($file),
            'published_at' => date('Y-m-d', filemtime($file)),
        ];
    }

    /**
     * sha256 旁路缓存：安装包十几 MB，只在 mtime 变化时重算。
     *
     * @param string $file
     * @return string
     */
    public static function sha256Cached($file)
    {
        $cacheDir = ROOT_DIR . '/logs/download-manifest-hash';
        if (!is_dir($cacheDir)) {
            @mkdir($cacheDir, 0755, true);
        }
        $cacheFile = $cacheDir . '/' . sha1(basename($file)) . '.txt';
        $mtime = (string) filemtime($file);
        if (is_file($cacheFile)) {
            $parts = explode(' ', trim((string) @file_get_contents($cacheFile)), 2);
            if (count($parts) === 2 && $parts[0] === $mtime) {
                return $parts[1];
            }
        }
        $hash = hash_file('sha256', $file);
        @file_put_contents($cacheFile, $mtime . ' ' . $hash, LOCK_EX);
        return $hash;
    }
}
