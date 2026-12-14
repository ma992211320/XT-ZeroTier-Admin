<?php
namespace App\Services;

/** 使用内联样式和表格布局，兼容桌面与手机邮件客户端。 */
class RegistrationEmailTemplate {
    public static function build($code,$brand='ZeroTier 管理平台'){
        if(!is_string($code)||!preg_match('/^[0-9]{6}$/D',$code)){
            throw new \InvalidArgumentException('验证码必须为六位数字');
        }
        $brand=htmlspecialchars((string)$brand,ENT_QUOTES|ENT_SUBSTITUTE,'UTF-8');
        $text="你的注册验证码是：".$code."\n\n验证码 5 分钟内有效，仅用于注册账号。请勿向他人提供验证码。\n如果不是你本人操作，请忽略此邮件。";
        $html=<<<HTML
<!doctype html>
<html lang="zh-CN">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>注册邮箱验证码</title></head>
<body style="margin:0;padding:0;background-color:#f3f6fb;color:#17233b;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','Microsoft YaHei',Arial,sans-serif;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;">完成邮箱验证，开启你的账号。验证码 5 分钟内有效。</div>
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="background-color:#f3f6fb;">
<tr><td align="center" style="padding:40px 16px;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="max-width:560px;">
<tr><td style="padding:0 8px 22px;font-size:16px;font-weight:700;color:#2457d6;">{$brand}</td></tr>
<tr><td style="background-color:#ffffff;border:1px solid #e4eaf3;border-top:4px solid #2457d6;border-radius:16px;padding:36px 28px;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0">
<tr><td style="font-size:12px;letter-spacing:2px;font-weight:700;color:#2457d6;padding-bottom:12px;">邮箱验证 · ACCOUNT VERIFICATION</td></tr>
<tr><td style="font-size:26px;line-height:1.4;font-weight:700;padding-bottom:16px;">欢迎注册，验证你的邮箱</td></tr>
<tr><td style="font-size:15px;line-height:1.9;color:#637089;padding-bottom:24px;">你好，感谢你的注册。请在注册页面输入下方验证码，完成邮箱验证。</td></tr>
<tr><td align="center" style="background-color:#f0f5ff;border:1px solid #dce7ff;border-radius:12px;padding:22px 10px;">
<div style="font-size:13px;color:#60718f;padding-bottom:10px;">你的注册验证码</div>
<div style="font-family:Consolas,Monaco,'Courier New',monospace;font-size:36px;line-height:1.4;font-weight:700;letter-spacing:7px;color:#2457d6;white-space:nowrap;">{$code}</div>
<div style="font-size:13px;color:#60718f;padding-top:10px;">请在 <strong style="color:#2457d6;">5 分钟</strong> 内完成验证</div>
</td></tr>
<tr><td style="padding-top:24px;font-size:13px;line-height:1.9;color:#637089;">为保障账号安全，请勿将验证码提供给任何人。<br>如果不是你本人操作，请忽略此邮件。</td></tr>
<tr><td style="padding-top:24px;"><div style="border-top:1px solid #edf0f5;padding-top:18px;font-size:12px;line-height:1.8;color:#8b96a9;">这是一封系统自动发送的邮件，请勿直接回复。</div></td></tr>
</table>
</td></tr>
<tr><td align="center" style="padding:22px 8px 0;font-size:12px;line-height:1.8;color:#929db0;">{$brand}<br>安全连接，从验证开始</td></tr>
</table>
</td></tr></table>
</body></html>
HTML;
        return ['text'=>$text,'html'=>$html];
    }
}
