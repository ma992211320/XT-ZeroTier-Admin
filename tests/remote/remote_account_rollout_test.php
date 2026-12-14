<?php
require __DIR__ . '/../../app/modules/remote/helpers/RemoteAccountRollout.php';

use App\Helpers\RemoteAccountRollout;

$original = [];
foreach (['XT_REMOTE_ACCOUNTS_ENABLED', 'XT_REMOTE_PILOT_IDS'] as $key) {
    $original[$key] = getenv($key);
}
function checkRollout(bool $condition): void {
    if (!$condition) { throw new RuntimeException('Remote account rollout isolation failed'); }
}
try {
    putenv('XT_REMOTE_ACCOUNTS_ENABLED');
    putenv('XT_REMOTE_PILOT_IDS');
    checkRollout(!RemoteAccountRollout::enabled() && !RemoteAccountRollout::allows(4));
    putenv('XT_REMOTE_PILOT_IDS=4');
    checkRollout(RemoteAccountRollout::enabled() && RemoteAccountRollout::allows(4));
    checkRollout(!RemoteAccountRollout::allows(0) && !RemoteAccountRollout::allows(3) && !RemoteAccountRollout::allows(5));
    foreach (['04', '4,', '4,0', '4,*', '4 5', "4\n"] as $invalid) {
        putenv('XT_REMOTE_PILOT_IDS='.$invalid);
        checkRollout(!RemoteAccountRollout::enabled() && !RemoteAccountRollout::allows(4));
    }
    putenv('XT_REMOTE_ACCOUNTS_ENABLED=1');
    checkRollout(RemoteAccountRollout::allows(4) && RemoteAccountRollout::allows(5) && !RemoteAccountRollout::allows(0));
    echo "PASS: pilot account isolation, invalid configuration denied, global opt-in\n";
} finally {
    foreach ($original as $key => $value) {
        putenv($value === false ? $key : $key.'='.$value);
    }
}
