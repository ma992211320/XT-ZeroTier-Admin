<?php
namespace App\Helpers;

/** Read-only access to a server-owned rendezvous database, never a client path. */
final class RemoteEngineRegistry
{
    private \PDO $db;
    public function __construct(string $serverConfiguredPath)
    {
        if (!is_file($serverConfiguredPath) || !is_readable($serverConfiguredPath)) {
            throw new \RuntimeException('Remote identity registry unavailable');
        }
        $this->db = new \PDO('sqlite:'.$serverConfiguredPath, null, null, [
            \PDO::ATTR_ERRMODE => \PDO::ERRMODE_EXCEPTION,
            \PDO::SQLITE_ATTR_OPEN_FLAGS => \PDO::SQLITE_OPEN_READONLY,
        ]);
        $this->db->exec('PRAGMA query_only=ON');
        $this->db->exec('PRAGMA busy_timeout=1000');
    }
    public function publicKey(string $id): string
    {
        if (!preg_match('/^[0-9]{6,16}$/D',$id)) { throw new \InvalidArgumentException('Invalid device ID'); }
        $q=$this->db->prepare('SELECT pk FROM peer WHERE id=? LIMIT 2');$q->execute([$id]);
        $rows=$q->fetchAll(\PDO::FETCH_COLUMN);
        // Duplicate IDs or incomplete registration are not a verified identity.
        if (count($rows)!==1 || !is_string($rows[0]) || strlen($rows[0])!==32) {
            throw new \RuntimeException('Remote identity is not uniquely registered');
        }
        return base64_encode($rows[0]);
    }
}
