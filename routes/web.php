<?php
// 路由配置

// 引入控制器
require APP_DIR . '/controllers/HomeController.php';
require APP_DIR . '/controllers/AuthController.php';
require APP_DIR . '/controllers/UserController.php';
require APP_DIR . '/controllers/AdminController.php';
require APP_DIR . '/controllers/ErrorController.php';
require APP_DIR . '/controllers/PlatformMallController.php';
require APP_DIR . '/controllers/EnrollServerController.php';
require APP_DIR . '/controllers/ServerMetricsController.php';
require APP_DIR . '/controllers/ServerClashctlController.php';
require APP_DIR . '/controllers/AssistApiController.php';
require APP_DIR . '/controllers/AssistUpdateController.php';
require APP_DIR . '/controllers/ProjectsUpdateController.php';
require APP_DIR . '/controllers/AssistTokenAdminController.php';
require_once APP_DIR . '/controllers/AdminSearchController.php';
require APP_DIR . '/controllers/RechargeCodeAdminController.php';
require APP_DIR . '/controllers/RechargeCodeUserController.php';
require APP_DIR . '/controllers/DesktopApiController.php';
require APP_DIR . '/controllers/StoragedLicenseController.php';
require APP_DIR . '/controllers/StoragedAclController.php';
require APP_DIR . '/controllers/StoragedAclAdminController.php';
require APP_DIR . '/controllers/CronController.php';
require APP_DIR . '/controllers/NetworkExitController.php';
require APP_DIR . '/controllers/MeshDeviceAdminController.php';
require APP_DIR . '/controllers/BoxApiController.php';
require APP_DIR . '/controllers/BoxAppAdminController.php';
require APP_DIR . '/controllers/ProjectCloudApiController.php';
require APP_DIR . '/controllers/ProjectCloudAdminController.php';

require_once APP_DIR . '/controllers/AssistAccessController.php';

require_once APP_DIR . '/controllers/AdminAccountController.php';

require_once APP_DIR.'/controllers/RouterController.php';
require_once APP_DIR . '/controllers/UserDeviceController.php';

require_once APP_DIR . '/controllers/PrintBillingController.php';
require_once APP_DIR . '/controllers/MembershipController.php';
require_once APP_DIR . '/controllers/PkgController.php';

// 路由规则
$routes = [
    '/admin/servers/{id}/clashctl' => ['controller'=>'ServerClashctlController','action'=>'page','method'=>'GET','middleware'=>'admin'],
    '/admin/servers/{id}/clashctl/status' => ['controller'=>'ServerClashctlController','action'=>'status','method'=>'GET','middleware'=>'admin'],
    '/admin/servers/{id}/clashctl/command' => ['controller'=>'ServerClashctlController','action'=>'command','method'=>'POST','middleware'=>'admin'],
    '/api/server-agent/clashctl' => ['controller'=>'ServerClashctlController','action'=>'sync','method'=>'POST'],
    '/api/print-billing/register' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/access' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/authorize' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/reserve' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/start' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/finish' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/account' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/share_access' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/owner_users' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/api/print-billing/owner_jobs' => ['controller'=>'PrintBillingController','action'=>'api','method'=>'POST'],
    '/admin/print-billing' => ['controller'=>'PrintBillingController','action'=>'admin','method'=>'GET','middleware'=>'admin'],
    '/admin/print-billing/settings' => ['controller'=>'PrintBillingController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/admin/print-billing/resolve' => ['controller'=>'PrintBillingController','action'=>'resolve','method'=>'POST','middleware'=>'admin'],
    '/user/print-billing' => ['controller'=>'PrintBillingController','action'=>'user','method'=>'GET','middleware'=>'auth'],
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
    '/router-resource/{grant}/{resource}' => ['controller'=>'RouterController','action'=>'consoleResource','method'=>['GET','OPTIONS']],
    '/router-access/{grant}/(.*)' => ['controller'=>'RouterController','action'=>'consoleAccess','method'=>['GET','POST','OPTIONS']],
    '/api/router/login' => ['controller'=>'RouterController','action'=>'login','method'=>'POST'],
    '/api/router/aiCheck' => ['controller'=>'RouterController','action'=>'aiCheck','method'=>'POST'],
    '/api/router/aiResult' => ['controller'=>'RouterController','action'=>'aiResult','method'=>'POST'],
    '/admin/settings/router-ai/save' => ['controller'=>'SettingsAdminController','action'=>'routerAiSave','method'=>'POST','middleware'=>'admin'],
    '/api/router/heartbeat' => ['controller'=>'RouterController','action'=>'heartbeat','method'=>'POST'],
    '/api/router/configure' => ['controller'=>'RouterController','action'=>'configure','method'=>'POST'],
    '/api/router/authorize' => ['controller'=>'RouterController','action'=>'authorize','method'=>'POST'],
    '/api/router/logout' => ['controller'=>'RouterController','action'=>'logout','method'=>'POST'],
    '/api/router/release' => ['controller'=>'RouterController','action'=>'release','method'=>'GET'],
    '/api/router/routeLists' => ['controller'=>'RouterController','action'=>'routeLists','method'=>'GET'],
    '/api/router/relayPoll' => ['controller'=>'RouterController','action'=>'relayPoll','method'=>'GET'],
    '/api/router/relayResult' => ['controller'=>'RouterController','action'=>'relayResult','method'=>'POST'],
    '/admin/routers' => ['controller'=>'RouterController','action'=>'page','method'=>'GET','middleware'=>'admin'],
    '/admin/routers/save' => ['controller'=>'RouterController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/user/routers' => ['controller'=>'RouterController','action'=>'page','method'=>'GET','middleware'=>'auth'],
    '/user/devices' => ['controller' => 'UserDeviceController', 'action' => 'index', 'method' => 'GET', 'middleware' => 'auth'],
    '/user/devices/post' => ['controller' => 'UserDeviceController', 'action' => 'post', 'method' => 'POST', 'middleware' => 'auth'],
    '/user/routers/save' => ['controller'=>'RouterController','action'=>'save','method'=>'POST','middleware'=>'auth'],
    '/user/routers/diagnose' => ['controller'=>'RouterController','action'=>'diagnose','method'=>'POST','middleware'=>'auth'],
    '/api/box/catalog' => ['controller'=>'BoxApiController','action'=>'catalog','method'=>'GET'],
    '/api/box/download' => ['controller'=>'BoxApiController','action'=>'download','method'=>'GET'],
    '/api/box/profile' => ['controller'=>'BoxApiController','action'=>'profile','method'=>'GET'],
    '/api/box/handoff' => ['controller'=>'BoxApiController','action'=>'handoff','method'=>'POST'],
    '/api/pkg/{name}' => ['controller'=>'PkgController','action'=>'download','method'=>'GET'],
    '/api/box/membership/buy' => ['controller'=>'BoxApiController','action'=>'membershipBuy','method'=>'POST'],
    '/admin/box-apps' => ['controller'=>'BoxAppAdminController','action'=>'index','method'=>'GET','middleware'=>'admin'],
    '/admin/box-apps/save' => ['controller'=>'BoxAppAdminController','action'=>'save','method'=>'POST','middleware'=>'admin'],
    '/admin/box-apps/delete' => ['controller'=>'BoxAppAdminController','action'=>'delete','method'=>'POST','middleware'=>'admin'],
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
    '/admin/network-exit/mark' => ['controller'=>'NetworkExitController','action'=>'mark','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/enroll' => ['controller'=>'NetworkExitController','action'=>'enroll','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/linux-enroll' => ['controller'=>'NetworkExitController','action'=>'linuxEnroll','method'=>'POST','middleware'=>'admin'],
    '/admin/network-exit/linux-enroll-status' => ['controller'=>'NetworkExitController','action'=>'linuxEnrollStatus','method'=>'POST','middleware'=>'admin'],
    '/user/network-exit/mode' => ['controller'=>'NetworkExitController','action'=>'mode','method'=>'POST','middleware'=>'auth'],
    '/admin/network-exit/enroll-status' => ['controller'=>'NetworkExitController','action'=>'enrollStatus','method'=>'POST','middleware'=>'admin'],
    '/user/network-exit/choose' => ['controller'=>'NetworkExitController','action'=>'choose','method'=>'POST','middleware'=>'auth'],
    '/router-console/{id}/(.*)' => ['controller'=>'RouterController','action'=>'console','method'=>['GET','POST'],'middleware'=>'auth'],

    '/admin/settings/mail/save' => ['controller'=>'SettingsAdminController','action'=>'mailSave','method'=>'POST','middleware'=>'admin'],
    '/admin/settings/mail/test' => ['controller'=>'SettingsAdminController','action'=>'mailTest','method'=>'POST','middleware'=>'admin'],
    '/admin/account/profile' => ['controller'=>'AdminAccountController','action'=>'profile','method'=>'GET','middleware'=>'admin'],
    '/admin/account/email/code' => ['controller'=>'AdminAccountController','action'=>'emailCode','method'=>'POST','middleware'=>'admin'],
    '/admin/account/email/post' => ['controller'=>'AdminAccountController','action'=>'emailPost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/profile/post' => ['controller'=>'AdminAccountController','action'=>'profilePost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/password' => ['controller'=>'AdminAccountController','action'=>'password','method'=>'GET','middleware'=>'admin'],
    '/admin/account/password/post' => ['controller'=>'AdminAccountController','action'=>'passwordPost','method'=>'POST','middleware'=>'admin'],
    '/admin/account/devices' => ['controller'=>'AdminAccountController','action'=>'devices','method'=>'GET','middleware'=>'admin'],
    '/admin/account/devices/revoke' => ['controller'=>'AdminAccountController','action'=>'revoke','method'=>'POST','middleware'=>'admin'],
    '/admin/account/logout' => ['controller'=>'AdminAccountController','action'=>'logout','method'=>'POST','middleware'=>'admin'],

    '/api/assist/access/bootstrap' => ['controller'=>'AssistAccessController','action'=>'bootstrap','method'=>'GET'],
    '/api/assist/access/login' => ['controller'=>'AssistAccessController','action'=>'login','method'=>'POST'],
    '/api/assist/access/logout' => ['controller'=>'AssistAccessController','action'=>'logout','method'=>'POST'],
    '/api/assist/access/status' => ['controller'=>'AssistAccessController','action'=>'status','method'=>'POST'],
    '/api/assist/access/activate' => ['controller'=>'AssistAccessController','action'=>'activate','method'=>'POST'],
    '/assist-activate' => ['controller'=>'AssistAccessController','action'=>'landing','method'=>'GET'],
    '/admin/assist-access' => ['controller'=>'AssistAccessController','action'=>'admin','method'=>'GET','middleware'=>'admin'],
    '/admin/assist-access/post' => ['controller'=>'AssistAccessController','action'=>'admin','method'=>'POST','middleware'=>'admin'],

    // 官网公开页
    '/' => [
        'controller' => 'HomeController',
        'action' => 'index',
        'method' => 'GET'
    ],
    '/repair' => [
        'controller' => 'HomeController',
        'action' => 'repair',
        'method' => 'GET'
    ],
    '/projects' => [
        'controller' => 'HomeController',
        'action' => 'projects',
        'method' => 'GET'
    ],
    '/console' => [
        'controller' => 'HomeController',
        'action' => 'console',
        'method' => 'GET'
    ],
    '/printer' => [
        'controller' => 'HomeController',
        'action' => 'printer',
        'method' => 'GET'
    ],
    '/projects-guide' => [
        'controller' => 'HomeController',
        'action' => 'projectsGuide',
        'method' => 'GET'
    ],
    '/repair-guide' => [
        'controller' => 'HomeController',
        'action' => 'repairGuide',
        'method' => 'GET'
    ],
    '/console-guide' => [
        'controller' => 'HomeController',
        'action' => 'consoleGuide',
        'method' => 'GET'
    ],
    '/printer-guide' => [
        'controller' => 'HomeController',
        'action' => 'printerGuide',
        'method' => 'GET'
    ],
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
    '/download-pkg' => [
        'controller' => 'HomeController',
        'action' => 'downloadPkg',
        'method' => 'GET'
    ],
    '/download' => [
        'controller' => 'HomeController',
        'action' => 'download',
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
    '/download-assist-setup' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistSetup',
        'method' => ['GET', 'HEAD']
    ],
    '/download-assist-portable' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistPortable',
        'method' => ['GET', 'HEAD']
    ],
    '/download-assist-beta' => [
        'controller' => 'HomeController',
        'action' => 'downloadAssistBeta',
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
    
    // 认证路由
    '/login' => [
        'controller' => 'AuthController',
        'action' => 'login',
        'method' => 'GET'
    ],
    '/login/post' => [
        'controller' => 'AuthController',
        'action' => 'loginPost',
        'method' => 'POST'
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
    '/api/desktop/register-code' => ['controller'=>'DesktopApiController','action'=>'registerEmailCode','method'=>'POST'],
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
    '/cron/run' => [
        'controller' => 'CronController',
        'action' => 'run',
        'method' => 'GET'
    ],
    
    // 用户路由
    '/user/dashboard' => [
        'controller' => 'UserController',
        'action' => 'dashboard',
        'method' => 'GET',
        'middleware' => 'auth'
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
    '/user/team' => [
        'controller' => 'UserController',
        'action' => 'team',
        'method' => 'GET',
        'middleware' => 'auth'
    ],
    '/user/recharge-user' => [
        'controller' => 'UserController',
        'action' => 'rechargeUser',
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
    
    // 管理员路由
    '/admin/dashboard' => [
        'controller' => 'AdminController',
        'action' => 'dashboard',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/users' => [
            'controller' => 'AdminController',
            'action' => 'users',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-user' => [
            'controller' => 'AdminController',
            'action' => 'addUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-user/post' => [
            'controller' => 'AdminController',
            'action' => 'addUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/edit-user/{id}' => [
            'controller' => 'AdminController',
            'action' => 'editUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-user/post' => [
            'controller' => 'AdminController',
            'action' => 'editUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/user-exit-traffic/{id}' => [
            'controller' => 'AdminController',
            'action' => 'userExitTraffic',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/user-exit-traffic/post' => [
            'controller' => 'AdminController',
            'action' => 'userExitTrafficPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
    '/admin/networks' => [
        'controller' => 'AdminController',
        'action' => 'networks',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/network-status' => [
        'controller' => 'AdminController',
        'action' => 'networkStatus',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
    '/admin/settings' => [
        'controller' => 'AdminController',
        'action' => 'settings',
        'method' => 'GET',
        'middleware' => 'admin'
    ],
        '/admin/settings/post' => [
            'controller' => 'AdminController',
            'action' => 'settingsPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall' => [
            'controller' => 'AdminController',
            'action' => 'platformMall',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/add' => [
            'controller' => 'AdminController',
            'action' => 'platformMallAdd',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/add/post' => [
            'controller' => 'AdminController',
            'action' => 'platformMallAddPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/edit/{id}' => [
            'controller' => 'AdminController',
            'action' => 'platformMallEdit',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/edit/post' => [
            'controller' => 'AdminController',
            'action' => 'platformMallEditPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/delete/{id}' => [
            'controller' => 'AdminController',
            'action' => 'platformMallDelete',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/platform-mall/toggle/{id}' => [
            'controller' => 'AdminController',
            'action' => 'platformMallToggle',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}' => [
            'controller' => 'AdminController',
            'action' => 'networkDetail',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-network/{id}' => [
            'controller' => 'AdminController',
            'action' => 'editNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-network/post' => [
            'controller' => 'AdminController',
            'action' => 'editNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/recharge-user/{id}' => [
            'controller' => 'AdminController',
            'action' => 'rechargeUser',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/recharge-user/post' => [
            'controller' => 'AdminController',
            'action' => 'rechargeUserPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/servers' => [
            'controller' => 'AdminController',
            'action' => 'servers',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-server' => [
            'controller' => 'AdminController',
            'action' => 'addServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/add-server/post' => [
            'controller' => 'AdminController',
            'action' => 'addServerPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/add-server/enroll' => [
            'controller' => 'AdminController',
            'action' => 'addServerEnroll',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/add-server/enroll-status' => [
            'controller' => 'AdminController',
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
        '/install-exit.sh' => [
            'controller' => 'EnrollServerController',
            'action' => 'installExitScript',
            'method' => 'GET'
        ],
        '/api/exit-enroll' => [
            'controller' => 'EnrollServerController',
            'action' => 'enrollExit',
            'method' => 'POST'
        ],
        '/api/server-agent/exit-ready' => [
            'controller' => 'ServerMetricsController',
            'action' => 'exitReady',
            'method' => 'POST'
        ],
        '/api/server-agent/exits' => [
            'controller' => 'ServerMetricsController',
            'action' => 'exits',
            'method' => ['GET', 'POST']
        ],
        '/api/server-agent/relays' => [
            'controller' => 'ServerMetricsController',
            'action' => 'relays',
            'method' => ['GET', 'POST']
        ],
        '/admin/server-metrics' => [
            'controller' => 'AdminController',
            'action' => 'serverMetrics',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/server-agent-command/{id}' => [
            'controller' => 'AdminController',
            'action' => 'serverAgentCommand',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/networks/{nwid}/ip-names' => [
            'controller' => 'AssistApiController',
            'action' => 'ipNames',
            'method' => 'GET'
        ],
        '/api/networks/{nwid}/enroll' => [
            'controller' => 'AssistApiController',
            'action' => 'enroll',
            'method' => 'POST'
        ],
        '/api/assist/latest' => [
            'controller' => 'AssistUpdateController',
            'action' => 'latest',
            'method' => 'GET'
        ],
        '/api/projects/latest' => [
            'controller' => 'ProjectsUpdateController',
            'action' => 'latest',
            'method' => 'GET'
        ],
        '/api/desktop/login' => [
            'controller' => 'DesktopApiController',
            'action' => 'login',
            'method' => 'POST'
        ],
        '/api/desktop/register' => [
            'controller' => 'DesktopApiController',
            'action' => 'register',
            'method' => 'POST'
        ],
        '/api/desktop/me' => [
            'controller' => 'DesktopApiController',
            'action' => 'me',
            'method' => 'GET'
        ],
        '/api/desktop/session/zerotier' => [
            'controller' => 'DesktopApiController',
            'action' => 'sessionZerotier',
            'method' => 'POST'
        ],
        '/api/desktop/logout' => [
            'controller' => 'DesktopApiController',
            'action' => 'logout',
            'method' => 'POST'
        ],
        '/api/desktop/web-ticket' => [
            'controller' => 'DesktopApiController',
            'action' => 'webTicket',
            'method' => 'POST'
        ],
        '/api/desktop/products' => [
            'controller' => 'DesktopApiController',
            'action' => 'products',
            'method' => 'GET'
        ],
        '/api/desktop/networks/check-name' => [
            'controller' => 'DesktopApiController',
            'action' => 'checkName',
            'method' => 'POST'
        ],
        '/api/desktop/purchase' => [
            'controller' => 'DesktopApiController',
            'action' => 'purchase',
            'method' => 'POST'
        ],
        '/api/desktop/networks' => [
            'controller' => 'DesktopApiController',
            'action' => 'networks',
            'method' => 'GET'
        ],
        '/api/desktop/usb/report' => [
            'controller' => 'DesktopApiController',
            'action' => 'usbReport',
            'method' => 'POST'
        ],
        '/api/desktop/usb/forget' => [
            'controller' => 'DesktopApiController',
            'action' => 'usbForget',
            'method' => 'POST'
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
        '/api/desktop/recharge-code' => [
            'controller' => 'DesktopApiController',
            'action' => 'redeemCode',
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
        '/api/desktop/networks/{nwid}/authorize-self' => [
            'controller' => 'DesktopApiController',
            'action' => 'authorizeSelf',
            'method' => 'POST'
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
        '/api/desktop/software/pmcloud/mirror/list' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorList','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/init' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorInit','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/complete' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorComplete','method'=>'POST'],
        '/api/desktop/software/pmcloud/mirror/drop' => ['controller'=>'ProjectCloudApiController','action'=>'mirrorDrop','method'=>'POST'],
        '/admin/search' => [
            'controller' => 'AdminSearchController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assist-tokens' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'index',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assist-tokens/issue' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'issue',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/assist-tokens/revoke' => [
            'controller' => 'AssistTokenAdminController',
            'action' => 'revoke',
            'method' => 'POST',
            'middleware' => 'admin'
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
        '/admin/project-cloud/save' => ['controller'=>'ProjectCloudAdminController','action'=>'save','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/plans' => ['controller'=>'ProjectCloudAdminController','action'=>'savePlans','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/traffic' => ['controller'=>'ProjectCloudAdminController','action'=>'saveTraffic','method'=>'POST','middleware'=>'admin'],
        '/admin/project-cloud/diagnose' => ['controller'=>'ProjectCloudAdminController','action'=>'diagnose','method'=>'POST','middleware'=>'admin'],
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
        '/admin/edit-server/{id}' => [
            'controller' => 'AdminController',
            'action' => 'editServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/edit-server/post' => [
            'controller' => 'AdminController',
            'action' => 'editServerPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/delete-server/{id}' => [
            'controller' => 'AdminController',
            'action' => 'deleteServer',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/check-server-status/{id}' => [
            'controller' => 'AdminController',
            'action' => 'checkServerStatus',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/servers/{serverId}/networks' => [
            'controller' => 'AdminController',
            'action' => 'serverNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks' => [
            'controller' => 'AdminController',
            'action' => 'getServerNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks/{networkId}/toggle-ipv4' => [
            'controller' => 'AdminController',
            'action' => 'toggleAssignIPv4',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/networks/{networkId}/delete' => [
            'controller' => 'AdminController',
            'action' => 'deleteNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/temp-network/delete' => [
            'controller' => 'AdminController',
            'action' => 'deleteTempNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/servers/{serverId}/temp-network/adopt' => [
            'controller' => 'AdminController',
            'action' => 'adoptTempNetwork',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/create-network' => [
            'controller' => 'AdminController',
            'action' => 'createNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/create-network/post' => [
            'controller' => 'AdminController',
            'action' => 'createNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/create-network/preview-pool' => [
            'controller' => 'AdminController',
            'action' => 'createNetworkPreviewPool',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/create-network/check-name' => [
            'controller' => 'AdminController',
            'action' => 'createNetworkCheckName',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/unassigned-networks/adopt/{id}' => [
            'controller' => 'AdminController',
            'action' => 'adoptUnassigned',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/unassigned-networks' => [
            'controller' => 'AdminController',
            'action' => 'unassignedNetworks',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assign-network/{id}' => [
            'controller' => 'AdminController',
            'action' => 'assignNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/assign-network/post' => [
            'controller' => 'AdminController',
            'action' => 'assignNetworkPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/ip-pool-config/{id}' => [
            'controller' => 'AdminController',
            'action' => 'ipPoolConfig',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/ip-pool-config/post' => [
            'controller' => 'AdminController',
            'action' => 'ipPoolConfigPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/test-network/{id}' => [
            'controller' => 'AdminController',
            'action' => 'testNetwork',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/routes' => [
            'controller' => 'AdminController',
            'action' => 'networkRoutes',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools' => [
            'controller' => 'AdminController',
            'action' => 'ipPools',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools/add' => [
            'controller' => 'AdminController',
            'action' => 'addIpPool',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/network-detail/{id}/ip-pools/delete/{poolStart}/{poolEnd}' => [
            'controller' => 'AdminController',
            'action' => 'deleteIpPool',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes' => [
            'controller' => 'AdminController',
            'action' => 'getNetworkRoutes',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes/add' => [
            'controller' => 'AdminController',
            'action' => 'addNetworkRoute',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/api/admin/network/{id}/routes/delete' => [
            'controller' => 'AdminController',
            'action' => 'deleteNetworkRoute',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/delete-user/{userId}' => [
            'controller' => 'AdminController',
            'action' => 'deleteUser',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/network-notification/{id}' => [
            'controller' => 'AdminController',
            'action' => 'networkNotification',
            'method' => 'GET',
            'middleware' => 'admin'
        ],
        '/admin/network-notification/post' => [
            'controller' => 'AdminController',
            'action' => 'networkNotificationPost',
            'method' => 'POST',
            'middleware' => 'admin'
        ],
        '/admin/cron-notification' => [
            'controller' => 'AdminController',
            'action' => 'cronNotification',
            'method' => 'GET',
            'middleware' => 'admin'
        ],

];

require_once APP_DIR . '/helpers/RemoteAccountRollout.php';
if (App\Helpers\RemoteAccountRollout::enabled()) {
    require_once APP_DIR . '/controllers/RemoteAccountApiController.php';
    foreach (['devices' => 'GET', 'challenge' => 'POST', 'enroll' => 'POST', 'rename' => 'POST'] as $action => $method) {
        $routes['/api/box/remote/' . $action] = [
            'controller' => 'RemoteAccountApiController',
            'action' => $action,
            'method' => $method,
        ];
    }
}


// 处理请求
$requestUri = $_SERVER['REQUEST_URI'];
$requestMethod = $_SERVER['REQUEST_METHOD'];

// 移除查询字符串
$requestUri = strtok($requestUri, '?');

// 匹配路由
$matched = false;
foreach ($routes as $route => $config) {
    // 处理带参数的路由
    $routePattern = preg_replace('/\{([^}]+)\}/', '([^/]+)', $route);
    $routePattern = '#^' . $routePattern . '$#';
    
    if (preg_match($routePattern, $requestUri, $matches) && (is_array($config['method']) ? in_array($requestMethod, $config['method']) : $config['method'] === $requestMethod)) {
        // 检查中间件
        if (isset($config['middleware'])) {
            require APP_DIR . '/middlewares/' . ucfirst($config['middleware']) . 'Middleware.php';
            $middlewareClass = ucfirst($config['middleware']) . 'Middleware';
            $middleware = new $middlewareClass();
            if (!$middleware->handle()) {
                exit;
            }
        }
        
        // 调用控制器
        $controllerClass = $config['controller'];
        $action = $config['action'];
        $controller = new $controllerClass();
        
        // 提取参数
        array_shift($matches); // 移除完整匹配
        if (!empty($matches)) {
            $controller->$action(...$matches);
        } else {
            $controller->$action();
        }
        
        $matched = true;
        break;
    }
}

// 404处理
if (!$matched) {
    require APP_DIR . '/controllers/ErrorController.php';
    $controller = new ErrorController();
    $controller->notFound();
}
