<?php
// CosClient::listObjects() 的解析：按 COS 的 XML 顺序（Key、LastModified、ETag、Size、Owner）逐个对象解析，不漏对象；NextMarker 接页。
// 运行：php -n tests/projects/cos_list_test.php
define('ROOT_DIR', dirname(__DIR__, 2)); define('APP_DIR', ROOT_DIR . '/app'); define('DB_DIR', ROOT_DIR . '/db');
require APP_DIR . '/modules/projects/services/ProjectCloudService.php';
use App\Services\CosClient;

class ListFakeCos extends CosClient {
    public $pages = [];
    public $calls = [];
    public function __construct() { parent::__construct('test-1250000000', 'ap-guangzhou', 'AKIDtest', 'secret'); }
    public function request($method, $key, array $params = [], $body = '', array $headers = [], $timeout = 30) {
        $this->calls[] = [$method, $key, $params];
        $page = array_shift($this->pages);
        return $page === null ? [404, [], '<Error><Code>NoSuchBucket</Code></Error>'] : [200, [], $page];
    }
}
function check($v, $m) { if (!$v) { throw new RuntimeException($m); } }
$one = function ($key, $time, $size, $tag) {
    return "<Contents><Key>$key</Key><LastModified>$time</LastModified><ETag>&quot;$tag&quot;</ETag><Size>$size</Size><Owner><ID>qcs::1250000000:uin/1</ID><DisplayName>1</DisplayName></Owner></Contents>";
};
$cos = new ListFakeCos();
$cos->pages = [
    '<ListBucketResult><Name>b-1250000000</Name><Prefix>pm/1/</Prefix><Marker></Marker><MaxKeys>1000</MaxKeys><IsTruncated>true</IsTruncated><NextMarker>pm/1/202612/c</NextMarker>'
    . $one('pm/1/202612/a', '2026-12-02T16:18:03.000Z', 123, 'aaa') . $one('pm/1/202612/b', '2026-12-03T01:02:03.000Z', 4567, 'bbb') . $one('pm/1/202612/c', '2026-12-03T01:02:04.000Z', 8, 'ccc') . '</ListBucketResult>',
    '<ListBucketResult><Name>b-1250000000</Name><Prefix>pm/1/</Prefix><Marker>pm/1/202612/c</Marker><MaxKeys>1000</MaxKeys><IsTruncated>false</IsTruncated>' . $one('pm/1/speedtest/0123456789abcdef', '2026-12-02T10:00:00.000Z', 1024, 'ddd') . '</ListBucketResult>',
];
$r = $cos->listObjects('pm/1/');
check(count($r['objects']) === 3 && $r['more'] === true && $r['marker'] === 'pm/1/202612/c', '第一页：3 个对象都解析出来，more，marker 接到 NextMarker：' . json_encode($r));
check($r['objects'][1] === ['key' => 'pm/1/202612/b', 'size' => 4567, 'time' => strtotime('2026-12-03T01:02:03.000Z')], '大小、上传时间：' . json_encode($r['objects'][1]));
check($cos->calls[0] === ['GET', '', ['max-keys' => '1000', 'prefix' => 'pm/1/']], '请求参数（空的 marker 不带）：' . json_encode($cos->calls[0]));
$r = $cos->listObjects('pm/1/', 'pm/1/202612/c');
check(count($r['objects']) === 1 && $r['more'] === false && $r['objects'][0]['key'] === 'pm/1/speedtest/0123456789abcdef' && $r['objects'][0]['size'] === 1024, '第二页：' . json_encode($r));
check($cos->calls[1][2] === ['max-keys' => '1000', 'prefix' => 'pm/1/', 'marker' => 'pm/1/202612/c'], '带 marker：' . json_encode($cos->calls[1]));
$cos->pages = ['<ListBucketResult><Name>b</Name><Prefix>pm/9/</Prefix><IsTruncated>false</IsTruncated></ListBucketResult>'];
$r = $cos->listObjects('pm/9/', 'x');
check($r === ['objects' => [], 'more' => false, 'marker' => 'x'], '空页：marker 原样带回：' . json_encode($r));
$cos->pages = ['<ListBucketResult><IsTruncated>true</IsTruncated></ListBucketResult>'];
$r = $cos->listObjects('pm/9/', '', 5000);
check($cos->calls[count($cos->calls) - 1][2]['max-keys'] === '1000' && $r['marker'] === '', 'max 封顶 1000，没有对象时 marker 不变');
$cos->pages = [];
try { $cos->listObjects('pm/1/'); throw new RuntimeException('want failure'); }
catch (RuntimeException $e) { check(strpos($e->getMessage(), '列对象失败（HTTP 404 NoSuchBucket') !== false, '列不动时报错：' . $e->getMessage()); }
// 一整页 1000 个也不能漏
$cos->pages = ['<ListBucketResult><IsTruncated>false</IsTruncated>' . implode('', array_map(fn($i) => $one(sprintf('pm/1/202612/%032d-abcdef01', $i), '2026-12-02T16:18:03.000Z', $i, 't'), range(1, 1000))) . '</ListBucketResult>'];
$r = $cos->listObjects('pm/1/');
check(count($r['objects']) === 1000 && $r['objects'][999]['key'] === 'pm/1/202612/' . str_pad('1000', 32, '0', STR_PAD_LEFT) . '-abcdef01' && $r['objects'][999]['size'] === 1000, '一页 1000 个都在：' . count($r['objects']));
echo "cos_list_test OK\n";
