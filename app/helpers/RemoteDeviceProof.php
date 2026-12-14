<?php
namespace App\Helpers;

/** Device challenge signatures. Caller must atomically consume the stored challenge
 * and verify the key against the trusted engine identity before granting ownership.
 * This helper alone neither enrolls devices nor authorizes remote sessions.
 */
final class RemoteDeviceProof
{
    public static function message(int $userId, string $deviceId, string $nonce, int $expires): string
    {
        if ($userId < 1 || !preg_match('/^[0-9]{6,16}$/D', $deviceId)
            || !preg_match('/^[a-f0-9]{64}$/D', $nonce) || $expires < 1) {
            throw new \InvalidArgumentException('Invalid remote device challenge');
        }
        return "XT-REMOTE-ENROLL-V1\n$userId\n$deviceId\n$nonce\n$expires";
    }

    public static function verify(int $userId, string $deviceId, string $nonce, int $expires,
        string $publicKey, string $signature, int $now): bool
    {
        if ($expires <= $now || $expires > $now + 120) { return false; }
        $key = base64_decode($publicKey, true);
        $sig = base64_decode($signature, true);
        if ($key === false || $sig === false || strlen($key) !== 32 || strlen($sig) !== 64) { return false; }
        try {
            return sodium_crypto_sign_verify_detached($sig, self::message($userId, $deviceId, $nonce, $expires), $key);
        } catch (\InvalidArgumentException $e) { return false; }
    }
}
