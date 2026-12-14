<?php
namespace App\Services;

use App\Helpers\DesktopApiException as CloudFault;

trait MirrorUploadQuota {
    private static function createMirrorQuotaTable($db) {
        $db->execute("CREATE TABLE IF NOT EXISTS pm_cloud_mirror_quota (
            license_id INT NOT NULL PRIMARY KEY,
            last_file_id BIGINT NOT NULL,
            byte_ceiling BIGINT NOT NULL
        ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4");
    }

    // The caller holds the same license row lock as all file reservations.
    // Count every allocated row, including deleted files. This is a conservative
    // upper bound even if an old object changes state. At the limit, fall back
    // to the normal authoritative live-byte accounting so deletions free space.
    private function checkMirrorReservation(array $license, $size) {
        $access = $this->access($license);
        if (!$access['upload']) {
            throw new CloudFault('CLOUD_READONLY', $access['notice'] ?: '这台储存端还没开通云端服务', 403);
        }
        $lid = (int) $license['id'];
        $last = $this->db->fetchOne('SELECT last_file_id, byte_ceiling FROM pm_cloud_mirror_quota WHERE license_id=?', [$lid]);
        $after = (int) ($last['last_file_id'] ?? 0);
        $upper = (int) ($last['byte_ceiling'] ?? 0);
        $tail = $this->db->fetchOne('SELECT MAX(id) AS hi, SUM(size) AS bytes_added FROM pm_cloud_files WHERE id>? AND license_id=?', [$after, $lid]);
        if ($tail['hi'] !== null) {
            $upper += (int) $tail['bytes_added'];
            $this->db->execute('REPLACE INTO pm_cloud_mirror_quota (license_id,last_file_id,byte_ceiling) VALUES (?,?,?)', [$lid, (int) $tail['hi'], $upper]);
        }
        if ($upper + $size > (int) $access['quota']) {
            $this->checkQuota($license, $size);
        }
    }
}
