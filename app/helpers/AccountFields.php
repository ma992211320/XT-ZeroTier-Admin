<?php
declare(strict_types=1);

namespace App\Helpers;

/**
 * 注册账号类型与公司名称校验。
 * 模块：账号注册。个人不存公司名；公司必填 2～80 字。
 */
class AccountFields
{
    /**
     * @return array{account_type:string,company_name:?string,error:string}
     */
    public static function normalize($type, $companyName, bool $requireType = false): array
    {
        $type = strtolower(trim((string) $type));
        $companyName = trim((string) $companyName);

        if ($type === '') {
            if ($requireType) {
                return ['account_type' => 'personal', 'company_name' => null, 'error' => '请选择个人用户或公司用户'];
            }
            $type = 'personal';
        }
        if ($type !== 'personal' && $type !== 'company') {
            return ['account_type' => 'personal', 'company_name' => null, 'error' => '账号类型无效'];
        }

        if ($type === 'personal') {
            return ['account_type' => 'personal', 'company_name' => null, 'error' => ''];
        }

        $len = function_exists('mb_strlen') ? mb_strlen($companyName) : strlen($companyName);
        if ($companyName === '' || $len < 2 || $len > 80) {
            return ['account_type' => 'company', 'company_name' => null, 'error' => '公司用户请填写公司名称（2～80 个字）'];
        }

        return ['account_type' => 'company', 'company_name' => $companyName, 'error' => ''];
    }
}
