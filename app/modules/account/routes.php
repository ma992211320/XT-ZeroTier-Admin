<?php
// 账号与登录（注册、登录、找回密码、后台账号、子管理员、我的设备）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/account/controllers/UserDeviceController.php';
require_once APP_DIR . '/modules/account/controllers/AdminAccountController.php';
require_once APP_DIR . '/modules/account/controllers/AuthController.php';
require_once APP_DIR . '/modules/account/controllers/UserController.php';
require_once APP_DIR . '/modules/account/controllers/UserAdminController.php';

return [
    '/user/devices' => ['controller' => 'UserDeviceController', 'action' => 'index', 'method' => 'GET', 'middleware' => 'auth'],
    '/user/devices/post' => ['controller' => 'UserDeviceController', 'action' => 'post', 'method' => 'POST', 'middleware' => 'auth'],
    '/admin/account/profile' => ['controller'=>'AdminAccountController','action'=>'profile','method'=>'GET','middleware'=>'admin'],
    '/admin/account/email/code' => ['controller'=>'AdminAccountController','action'=>'emailCode','method'=>'POST','middleware'=>'admin'],
    '/admin/account/email/post' => ['controller'=>'AdminAccountController','action'=>'emailPost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/profile/post' => ['controller'=>'AdminAccountController','action'=>'profilePost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/password' => ['controller'=>'AdminAccountController','action'=>'password','method'=>'GET','middleware'=>'admin'],
    '/admin/account/password/post' => ['controller'=>'AdminAccountController','action'=>'passwordPost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/devices' => ['controller'=>'AdminAccountController','action'=>'devices','method'=>'GET','middleware'=>'admin'],
    '/admin/account/devices/revoke' => ['controller'=>'AdminAccountController','action'=>'revoke','method'=>'POST','middleware'=>'admin'],
    '/admin/account/logout' => ['controller'=>'AdminAccountController','action'=>'logout','method'=>'POST','middleware'=>'admin'],
    '/login' => [
        'controller' => 'AuthController',
        'action' => 'login',
        'method' => 'GET'
    ],
    '/login/post' => [
        'controller' => 'AuthController',
        'action' => 'loginPost',
        'method' => ['GET', 'POST']
    ],
    '/register' => [
        'controller' => 'AuthController',
        'action' => 'register',
        'method' => 'GET'
    ],
    '/register/send-code' => ['controller'=>'AuthController','action'=>'registerEmailCode','method'=>'POST'],
    '/forgot-password' => ['controller'=>'AuthController','action'=>'forgotPassword','method'=>'GET'],
    '/forgot-password/send-code' => ['controller'=>'AuthController','action'=>'forgotPasswordCode','method'=>'POST'],
    '/forgot-password/post' => ['controller'=>'AuthController','action'=>'forgotPasswordPost','method'=>'POST'],
    '/user/profile/password-code' => ['controller'=>'AuthController','action'=>'profilePasswordCode','method'=>'POST','middleware'=>'auth'],
    '/user/profile/password' => ['controller'=>'AuthController','action'=>'profilePasswordPost','method'=>'POST','middleware'=>'auth'],
    '/register/post' => [
        'controller' => 'AuthController',
        'action' => 'registerPost',
        'method' => 'POST'
    ],
    '/logout' => [
        'controller' => 'AuthController',
        'action' => 'logout',
        'method' => 'GET'
    ],
    '/sso/web' => [
        'controller' => 'AuthController',
        'action' => 'webSso',
        'method' => 'GET'
    ],
    '/user/dashboard' => [
        'controller' => 'UserController',
        'action' => 'dashboard',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/dashboard/cloud-usage' => ['controller'=>'UserController','action'=>'dashboardCloudUsage','method'=>'GET','middleware'=>'auth'],
    '/user/team' => [
        'controller' => 'UserController',
        'action' => 'team',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/profile' => [
            'controller' => 'UserController',
            'action' => 'profile',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
        '/user/profile/post' => [
            'controller' => 'UserController',
            'action' => 'profilePost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/user/profile/revoke-desktop' => [
            'controller' => 'UserController',
            'action' => 'revokeDesktopToken',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
    '/admin/users' => [
            'controller' => 'UserAdminController',
            'action' => 'users',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-user' => [
            'controller' => 'UserAdminController',
            'action' => 'addUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-user/post' => [
            'controller' => 'UserAdminController',
            'action' => 'addUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/edit-user/{id}' => [
            'controller' => 'UserAdminController',
            'action' => 'editUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-user/post' => [
            'controller' => 'UserAdminController',
            'action' => 'editUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/delete-user/{userId}' => [
            'controller' => 'UserAdminController',
            'action' => 'deleteUser',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
];
