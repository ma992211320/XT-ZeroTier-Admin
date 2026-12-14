<?php
require_once dirname(__DIR__, 2) . '/app/modules/account/helpers/UserHierarchy.php';
use App\Helpers\UserHierarchy;

foreach ([
    ['', 'owner@example.test', true],
    ['invalid', 'owner@example.test', true],
    ['owner@example.test', 'OWNER@example.test', true],
    ['owner@example.test', 'ordinary@example.test', false],
] as [$setting, $account, $expected]) {
    putenv('XT_PROTECTED_ACCOUNT_EMAIL=' . $setting);
    if (UserHierarchy::accountDeletionProtected($account) !== $expected) {
        throw new RuntimeException('Protected account deletion policy check failed');
    }
}
echo "Protected account deletion policy checks passed\n";
