<?php
namespace App\Helpers;

/** Single-host sliding window. Lock covers the complete read/check/write. */
final class RemoteRequestLimit
{
    public static function allow(string $directory,string $subject,int $limit,int $window,int $now): bool
    {
        if ($limit<1 || $window<1 || $now<0) { throw new \InvalidArgumentException('Invalid request limit'); }
        if (!is_dir($directory) && !@mkdir($directory,0700,true) && !is_dir($directory)) { return false; }
        $file=@fopen($directory.'/'.hash('sha256',$subject).'.json','c+');
        if (!$file) { return false; }
        try {
            if (!flock($file,LOCK_EX)) { return false; }
            $raw=stream_get_contents($file,65537);
            if ($raw===false || strlen($raw)>65536) { return false; }
            $times=$raw===''?[]:json_decode($raw,true);
            if (!is_array($times)) { return false; }
            $kept=[];
            foreach($times as $ts) {
                if (!is_int($ts)) { return false; }
                if ($ts>$now-$window) { $kept[]=$ts; }
            }
            if (count($kept)>=$limit) { return false; }
            $kept[]=$now;$encoded=json_encode($kept);
            if (!rewind($file) || !ftruncate($file,0) || fwrite($file,$encoded)!==strlen($encoded) || !fflush($file)) { return false; }
            return true;
        } finally { flock($file,LOCK_UN);fclose($file); }
    }
}
