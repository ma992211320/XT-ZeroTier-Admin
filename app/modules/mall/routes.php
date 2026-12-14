<?php
// 平台商城与订单
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/account/controllers/UserController.php';
require_once APP_DIR . '/modules/mall/controllers/PlatformMallController.php';
require_once APP_DIR . '/modules/mall/controllers/PlatformMallAdminController.php';
require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';

return [
    '/user/orders' => [
        'controller' => 'UserController',
        'action' => 'orders',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/order-detail/{id}' => [
        'controller' => 'UserController',
        'action' => 'orderDetail',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/node-management' => [
        'controller' => 'UserController',
        'action' => 'nodeManagement',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/node-management/post' => [
        'controller' => 'UserController',
        'action' => 'nodeManagementPost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/remove-node' => [
        'controller' => 'UserController',
        'action' => 'removeNode',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/node-pricing' => [
        'controller' => 'UserController',
        'action' => 'nodePricing',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/node-pricing/post' => [
        'controller' => 'UserController',
        'action' => 'nodePricingPost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
        '/user/platform-mall' => [
            'controller' => 'PlatformMallController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
    '/user/platform-mall/open/{id}' => [
        'controller' => 'PlatformMallController',
        'action' => 'open',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/platform-mall/check-name' => [
        'controller' => 'PlatformMallController',
        'action' => 'checkName',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/platform-mall/preview-pool' => [
        'controller' => 'PlatformMallController',
        'action' => 'previewPool',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/platform-mall/purchase/post' => [
        'controller' => 'PlatformMallController',
        'action' => 'purchasePost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
    '/user/platform-mall/renew/post' => [
        'controller' => 'PlatformMallController',
        'action' => 'renewPost',
        'method' => 'POST',
        'middleware' => 'auth'
    ],
        '/user/platform-mall/success' => [
            'controller' => 'PlatformMallController',
            'action' => 'success',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
        '/admin/platform-mall' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/add' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'add',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/add/post' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'addPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/edit/{id}' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'edit',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/edit/post' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'editPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/delete/{id}' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'delete',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/toggle/{id}' => [
            'controller' => 'PlatformMallAdminController',
            'action' => 'toggle',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/desktop/products' => [
            'controller' => 'DesktopApiController',
            'action' => 'products',
            'method' => 'GET'
        ],
        '/api/desktop/purchase' => [
            'controller' => 'DesktopApiController',
            'action' => 'purchase',
            'method' => 'POST'
        ],
        '/api/desktop/nodes/bind' => [
            'controller' => 'DesktopApiController',
            'action' => 'bindNode',
            'method' => 'POST'
        ],
        '/api/desktop/nodes/unbind' => [
            'controller' => 'DesktopApiController',
            'action' => 'unbindNode',
            'method' => 'POST'
        ],
];
