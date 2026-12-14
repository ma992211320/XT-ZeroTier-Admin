<?php

declare(strict_types=1);

require_once DB_DIR . '/Connection.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/Security.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCode.php';
require_once APP_DIR . '/modules/membership/helpers/RechargeCodeException.php';

use App\Helpers\Schema;
use App\Helpers\Security;
use App\Helpers\RechargeCode;
use App\Helpers\RechargeCodeException;

/**
 * 最高管理员：批量生成充值卡密、再复制未用明文、补出无明文旧码、作废未用码。
 * 模块：充值卡密。
 */
class RechargeCodeAdminController
{
    /** @var Connection */
    private $db;

    public function __construct()
    {
        $this->db = Connection::getInstance();
        Schema::ensure($this->db);
    }

    /**
     * 列表与生成表单。
     */
    public function index(): void
    {
        $this->render();
    }

    /**
     * 按面额与张数生成一批。
     */
    public function generate(): void
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
            return;
        }

        try {
            $issued = RechargeCode::generate(
                $this->db,
                $_POST['amount'] ?? '',
                $_POST['count'] ?? 0,
                (string) ($_POST['note'] ?? ''),
                (int) ($_SESSION['user']['id'] ?? 0)
            );
        } catch (RechargeCodeException $e) {
            $this->render(['flashError' => $e->getMessage()]);
            return;
        }

        Security::log(
            '生成充值卡密 batch=' . $issued['batch_id']
            . ' count=' . $issued['count']
            . ' amount=' . $issued['amount']
        );

        $this->render([
            'issuedBatchId' => $issued['batch_id'],
            'issuedAmount' => $issued['amount'],
            'issuedCodes' => $issued['codes'],
        ]);
    }

    /**
     * 作废一张未使用卡密。
     */
    public function revoke(): void
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
            return;
        }

        $id = (int) ($_POST['id'] ?? 0);
        try {
            RechargeCode::revokeUnused($this->db, $id);
        } catch (RechargeCodeException $e) {
            $this->render(['flashError' => $e->getMessage()]);
            return;
        }

        Security::log('作废充值卡密 id=' . $id);
        header('Location: /admin/recharge-codes');
        exit;
    }

    /**
     * 单张未使用卡密换发新明文。
     */
    public function reissue(): void
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
            return;
        }

        try {
            $one = RechargeCode::reissue($this->db, (int) ($_POST['id'] ?? 0));
        } catch (RechargeCodeException $e) {
            $this->render(['flashError' => $e->getMessage()]);
            return;
        }

        Security::log('补出充值卡密 id=' . $one['id']);
        $this->render([
            'issuedBatchId' => $one['batch_id'],
            'issuedAmount' => $one['amount'],
            'issuedCodes' => [['id' => $one['id'], 'plain' => $one['plain']]],
            'issuedNotice' => '已补出 1 张新卡密，原码不能再兑。请复制下方新码。',
        ]);
    }

    /**
     * 为缺失明文的未使用卡密批量换发。
     */
    public function reissueMissing(): void
    {
        if (!Security::verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->render(['flashError' => '无效的请求，请重试']);
            return;
        }

        try {
            $codes = RechargeCode::reissueMissingPlain($this->db, $_POST['batch_id'] ?? '');
        } catch (RechargeCodeException $e) {
            $this->render(['flashError' => $e->getMessage()]);
            return;
        }

        Security::log('补出缺失明文卡密 count=' . count($codes));
        $this->render([
            'issuedCodes' => $codes,
            'issuedNotice' => '已为 ' . count($codes) . ' 张无明文的未使用卡密换发新码，原码不能再兑。请复制下方新码。',
        ]);
    }

    /**
     * @param array<string,mixed> $extra
     */
    private function render(array $extra = []): void
    {
        $status = (string) ($_GET['status'] ?? '');
        $codes = RechargeCode::listRecent($this->db, $status);
        $csrfToken = Security::generateCsrfToken();
        $filterStatus = $status;
        $missingPlainCount = 0;
        foreach ($codes as $row) {
            if (($row['status'] ?? '') === RechargeCode::STATUS_UNUSED
                && trim((string) ($row['code_plain'] ?? '')) === '') {
                $missingPlainCount++;
            }
        }
        // 各状态张数与金额（全部卡密，不受筛选和 300 条上限影响），页面顶部统计用
        $statusTotals = ['unused' => ['c' => 0, 'amount' => 0], 'used' => ['c' => 0, 'amount' => 0], 'revoked' => ['c' => 0, 'amount' => 0]];
        try {
            foreach ($this->db->fetchAll('SELECT status, COUNT(*) AS c, COALESCE(SUM(amount), 0) AS amount FROM recharge_codes GROUP BY status') ?: [] as $row) {
                $statusTotals[$row['status']] = ['c' => (int) $row['c'], 'amount' => (float) $row['amount']];
            }
        } catch (\Throwable $e) {
            // 统计失败不影响列表
        }
        extract($extra, EXTR_SKIP);
        include APP_DIR . '/modules/membership/views/admin/recharge_codes.php';
        exit;
    }
}
