<?php
namespace App\Services;
require_once APP_DIR . '/common/helpers/MailSettings.php';
use App\Helpers\MailSettings;

/** 复用 PHP cURL SMTP，支持隐式 TLS 和强制 STARTTLS，验证证书。 */
class SmtpMailer {
    // libcurl 的 CURLE_LOGIN_DENIED=67，部分 PHP 构建未导出该常量。
    const LOGIN_DENIED = 67;
    private $transport;
    public function __construct($transport=null){$this->transport=$transport;}
    public static function message(array $cfg,$recipient,$subject,$body,$html=null){
        $recipient=MailSettings::address($recipient);$from=MailSettings::address($cfg['from_email']);
        if(preg_match('/[\r\n]/',(string)$subject)||mb_strlen($subject)>150){throw new \InvalidArgumentException('邮件标题格式不正确');}
        $display='=?UTF-8?B?'.base64_encode((string)$cfg['from_name']).'?=';
        $domain=substr(strrchr($from,'@'),1);
        $content="Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n".chunk_split(base64_encode((string)$body),76,"\r\n");
        if($html!==null){
            $boundary='alternative_'.bin2hex(random_bytes(18));
            $content='Content-Type: multipart/alternative; boundary="'.$boundary."\"\r\n\r\n".
                '--'.$boundary."\r\n".$content."\r\n--".$boundary."\r\n".
                "Content-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n".
                chunk_split(base64_encode((string)$html),76,"\r\n").'--'.$boundary."--\r\n";
        }
        return 'Date: '.gmdate('D, d M Y H:i:s').' +0000'."\r\n".
            'Message-ID: <'.bin2hex(random_bytes(16)).'@'.$domain.">\r\n".
            'From: '.$display.' <'.$from.">\r\n".'To: <'.$recipient.">\r\n".
            'Subject: =?UTF-8?B?'.base64_encode((string)$subject)."?=\r\n".
            "MIME-Version: 1.0\r\n".$content;
    }
    private static function safeReply($line,array $cfg,$recipient) {
        $secrets=[$cfg['password'],base64_encode($cfg['password']),base64_encode($cfg['username']),base64_encode("\0".$cfg['username']."\0".$cfg['password'])];
        $line=str_replace(array_filter($secrets),'[已隐藏]',(string)$line);
        $line=preg_replace('/[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}/i','[邮箱已隐藏]',$line);
        return mb_substr(trim(preg_replace('/[\x00-\x20\x7f]+/',' ',$line)),0,400);
    }
    public function send(array $cfg,$recipient,$subject,$body,$html=null){
        $recipient=MailSettings::address($recipient);$message=self::message($cfg,$recipient,$subject,$body,$html);
        $stream=fopen('php://temp','w+');if(!$stream){throw new \RuntimeException('准备邮件失败');}fwrite($stream,$message);rewind($stream);
        $failureReply='';
        $options=[CURLOPT_HEADERFUNCTION=>static function($handle,$line) use (&$failureReply,$cfg,$recipient) {
                if(preg_match('/^[45][0-9]{2}[ -]/',$line)){$failureReply=self::safeReply($line,$cfg,$recipient);}
                return strlen($line);
            },CURLOPT_URL=>($cfg['security']==='ssl'?'smtps':'smtp').'://'.$cfg['host'].':'.(int)$cfg['port'],
            CURLOPT_USERNAME=>$cfg['username'],CURLOPT_PASSWORD=>$cfg['password'],CURLOPT_MAIL_FROM=>$cfg['from_email'],CURLOPT_MAIL_RCPT=>[$recipient],
            CURLOPT_UPLOAD=>true,CURLOPT_INFILE=>$stream,CURLOPT_INFILESIZE=>strlen($message),CURLOPT_USE_SSL=>CURLUSESSL_ALL,
            CURLOPT_SSLVERSION=>CURL_SSLVERSION_TLSv1_2,CURLOPT_SSL_VERIFYPEER=>true,CURLOPT_SSL_VERIFYHOST=>2,CURLOPT_CONNECTTIMEOUT=>8,CURLOPT_TIMEOUT=>25,CURLOPT_RETURNTRANSFER=>true];
        if(strtolower($cfg['host'])==='smtp.qq.com'){$options[CURLOPT_LOGIN_OPTIONS]='AUTH=LOGIN';}
        try{
            if($this->transport){$result=($this->transport)($options);$errno=$result['errno'];$code=$result['code'];}
            else{$ch=curl_init();try{curl_setopt_array($ch,$options);curl_exec($ch);$errno=curl_errno($ch);$code=(int)curl_getinfo($ch,CURLINFO_RESPONSE_CODE);}finally{curl_close($ch);}}
        }finally{fclose($stream);}
        if($errno!==0||$code<200||$code>=300){
            if($errno===self::LOGIN_DENIED||in_array($code,[530,534,535],true)){throw new \RuntimeException('SMTP 认证失败（SMTP '.$code.' / cURL '.$errno.'）'.($failureReply!==''?'：'.$failureReply:'，请核对完整邮箱账号及其对应授权码'));}
            if($errno===CURLE_OPERATION_TIMEDOUT){throw new \RuntimeException('连接邮件服务器超时，请检查服务器地址、端口及出站访问');}
            throw new \RuntimeException('邮件发送失败，请检查 SMTP 地址、加密方式、证书和发件邮箱（状态 '.$code.' / '.$errno.'）');
        }
    }
}
