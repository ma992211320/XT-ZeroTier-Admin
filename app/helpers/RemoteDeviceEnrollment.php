<?php
namespace App\Helpers;
require_once __DIR__.'/RemoteEnrollmentChallenge.php';

final class RemoteEnrollmentDenied extends \RuntimeException {}
final class RemoteDeviceNotOwned extends \RuntimeException {}

/** Internal enrollment operation; deliberately not a public HTTP endpoint. */
final class RemoteDeviceEnrollment
{
    private \PDO $db;
    public function __construct(\PDO $db) { $this->db=$db; }

    public function enroll(int $userId, string $nonce, string $signature, string $trustedKey, string $name, int $now): array
    {
        $name=trim($name);
        if ($name==='' || strlen($name)>160 || preg_match('/[\x00-\x1f\x7f]/',$name)) {
            throw new \InvalidArgumentException('Invalid device name');
        }
        $this->db->beginTransaction();
        try {
            $identity=(new RemoteEnrollmentChallenge($this->db))->consume($userId,$nonce,$signature,$trustedKey,$now);
            if ($identity===null) { throw new RemoteEnrollmentDenied('Device proof rejected'); }
            $q=$this->db->prepare('SELECT user_id,public_key FROM remote_account_devices WHERE device_id=?');
            $q->execute([$identity['device_id']]);$existing=$q->fetch(\PDO::FETCH_ASSOC);
            if ($existing) {
                if ((int)$existing['user_id']!==$userId) {
                    throw new RemoteEnrollmentDenied('Device already bound or identity changed');
                }
                if (!hash_equals($existing['public_key'],$identity['public_key'])) {
                    // The consumed proof verifies the current registry key; preserve ownership
                    // and replace only the identity observed in this transaction.
                    $q=$this->db->prepare('UPDATE remote_account_devices SET public_key=?,name=?,updated_at=? WHERE device_id=? AND user_id=? AND public_key=?');
                    $q->execute([$identity['public_key'],$name,$now,$identity['device_id'],$userId,$existing['public_key']]);
                    if ($q->rowCount()!==1) { throw new RemoteEnrollmentDenied('Device identity changed during reenrollment'); }
                } else {
                    $q=$this->db->prepare('UPDATE remote_account_devices SET name=?,updated_at=? WHERE device_id=? AND user_id=?');
                    $q->execute([$name,$now,$identity['device_id'],$userId]);
                }
            } else {
                // Unique device_id makes concurrent cross-account binding fail closed.
                $q=$this->db->prepare('INSERT INTO remote_account_devices(device_id,user_id,public_key,name,created_at,updated_at) VALUES(?,?,?,?,?,?)');
                $q->execute([$identity['device_id'],$userId,$identity['public_key'],$name,$now,$now]);
            }
            $this->db->commit();
            return ['device_id'=>$identity['device_id'],'name'=>$name];
        } catch (\Throwable $e) {
            if ($this->db->inTransaction()) { $this->db->rollBack(); }
            throw $e;
        }
    }

    public function devices(int $userId): array
    {
        if ($userId<1) { throw new \InvalidArgumentException('Authenticated account required'); }
        $q=$this->db->prepare('SELECT device_id,name,remark,public_key,created_at,updated_at FROM remote_account_devices WHERE user_id=? ORDER BY COALESCE(NULLIF(remark,\'\'),name),device_id');
        $q->execute([$userId]);
        $items=$q->fetchAll(\PDO::FETCH_ASSOC);
        foreach ($items as &$item) { $item['remark']=(string)($item['remark']??''); }
        unset($item);
        return $items;
    }

    /** Account-set remark; an empty remark clears it. Enrollment never rewrites this column. */
    public function rename(int $userId, string $deviceId, string $remark, int $now): array
    {
        if ($userId<1) { throw new \InvalidArgumentException('Authenticated account required'); }
        if (!preg_match('/^[0-9]{6,16}$/D',$deviceId)) { throw new \InvalidArgumentException('Invalid device ID'); }
        $remark=trim($remark);
        if (strlen($remark)>160 || preg_match('/[\x00-\x1f\x7f]/',$remark)) {
            throw new \InvalidArgumentException('Invalid device remark');
        }
        // Ownership is read explicitly: an unchanged value reports zero affected rows on MySQL.
        $q=$this->db->prepare('SELECT user_id FROM remote_account_devices WHERE device_id=?');
        $q->execute([$deviceId]);$owner=$q->fetchColumn();
        if ($owner===false || (int)$owner!==$userId) { throw new RemoteDeviceNotOwned('Device is not bound to this account'); }
        $q=$this->db->prepare('UPDATE remote_account_devices SET remark=?,updated_at=? WHERE device_id=? AND user_id=?');
        $q->execute([$remark===''?null:$remark,$now,$deviceId,$userId]);
        return ['device_id'=>$deviceId,'remark'=>$remark];
    }
}
