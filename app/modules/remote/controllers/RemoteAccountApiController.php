<?php
require_once DB_DIR.'/Connection.php';
require_once APP_DIR . '/common/helpers/DesktopToken.php';
require_once APP_DIR . '/modules/remote/helpers/RemoteAccountRollout.php';
require_once APP_DIR . '/modules/remote/helpers/RemoteRequestLimit.php';
require_once APP_DIR . '/modules/remote/services/RemoteAccountDeviceService.php';

/** Not routed until engine signing, deployment and rate limits are validated. */
final class RemoteAccountApiController
{
    public function devices() { $this->run('devices'); }
    public function challenge() { $this->run('challenge'); }
    public function enroll() { $this->run('enroll'); }
    public function rename() { $this->run('rename'); }

    private function run(string $operation): void
    {
        header('Content-Type: application/json; charset=utf-8');
        header('Cache-Control: no-store');
        try {
            // Explicit deployment switch; absent by default.
            if (!App\Helpers\RemoteAccountRollout::enabled()) {
                throw new App\Helpers\DesktopApiException('REMOTE_UNAVAILABLE','远程账号功能尚未开放',503);
            }
            $expected=$operation==='devices'?'GET':'POST';
            if (($_SERVER['REQUEST_METHOD']??'')!==$expected) {
                throw new App\Helpers\DesktopApiException('METHOD_NOT_ALLOWED','请求方式无效',405);
            }
            $limitDir=ROOT_DIR.'/logs/remote-account-rate';
            // Use the transport address, not an untrusted forwarded header.
            if (!App\Helpers\RemoteRequestLimit::allow($limitDir,'ip:'.($_SERVER['REMOTE_ADDR']??'unknown'),600,60,time())) {
                throw new App\Helpers\DesktopApiException('RATE_LIMIT','请求过于频繁，请稍后重试',429);
            }
            $db=Connection::getInstance();
            $token=App\Helpers\DesktopToken::requireValid($db);
            $userId=(int)$token['user_id'];
            if (!$db->fetchOne('SELECT id FROM users WHERE id=?',[$userId])) {
                throw new App\Helpers\DesktopApiException('TOKEN_INVALID','请重新登录 XT盒子',401);
            }
            if (!App\Helpers\RemoteAccountRollout::allows($userId)) {
                throw new App\Helpers\DesktopApiException('REMOTE_PILOT_ONLY','此账号尚未开通远程协助测试',403);
            }
            if (!App\Helpers\RemoteRequestLimit::allow($limitDir,'account:'.$userId.':'.$operation,$operation==='devices'?120:20,60,time())) {
                throw new App\Helpers\DesktopApiException('RATE_LIMIT','请求过于频繁，请稍后重试',429);
            }
            $path=getenv('XT_REMOTE_REGISTRY_PATH');
            if (!is_string($path) || $path==='') { throw new RuntimeException('Registry not configured'); }
            $service=new App\Services\RemoteAccountDeviceService($db->getPdo(),new App\Helpers\RemoteEngineRegistry($path));
            $body=[];
            if ($expected==='POST') {
                $raw=file_get_contents('php://input',false,null,0,4097);
                if ($raw===false || strlen($raw)>4096) { throw new InvalidArgumentException('Request too large'); }
                $body=json_decode($raw,true,16,JSON_THROW_ON_ERROR);
                if (!is_array($body)) { throw new InvalidArgumentException('Invalid JSON'); }
            }
            if ($operation==='devices') { $data=['account_id'=>$userId,'items'=>$service->devices($userId)]; }
            elseif ($operation==='challenge') { $data=$service->challenge($userId,self::field($body,'device_id'),time()); }
            elseif ($operation==='rename') { $data=$service->rename($userId,self::field($body,'device_id'),self::field($body,'remark'),time()); }
            else { $data=$service->enroll($userId,self::field($body,'nonce'),self::field($body,'signature'),self::field($body,'name'),time()); }
            echo json_encode(['ok'=>true,'data'=>$data],JSON_UNESCAPED_UNICODE|JSON_THROW_ON_ERROR);
        } catch (App\Helpers\DesktopApiException $e) {
            $this->fail($e->httpStatus,$e->errorCode,$e->getMessage());
        } catch (App\Helpers\RemoteDeviceNotOwned $e) {
            $this->fail(403,'REMOTE_DEVICE_NOT_OWNED','设备不属于当前账号或尚未绑定');
        } catch (App\Helpers\RemoteEnrollmentDenied $e) {
            $this->fail(403,'REMOTE_ENROLLMENT_DENIED','设备绑定验证未通过，请在目标电脑检查登录账号并重新发起验证');
        } catch (InvalidArgumentException|JsonException $e) {
            $this->fail(400,'INVALID_INPUT','请求参数无效');
        } catch (Throwable $e) {
            // Never expose signatures, keys, SQL, registry paths or exception text.
            $this->fail(503,'REMOTE_UNAVAILABLE','远程协助服务暂时不可用，请稍后重试');
        }
    }
    private static function field(array $body,string $key): string
    {
        if (!isset($body[$key]) || !is_string($body[$key])) { throw new InvalidArgumentException('Missing field'); }
        return $body[$key];
    }
    private function fail(int $status,string $code,string $message): void
    {
        http_response_code($status);
        echo json_encode(['ok'=>false,'code'=>$code,'message'=>$message],JSON_UNESCAPED_UNICODE);
    }
}
