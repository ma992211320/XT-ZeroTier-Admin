<?php
use App\Helpers\DesktopApiException;
use App\Services\BoxRelayDirectory;

require_once APP_DIR . '/modules/network/services/BoxRelayDirectory.php';
require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/modules/remote/helpers/RemoteRequestLimit.php';

final class BoxRelayDirectoryController
{
    public function challenge() { $this->handle('challenge'); }
    public function exchange() { $this->handle('exchange'); }

    /** One short lookup per stream lease. Forwarding happens in the relay process. */
    public function streamAuthorize(): void
    {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        http_response_code(503);
        $slot = null;
        try {
            $policy = BoxRelayDirectory::serverRelayPolicy();
            if ($policy === false) {
                throw new DesktopApiException('UNAVAILABLE', '', 503);
            }
            if (!in_array($_SERVER['REMOTE_ADDR'] ?? '', ['127.0.0.1','::1'], true)) {
                throw new DesktopApiException('DENIED', '', 403);
            }
            // Accept credentials only in the HTTP header. No request body is needed.
            if (($_SERVER['QUERY_STRING'] ?? '') !== '' || !in_array((string)($_SERVER['CONTENT_LENGTH'] ?? ''), ['', '0'], true) ||
                file_get_contents('php://input', false, null, 0, 1) !== '') {
                throw new DesktopApiException('INVALID_INPUT', '', 400);
            }
            if (!preg_match('/^Bearer ([a-f0-9]{64})$/iD', $_SERVER['HTTP_AUTHORIZATION'] ?? '', $matches)) {
                throw new DesktopApiException('DENIED', '', 401);
            }
            if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR.'/logs/box-relay-rate', 'stream-authorize', 600, 60, time())) {
                header('Retry-After: 5');
                throw new DesktopApiException('RATE_LIMIT', '', 429);
            }
            $db = Connection::getInstance();
            $device = BoxRelayDirectory::authenticate($db, $matches[1]);
            if (!BoxRelayDirectory::serverRelayAllows($policy, $device['network_id'], $device['node_id'])) {
                throw new DesktopApiException('DENIED', '', 403);
            }
            $claims = ['network_id'=>$device['network_id'], 'node_id'=>$device['node_id'], 'expires_at'=>(int)$device['expires_at']];
            if (array_key_exists('HTTP_X_XT_RELAY_TARGET',$_SERVER)) {
                // At most two PHP workers can be waiting for fresh controller data.
                for ($i=0; $i<2; ++$i) {
                    $file = @fopen(ROOT_DIR.'/logs/box-relay-rate/dynamic-slot-'.$i, 'c');
                    if (!$file) { throw new DesktopApiException('UNAVAILABLE','',503); }
                    if (flock($file, LOCK_EX|LOCK_NB)) { $slot=$file; break; }
                    fclose($file);
                }
                if ($slot === null) {
                    header('Retry-After: 1');
                    throw new DesktopApiException('RATE_LIMIT','',429);
                }
                $target = BoxRelayDirectory::authorizeStreamTarget($db,$device,$_SERVER['HTTP_X_XT_RELAY_TARGET']);
                $claims = array_replace($claims,$target);
            }
            $result = json_encode($claims, JSON_THROW_ON_ERROR);
            http_response_code(200);
            echo $result;
        } catch (DesktopApiException $e) {
            http_response_code($e->httpStatus);
            echo json_encode(['code'=>$e->errorCode]);
        } catch (Throwable $e) {
            http_response_code(503);
            echo '{"code":"UNAVAILABLE"}';
        } finally {
            if (is_resource($slot)) { fclose($slot); }
        }
    }

    private function handle(string $method): void
    {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        try {
            // Fixed number of buckets bounds disk use even with many source IPs.
            $bucket = substr(hash('sha256', $_SERVER['REMOTE_ADDR'] ?? ''), 0, 2);
            if (!\App\Helpers\RemoteRequestLimit::allow(ROOT_DIR.'/logs/box-relay-rate', $bucket, 300, 60, time())) {
                header('Retry-After: 60');
                throw new DesktopApiException('RATE_LIMIT', '设备请求过于频繁', 429);
            }
            $raw=file_get_contents('php://input', false, null, 0, 2049);
            if (!$raw || strlen($raw)>2048) { throw new DesktopApiException('INVALID_INPUT','设备请求过大或为空'); }
            $data=json_decode($raw, true, 4);
            if (!is_array($data)) { throw new DesktopApiException('INVALID_INPUT','设备请求无效'); }
            $result=BoxRelayDirectory::$method(Connection::getInstance(),$data);
            echo json_encode(['ok'=>true,'data'=>$result],JSON_THROW_ON_ERROR);
        } catch (DesktopApiException $e) {
            http_response_code($e->httpStatus);
            echo json_encode(['ok'=>false,'code'=>$e->errorCode,'message'=>$e->getMessage()]);
        } catch (Throwable $e) {
            http_response_code(503);
            echo json_encode(['ok'=>false,'code'=>'UNAVAILABLE','message'=>'暂时无法验证设备']);
        }
    }
}
