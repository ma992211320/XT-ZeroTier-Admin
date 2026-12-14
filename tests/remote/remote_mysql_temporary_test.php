<?php
// Explicit opt-in: use connection-local temporary tables, never persistent DDL.
if (PHP_SAPI !== 'cli' || ($argv[1] ?? '') !== '--temporary-tables') { exit(2); }
require_once dirname(__DIR__, 2).'/db/Connection.php';
require_once dirname(__DIR__, 2).'/app/modules/remote/helpers/RemoteDeviceEnrollment.php';

use App\Helpers\RemoteDeviceEnrollment;
use App\Helpers\RemoteEnrollmentChallenge;

$db = Connection::getInstance()->getPdo();
$sql = file_get_contents(dirname(__DIR__, 2).'/db/migrations/20261103_remote_enrollment.sql');
$sql = preg_replace('/^--[^\n]*\n/m', '', $sql);
$statements = array_values(array_filter(array_map('trim', explode(';', $sql))));
$tables = ['remote_enrollment_challenges','remote_account_devices'];
if (count($statements) !== count($tables)) { throw new RuntimeException('Unexpected migration'); }
foreach ($tables as $i => $table) {
    $prefix = 'CREATE TABLE IF NOT EXISTS '.$table.' (';
    if (strpos($statements[$i], $prefix) !== 0) { throw new RuntimeException('Unexpected table'); }
    $db->exec('CREATE TEMPORARY TABLE '.$table.' ('.substr($statements[$i], strlen($prefix)));
}
// The remark migration alters the connection-local temporary table, not the real one.
$remark = file_get_contents(dirname(__DIR__, 2).'/db/migrations/20261107_remote_device_remark.sql');
$remark = trim(preg_replace('/^--[^\n]*\n/m', '', $remark));
if (strpos($remark, 'ALTER TABLE remote_account_devices ADD COLUMN remark ') !== 0) { throw new RuntimeException('Unexpected remark migration'); }
$db->exec(rtrim($remark, ";\n"));
$pair = sodium_crypto_sign_keypair();
$key = base64_encode(sodium_crypto_sign_publickey($pair));
$now = time();
$service = new RemoteDeviceEnrollment($db);
foreach ([7,8] as $user) {
    $challenge = (new RemoteEnrollmentChallenge($db))->issue($user,'123456789',$key,$now);
    $signature = base64_encode(sodium_crypto_sign_detached($challenge['message'],sodium_crypto_sign_secretkey($pair)));
    try {
        $service->enroll($user,$challenge['nonce'],$signature,$key,'Test PC',$now);
        if ($user !== 7) { throw new LogicException('Second owner accepted'); }
    } catch (RuntimeException $e) {
        if ($user !== 8 || $e->getMessage() !== 'Device already bound or identity changed') { throw $e; }
    }
}
if (count($service->devices(7)) !== 1 || $service->devices(8) !== [] ||
    (int)$db->query('SELECT COUNT(*) FROM remote_enrollment_challenges WHERE consumed_at IS NOT NULL')->fetchColumn() !== 1) {
    throw new RuntimeException('Incorrect ownership or rollback');
}
$nextPair = sodium_crypto_sign_keypair();
$nextKey = base64_encode(sodium_crypto_sign_publickey($nextPair));
$renew = (new RemoteEnrollmentChallenge($db))->issue(7,'123456789',$nextKey,$now);
$signature = base64_encode(sodium_crypto_sign_detached($renew['message'],sodium_crypto_sign_secretkey($nextPair)));
$service->enroll(7,$renew['nonce'],$signature,$nextKey,'Upgraded PC',$now);
$device = $service->devices(7)[0];
if ($device['public_key'] !== $nextKey || $device['name'] !== 'Upgraded PC' || count($service->devices(7)) !== 1) {
    throw new RuntimeException('Same-account key rotation failed on MySQL');
}
// Unchanged remark values report zero affected rows on MySQL; ownership must still be verified explicitly.
$service->rename(7,'123456789','会议室',$now);
$service->rename(7,'123456789','会议室',$now);
if ($service->devices(7)[0]['remark'] !== '会议室') { throw new RuntimeException('MySQL remark not stored'); }
try { $service->rename(8,'123456789','会议室',$now); throw new LogicException('Foreign remark accepted on MySQL'); }
catch (App\Helpers\RemoteDeviceNotOwned $e) {}
$service->rename(7,'123456789','',$now);
if ($db->query("SELECT remark FROM remote_account_devices WHERE device_id='123456789'")->fetchColumn() !== null) { throw new RuntimeException('Cleared remark is not NULL on MySQL'); }
echo "PASS MySQL temporary schema, enrollment, owner isolation, rollback, verified key rotation and remarks\n";
