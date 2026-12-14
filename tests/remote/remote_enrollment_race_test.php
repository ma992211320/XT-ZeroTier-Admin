<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteDeviceEnrollment.php';
use App\Helpers\RemoteDeviceEnrollment;
use App\Helpers\RemoteEnrollmentChallenge;

$file = tempnam(sys_get_temp_dir(), 'xt-bind-race-');
try {
    $db = new PDO('sqlite:'.$file);
    $db->exec('CREATE TABLE remote_enrollment_challenges(nonce TEXT PRIMARY KEY,user_id INT,device_id TEXT,public_key TEXT,expires_at INT,consumed_at INT);
        CREATE TABLE remote_account_devices(device_id TEXT PRIMARY KEY,user_id INT,public_key TEXT,name TEXT,created_at INT,updated_at INT)');
    $pair = sodium_crypto_sign_keypair();
    $key = base64_encode(sodium_crypto_sign_publickey($pair));
    $now = time();
    foreach ([7, 8] as $user) {
        $challenge = (new RemoteEnrollmentChallenge($db))->issue($user,'123456789',$key,$now);
        $proofs[$user] = [$challenge['nonce'],base64_encode(sodium_crypto_sign_detached($challenge['message'],sodium_crypto_sign_secretkey($pair)))];
    }
    unset($db);
    foreach ($proofs as $user => [$nonce,$signature]) {
        [$parent,$child] = stream_socket_pair(STREAM_PF_UNIX,STREAM_SOCK_STREAM,0);
        $pid = pcntl_fork();
        if ($pid < 0) { throw new RuntimeException('fork failed'); }
        if ($pid === 0) {
            fclose($parent);
            $connection = new PDO('sqlite:'.$file);
            $connection->exec('PRAGMA busy_timeout=3000');
            stream_set_timeout($child,5);
            if (fwrite($child,'R') !== 1) { exit(2); }
            if (fread($child,1) !== 'G') { exit(2); }
            try {
                (new RemoteDeviceEnrollment($connection))->enroll($user,$nonce,$signature,$key,'Office',$now);
                exit(0);
            } catch (RuntimeException $e) { exit(1); }
        }
        fclose($child);
        stream_set_timeout($parent,5);
        $workers[$user] = [$pid,$parent];
    }
    foreach ($workers as [$pid,$gate]) {
        if (fread($gate,1) !== 'R') { throw new RuntimeException('worker did not reach barrier'); }
    }
    foreach ($workers as [$pid,$gate]) {
        if (fwrite($gate,'G') !== 1) { throw new RuntimeException('worker gate closed'); }
    }
    $winners = [];
    foreach ($workers as $user => [$pid,$gate]) {
        pcntl_waitpid($pid,$status);
        fclose($gate);
        if (!pcntl_wifexited($status) || pcntl_wexitstatus($status)>1) { throw new RuntimeException('worker crashed'); }
        if (pcntl_wexitstatus($status)===0) { $winners[]=$user; }
    }
    $db = new PDO('sqlite:'.$file);
    foreach (['SELECT user_id FROM remote_account_devices','SELECT user_id FROM remote_enrollment_challenges WHERE consumed_at IS NOT NULL'] as $query) {
        $ids = array_map('intval',$db->query($query)->fetchAll(PDO::FETCH_COLUMN));
        if (count($winners)!==1 || $ids!==$winners) { throw new RuntimeException('ownership and consumed proofs disagree'); }
    }
    echo "PASS: concurrent claims commit exactly one owner and its proof\n";
} finally { unlink($file); }
