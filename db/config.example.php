<?php
return [
    'host' => getenv('XT_DB_HOST') ?: '127.0.0.1',
    'port' => (int) (getenv('XT_DB_PORT') ?: 3306),
    'dbname' => getenv('XT_DB_NAME') ?: 'xt_zerotier',
    'username' => getenv('XT_DB_USER') ?: 'xt_zerotier',
    'password' => getenv('XT_DB_PASSWORD') ?: '',
    'charset' => 'utf8mb4',
    'collation' => 'utf8mb4_unicode_ci',
    'prefix' => '',
];
