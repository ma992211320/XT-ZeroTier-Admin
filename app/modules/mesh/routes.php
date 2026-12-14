<?php
// XT 组网助手（设备、时延、分流规则、Linux 接入）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/mesh/controllers/MeshDeviceAdminController.php';
require_once APP_DIR . '/modules/server/controllers/EnrollServerController.php';
require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';

return [
    '/admin/mesh-devices' => ['controller'=>'MeshDeviceAdminController','action'=>'index','method'=>'GET','middleware'=>'admin'],
    '/admin/mesh-devices/live-status' => ['controller'=>'MeshDeviceAdminController','action'=>'liveStatus','method'=>'POST','middleware'=>'admin'],
    '/admin/mesh-devices/command' => ['controller'=>'MeshDeviceAdminController','action'=>'command','method'=>'POST','middleware'=>'admin'],
    '/admin/mesh-devices/command-status' => ['controller'=>'MeshDeviceAdminController','action'=>'commandStatus','method'=>'POST','middleware'=>'admin'],
    '/admin/mesh-devices/delete' => ['controller'=>'MeshDeviceAdminController','action'=>'delete','method'=>'POST','middleware'=>'admin'],
    '/user/mesh-devices' => ['controller'=>'MeshDeviceAdminController','action'=>'index','method'=>'GET','middleware'=>'subadmin'],
    '/user/mesh-devices/live-status' => ['controller'=>'MeshDeviceAdminController','action'=>'liveStatus','method'=>'POST','middleware'=>'subadmin'],
    '/user/mesh-devices/command' => ['controller'=>'MeshDeviceAdminController','action'=>'command','method'=>'POST','middleware'=>'subadmin'],
    '/user/mesh-devices/command-status' => ['controller'=>'MeshDeviceAdminController','action'=>'commandStatus','method'=>'POST','middleware'=>'subadmin'],
    '/user/mesh-devices/delete' => ['controller'=>'MeshDeviceAdminController','action'=>'delete','method'=>'POST','middleware'=>'subadmin'],
        '/install-xtmesh.sh' => [
            'controller' => 'EnrollServerController',
            'action' => 'installMeshScript',
            'method' => 'GET'
        ],
        '/api/mesh-enroll' => [
            'controller' => 'EnrollServerController',
            'action' => 'enrollMesh',
            'method' => 'POST'
        ],
        '/api/desktop/mesh/config' => [
            'controller' => 'DesktopApiController',
            'action' => 'meshConfig',
            'method' => 'GET'
        ],
        '/api/desktop/mesh/latency' => ['controller'=>'DesktopApiController','action'=>'meshLatency','method'=>'POST'],
        '/api/desktop/mesh/choose' => [
            'controller' => 'DesktopApiController',
            'action' => 'meshChoose',
            'method' => 'POST'
        ],
        '/api/desktop/mesh/command-result' => [
            'controller' => 'DesktopApiController',
            'action' => 'meshCommandResult',
            'method' => 'POST'
        ],
        '/api/desktop/mesh/report' => [
            'controller' => 'DesktopApiController',
            'action' => 'meshReport',
            'method' => 'POST'
        ],
];
