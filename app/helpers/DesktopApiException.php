<?php
namespace App\Helpers;

/**
 * 桌面 JSON API 的业务错误：带稳定错误码、HTTP 状态和可选附加数据。
 * 模块：桌面认证 / 网络商城。不用于网页表单流程。
 */
class DesktopApiException extends \Exception
{
    /** @var string */
    public $errorCode;

    /** @var int */
    public $httpStatus;

    /** @var array|null */
    public $data;

    /**
     * @param string     $code    稳定错误码，如 BALANCE_INSUFFICIENT
     * @param string     $message 给客户端展示的说明
     * @param int        $http    HTTP 状态
     * @param array|null $data    附加字段（余额、retry_after 等）
     */
    public function __construct($code, $message, $http = 400, array $data = null)
    {
        parent::__construct($message);
        $this->errorCode = (string) $code;
        $this->httpStatus = (int) $http;
        $this->data = $data;
    }
}
