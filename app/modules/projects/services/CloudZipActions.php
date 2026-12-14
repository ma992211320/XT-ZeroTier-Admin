<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

/**
 * 网页端「云端文件」的末端文件夹打包下载（只有里面没有子文件夹的文件夹能打）。文件只在 COS 上，服务器没有副本：从 COS 内网取出来、拼成一个 zip 放进暂存目录，
 * 再由 nginx 的 /_pmcloud_zip/ 发给浏览器。不让 PHP 边取边发：FPM 的请求上限是 100 秒，慢速浏览器会把 PHP 进程拖到超时；
 * nginx 发静态文件不占 PHP 进程，还支持断点续传。图片、PDF 本来就压缩过，zip 里一律原样存放。
 */
trait CloudZipActions {
    const ZIP_MAX_FILES = 3000;         // 一个包最多装这么多文件
    const ZIP_MAX_BYTES = 1073741824;   // 压缩前合计最多 1 GiB（服务器从 COS 内网取实测约 60 MB/s，加上校验、写盘远在 100 秒以内）
    const ZIP_DIR_MAX = 4294967296;     // 暂存目录里所有包合计的上限
    const ZIP_TTL = 900;                // 包留 15 分钟；下载开始后文件被清理也不影响那次下载（Linux 上已打开的文件删了内容还在）
    const ZIP_TIME_LIMIT = 80;          // 给 FPM 的 100 秒上限留 20 秒余量
    const ZIP_BATCH_FILES = 16;         // 一批取几个文件
    const ZIP_BATCH_BYTES = 16777216;   // 一批合计最多 16 MiB：一批的内容到 close() 为止都在内存里
    const ZIP_BIG_FILE = 4194304;       // 比这大的文件先落盘再进包，不占内存；各占一批
    const ZIP_NGINX_PREFIX = '/_pmcloud_zip/';

    /** zip 暂存目录：数据盘、站点目录之外；nginx 的 /_pmcloud_zip/ 指向这里。 */
    private static $zipDir = '/data/xt-runtime/pmcloud-zip';

    public static function zipDir() { return self::$zipDir; }

    /**
     * 把文件夹打成一个 zip，返回 ['token' => 领取用的令牌, 'folder' => 文件夹名, 'size' => 包的字节数, 'count' => 文件数]。
     * $kind=project 是项目共享的子目录（$q：share_id、project_id、category、rel_dir），
     * $kind=scan 是扫描共享的文件夹（$q：share_id、path、snapshot；首次同步中的草稿也能打，里面是已同步到的文件）。
     * 文件夹里还有子文件夹的不能打（ZIP_NOT_LEAF）。解压出来是一个以这个文件夹命名的目录。
     */
    public function webFolderZip(array $ctx, $kind, array $q) {
        $started = microtime(true);
        $list = $this->zipFiles($ctx, $kind, $q);
        $files = $list['files'];
        $bytes = array_sum(array_column($files, 'size'));
        if (count($files) > self::ZIP_MAX_FILES) {
            throw new CloudFault('ZIP_TOO_LARGE', '这个文件夹里的文件超过 ' . self::ZIP_MAX_FILES . ' 个，网页端一次最多打包这么多', 413);
        }
        if ($bytes > self::ZIP_MAX_BYTES) {
            throw new CloudFault('ZIP_TOO_LARGE', '这个文件夹有 ' . self::human($bytes) . '，一次最多打包 1 GB', 413);
        }
        $dir = self::$zipDir;
        if (!is_dir($dir) && !@mkdir($dir, 0700, true)) { throw new CloudFault('CLOUD_ERROR', '打包目录不可用', 503); }
        // 包拼完之前，大文件各有一份落盘的副本，所以按两倍算占用
        if ($this->zipSweep() + 2 * $bytes > self::ZIP_DIR_MAX) { throw new CloudFault('ZIP_BUSY', '正在打包的人太多，请过几分钟再试', 503); }

        $token = bin2hex(random_bytes(16));
        $work = $dir . '/' . $token . '.part';
        $final = $dir . '/' . $token . '.zip';
        $done = 0;
        $zip = new \ZipArchive();
        try {
            foreach (self::zipBatches($files) as $batch) {
                if (microtime(true) - $started > self::ZIP_TIME_LIMIT) { throw new CloudFault('ZIP_TIMEOUT', '打包用的时间太长，请换个较小的文件夹再试', 504); }
                // 每批开一次、写完就关：addFromString 的内容到 close() 为止都在内存里，关一次才落盘
                if (!$zip->open($work, $done ? 0 : (\ZipArchive::CREATE | \ZipArchive::OVERWRITE))) { throw new CloudFault('CLOUD_ERROR', '写压缩包失败', 502); }
                $jobs = [];
                $spilled = [];
                foreach ($batch as $i) {
                    $big = $files[$i]['size'] > self::ZIP_BIG_FILE;
                    $jobs[$i] = ['key' => $files[$i]['key'], 'size' => $files[$i]['size'], 'sha256' => $files[$i]['sha256'], 'file' => $big ? $dir . '/' . $token . '-' . $i . '.part' : null];
                }
                $got = $this->cos()->fetch($jobs);
                foreach ($batch as $i) {
                    $name = $list['folder'] . '/' . $files[$i]['name'];
                    $added = empty($jobs[$i]['file']) ? $zip->addFromString($name, $got[$i]['data']) : $zip->addFile($jobs[$i]['file'], $name);
                    if (!empty($jobs[$i]['file'])) { $spilled[] = $jobs[$i]['file']; }
                    if (!$added || !$zip->setCompressionName($name, \ZipArchive::CM_STORE)) { throw new CloudFault('CLOUD_ERROR', '写压缩包失败', 502); }
                    if ($files[$i]['mtime'] > 0) { @$zip->setMtimeName($name, $files[$i]['mtime']); }
                }
                unset($got);
                if (!$zip->close()) { throw new CloudFault('CLOUD_ERROR', '写压缩包失败', 502); }   // 落盘的大文件到这时才读进包
                foreach ($spilled as $p) { @unlink($p); }
                $done += count($batch);
            }
        } catch (\Throwable $e) {
            unset($zip);   // 没关的包直接丢弃
            foreach (glob($dir . '/' . $token . '*') ?: [] as $p) { @unlink($p); }
            if ($e instanceof CloudFault) { throw $e; }
            throw new CloudFault('CLOUD_ERROR', '读取云端文件失败，打包没有完成：' . $e->getMessage(), 502);
        }
        if (!@rename($work, $final)) {
            @unlink($work);
            throw new CloudFault('CLOUD_ERROR', '写压缩包失败', 502);
        }
        return ['token' => $token, 'folder' => $list['folder'], 'size' => (int) filesize($final), 'count' => count($files)];
    }

    /** 领取打好的包之前再核一次：这台储存端、这个共享现在还有下载权限，包也还在。返回包的路径。 */
    public function zipDownloadPath(array $ctx, $shareId, $token) {
        $this->requireDownloadCtx($ctx);
        if (!self::can($ctx, (string) $shareId, 'download')) { throw new CloudFault('FORBIDDEN', '没有这个共享的下载权限', 403); }
        $path = self::$zipDir . '/' . $token . '.zip';
        if (!preg_match('/^[0-9a-f]{32}$/', (string) $token) || !is_file($path)) { throw new CloudFault('NOT_FOUND', '这个压缩包已经过期，请重新打包', 409); }
        return $path;
    }

    /**
     * 末端文件夹（里面没有子文件夹）直下的文件，装进包时放在以文件夹命名的目录下；mtime 是源文件的修改时间（扫描共享）或云端就绪时间（项目共享）。
     * 只有末端文件夹能打包：上面的层级动辄几万个文件，要打就点进最里层。
     */
    private function zipFiles(array $ctx, $kind, array $q) {
        $lid = (int) $ctx['license']['id'];
        $this->requireDownloadCtx($ctx);
        $notLeaf = new CloudFault('ZIP_NOT_LEAF', '这个文件夹里还有子文件夹，只有里面没有子文件夹的末端文件夹才能打包下载，请再点进一层', 409);
        if ((string) $kind === 'scan') {
            $sid = (string) ($q['share_id'] ?? '');
            if (!self::can($ctx, $sid, 'download')) { throw new CloudFault('FORBIDDEN', '缺少扫描共享下载权限', 403); }
            $r = $this->scanState($lid, $sid);
            $rev = $this->scanRevision($r, true);
            // 带着页面上看到的版本号来：期间换了版本就让页面刷新后再点
            if ($rev === '' || (string) ($q['snapshot'] ?? '') !== $rev) { throw new CloudFault('SCAN_CHANGED', '目录已更新，请刷新后再打包', 409); }
            $folder = self::scanPath($q['path'] ?? '', true);
            if ($folder === '') { throw new CloudFault('INVALID_INPUT', '请进入文件夹后再打包', 400); }
            $ph = self::scanHash($folder);
            if (!$this->db->fetchOne('SELECT path FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND path_hash=? AND is_dir=1', [$lid, $sid, $rev, $ph])) {
                throw new CloudFault('NOT_FOUND', '目录已移除', 409);
            }
            if ($this->db->fetchOne('SELECT path FROM pm_scan_entries WHERE license_id=? AND share_id=? AND snapshot=? AND parent_hash=? AND is_dir=1 LIMIT 1', [$lid, $sid, $rev, $ph])) { throw $notLeaf; }
            // 多取一个：超过上限的到不了打包那一步，整个清单不用读进内存
            $rows = $this->db->fetchAll("SELECT e.name,e.mtime,f.size,f.sha256,f.object_key FROM pm_scan_entries e JOIN pm_cloud_files f ON f.id=e.file_id AND f.license_id=e.license_id AND f.share_id=e.share_id AND f.state='ready'
                WHERE e.license_id=? AND e.share_id=? AND e.snapshot=? AND e.parent_hash=? AND e.is_dir=0 ORDER BY e.name,e.path_hash LIMIT " . (self::ZIP_MAX_FILES + 1), [$lid, $sid, $rev, $ph]) ?: [];
            $files = array_map(fn($e) => ['name' => (string) $e['name'], 'key' => (string) $e['object_key'], 'size' => (int) $e['size'], 'sha256' => (string) $e['sha256'], 'mtime' => (int) $e['mtime']], $rows);
        } elseif ((string) $kind === 'project') {
            $shareId = trim((string) ($q['share_id'] ?? ''));
            if (!self::can($ctx, $shareId, 'download')) { throw new CloudFault('FORBIDDEN', '没有这个共享的下载权限', 403); }
            $p = $this->projectRow($lid, $shareId, trim((string) ($q['project_id'] ?? '')));
            $category=$this->projectBrowserCategory($ctx,$shareId,$q);
            $folder = self::cleanRel($q['rel_dir'] ?? '');
            if ($folder === '') { throw new CloudFault('INVALID_INPUT', '请进入子目录后再打包', 400); }
            // 项目共享的子目录是隐含的（下面有文件才算有）：有文件在更深的目录里，就说明这里有子目录
            $args = [$lid,$shareId,$p['project_id'],$category];
            if ($this->db->fetchOne("SELECT 1 FROM pm_cloud_files WHERE license_id=? AND share_id=? AND project_id=? AND category=? AND role IN ('mirror','staged') AND state='ready' AND rel_dir LIKE ? ESCAPE '!' LIMIT 1", [...$args, self::likePrefix($folder)])) { throw $notLeaf; }
            $rows = $this->db->fetchAll("SELECT name,size,sha256,object_key,ready_at FROM pm_cloud_files
                WHERE license_id=? AND share_id=? AND project_id=? AND category=? AND role IN ('mirror','staged') AND state='ready' AND rel_dir=? ORDER BY name,id LIMIT " . (self::ZIP_MAX_FILES + 1), [...$args, $folder]) ?: [];
            $files = array_map(fn($f) => [
                'name' => (string) $f['name'], 'key' => (string) $f['object_key'], 'size' => (int) $f['size'], 'sha256' => (string) $f['sha256'],
                'mtime' => $f['ready_at'] ? (int) strtotime((string) $f['ready_at']) : 0,
            ], $rows);
        } else {
            throw new CloudFault('INVALID_INPUT', '未知的共享类型', 400);
        }
        if (!$files) { throw new CloudFault('NOT_FOUND', '这个文件夹在云端还没有文件', 409); }
        $folder = str_replace('\\', '/', $folder);   // zip 里的路径一律用「/」
        $cut = strrpos($folder, '/');
        return ['folder' => $cut === false ? $folder : substr($folder, $cut + 1), 'files' => $files];
    }

    /** SQL LIKE 的前缀：转义通配符后接「/任意」。 */
    private static function likePrefix($s) {
        return str_replace(['!', '%', '_'], ['!!', '!%', '!_'], (string) $s) . '/%';
    }

    /** 分批：一批最多 ZIP_BATCH_FILES 个、合计不超过 ZIP_BATCH_BYTES；要先落盘的大文件各占一批。 */
    private static function zipBatches(array $files) {
        $batches = [];
        $cur = [];
        $bytes = 0;
        foreach ($files as $i => $f) {
            $big = $f['size'] > self::ZIP_BIG_FILE;
            if ($cur && ($big || count($cur) >= self::ZIP_BATCH_FILES || $bytes + $f['size'] > self::ZIP_BATCH_BYTES)) { $batches[] = $cur; $cur = []; $bytes = 0; }
            $cur[] = $i;
            $bytes += $f['size'];
            if ($big) { $batches[] = $cur; $cur = []; $bytes = 0; }
        }
        if ($cur) { $batches[] = $cur; }
        return $batches;
    }

    /** 清掉过期的包和没拼完的半成品，返回目录现在占的字节数。 */
    private function zipSweep() {
        $bytes = 0;
        foreach (scandir(self::$zipDir) ?: [] as $f) {
            $p = self::$zipDir . '/' . $f;
            if ($f[0] === '.' || !is_file($p)) { continue; }
            clearstatcache(true, $p);
            if (filemtime($p) < time() - self::ZIP_TTL) { @unlink($p); } else { $bytes += (int) filesize($p); }
        }
        return $bytes;
    }
}
