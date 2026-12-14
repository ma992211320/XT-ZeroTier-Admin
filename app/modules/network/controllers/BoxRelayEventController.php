<?php
use App\Helpers\DesktopApiException;
use App\Services\BoxRelayDirectory;
use App\Services\BoxRelayEventService;
use App\Services\BoxRelayDiagnosis;

require_once DB_DIR . '/Connection.php';

class BoxRelayEventController
{
    // The four fixed files bound simultaneous expensive handlers on this web host.
    // Keeping the last admission time also bounds rejected-token traffic to 16/s.
    private function acquireSlot(string $directory)
    {
        if (!is_dir($directory) && !@mkdir($directory, 0700) && !is_dir($directory)) {
            throw new RuntimeException('Event admission unavailable');
        }
        // The OS temp directory is shared. Never open files in a symlink or a
        // pre-created directory owned by another local user.
        $stat = lstat($directory);
        $uid = function_exists('posix_geteuid') ? posix_geteuid() : null;
        if ($uid === null) {
            $probe = tmpfile();
            if (!$probe) { throw new RuntimeException('Event admission unavailable'); }
            $uid = fstat($probe)['uid'];
            fclose($probe);
        }
        if (!$stat || ($stat['mode'] & 0170777) !== 0040700 || $stat['uid'] !== $uid) {
            throw new RuntimeException('Event admission unavailable');
        }
        $now = microtime(true);
        for ($i=0; $i<4; ++$i) {
            $file = fopen($directory.'/'.$i.'.lock', 'c+');
            if (!$file) { throw new RuntimeException('Event admission unavailable'); }
            if (flock($file, LOCK_EX | LOCK_NB)) {
                $previous = (float)stream_get_contents($file, 32);
                if ($previous > $now || $now-$previous >= 0.25) {
                    if (!rewind($file) || !ftruncate($file,0) || fwrite($file,(string)$now) === false || !fflush($file)) {
                        fclose($file);
                        throw new RuntimeException('Event admission unavailable');
                    }
                    return $file;
                }
            }
            fclose($file);
        }
        throw new DesktopApiException('EVENT_BUSY', '上报服务繁忙', 429, ['retry_after'=>5]);
    }

    public function report(): void
    {
        require_once APP_DIR . '/modules/network/services/BoxRelayEventService.php';
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        $slot = null;
        try {
            $header = $_SERVER['HTTP_AUTHORIZATION'] ?? '';
            if (!preg_match('/^Bearer ([^\s]{16,2048})$/iD', $header, $matches)) {
                throw new DesktopApiException('DEVICE_UNAUTHORIZED','需要有效的设备凭据',403);
            }
            if ((int)($_SERVER['CONTENT_LENGTH'] ?? 0) > BoxRelayEventService::BODY_BYTES) {
                throw new DesktopApiException('BODY_TOO_LARGE','上报内容过大',413);
            }
            $path = sys_get_temp_dir().'/xtbox-relay-events-'.substr(hash('sha256',APP_DIR),0,16);
            $slot = $this->acquireSlot($path);
            $raw = file_get_contents('php://input', false, null, 0, BoxRelayEventService::BODY_BYTES+1);
            if ($raw === false || strlen($raw)>BoxRelayEventService::BODY_BYTES) {
                throw new DesktopApiException('BODY_TOO_LARGE','上报内容过大',413);
            }
            require_once APP_DIR . '/modules/network/services/BoxRelayDirectory.php';
            $db = Connection::getInstance();
            $device = BoxRelayDirectory::authenticate($db,$matches[1]);
            $result = (new BoxRelayEventService($db->getPdo()))->ingest($device,$raw,time());
            echo json_encode(['ok'=>true,'data'=>$result]);
        } catch (DesktopApiException $e) {
            http_response_code($e->httpStatus);
            if (isset($e->data['retry_after'])) { header('Retry-After: '.(int)$e->data['retry_after']); }
            echo json_encode(['ok'=>false,'code'=>$e->errorCode,'message'=>$e->getMessage(),'data'=>$e->data], JSON_UNESCAPED_UNICODE);
        } catch (Throwable $e) {
            http_response_code(503);
            header('Retry-After: 60');
            echo json_encode(['ok'=>false,'code'=>'RELAY_EVENTS_UNAVAILABLE','message'=>'事件服务暂时不可用'],JSON_UNESCAPED_UNICODE);
        } finally {
            if (is_resource($slot)) { fclose($slot); }
        }
    }

    public function timeline($id): void
    {
        if (($_SESSION['user']['role'] ?? '') !== 'admin') { http_response_code(403); return; }
        require_once APP_DIR . '/modules/network/services/BoxRelayEventService.php';
        $db = Connection::getInstance();
        $network = ctype_digit((string)$id)
            ? $db->fetchOne('SELECT id,network_id,name FROM networks WHERE id=?', [(int)$id]) : false;
        if (!$network) { http_response_code(404); echo '网络不存在'; return; }
        $before = filter_input(INPUT_GET, 'before', FILTER_VALIDATE_INT, ['options'=>['min_range'=>1]]);
        if ($before === false) { http_response_code(400); echo '无效的分页位置'; return; }
        $events = [];
        $analyses = [];
        $daily = [];
        $nextBefore = null;
        $unavailable = false;
        try {
            $service = new BoxRelayEventService($db->getPdo());
            $events = $service->timeline($network['network_id'], (int)$before, time());
            if (count($events) > BoxRelayEventService::PAGE_SIZE) {
                array_pop($events);
                $nextBefore = (int)end($events)['id'];
            }
            $diagnosis = new BoxRelayDiagnosis($db->getPdo());
            $analyses = $diagnosis->recent($network['network_id'], time());
            $daily = $diagnosis->daily($network['network_id'], time());
        } catch (Throwable $e) {
            $unavailable = true;
            http_response_code(503);
        }
        header('Cache-Control: no-store');
        include APP_DIR . '/modules/network/views/admin/relay_events.php';
    }
}
