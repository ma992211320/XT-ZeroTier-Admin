<?php
// 缓存类
namespace App\Helpers;

class Cache {
    private $cacheDir;
    
    public function __construct() {
        // 必须选定一个当前进程真正可写的目录，且读/写/删共用同一目录，
        // 否则 delete() 删不掉实际生效的缓存文件，会导致失效后仍读到旧数据
        $this->cacheDir = APP_DIR . '/cache';
        if (!file_exists($this->cacheDir)) {
            @mkdir($this->cacheDir, 0755, true);
        }
        if (!is_dir($this->cacheDir) || !is_writable($this->cacheDir)) {
            $this->cacheDir = sys_get_temp_dir() . '/zerotier_cache';
            if (!file_exists($this->cacheDir)) {
                @mkdir($this->cacheDir, 0755, true);
            }
        }
    }
    
    /**
     * 设置缓存
     * @param string $key 缓存键
     * @param mixed $data 缓存数据
     * @param int $expire 过期时间（秒）
     * @return bool 是否成功
     */
    public function set($key, $data, $expire = 300) {
        $key = md5($key);
        $cacheFile = $this->cacheDir . '/' . $key . '.cache';
        $data = [
            'data' => $data,
            'expire' => time() + $expire
        ];
        
        // 尝试写入缓存文件
        if (@file_put_contents($cacheFile, json_encode($data)) !== false) {
            return true;
        }
        
        // 如果写入失败，切换到临时目录并重试
        $this->cacheDir = sys_get_temp_dir() . '/zerotier_cache';
        @mkdir($this->cacheDir, 0755, true);
        $cacheFile = $this->cacheDir . '/' . $key . '.cache';
        return @file_put_contents($cacheFile, json_encode($data)) !== false;
    }
    
    /**
     * 获取缓存
     * @param string $key 缓存键
     * @return mixed 缓存数据或false
     */
    public function get($key) {
        $key = md5($key);
        $cacheFile = $this->cacheDir . '/' . $key . '.cache';
        
        if (!@file_exists($cacheFile)) {
            return false;
        }
        
        $data = @json_decode(@file_get_contents($cacheFile), true);
        if (!$data) {
            return false;
        }
        
        if (time() > $data['expire']) {
            @unlink($cacheFile);
            return false;
        }
        
        return $data['data'];
    }
    
    /**
     * 删除缓存
     * @param string $key 缓存键
     * @return bool 是否成功
     */
    public function delete($key) {
        $key = md5($key);
        $cacheFile = $this->cacheDir . '/' . $key . '.cache';
        
        if (@file_exists($cacheFile)) {
            return @unlink($cacheFile);
        }
        
        return true;
    }
    
    /**
     * 清除所有缓存
     * @return bool 是否成功
     */
    public function clear() {
        $files = @glob($this->cacheDir . '/*.cache');
        if (is_array($files)) {
            foreach ($files as $file) {
                @unlink($file);
            }
        }
        return true;
    }
}