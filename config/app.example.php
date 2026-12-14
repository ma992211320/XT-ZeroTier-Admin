<?php
return [
    'name' => 'XT ZeroTier 管理平台',
    'version' => '1.0.0',
    'debug' => false,
    'timezone' => 'Asia/Shanghai',
    'zeroTier' => [
        'apiUrl' => getenv('XT_ZEROTIER_API_URL') ?: 'http://127.0.0.1:9993',
        'apiKey' => getenv('XT_ZEROTIER_API_TOKEN') ?: '',
    ],
];
