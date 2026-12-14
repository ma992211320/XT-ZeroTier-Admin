<?php
namespace App\Helpers;
require_once __DIR__ . '/RemoteDeviceProof.php';

/** Storage adapter for the enrollment API. The caller authenticates the XT
 * account and supplies the key read from the trusted rendezvous registry.
 * No key supplied by the enrolling client is accepted here.
 */
final class RemoteEnrollmentChallenge
{
    private \PDO $db;
    public function __construct(\PDO $db) { $this->db = $db; }

    public function issue(int $userId, string $deviceId, string $registeredKey, int $now): array
    {
        $key = base64_decode($registeredKey, true);
        if ($key === false || strlen($key) !== 32) { throw new \InvalidArgumentException('Unverified engine identity'); }
        $nonce = bin2hex(random_bytes(32));
        // Existing clients reject remaining lifetimes above 120 seconds using local time.
        // A signed 90-second lifetime leaves 30 seconds of slow-clock headroom.
        $expires = $now + 90;
        $message = RemoteDeviceProof::message($userId, $deviceId, $nonce, $expires);
        // Expiry is indexed. Remove only challenges that consume() already rejects.
        $purge = $this->db->prepare('DELETE FROM remote_enrollment_challenges WHERE expires_at <= ?');
        $purge->execute([$now]);
        $q = $this->db->prepare('INSERT INTO remote_enrollment_challenges (nonce,user_id,device_id,public_key,expires_at) VALUES (?,?,?,?,?)');
        $q->execute([$nonce,$userId,$deviceId,$registeredKey,$expires]);
        return ['account_id'=>$userId,'device_id'=>$deviceId,'nonce'=>$nonce,'expires_at'=>$expires,'message'=>$message];
    }

    /** Returns the proven identity once. Ownership insertion must share the
     * caller's transaction so a failed enrollment can roll back consumption.
     */
    public function consume(int $userId, string $nonce, string $signature, string $currentRegisteredKey, int $now): ?array
    {
        if (!$this->db->inTransaction()) { throw new \LogicException('Enrollment requires a transaction'); }
        if (!preg_match('/^[a-f0-9]{64}$/D', $nonce)) { return null; }
        $q = $this->db->prepare('SELECT * FROM remote_enrollment_challenges WHERE nonce=? AND user_id=? AND consumed_at IS NULL');
        $q->execute([$nonce,$userId]);
        $row = $q->fetch(\PDO::FETCH_ASSOC);
        $reason = !$row ? 'request_missing_or_consumed'
            : (!hash_equals($row['public_key'],$currentRegisteredKey) ? 'registry_key_changed'
            : ((int)$row['expires_at'] <= $now || (int)$row['expires_at'] > $now + 120 ? 'request_time_invalid'
            : (!RemoteDeviceProof::verify($userId,$row['device_id'],$nonce,(int)$row['expires_at'],$row['public_key'],$signature,$now) ? 'signature_invalid' : '')));
        if ($reason !== '') {
            error_log('XT_ENROLL_DIAG '.json_encode(['reason'=>$reason,'device_id'=>$row['device_id']??null,'server_time'=>$now,'expires_at'=>$row['expires_at']??null]));
            return null;
        }
        $q = $this->db->prepare('UPDATE remote_enrollment_challenges SET consumed_at=? WHERE nonce=? AND user_id=? AND consumed_at IS NULL AND expires_at>?');
        $q->execute([$now,$nonce,$userId,$now]);
        if ($q->rowCount() !== 1) { return null; }
        return ['device_id'=>$row['device_id'],'public_key'=>$row['public_key']];
    }
}
