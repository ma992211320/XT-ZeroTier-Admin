<?php
// 服务器与控制器节点（接入、指标、中继）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/server/controllers/ServerAdminController.php';
require_once APP_DIR . '/modules/server/controllers/EnrollServerController.php';
require_once APP_DIR . '/modules/server/controllers/ServerMetricsController.php';

return [
        '/admin/servers' => [
            'controller' => 'ServerAdminController',
            'action' => 'servers',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-server' => [
            'controller' => 'ServerAdminController',
            'action' => 'addServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-server/post' => [
            'controller' => 'ServerAdminController',
            'action' => 'addServerPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/add-server/enroll' => [
            'controller' => 'ServerAdminController',
            'action' => 'addServerEnroll',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/add-server/enroll-status' => [
            'controller' => 'ServerAdminController',
            'action' => 'addServerEnrollStatus',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/install-zt.sh' => [
            'controller' => 'EnrollServerController',
            'action' => 'installScript',
            'method' => 'GET'
        ],
        '/api/enroll-server' => [
            'controller' => 'EnrollServerController',
            'action' => 'enroll',
            'method' => 'POST'
        ],
        '/server-agent.sh' => [
            'controller' => 'ServerMetricsController',
            'action' => 'agentScript',
            'method' => 'GET'
        ],
        '/api/server-metrics' => [
            'controller' => 'ServerMetricsController',
            'action' => 'report',
            'method' => 'POST'
        ],
        '/api/server-agent/relays' => [
            'controller' => 'ServerMetricsController',
            'action' => 'relays',
            'method' => ['GET', 'POST']
        ],
        '/admin/server-metrics' => [
            'controller' => 'ServerAdminController',
            'action' => 'serverMetrics',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/server-agent-command/{id}' => [
            'controller' => 'ServerAdminController',
            'action' => 'serverAgentCommand',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/edit-server/{id}' => [
            'controller' => 'ServerAdminController',
            'action' => 'editServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-server/post' => [
            'controller' => 'ServerAdminController',
            'action' => 'editServerPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/delete-server/{id}' => [
            'controller' => 'ServerAdminController',
            'action' => 'deleteServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/check-server-status/{id}' => [
            'controller' => 'ServerAdminController',
            'action' => 'checkServerStatus',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/servers/{serverId}/networks' => [
            'controller' => 'ServerAdminController',
            'action' => 'serverNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks' => [
            'controller' => 'ServerAdminController',
            'action' => 'getServerNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks/{networkId}/toggle-ipv4' => [
            'controller' => 'ServerAdminController',
            'action' => 'toggleAssignIPv4',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks/{networkId}/delete' => [
            'controller' => 'ServerAdminController',
            'action' => 'deleteNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/temp-network/delete' => [
            'controller' => 'ServerAdminController',
            'action' => 'deleteTempNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/temp-network/adopt' => [
            'controller' => 'ServerAdminController',
            'action' => 'adoptTempNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
];
