<?php
if (session_status() == PHP_SESSION_NONE) {
    session_start();
}

$networkId = $_GET['network_id'] ?? $_POST['network_id'] ?? '';
$memberId = $_GET['member_id'] ?? $_POST['member_id'] ?? '';

if (!empty($networkId) && !is_numeric($networkId)) {
    require_once __DIR__ . '/../../../../../db/Connection.php';
    $db = Connection::getInstance();
    $networkLookup = $db->fetchOne('SELECT id FROM networks WHERE network_id = ?', [$networkId]);
    if ($networkLookup) {
        header('Location: /user/authorize-mobile?network_id=' . urlencode($networkLookup['id']) . '&member_id=' . urlencode($memberId));
        exit;
    }
}

// 登录和网络权限在 UserController::authorizeMobile 里检查
if (!empty($denied)) {
    $error = '网络不存在或没有权限操作该网络';
    $networkId = '';
}

$userTitle = '授权节点';
$userPageHeading = '移动端授权';
$activePage = 'networks';
include APP_DIR . '/modules/account/views/user/layout_start.php';
?>

<div class="user-mobile-auth">
    <?php if (isset($error)): ?>
    <div class="user-alert user-alert-error">
        <i class="bi bi-exclamation-circle-fill"></i>
        <span><?php echo htmlspecialchars($error); ?></span>
    </div>
    <?php endif; ?>

    <?php if (isset($_GET['success'])): ?>
    <div class="user-alert user-alert-success">
        <i class="bi bi-check-circle-fill"></i>
        <span><?php echo htmlspecialchars($_GET['success']); ?></span>
    </div>
    <?php endif; ?>

    <?php if (isset($_GET['error'])): ?>
    <div class="user-alert user-alert-error">
        <i class="bi bi-exclamation-circle-fill"></i>
        <span><?php echo htmlspecialchars($_GET['error']); ?></span>
    </div>
    <?php endif; ?>

    <?php if (!empty($networkId) && !empty($memberId)): ?>
    <?php
        require_once __DIR__ . '/../../../../../db/Connection.php';
        $db = Connection::getInstance();
        $network = $db->fetchOne('SELECT name, network_id, api_url, api_key FROM networks WHERE id = ?', [$networkId]);

        $memberStatus = null;

        if ($network) {
            $dbMember = $db->fetchOne('SELECT authorization_status FROM network_members WHERE network_id = ? AND member_id = ?', [$network['network_id'], $memberId]);

            if ($dbMember) {
                $memberStatus = $dbMember['authorization_status'] ? 'authorized' : null;
            } elseif ($network['api_url'] && $network['api_key']) {
                require_once __DIR__ . '/../../../../common/helpers/ZeroTierApi.php';
                try {
                    $api = new \App\Helpers\ZeroTierApi($network['api_url'], $network['api_key']);
                    $members = $api->getMembers($network['network_id']);
                    foreach ($members as $member) {
                        if ($member['nodeId'] === $memberId) {
                            $memberStatus = isset($member['authorized']) ? ($member['authorized'] ? 'authorized' : null) : null;
                            break;
                        }
                    }
                } catch (Exception $e) {
                }
            }
        }
    ?>
    <div class="user-card">
        <h3 class="user-card-title"><i class="bi bi-shield-check"></i> 授权节点</h3>
        <dl class="user-dl">
            <div class="user-dl-row"><dt>网络名称</dt><dd><?php echo htmlspecialchars($network['name'] ?? '未知'); ?></dd></div>
            <div class="user-dl-row"><dt>网络 ID</dt><dd class="font-mono"><?php echo htmlspecialchars($network['network_id'] ?? $networkId); ?></dd></div>
            <div class="user-dl-row"><dt>成员 ID</dt><dd class="font-mono"><?php echo htmlspecialchars($memberId); ?></dd></div>
        </dl>

        <?php if ($memberStatus === 'authorized'): ?>
        <div class="user-alert user-alert-success">
            <i class="bi bi-check-circle-fill"></i>
            <span>已完成授权操作，该成员已被授权加入网络。</span>
        </div>
        <?php elseif ($memberStatus === 'rejected'): ?>
        <div class="user-alert user-alert-error">
            <i class="bi bi-x-circle-fill"></i>
            <span>已完成拒绝操作，该成员已被拒绝加入网络。如果误操作，请重新申请。</span>
        </div>
        <?php else: ?>
        <form action="/user/authorize-mobile/post" method="post" class="user-mt-4">
            <input type="hidden" name="csrf_token" value="<?php echo htmlspecialchars($csrfToken ?? ''); ?>">
            <input type="hidden" name="network_id" value="<?php echo htmlspecialchars($networkId); ?>">
            <input type="hidden" name="member_id" value="<?php echo htmlspecialchars($memberId); ?>">

            <div class="user-form-group">
                <label class="user-form-label" for="member_name">成员名称</label>
                <input type="text" id="member_name" name="member_name" class="user-form-input" placeholder="请输入成员名称" required>
            </div>

            <div class="user-form-group">
                <span class="user-form-label">授权时间</span>
                <div class="user-radio-group">
                    <label class="user-radio-label"><input type="radio" name="auth_days" value="30" checked> 30 天</label>
                    <label class="user-radio-label"><input type="radio" name="auth_days" value="90"> 90 天</label>
                    <label class="user-radio-label"><input type="radio" name="auth_days" value="365"> 365 天</label>
                    <label class="user-radio-label"><input type="radio" name="auth_days" value="0"> 永久</label>
                </div>
            </div>

            <button type="submit" name="action" value="authorize" class="user-btn user-btn-primary" style="width:100%;margin-bottom:8px;">授权</button>
            <button type="submit" name="action" value="reject" class="user-btn user-btn-danger" style="width:100%;">拒绝授权</button>
        </form>
        <?php endif; ?>
    </div>
    <?php elseif (empty($denied)): ?>
    <div class="user-alert user-alert-error">
        <i class="bi bi-exclamation-circle-fill"></i>
        <span>缺少必要参数，请通过正确的链接访问此页面</span>
    </div>
    <?php endif; ?>
</div>

<?php include APP_DIR . '/modules/account/views/user/layout_end.php'; ?>
