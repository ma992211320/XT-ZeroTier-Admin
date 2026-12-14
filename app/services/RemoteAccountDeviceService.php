<?php
namespace App\Services;
require_once __DIR__.'/../helpers/RemoteEngineRegistry.php';
require_once __DIR__.'/../helpers/RemoteDeviceEnrollment.php';

use App\Helpers\RemoteEngineRegistry;
use App\Helpers\RemoteEnrollmentChallenge;
use App\Helpers\RemoteDeviceEnrollment;

/** userId must come from DesktopToken, never request JSON. */
final class RemoteAccountDeviceService
{
    private \PDO $db;
    private RemoteEngineRegistry $registry;
    public function __construct(\PDO $db, RemoteEngineRegistry $registry) { $this->db=$db; $this->registry=$registry; }

    public function challenge(int $userId, string $deviceId, int $now): array
    {
        $this->requireAccount($userId);
        $key=$this->registry->publicKey($deviceId);
        return (new RemoteEnrollmentChallenge($this->db))->issue($userId,$deviceId,$key,$now);
    }

    public function enroll(int $userId, string $nonce, string $signature, string $name, int $now): array
    {
        $this->requireAccount($userId);
        if (!preg_match('/^[a-f0-9]{64}$/D',$nonce)) { throw new \InvalidArgumentException('Invalid challenge'); }
        $q=$this->db->prepare('SELECT device_id FROM remote_enrollment_challenges WHERE nonce=? AND user_id=? AND consumed_at IS NULL AND expires_at>?');
        $q->execute([$nonce,$userId,$now]);$id=$q->fetchColumn();
        if ($id===false) { throw new \App\Helpers\RemoteEnrollmentDenied('Challenge unavailable'); }
        // Re-read the authoritative identity at completion; client cannot choose it.
        $key=$this->registry->publicKey($id);
        return (new RemoteDeviceEnrollment($this->db))->enroll($userId,$nonce,$signature,$key,$name,$now);
    }

    public function rename(int $userId, string $deviceId, string $remark, int $now): array
    {
        $this->requireAccount($userId);
        return (new RemoteDeviceEnrollment($this->db))->rename($userId,$deviceId,$remark,$now);
    }

    public function devices(int $userId): array
    {
        $this->requireAccount($userId);
        $items = (new RemoteDeviceEnrollment($this->db))->devices($userId);
        foreach ($items as &$item) {
            try {
                $current = $this->registry->publicKey($item['device_id']);
                $item['identity'] = hash_equals($item['public_key'], $current) ? 'verified' : 'changed';
                if ($item['identity'] === 'verified') {
                    $item['verified_device_key'] = $current;
                }
            } catch (\RuntimeException $e) {
                $item['identity'] = 'unknown';
            }
            unset($item['public_key']);
        }
        unset($item);
        return $items;
    }
    private function requireAccount(int $userId): void
    {
        if ($userId<1) { throw new \InvalidArgumentException('Authenticated XT account required'); }
    }
}
