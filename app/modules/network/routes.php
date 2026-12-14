<?php
// ZeroTier 网络（建网、授权、IP 池、网页控制台）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/site/controllers/HomeController.php';
require_once APP_DIR . '/modules/account/controllers/UserController.php';
require_once APP_DIR . '/modules/network/controllers/NetworkAdminController.php';
require_once APP_DIR . '/modules/network/controllers/BoxRelayEventController.php';
require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';

require_once APP_DIR . '/modules/network/controllers/BoxRelayDirectoryController.php';

return [
    '/api/box/relay/challenge' => ['controller'=>'BoxRelayDirectoryController','action'=>'challenge','method'=>'POST'],
    '/api/box/relay/exchange' => ['controller'=>'BoxRelayDirectoryController','action'=>'exchange','method'=>'POST'],
    '/api/box/relay/stream-authorize' => ['controller'=>'BoxRelayDirectoryController','action'=>'streamAuthorize','method'=>'POST'],
    '/admin/network-detail/{id}/relay-events' => [
        'controller'=>'BoxRelayEventController','action'=>'timeline','method'=>'GET','middleware'=>'admin',
    ],
    '/api/box/relay/events' => ['controller'=>'BoxRelayEventController','action'=>'report','method'=>'POST'],
    '/console' => [
        'controller' => 'HomeController',
        'action' => 'console',
        'method' => 'GET'
    ],
    '/console-guide' => [
        'controller' => 'HomeController',
        'action' => 'consoleGuide',
        'method' => 'GET'
    ],
    '/user/networks' => [
        'controller' => 'UserController',
        'action' => 'networks',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/network-detail/{id}' => [
        'controller' => 'UserController',
        'action' => 'networkDetail',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/update-member-name' => [
        'controller' => 'UserController',
        'action' => 'updateMemberName',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/toggle-active-bridge' => [
        'controller' => 'UserController',
        'action' => 'toggleActiveBridge',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/toggle-authorization' => [
        'controller' => 'UserController',
        'action' => 'toggleAuthorization',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/get-authorization-info' => [
        'controller' => 'UserController',
        'action' => 'getAuthorizationInfo',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/edit-network/{id}' => [
        'controller' => 'UserController',
        'action' => 'editNetwork',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/edit-network/post' => [
        'controller' => 'UserController',
        'action' => 'editNetworkPost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/authorize-mobile' => [
        'controller' => 'UserController',
        'action' => 'authorizeMobile',
        'method' => ['GET', 'POST'],
        'middleware' => 'auth'
    ],
    '/user/authorize-mobile/post' => [
        'controller' => 'UserController',
        'action' => 'authorizeMobilePost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/authorize-success' => [
        'controller' => 'UserController',
        'action' => 'authorizeSuccess',
        'method' => 'GET'
    ],
    '/user/zerotier' => [
        'controller' => 'UserController',
        'action' => 'zerotier',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/zerotier/post' => [
        'controller' => 'UserController',
        'action' => 'zerotierPost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/admin/networks' => [
        'controller' => 'NetworkAdminController',
        'action' => 'networks',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/networks/live-status' => [
        'controller' => 'NetworkAdminController',
        'action' => 'networksLiveStatus',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/network-status' => [
        'controller' => 'NetworkAdminController',
        'action' => 'networkStatus',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
        '/admin/network-detail/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'networkDetail',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-network/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'editNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-network/post' => [
            'controller' => 'NetworkAdminController',
            'action' => 'editNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/desktop/session/zerotier' => [
            'controller' => 'DesktopApiController',
            'action' => 'sessionZerotier',
            'method' => 'POST'
        ],
        '/api/desktop/networks/check-name' => [
            'controller' => 'DesktopApiController',
            'action' => 'checkName',
            'method' => 'POST'
        ],
        '/api/desktop/networks' => [
            'controller' => 'DesktopApiController',
            'action' => 'networks',
            'method' => 'GET'
        ],
        '/api/desktop/networks/{nwid}/authorize-self' => [
            'controller' => 'DesktopApiController',
            'action' => 'authorizeSelf',
            'method' => 'POST'
        ],
        '/api/desktop/networks/{nwid}/moon' => [
            'controller' => 'DesktopApiController',
            'action' => 'networkMoon',
            'method' => 'GET'
        ],
        '/admin/create-network' => [
            'controller' => 'NetworkAdminController',
            'action' => 'createNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/create-network/post' => [
            'controller' => 'NetworkAdminController',
            'action' => 'createNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/create-network/preview-pool' => [
            'controller' => 'NetworkAdminController',
            'action' => 'previewPool',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/create-network/check-name' => [
            'controller' => 'NetworkAdminController',
            'action' => 'checkName',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/unassigned-networks/adopt/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'adoptUnassigned',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/unassigned-networks' => [
            'controller' => 'NetworkAdminController',
            'action' => 'unassignedNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assign-network/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'assignNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assign-network/post' => [
            'controller' => 'NetworkAdminController',
            'action' => 'assignNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/ip-pool-config/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'ipPoolConfig',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/ip-pool-config/post' => [
            'controller' => 'NetworkAdminController',
            'action' => 'ipPoolConfigPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/test-network/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'testNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/routes' => [
            'controller' => 'NetworkAdminController',
            'action' => 'networkRoutes',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools' => [
            'controller' => 'NetworkAdminController',
            'action' => 'ipPools',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools/add' => [
            'controller' => 'NetworkAdminController',
            'action' => 'addIpPool',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools/delete/{poolStart}/{poolEnd}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'deleteIpPool',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes' => [
            'controller' => 'NetworkAdminController',
            'action' => 'getNetworkRoutes',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes/add' => [
            'controller' => 'NetworkAdminController',
            'action' => 'addNetworkRoute',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes/delete' => [
            'controller' => 'NetworkAdminController',
            'action' => 'deleteNetworkRoute',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/network-notification/{id}' => [
            'controller' => 'NetworkAdminController',
            'action' => 'networkNotification',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-notification/post' => [
            'controller' => 'NetworkAdminController',
            'action' => 'networkNotificationPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
];
