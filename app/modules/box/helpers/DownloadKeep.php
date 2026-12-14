<?php
/**
 * 下载目录版本保留
 * 每个安装包通道只保留最近五个版本号，并删除已改名的旧项目管理包
 * @author 马海清
 */
namespace App\Helpers;

require_once __DIR__ . '/../../site/helpers/HomeDownloads.php';

class DownloadKeep {
    const KEEP = 5;

    /**
     * 裁剪 downloads 目录。返回已删除文件的文件名。
     *
     * @param string $dir
     * @return array
     */
    public static function prune($dir) {
        $gone = array();
        $channels = array(
            array('XT项目管理-储存端-', false),
            array('XT项目管理-储存端-', true),
            array('XT项目管理-用户端-', false),
            array('XT项目管理-用户端-', true),
            array('XT远程修复助手-', false),
            array('XT远程修复助手-', true),
            array('品茗远程协助诊断-', false),
            array('品茗远程协助诊断-', true),
            array('测试版-品茗远程协助诊断-', true),
            array('测试版-品茗远程协助诊断-', false),
            array('测试版-XT远程修复助手-', true),
            array('测试版-XT远程修复助手-', false),
            array('测试版-XT项目管理-储存端-', false),
            array('测试版-XT项目管理-储存端-', true),
            array('测试版-XT项目管理-用户端-', false),
            array('测试版-XT项目管理-用户端-', true),
            array('XT网络锁助手-', true),
            array('XT组网助手-', true),
            array('测试版-XT组网助手-', true),
            array('XT盒子-', true),
            array('XT远程打印-', false),
            array('XT远程打印-', true),
            array('测试版-XT远程打印-', false),
            array('测试版-XT远程打印-', true),
            array('测试版-XT远程打印收费版-', true),
            array('XT远程打印收费版-', true),
            array('测试版-XT远程打印收费版服务端-', true),
            array('测试版-XT远程打印收费版用户端-', true),
            array('XT远程打印收费版服务端-', true),
            array('XT远程打印收费版用户端-', true),
        );
        foreach ($channels as $ch) {
            $gone = array_merge($gone, self::keepChannel($dir, $ch[0], $ch[1], self::KEEP));
        }
        foreach (array('品茗项目管理-储存端-', '品茗项目管理-用户端-') as $prefix) {
            foreach ((array) glob($dir . '/' . $prefix . '*.exe') as $f) {
                if (is_file($f) && @unlink($f)) {
                    $gone[] = basename($f);
                }
            }
        }
        return $gone;
    }

    /**
     * @param string $dir
     * @param string $prefix
     * @param bool   $setup
     * @param int    $keep
     * @return array
     */
    private static function keepChannel($dir, $prefix, $setup, $keep) {
        $matched = array();
        foreach ((array) glob($dir . '/' . $prefix . '*.exe') as $f) {
            $ver = HomeDownloads::fileVersion(basename($f), $setup);
            if ($ver === null) {
                continue;
            }
            $matched[] = array('file' => $f, 'ver' => $ver);
        }
        usort($matched, function ($a, $b) {
            return HomeDownloads::compareVersions($b['ver'], $a['ver']);
        });
        $gone = array();
        foreach (array_slice($matched, $keep) as $row) {
            if (is_file($row['file']) && @unlink($row['file'])) {
                $gone[] = basename($row['file']);
            }
        }
        return $gone;
    }
}

if (PHP_SAPI === 'cli' && isset($argv[0]) && realpath($argv[0]) === realpath(__FILE__)) {
    $dir = isset($argv[1]) ? $argv[1] : '';
    if ($dir === '' || !is_dir($dir)) {
        fwrite(STDERR, "用法: php DownloadKeep.php <downloads目录>\n");
        exit(1);
    }
    foreach (DownloadKeep::prune($dir) as $name) {
        echo "已删除旧包: {$name}\n";
    }
}
