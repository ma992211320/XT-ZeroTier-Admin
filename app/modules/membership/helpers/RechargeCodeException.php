<?php

declare(strict_types=1);

namespace App\Helpers;

/**
 * 卡密生成或核销失败。消息可直接给网页展示，不含明文卡密。
 * 模块：充值卡密。
 */
class RechargeCodeException extends \RuntimeException
{
    /** @var string */
    public $errorCode;

    /**
     * @param string $code    INVALID|LOCKED|INPUT
     * @param string $message 给用户看的说明
     */
    public function __construct(string $code, string $message)
    {
        parent::__construct($message);
        $this->errorCode = $code;
    }
}
