<?php
namespace App\Services;

/**
 * 腾讯云 COS XML API 的最小客户端：签名、分块上传、预签名地址、删除。
 * 不引 SDK；对象键只用 [a-z0-9/_-]，免得编码出岔子。
 * 服务器在同地域时默认域名解析到内网，PHP 发的请求和 nginx 转发都走内网。
 */
class CosClient {
    private $bucket;
    private $region;
    private $secretId;
    private $secretKey;

    public function __construct($bucket, $region, $secretId, $secretKey) {
        $this->bucket = (string) $bucket;
        $this->region = (string) $region;
        $this->secretId = (string) $secretId;
        $this->secretKey = (string) $secretKey;
    }

    public static function validBucket($b) { return (bool) preg_match('/^[a-z0-9][a-z0-9-]{0,48}-\d{6,12}$/', (string) $b); }
    public static function validRegion($r) { return (bool) preg_match('/^ap-[a-z]+(-[0-9])?$/', (string) $r); }
    public static function validKey($k) { return (bool) preg_match('#^[a-z0-9][a-z0-9/_-]{0,200}$#', (string) $k); }

    public function host() { return $this->bucket . '.cos.' . $this->region . '.myqcloud.com'; }

    /**
     * Authorization 串。$params/$headers 只放要参与签名的项。
     */
    public function sign($method, $path, array $params = [], array $headers = [], $ttl = 900) {
        $now = time() - 60; // 容忍本机与 COS 的少许时差
        $keyTime = $now . ';' . ($now + 60 + (int) $ttl);
        $signKey = hash_hmac('sha1', $keyTime, $this->secretKey);
        [$paramStr, $paramList] = self::canon($params);
        [$headerStr, $headerList] = self::canon($headers);
        $httpString = strtolower($method) . "\n" . $path . "\n" . $paramStr . "\n" . $headerStr . "\n";
        $toSign = "sha1\n" . $keyTime . "\n" . sha1($httpString) . "\n";
        $sig = hash_hmac('sha1', $toSign, $signKey);
        return 'q-sign-algorithm=sha1&q-ak=' . $this->secretId . '&q-sign-time=' . $keyTime . '&q-key-time=' . $keyTime
            . '&q-header-list=' . $headerList . '&q-url-param-list=' . $paramList . '&q-signature=' . $sig;
    }

    private static function canon(array $kv) {
        $m = [];
        foreach ($kv as $k => $v) {
            $m[strtolower(rawurlencode((string) $k))] = rawurlencode((string) $v);
        }
        ksort($m, SORT_STRING);
        $pairs = [];
        foreach ($m as $k => $v) { $pairs[] = $k . '=' . $v; }
        return [implode('&', $pairs), implode(';', array_keys($m))];
    }

    /** 预签名地址：只签 host，调用方可以自由带 Range、Content-Length。 */
    public function presign($method, $key, array $params = [], $ttl = 900, $scheme = 'https') {
        $path = '/' . $key;
        $auth = $this->sign($method, $path, $params, ['host' => $this->host()], $ttl);
        $q = [];
        foreach ($params as $k => $v) { $q[] = rawurlencode((string) $k) . '=' . rawurlencode((string) $v); }
        foreach (explode('&', $auth) as $pair) {
            [$k, $v] = explode('=', $pair, 2);
            $q[] = $k . '=' . rawurlencode($v);
        }
        return $scheme . '://' . $this->host() . $path . '?' . implode('&', $q);
    }

    /** 发请求。返回 [status, headers(lowercase=>value), body]。 */
    public function request($method, $key, array $params = [], $body = '', array $headers = [], $timeout = 30) {
        $path = '/' . $key;
        $host = $this->host();
        $signHeaders = ['host' => $host];
        if ($body !== '') {
            $signHeaders['content-md5'] = base64_encode(md5($body, true));
        }
        $auth = $this->sign($method, $path, $params, $signHeaders, 300);
        $q = [];
        foreach ($params as $k => $v) { $q[] = rawurlencode((string) $k) . ($v === '' ? '' : '=' . rawurlencode((string) $v)); }
        $url = 'https://' . $host . $path . ($q ? '?' . implode('&', $q) : '');
        $hdr = ['Authorization: ' . $auth, 'Host: ' . $host];
        if ($body !== '') {
            $hdr[] = 'Content-MD5: ' . $signHeaders['content-md5'];
        }
        foreach ($headers as $k => $v) { $hdr[] = $k . ': ' . $v; }
        $respHeaders = [];
        $ch = curl_init($url);
        curl_setopt_array($ch, [
            CURLOPT_CUSTOMREQUEST => $method,
            CURLOPT_RETURNTRANSFER => true,
            CURLOPT_HTTPHEADER => $hdr,
            CURLOPT_TIMEOUT => $timeout,
            CURLOPT_CONNECTTIMEOUT => 8,
            CURLOPT_PROXY => '', // 本机 shell 可能带代理变量，COS 走内网直连
            CURLOPT_NOPROXY => '*',
            CURLOPT_HEADERFUNCTION => function ($c, $line) use (&$respHeaders) {
                $p = strpos($line, ':');
                if ($p !== false) { $respHeaders[strtolower(trim(substr($line, 0, $p)))] = trim(substr($line, $p + 1)); }
                return strlen($line);
            },
        ]);
        if ($method === 'HEAD') { curl_setopt($ch, CURLOPT_NOBODY, true); }
        if ($body !== '' || $method === 'POST' || $method === 'PUT') {
            curl_setopt($ch, CURLOPT_POSTFIELDS, $body);
        }
        $out = curl_exec($ch);
        if ($out === false) {
            $err = curl_error($ch);
            curl_close($ch);
            throw new \RuntimeException('连接 COS 失败：' . $err);
        }
        $status = (int) curl_getinfo($ch, CURLINFO_RESPONSE_CODE);
        curl_close($ch);
        return [$status, $respHeaders, (string) $out];
    }

    private static function fail($what, $status, $body) {
        $code = '';
        $msg = '';
        if (preg_match('#<Code>([^<]*)</Code>#', $body, $m)) { $code = $m[1]; }
        if (preg_match('#<Message>([^<]*)</Message>#', $body, $m)) { $msg = $m[1]; }
        return new \RuntimeException($what . '失败（HTTP ' . $status . ($code !== '' ? ' ' . $code : '') . ($msg !== '' ? '：' . $msg : '') . '）');
    }

    public function initMultipart($key) {
        [$st, , $body] = $this->request('POST', $key, ['uploads' => ''], '', ['Content-Type' => 'application/octet-stream']);
        if ($st !== 200 || !preg_match('#<UploadId>([^<]+)</UploadId>#', $body, $m)) { throw self::fail('创建分块上传', $st, $body); }
        return $m[1];
    }

    /** 已传上去的块：[partNumber => [etag, size]]。 */
    public function listParts($key, $uploadId) {
        $parts = [];
        $marker = 0;
        for ($i = 0; $i < 20; $i++) {
            $params = ['uploadId' => $uploadId, 'max-parts' => '1000'];
            if ($marker > 0) { $params['part-number-marker'] = (string) $marker; }
            [$st, , $body] = $this->request('GET', $key, $params);
            if ($st === 404) { return null; }
            if ($st !== 200) { throw self::fail('查询已传分块', $st, $body); }
            preg_match_all('#<Part>(.*?)</Part>#s', $body, $all);
            foreach ($all[1] as $p) {
                if (preg_match('#<PartNumber>(\d+)</PartNumber>#', $p, $n) && preg_match('#<ETag>([^<]*)</ETag>#', $p, $e) && preg_match('#<Size>(\d+)</Size>#', $p, $s)) {
                    $parts[(int) $n[1]] = [html_entity_decode($e[1]), (int) $s[1]];
                }
            }
            if (!preg_match('#<IsTruncated>true</IsTruncated>#', $body) || !preg_match('#<NextPartNumberMarker>(\d+)</NextPartNumberMarker>#', $body, $nm)) { break; }
            $marker = (int) $nm[1];
        }
        ksort($parts);
        return $parts;
    }

    public function completeMultipart($key, $uploadId, array $parts) {
        $xml = '<CompleteMultipartUpload>';
        foreach ($parts as $n => $p) {
            $xml .= '<Part><PartNumber>' . (int) $n . '</PartNumber><ETag>' . htmlspecialchars($p[0], ENT_XML1) . '</ETag></Part>';
        }
        $xml .= '</CompleteMultipartUpload>';
        [$st, , $body] = $this->request('POST', $key, ['uploadId' => $uploadId], $xml, ['Content-Type' => 'application/xml'], 120);
        if ($st !== 200 || strpos($body, '<Error>') !== false) { throw self::fail('合并分块', $st, $body); }
    }

    public function abortMultipart($key, $uploadId) {
        [$st, , $body] = $this->request('DELETE', $key, ['uploadId' => $uploadId]);
        if ($st !== 204 && $st !== 200 && $st !== 404) { throw self::fail('取消分块上传', $st, $body); }
    }

    /** 对象大小；不存在返回 null。 */
    public function head($key) {
        [$st, $h, $body] = $this->request('HEAD', $key);
        if ($st === 404) { return null; }
        if ($st !== 200) { throw self::fail('查询对象', $st, $body); }
        return (int) ($h['content-length'] ?? 0);
    }

    public function put($key, $data) {
        [$st, , $body] = $this->request('PUT', $key, [], $data, ['Content-Type' => 'application/octet-stream']);
        if ($st !== 200) { throw self::fail('上传对象', $st, $body); }
    }

    public function get($key) {
        [$st, , $body] = $this->request('GET', $key);
        if ($st !== 200) { throw self::fail('读取对象', $st, $body); }
        return $body;
    }

    public function delete($key) {
        [$st, , $body] = $this->request('DELETE', $key);
        if ($st !== 204 && $st !== 200 && $st !== 404) { throw self::fail('删除对象', $st, $body); }
    }
}
