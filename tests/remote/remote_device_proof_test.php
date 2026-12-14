<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteDeviceProof.php';
use App\Helpers\RemoteDeviceProof;
function verifyCheck($condition, $message) { if (!$condition) { throw new RuntimeException($message); } }
$pair = sodium_crypto_sign_keypair();
$pub = base64_encode(sodium_crypto_sign_publickey($pair));
$nonce = bin2hex(random_bytes(32));
$now = 1800000000; $expires = $now + 90;
$sig = base64_encode(sodium_crypto_sign_detached(RemoteDeviceProof::message(7, '123456789', $nonce, $expires), sodium_crypto_sign_secretkey($pair)));
verifyCheck(RemoteDeviceProof::verify(7,'123456789',$nonce,$expires,$pub,$sig,$now),'valid proof rejected');
foreach ([
 [8,'123456789',$nonce,$expires,$pub,$sig,$now],
 [7,'987654321',$nonce,$expires,$pub,$sig,$now],
 [7,'123456789',bin2hex(random_bytes(32)),$expires,$pub,$sig,$now],
 [7,'123456789',$nonce,$expires,$pub,$sig,$expires],
 [7,'123456789',$nonce,$expires,$pub,$sig,$now-121],
 [7,'123456789',$nonce,$expires,base64_encode(str_repeat('x',32)),$sig,$now],
 [7,'123456789',$nonce,$expires,$pub,'bad',$now],
] as $args) { verifyCheck(!RemoteDeviceProof::verify(...$args), 'invalid proof accepted'); }
echo "PASS: enrollment signature, account/device/nonce binding, expiry and wrong keys\n";
