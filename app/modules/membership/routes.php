<?php
// 会员与网络锁（充值卡密、授权租期）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/membership/controllers/MembershipController.php';
require_once APP_DIR . '/modules/site/controllers/HomeController.php';
require_once APP_DIR . '/modules/account/controllers/UserController.php';
require_once APP_DIR . '/modules/membership/controllers/RechargeCodeUserController.php';
require_once APP_DIR . '/modules/account/controllers/UserAdminController.php';
require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';
require_once APP_DIR . '/modules/membership/controllers/RechargeCodeAdminController.php';

return [
    '/membership' => ['controller'=>'MembershipController','action'=>'page','method'=>'GET'],
    '/membership/buy' => ['controller'=>'MembershipController','action'=>'buy','method'=>'POST','middleware'=>'auth'],
    '/user/membership' => ['controller'=>'MembershipController','action'=>'user','method'=>'GET','middleware'=>'auth'],
    '/user/membership/network' => ['controller'=>'MembershipController','action'=>'claimNetwork','method'=>'POST','middleware'=>'auth'],
    '/user/membership/lock-unbind' => ['controller'=>'MembershipController','action'=>'lockUnbind','method'=>'POST','middleware'=>'auth'],
    '/user/membership/exit-kick' => ['controller'=>'MembershipController','action'=>'exitKick','method'=>'POST','middleware'=>'auth'],
    '/admin/membership' => ['controller'=>'MembershipController','action'=>'admin','method'=>'GET','middleware'=>'admin'],
    '/admin/membership/tier' => ['controller'=>'MembershipController','action'=>'adminTier','method'=>'POST','middleware'=>'admin'],
    '/admin/membership/grant' => ['controller'=>'MembershipController','action'=>'adminGrant','method'=>'POST','middleware'=>'admin'],
    '/admin/membership/revoke' => ['controller'=>'MembershipController','action'=>'adminRevoke','method'=>'POST','middleware'=>'admin'],
    '/lock' => [
        'controller' => 'HomeController',
        'action' => 'lock',
        'method' => 'GET'
    ],
    '/lock-guide' => [
        'controller' => 'HomeController',
        'action' => 'lockGuide',
        'method' => 'GET'
    ],
    '/user/recharge-user' => [
        'controller' => 'UserController',
        'action' => 'rechargeUser',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
        '/user/recharge-code' => [
            'controller' => 'RechargeCodeUserController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
        '/user/recharge-code/post' => [
            'controller' => 'RechargeCodeUserController',
            'action' => 'redeemPost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/admin/recharge-user/{id}' => [
            'controller' => 'UserAdminController',
            'action' => 'rechargeUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/recharge-user/post' => [
            'controller' => 'UserAdminController',
            'action' => 'rechargeUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/desktop/lock/status' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockStatus',
            'method' => 'GET'
        ],
        '/api/desktop/lock/purchase' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockPurchase',
            'method' => 'POST'
        ],
        '/api/desktop/lock/activate' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockActivate',
            'method' => 'POST'
        ],
        '/api/desktop/lock/lease' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockLease',
            'method' => 'POST'
        ],
        '/api/desktop/lock/switch' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockSwitch',
            'method' => 'POST'
        ],
        '/api/desktop/lock/unbind' => [
            'controller' => 'DesktopApiController',
            'action' => 'lockUnbind',
            'method' => 'POST'
        ],
        '/api/desktop/recharge-code' => [
            'controller' => 'DesktopApiController',
            'action' => 'redeemCode',
            'method' => 'POST'
        ],
        '/admin/recharge-codes' => [
            'controller' => 'RechargeCodeAdminController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/recharge-codes/generate' => [
            'controller' => 'RechargeCodeAdminController',
            'action' => 'generate',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/recharge-codes/revoke' => [
            'controller' => 'RechargeCodeAdminController',
            'action' => 'revoke',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/recharge-codes/reissue' => [
            'controller' => 'RechargeCodeAdminController',
            'action' => 'reissue',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/recharge-codes/reissue-missing' => [
            'controller' => 'RechargeCodeAdminController',
            'action' => 'reissueMissing',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
];
