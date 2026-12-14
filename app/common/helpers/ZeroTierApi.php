<?php
// ZeroTier API 类
namespace App\Helpers;

// 直接包含Cache类
require_once __DIR__ . '/Cache.php';
require_once __DIR__ . '/Security.php';

use App\Helpers\Cache;
use App\Helpers\Security;

if (!class_exists('App\Helpers\ZeroTierApi')) {
    class ZeroTierApi {
    const CACHE_TTL = 20;

    private $apiUrl;
    private $apiToken;
    private $cache;
    
    /**
     * 构造函数
     * @param string $apiUrl API 端点 URL
     * @param string $apiToken API 令牌
     */
    public function __construct($apiUrl, $apiToken) {
        $this->apiUrl = rtrim($apiUrl, '/');
        $this->apiToken = $apiToken;
        $this->cache = new Cache();
    }

    private function cacheKey($suffix) {
        // 带上令牌指纹：同一地址换了令牌（重新接入、令牌填错）不能拿到旧令牌查到的结果
        return $this->apiUrl . '#' . substr(sha1((string) $this->apiToken), 0, 12) . $suffix;
    }

    private function assembledMembersKey($networkId) {
        return $this->cacheKey(':assembled-members:' . $networkId);
    }

    private function onlineCountKey($networkId, array $excludeIds = []) {
        $excludeIds = array_values($excludeIds);
        sort($excludeIds);
        return $this->cacheKey(':online-count:' . $networkId . ':' . md5(json_encode($excludeIds)));
    }

    public function invalidateNetworkCache($networkId, $memberId = null) {
        $this->cache->delete($this->assembledMembersKey($networkId));
        $this->cache->delete($this->onlineCountKey($networkId));
        $this->cache->delete($this->onlineCountKey($networkId, [
            'aabbcc0001', 'aabbcc0002', 'aabbcc0003', 'aabbcc0004', '1111111111'
        ]));
        $this->cache->delete($this->cacheKey('/controller/network/' . $networkId));
        $this->cache->delete($this->cacheKey('/controller/network/' . $networkId . '/member'));
        $this->cache->delete($this->cacheKey('/peer'));
        $this->cache->delete($this->cacheKey('/status'));
        if ($memberId) {
            $this->cache->delete($this->cacheKey('/controller/network/' . $networkId . '/member/' . $memberId));
        }
    }
    
    /**
     * 发送 HTTP 请求
     * @param string $endpoint  API 端点
     * @param string $method    请求方法
     * @param array  $data      请求数据
     * @param int $cacheTime 缓存时间（秒）
     * @return array            响应数据
     */
    private function request($endpoint, $method = 'GET', $data = null, $cacheTime = self::CACHE_TTL, $responseLimit = null) {
        // 对于 GET 请求，尝试从缓存获取
        if ($method === 'GET' && $cacheTime > 0) {
            $cachedData = $this->cache->get($this->cacheKey($endpoint));
            if ($cachedData !== false) {
                return $cachedData;
            }
        }
        
        $url = $this->apiUrl . $endpoint;
        $ch = curl_init($url);
        
        $headers = [
            'X-ZT1-Auth: ' . $this->apiToken,
            'Content-Type: application/json'
        ];
        
        curl_setopt($ch, CURLOPT_HTTPHEADER, $headers);
        curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
        curl_setopt($ch, CURLOPT_CONNECTTIMEOUT, 2);
        curl_setopt($ch, CURLOPT_TIMEOUT, 5);
        if ($responseLimit !== null) {
            $boundedBody = '';
            curl_setopt($ch, CURLOPT_CONNECTTIMEOUT_MS, 700);
            curl_setopt($ch, CURLOPT_TIMEOUT_MS, 1500);
            curl_setopt($ch, CURLOPT_WRITEFUNCTION, static function ($handle, $chunk) use (&$boundedBody, $responseLimit) {
                if (strlen($chunk) > $responseLimit - strlen($boundedBody)) { return 0; }
                $boundedBody .= $chunk;
                return strlen($chunk);
            });
        }
        
        if ($method === 'POST') {
            curl_setopt($ch, CURLOPT_POST, true);
            if ($data) {
                curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($data));
            }
        } elseif ($method === 'PUT') {
            curl_setopt($ch, CURLOPT_CUSTOMREQUEST, 'PUT');
            if ($data) {
                curl_setopt($ch, CURLOPT_POSTFIELDS, json_encode($data));
            }
        } elseif ($method === 'DELETE') {
            curl_setopt($ch, CURLOPT_CUSTOMREQUEST, 'DELETE');
        }
        
        $response = curl_exec($ch);
        $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
        $curlErrno = curl_errno($ch);
        $curlError = curl_error($ch);
        curl_close($ch);

        if ($responseLimit !== null) {
            if ($response === false || $curlError !== '' || $httpCode !== 200) {
                throw new \RuntimeException('Controller authorization data unavailable', $httpCode);
            }
            return json_decode($boundedBody, true, 24, JSON_THROW_ON_ERROR);
        }
        
        if ($curlErrno) {
            throw new \Exception('CURL 错误: ' . $curlError . ' - URL: ' . $url, $curlErrno);
        }
        
        if ($httpCode >= 400) {
            throw new \Exception('API 请求失败 (HTTP ' . $httpCode . '): ' . $response . ' - URL: ' . $url, $httpCode);
        }
        
        $result = json_decode($response, true);
        
        // 对于 GET 请求，缓存结果
        if ($method === 'GET' && $cacheTime > 0) {
            $this->cache->set($this->cacheKey($endpoint), $result, $cacheTime);
        }
        
        return $result;
    }

    private function requestMany(array $endpoints, $cacheTime = self::CACHE_TTL) {
        $results = [];
        $needed = [];
        foreach ($endpoints as $i => $endpoint) {
            if ($cacheTime > 0) {
                $cached = $this->cache->get($this->cacheKey($endpoint));
                if ($cached !== false) {
                    $results[$i] = $cached;
                    continue;
                }
            }
            $needed[$i] = $endpoint;
        }

        if (empty($needed)) {
            return $results;
        }

        foreach (array_chunk($needed, 6, true) as $chunk) {
            $chunkResults = $this->requestManyChunk($chunk);
            foreach ($chunk as $i => $endpoint) {
                $decoded = $chunkResults[$i] ?? null;
                if (!is_array($decoded)) {
                    try {
                        $decoded = $this->request($endpoint, 'GET', null, $cacheTime);
                    } catch (\Exception $e) {
                        $decoded = null;
                    }
                }
                $results[$i] = $decoded;
                if ($cacheTime > 0 && is_array($decoded)) {
                    $this->cache->set($this->cacheKey($endpoint), $decoded, $cacheTime);
                }
            }
        }
        return $results;
    }

    private function requestManyChunk(array $endpoints) {
        $results = [];
        $mh = curl_multi_init();
        $handles = [];
        foreach ($endpoints as $i => $endpoint) {
            $ch = curl_init($this->apiUrl . $endpoint);
            curl_setopt($ch, CURLOPT_HTTPHEADER, [
                'X-ZT1-Auth: ' . $this->apiToken,
                'Content-Type: application/json'
            ]);
            curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);
            curl_setopt($ch, CURLOPT_CONNECTTIMEOUT, 2);
            curl_setopt($ch, CURLOPT_TIMEOUT, 5);
            curl_multi_add_handle($mh, $ch);
            $handles[$i] = $ch;
        }

        do {
            $status = curl_multi_exec($mh, $running);
        } while ($status === CURLM_CALL_MULTI_PERFORM);

        while ($running && $status === CURLM_OK) {
            if (curl_multi_select($mh, 1.0) === -1) {
                usleep(1000);
            }
            do {
                $status = curl_multi_exec($mh, $running);
            } while ($status === CURLM_CALL_MULTI_PERFORM);
        }

        foreach ($handles as $i => $ch) {
            $response = curl_multi_getcontent($ch);
            $httpCode = curl_getinfo($ch, CURLINFO_HTTP_CODE);
            $err = curl_error($ch);
            curl_multi_remove_handle($mh, $ch);
            curl_close($ch);
            if ($err || $httpCode >= 400 || $response === false) {
                $results[$i] = null;
                continue;
            }
            $decoded = json_decode($response, true);
            $results[$i] = is_array($decoded) ? $decoded : null;
        }
        curl_multi_close($mh);
        return $results;
    }

    public static function isControllerNode($nodeId, $networkId) {
        return $nodeId === substr($networkId, 0, 10) || $nodeId === '1111111111';
    }

    private function isPeerActuallyOnline(array $peer) {
        return isset($peer['latency']) && $peer['latency'] > 0
            && isset($peer['paths']) && is_array($peer['paths']) && count($peer['paths']) > 0;
    }

    private function isNodeOnline($nodeId, $networkId, array $onlineNodes) {
        if (self::isControllerNode($nodeId, $networkId)) {
            return true;
        }
        if (!isset($onlineNodes[$nodeId])) {
            return false;
        }
        return $this->isPeerActuallyOnline($onlineNodes[$nodeId]);
    }

    private function applyOnlineStatus(array &$memberDetail, $networkId, array $onlineNodes) {
        $nodeId = $memberDetail['nodeId'];
        if (self::isControllerNode($nodeId, $networkId)) {
            $memberDetail['online'] = true;
            $memberDetail['peer'] = null;
            $memberDetail['isController'] = true;
            return;
        }
        $memberDetail['isController'] = false;
        if (isset($onlineNodes[$nodeId])) {
            $peer = $onlineNodes[$nodeId];
            $memberDetail['online'] = $this->isPeerActuallyOnline($peer);
            $memberDetail['peer'] = $peer;
            return;
        }
        $memberDetail['online'] = false;
        $memberDetail['peer'] = null;
    }

    private function loadPeers() {
        try {
            $status = $this->request('/peer');
            return is_array($status) ? $status : [];
        } catch (\Exception $e) {
            Security::log('获取节点状态失败: ' . $e->getMessage(), 'error');
            return [];
        }
    }

    private function peerMap(array $peers) {
        $onlineNodes = [];
        foreach ($peers as $peer) {
            if (isset($peer['address'])) {
                $onlineNodes[$peer['address']] = $peer;
            }
        }
        return $onlineNodes;
    }
    
    /**
     * 获取网络状态
     * @return array 网络状态
     */
    public function getStatus($fresh = false) {
        return $this->request('/status', 'GET', null, $fresh ? 0 : self::CACHE_TTL);
    }

    /**
     * 本机加入指定网络
     * @param string $networkId 网络 ID
     * @return array|null 加入结果
     */
    public function joinNetwork($networkId) {
        return $this->request('/network/' . $networkId, 'POST', new \stdClass());
    }

    /**
     * 控制器节点加入网络并授权，成员名称固定为「服务器」
     * @param string $networkId 网络 ID
     * @return string 控制器节点 ID
     */
    public function joinControllerAsServer($networkId) {
        $status = $this->getStatus();
        $address = isset($status['address']) ? trim((string) $status['address']) : '';
        if ($address === '') {
            throw new \Exception('无法读取控制器节点 ID');
        }

        $this->joinNetwork($networkId);
        $this->authorizeMember($networkId, $address, true);
        $this->request('/controller/network/' . $networkId . '/member/' . $address, 'POST', ['name' => '服务器']);
        $this->invalidateNetworkCache($networkId, $address);
        return $address;
    }

    /**
     * 只统计在线/总数，不拉取每个成员详情
     * @param string $networkId
     * @param array $excludeIds
     * @return array{online:int,total:int}
     */
    public function getOnlineCount($networkId, array $excludeIds = []) {
        $cached = $this->cache->get($this->onlineCountKey($networkId, $excludeIds));
        if ($cached !== false && is_array($cached)) {
            return $cached;
        }

        $response = $this->request('/controller/network/' . $networkId . '/member');
        if (!is_array($response)) {
            Security::log('Response 不是数组格式', 'error');
            return ['online' => 0, 'total' => 0];
        }

        $onlineNodes = $this->peerMap($this->loadPeers());
        $exclude = array_flip($excludeIds);
        $online = 0;
        $total = 0;
        foreach ($response as $nodeId => $status) {
            $nodeId = (string) $nodeId;
            if ($nodeId === '' || isset($exclude[$nodeId])) {
                continue;
            }
            $total++;
            if ($this->isNodeOnline($nodeId, $networkId, $onlineNodes)) {
                $online++;
            }
        }

        $result = ['online' => $online, 'total' => $total];
        $this->cache->set($this->onlineCountKey($networkId, $excludeIds), $result, self::CACHE_TTL);
        return $result;
    }

    /** 管理后台只需要节点数量；不逐个请求节点详情。 */
    public function getAdminMemberCounts(string $networkId, bool $includeAuthorization = false): array {
        $authorized = null;
        if ($includeAuthorization) {
            try {
                $bulk = $this->getRelayMembersFresh($networkId);
            } catch (\RuntimeException $e) {
                // 老版本控制器没有批量详情接口，后台仍可使用原来的读取方式。
                if (!in_array($e->getCode(), [404, 405, 501], true)) { throw $e; }
                $members = $this->getMembers($networkId);
                return [
                    'total' => count($members),
                    'authorized' => count(array_filter($members, static fn($m) => !empty($m['authorized']))),
                    'online' => count(array_filter($members, static fn($m) => !empty($m['online']))),
                ];
            }
            $members = $bulk['data'] ?? null;
            if (!is_array($members) || !array_is_list($members) || ($bulk['meta']['totalCount'] ?? null) !== count($members)) {
                throw new \UnexpectedValueException('不完整的网络成员数据');
            }
            $ids = [];
            $authorized = 0;
            foreach ($members as $member) {
                $id = $member['id'] ?? null;
                if (!is_string($id) || !preg_match('/^[0-9a-f]{10}$/D', $id) || isset($ids[$id])
                    || ($member['nwid'] ?? null) !== $networkId || !is_bool($member['authorized'] ?? null)) {
                    throw new \UnexpectedValueException('无效的网络成员数据');
                }
                $ids[$id] = true;
                $authorized += (int) $member['authorized'];
            }
        } else {
            $ids = $this->request('/controller/network/' . $networkId . '/member');
            if (!is_array($ids) || ($ids && array_is_list($ids))) {
                throw new \UnexpectedValueException('无效的网络成员列表');
            }
        }
        $result = ['total' => count($ids), 'authorized' => $authorized, 'online' => null];
        try {
            $peers = $this->request('/peer');
            if (is_array($peers) && array_is_list($peers)) {
                $known = $this->peerMap($peers);
                $result['online'] = 0;
                foreach (array_keys($ids) as $id) {
                    $result['online'] += (int) $this->isNodeOnline((string) $id, $networkId, $known);
                }
            }
        } catch (\Exception $e) {
            // 查不到节点状态时仍提供总数，在线数保持未知。
        }
        return $result;
    }
    
    /**
     * 获取网络成员列表
     * @param string $networkId 网络 ID
     * @return array 成员列表
     */
    public function getMembers($networkId) {
        $cached = $this->cache->get($this->assembledMembersKey($networkId));
        if ($cached !== false && is_array($cached)) {
            return $cached;
        }

        $response = $this->request('/controller/network/' . $networkId . '/member');
        if (!is_array($response)) {
            Security::log('Response 不是数组格式', 'error');
            return [];
        }

        $onlineNodes = $this->peerMap($this->loadPeers());
        $nodeIds = [];
        foreach ($response as $nodeId => $status) {
            $nodeId = (string) $nodeId;
            if ($nodeId !== '' && !in_array($nodeId, $nodeIds, true)) {
                $nodeIds[] = $nodeId;
            }
        }

        $endpoints = [];
        foreach ($nodeIds as $i => $nodeId) {
            $endpoints[$i] = '/controller/network/' . $networkId . '/member/' . $nodeId;
        }
        $details = $this->requestMany($endpoints);

        $members = [];
        foreach ($nodeIds as $i => $nodeId) {
            $memberDetail = $details[$i] ?? null;
            if (!is_array($memberDetail)) {
                Security::log('获取成员详情失败: ' . $nodeId, 'error');
                continue;
            }
            $memberDetail['nodeId'] = $nodeId;
            $this->applyOnlineStatus($memberDetail, $networkId, $onlineNodes);
            $members[] = $memberDetail;
        }

        $this->cache->set($this->assembledMembersKey($networkId), $members, self::CACHE_TTL);
        return $members;
    }

    /** 仅查看一个绑定节点，使用与成员列表相同的在线状态判断。 */
    public function getMemberWithOnlineStatus(string $networkId, string $memberId): ?array {
        if (!preg_match('/^[0-9a-f]{10}$/D', $memberId)) {
            return null;
        }
        try {
            $member = $this->request('/controller/network/' . $networkId . '/member/' . $memberId);
        } catch (\Exception $e) {
            if ($e->getCode() === 404) {
                return null;
            }
            throw $e;
        }
        if (!is_array($member)) {
            return null;
        }
        $member['nodeId'] = $memberId;
        $this->applyOnlineStatus($member, $networkId, $this->peerMap($this->loadPeers()));
        return $member;
    }
    
    /**
     * 授权成员
     * @param string $networkId 网络 ID
     * @param string $memberId  成员 ID
     * @param bool   $authorized 是否授权
     * @param string $expires 过期时间 (ISO 8601 格式)
     * @return array 操作结果
     */
    public function authorizeMember($networkId, $memberId, $authorized = true, $expires = null) {
        $data = ['authorized' => $authorized];
        if ($expires) {
            $data['expires'] = $expires;
        }
        $result = $this->request('/controller/network/' . $networkId . '/member/' . $memberId, 'POST', $data);
        $this->invalidateNetworkCache($networkId, $memberId);
        return $result;
    }
    
    /** 授权决策直接读控制器，禁止使用成员缓存。 */
    public function getMemberFresh($networkId, $memberId) {
        return $this->request('/controller/network/' . $networkId . '/member/' . $memberId, 'GET', null, 0);
    }

    /** Uncached, bounded reads. A missing bulk endpoint cannot establish IP ownership. */
    public function getRelayNetworkFresh($networkId) {
        return $this->request('/controller/network/' . $networkId, 'GET', null, 0, 65536);
    }

    public function getRelayMembersFresh($networkId) {
        return $this->request('/unstable/controller/network/' . $networkId . '/member', 'GET', null, 0, 524288);
    }

    /**
     * 取消授权成员
     * @param string $networkId 网络 ID
     * @param string $memberId  成员 ID
     * @return array 操作结果
     */
    public function deauthorizeMember($networkId, $memberId) {
        return $this->authorizeMember($networkId, $memberId, false);
    }
    
    /**
     * 获取网络信息
     * @param string $networkId 网络 ID
     * @return array 网络信息
     */
    public function getNetworkInfo($networkId,$fresh=false) {
        return $this->request('/controller/network/' . $networkId,'GET',null,$fresh?0:self::CACHE_TTL);
    }
    
    /**
     * 验证节点 ID 是否有效
     * @param string $networkId 网络 ID
     * @param string $nodeId    节点 ID
     * @return bool 是否有效
     */
    public function validateNodeId($networkId, $nodeId) {
        try {
            $members = $this->request('/controller/network/' . $networkId . '/member');
            if (!is_array($members)) {
                return false;
            }
            return array_key_exists($nodeId, $members);
        } catch (\Exception $e) {
            return false;
        }
    }
    
    /**
     * 切换活跃桥接状态
     * @param string $networkId  网络 ID
     * @param string $memberId   成员 ID
     * @param bool   $activeBridge 是否启用活跃桥接
     * @return array 操作结果
     */
    public function toggleActiveBridge($networkId, $memberId, $activeBridge) {
        $result = $this->request('/controller/network/' . $networkId . '/member/' . $memberId, 'POST', ['activeBridge' => $activeBridge]);
        $this->invalidateNetworkCache($networkId, $memberId);
        return $result;
    }
    
    /**
     * 创建网络
     * @param array $data 网络配置数据
     * @return array 网络信息
     */
    public function createNetwork($data) {
        // 获取控制器地址
        $status = $this->getStatus();
        $controllerAddress = $status['address'];
        
        // 发送创建网络请求
        $result = $this->request('/controller/network/' . $controllerAddress . '______', 'POST', $data);
        $this->cache->delete($this->cacheKey('/controller/network'));
        $this->cache->delete($this->cacheKey('/status'));
        return $result;
    }
    
    /**
     * 更新网络配置
     * @param string $networkId 网络 ID
     * @param array $data 网络配置数据
     * @return array 网络信息
     */
    public function updateNetwork($networkId, $data) {
        $result = $this->request('/controller/network/' . $networkId, 'POST', $data);
        $this->invalidateNetworkCache($networkId);
        $this->cache->delete($this->cacheKey('/controller/network')); // 对不存在的 ID 会新建网络，列表也要刷新
        return $result;
    }
    
    /**
     * 移除网络成员
     * @param string $networkId 网络 ID
     * @param string $memberId  成员 ID
     * @param bool $confirmOnTimeout 允许通过实时列表确认成员已移除
     * @return array 操作结果
     */
    public function removeMember($networkId, $memberId, $confirmOnTimeout = false) {
        $membersEndpoint = '/controller/network/' . $networkId . '/member';
        try {
            $result = $this->request($membersEndpoint . '/' . $memberId, 'DELETE');
        } catch (\Exception $deleteError) {
            if (!$confirmOnTimeout || $deleteError->getCode() !== CURLE_OPERATION_TIMEDOUT) {
                throw $deleteError;
            }

            // 删除可能已提交。绕过缓存查成员列表，只有确认成员已消失才继续。
            try {
                $members = $this->request($membersEndpoint, 'GET', null, 0);
            } catch (\Exception $checkError) {
                throw $deleteError;
            }
            if (!is_array($members) || array_key_exists(strtolower($memberId), $members)) {
                throw $deleteError;
            }
            $result = [];
        }
        $this->invalidateNetworkCache($networkId, $memberId);
        return $result;
    }
    
    /**
     * 固定成员的虚拟网 IP（恢复网络时把原地址配回去）
     * @param string $networkId 网络 ID
     * @param string $memberId  成员 ID
     * @param array  $ips       IP 列表
     * @return array 成员信息
     */
    public function setMemberIps($networkId, $memberId, array $ips) {
        $result = $this->request('/controller/network/' . $networkId . '/member/' . $memberId, 'POST', ['ipAssignments' => array_values($ips)]);
        $this->invalidateNetworkCache($networkId, $memberId);
        return $result;
    }

    /**
     * 把成员名称写进控制器，其他面板拉取成员时才能看到名字
     * @param string $networkId 网络 ID
     * @param string $memberId  成员 ID
     * @param string $name      成员名称（库里存的是转义后的，这里还原成原文）
     * @return array 成员信息
     */
    public function setMemberName($networkId, $memberId, $name) {
        $name = htmlspecialchars_decode((string) $name, ENT_QUOTES);
        $result = $this->request('/controller/network/' . $networkId . '/member/' . $memberId, 'POST', ['name' => $name]);
        $this->invalidateNetworkCache($networkId, $memberId);
        return $result;
    }

    /**
     * 把网络名称写进控制器（库里存的是转义后的，这里还原成原文）
     * 先确认网络存在：POST 不存在的网络 ID 会新建网络
     * @param string $networkId 网络 ID
     * @param string $name      网络名称
     * @return array 网络信息
     */
    public function setNetworkName($networkId, $name) {
        $this->getNetworkInfo($networkId, true);
        return $this->updateNetwork($networkId, ['name' => htmlspecialchars_decode((string) $name, ENT_QUOTES)]);
    }

    /**
     * 获取所有网络 ID
     * @return array 网络 ID 数组
     */
    public function getAllNetworks($fresh = false) {
        // $fresh：不读 20 秒缓存，判断网络在不在（删除/重建前后）必须用最新的
        return $this->request('/controller/network', 'GET', null, $fresh ? 0 : self::CACHE_TTL);
    }
    
    /**
     * 删除网络
     * @param string $networkId 网络 ID
     * @return array 操作结果
     */
    public function deleteNetwork($networkId) {
        $result = $this->request('/controller/network/' . $networkId, 'DELETE');
        $this->invalidateNetworkCache($networkId);
        $this->cache->delete($this->cacheKey('/controller/network'));
        return $result;
    }
}
}
