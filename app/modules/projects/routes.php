<?php
// XT 项目管理（储存端、用户端、项目云）
// 由 routes/web.php 合并全部模块的路由；新增路由写在这里，不改 routes/web.php。

require_once APP_DIR . '/modules/site/controllers/HomeController.php';
require_once APP_DIR . '/modules/projects/controllers/StoragedLicenseController.php';
require_once APP_DIR . '/modules/projects/controllers/StoragedAclController.php';
require_once APP_DIR . '/modules/projects/controllers/ProjectsUpdateController.php';
require_once APP_DIR . '/modules/desktop/controllers/DesktopApiController.php';
require_once APP_DIR . '/modules/projects/controllers/ProjectCloudApiController.php';
require_once APP_DIR . '/modules/projects/controllers/StoragedAclAdminController.php';
require_once APP_DIR . '/modules/projects/controllers/ProjectCloudAdminController.php';
require_once APP_DIR . '/modules/projects/controllers/ProjectCloudWebController.php';
require_once APP_DIR . '/modules/projects/controllers/CloudFilesAdminController.php';
require_once APP_DIR . '/modules/projects/controllers/ProjectRelayApiController.php';

return [
    '/projects' => [
        'controller' => 'HomeController',
        'action' => 'projects',
        'method' => 'GET'
    ],
    '/projects-guide' => [
        'controller' => 'HomeController',
        'action' => 'projectsGuide',
        'method' => 'GET'
    ],
    '/projects-download' => [
        'controller' => 'HomeController',
        'action' => 'projectsDownload',
        'method' => 'GET'
    ],
    '/projects-download-beta' => [
        'controller' => 'HomeController',
        'action' => 'projectsDownloadBeta',
        'method' => 'GET'
    ],
    '/projects-faq' => [
        'controller' => 'HomeController',
        'action' => 'projectsFaq',
        'method' => 'GET'
    ],
    '/projects-changelog' => [
        'controller' => 'HomeController',
        'action' => 'projectsChangelog',
        'method' => 'GET'
    ],
    '/download-storaged-setup' => [
        'controller' => 'HomeController',
        'action' => 'downloadStoragedSetup',
        'method' => ['GET', 'HEAD']
    ],
    '/download-storaged-portable' => [
        'controller' => 'HomeController',
        'action' => 'downloadStoragedPortable',
        'method' => ['GET', 'HEAD']
    ],
    '/download-storaged-beta-setup' => [
        'controller' => 'HomeController',
        'action' => 'downloadStoragedBetaSetup',
        'method' => ['GET', 'HEAD']
    ],
    '/download-storaged-beta-portable' => [
        'controller' => 'HomeController',
        'action' => 'downloadStoragedBetaPortable',
        'method' => ['GET', 'HEAD']
    ],
        '/user/storaged-license' => [
            'controller' => 'StoragedLicenseController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
        '/user/storaged-license/unbind' => [
            'controller' => 'StoragedLicenseController',
            'action' => 'unbindPost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/user/storaged-members' => [
            'controller' => 'StoragedAclController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'auth'
        ],
        '/user/storaged-members/approve' => [
            'controller' => 'StoragedAclController',
            'action' => 'approvePost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/user/storaged-members/perms' => [
            'controller' => 'StoragedAclController',
            'action' => 'permsPost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/user/storaged-members/revoke' => [
            'controller' => 'StoragedAclController',
            'action' => 'revokePost',
            'method' => 'POST',
            'middleware' => 'auth'
        ],
        '/user/storaged-members/cmd' => ['controller'=>'StoragedAclController','action'=>'cmdPost','method'=>'POST','middleware'=>'auth'],
        '/user/storaged-members/cmd-status' => ['controller'=>'StoragedAclController','action'=>'cmdStatus','method'=>'GET','middleware'=>'auth'],
        '/user/storaged-members/remote-update' => ['controller'=>'StoragedAclController','action'=>'remoteUpdatePost','method'=>'POST','middleware'=>'auth'],
        '/user/storaged-members/cloud-plan' => ['controller'=>'StoragedAclController','action'=>'cloudPlanPost','method'=>'POST','middleware'=>'auth'],
        '/user/storaged-members/cloud-traffic' => ['controller'=>'StoragedAclController','action'=>'cloudTrafficPost','method'=>'POST','middleware'=>'auth'],
        '/user/storaged-members/cloud-unlock' => ['controller'=>'StoragedAclController','action'=>'cloudUnlockPost','method'=>'POST','middleware'=>'auth'],
        '/user/storaged-members/cloud-retain' => ['controller'=>'StoragedAclController','action'=>'cloudRetainPost','method'=>'POST','middleware'=>'auth'],
    // 用户中心「云端文件」：只读浏览、预览、下载有云端副本的文件
    '/user/cloud-files' => ['controller'=>'ProjectCloudWebController','action'=>'index','method'=>'GET','middleware'=>'auth'],
    '/user/cloud-files/api' => ['controller'=>'ProjectCloudWebController','action'=>'api','method'=>'POST','middleware'=>'auth'],
    '/user/cloud-files/download' => ['controller'=>'ProjectCloudWebController','action'=>'download','method'=>['GET','HEAD'],'middleware'=>'auth'],
    '/user/cloud-files/inline' => ['controller'=>'ProjectCloudWebController','action'=>'inline','method'=>['GET','HEAD'],'middleware'=>'auth'],
    '/user/cloud-files/zip' => ['controller'=>'ProjectCloudWebController','action'=>'zip','method'=>['GET','HEAD'],'middleware'=>'auth'],
        '/api/projects/latest' => [
            'controller' => 'ProjectsUpdateController',
            'action' => 'latest',
            'method' => 'GET'
        ],
        '/api/desktop/software/license' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareLicense',
            'method' => 'GET'
        ],
        '/api/desktop/software/activate' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareActivate',
            'method' => 'POST'
        ],
        '/api/desktop/software/ticket' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareTicket',
            'method' => 'POST'
        ],
        '/api/desktop/software/startup-status' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareStartupStatus',
            'method' => 'POST'
        ],
        '/api/desktop/software/acl-sync' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareAclSync',
            'method' => 'POST'
        ],
        '/api/desktop/software/acl-wait' => ['controller' => 'DesktopApiController', 'action' => 'softwareAclWait', 'method' => 'POST'],
        '/api/desktop/software/identity' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareIdentity',
            'method' => 'POST'
        ],
        '/api/desktop/software/unbind' => [
            'controller' => 'DesktopApiController',
            'action' => 'softwareUnbind',
            'method' => 'POST'
        ],
        '/api/desktop/project-connection-diagnostics' => ['controller'=>'DesktopApiController','action'=>'projectConnectionDiagnostics','method'=>'POST'],
        '/api/projects/relay/host' => ['controller'=>'ProjectRelayApiController','action'=>'host','method'=>'POST'],
        '/api/projects/relay/client' => ['controller'=>'ProjectRelayApiController','action'=>'client','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/retain' => ['controller'=>'ProjectCloudApiController','action'=>'scanRetain','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/begin' => ['controller'=>'ProjectCloudApiController','action'=>'scanBegin','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/init' => ['controller'=>'ProjectCloudApiController','action'=>'scanInit','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/reuse' => ['controller'=>'ProjectCloudApiController','action'=>'scanReuse','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/complete' => ['controller'=>'ProjectCloudApiController','action'=>'scanComplete','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/entries' => ['controller'=>'ProjectCloudApiController','action'=>'scanEntries','method'=>'POST'],
        '/api/desktop/software/pmcloud/scan/commit' => ['controller'=>'ProjectCloudApiController','action'=>'scanCommit','method'=>'POST'],
        '/api/desktop/pmcloud/scan/shares' => ['controller'=>'ProjectCloudApiController','action'=>'scanShares','method'=>'POST'],
        '/api/desktop/pmcloud/scan/list' => ['controller'=>'ProjectCloudApiController','action'=>'scanList','method'=>'POST'],
        '/api/desktop/pmcloud/scan/download' => ['controller'=>'ProjectCloudApiController','action'=>'scanDownload','method'=>'GET'],
        '/api/desktop/pmcloud/status' => ['controller'=>'ProjectCloudApiController','action'=>'status','method'=>'POST'],
        '/api/desktop/pmcloud/upload/init' => ['controller'=>'ProjectCloudApiController','action'=>'uploadInit','method'=>'POST'],
        '/api/desktop/pmcloud/upload/complete' => ['controller'=>'ProjectCloudApiController','action'=>'uploadComplete','method'=>'POST'],
        '/api/desktop/pmcloud/upload/abort' => ['controller'=>'ProjectCloudApiController','action'=>'uploadAbort','method'=>'POST'],
        '/api/desktop/pmcloud/upload/states' => ['controller'=>'ProjectCloudApiController','action'=>'uploadStates','method'=>'POST'],
        '/api/desktop/pmcloud/list' => ['controller'=>'ProjectCloudApiController','action'=>'listDir','method'=>'POST'],
        '/api/desktop/pmcloud/download' => ['controller'=>'ProjectCloudApiController','action'=>'download','method'=>'GET'],
        '/api/desktop/pmcloud/speedtest' => ['controller'=>'ProjectCloudApiController','action'=>'speedTest','method'=>'POST'],
        '/api/desktop/pmcloud/speedtest/done' => ['controller'=>'ProjectCloudApiController','action'=>'speedTestDone','method'=>'POST'],
        '/api/desktop/pmcloud/project/create' => ['controller'=>'ProjectCloudApiController','action'=>'createProject','method'=>'POST'],
        '/api/desktop/software/pmcloud/project/created' => ['controller'=>'ProjectCloudApiController','action'=>'storageProjectCreated','method'=>'POST'],
        '/api/desktop/software/pmcloud/sync' => ['controller'=>'ProjectCloudApiController','action'=>'storageSync','method'=>'POST'],
        '/api/desktop/software/pmcloud/landed' => ['controller'=>'ProjectCloudApiController','action'=>'storageLanded','method'=>'POST'],
        '/api/desktop/software/pmcloud/fetch' => ['controller'=>'ProjectCloudApiController','action'=>'storageFetch','method'=>'GET'],
        '/api/desktop/software/pmcloud/plans' => ['controller'=>'ProjectCloudApiController','action'=>'plans','method'=>'POST'],
        '/api/desktop/pmcloud/plan/buy' => ['controller'=>'ProjectCloudApiController','action'=>'planBuy','method'=>'POST'],
        '/api/desktop/pmcloud/traffic/buy' => ['controller'=>'ProjectCloudApiController','action'=>'trafficBuy','method'=>'POST'],
        '/api/desktop/pmcloud/traffic/cancel' => ['controller'=>'ProjectCloudApiController','action'=>'trafficCancel','method'=>'POST'],
        '/api/desktop/pmcloud/plan/cancel' => ['controller'=>'ProjectCloudApiController','action'=>'planCancel','method'=>'POST'],
        '/api/desktop/software/pmcloud/retain' => ['controller'=>'ProjectCloudApiController','action'=>'setRetain','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/page' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorPage','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/head' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorHead','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/move' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorMove','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/drop-page' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorDropPage','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/list' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorList','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/init' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorInit','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/complete' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorComplete','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/drop' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorDrop','method'=>'POST'],
        '/admin/storaged-members' => [
            'controller' => 'StoragedAclAdminController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/storaged-members/cmd' => ['controller'=>'StoragedAclAdminController','action'=>'cmdPost','method'=>'POST','middleware'=>'admin'],
        '/admin/storaged-members/cmd-status' => ['controller'=>'StoragedAclAdminController','action'=>'cmdStatus','method'=>'GET','middleware'=>'admin'],
        '/admin/storaged-members/remote-update' => ['controller'=>'StoragedAclAdminController','action'=>'remoteUpdatePost','method'=>'POST','middleware'=>'admin'],
        '/admin/storaged-members/approve' => [
            'controller' => 'StoragedAclAdminController',
            'action' => 'approvePost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/storaged-members/perms' => [
            'controller' => 'StoragedAclAdminController',
            'action' => 'permsPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/storaged-members/revoke' => [
            'controller' => 'StoragedAclAdminController',
            'action' => 'revokePost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/project-cloud' => ['controller'=>'ProjectCloudAdminController','action'=>'index','method'=>'GET','middleware'=>'admin'],
        '/admin/project-cloud/statistics' => ['controller'=>'ProjectCloudAdminController','action'=>'statistics','method'=>'GET','middleware'=>'admin'],
        '/admin/project-cloud/save' => ['controller'=>'ProjectCloudAdminController','action'=>'save','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/plans' => ['controller'=>'ProjectCloudAdminController','action'=>'savePlans','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/traffic' => ['controller'=>'ProjectCloudAdminController','action'=>'saveTraffic','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/diagnose' => ['controller'=>'ProjectCloudAdminController','action'=>'diagnose','method'=>'POST','middleware'=>'admin'],
        // 后台「云端文件」：按客户的目录结构浏览 COS 上的文件（只读），对账、清理孤儿对象
        '/admin/project-cloud/files' => ['controller'=>'CloudFilesAdminController','action'=>'api','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/file' => ['controller'=>'CloudFilesAdminController','action'=>'download','method'=>['GET','HEAD'],'middleware'=>'admin'],
        '/admin/project-cloud/inline' => ['controller'=>'CloudFilesAdminController','action'=>'inline','method'=>['GET','HEAD'],'middleware'=>'admin'],
        '/admin/project-cloud/zip' => ['controller'=>'CloudFilesAdminController','action'=>'zip','method'=>['GET','HEAD'],'middleware'=>'admin'],
];
