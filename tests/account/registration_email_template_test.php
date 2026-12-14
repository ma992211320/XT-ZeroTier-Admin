<?php
define('APP_DIR',dirname(__DIR__, 2).'/app');
require APP_DIR . '/modules/account/services/RegistrationEmailTemplate.php';
require APP_DIR . '/common/services/SmtpMailer.php';
use App\Services\RegistrationEmailTemplate;
use App\Services\SmtpMailer;
function verifyTemplate($ok,$message){if(!$ok){throw new RuntimeException($message);}}
$mail=RegistrationEmailTemplate::build('012345','测试 <平台>');
verifyTemplate(str_contains($mail['html'],'测试 &lt;平台&gt;')&&!str_contains($mail['html'],'测试 <平台>'),'Brand escaping failed');
verifyTemplate(str_contains($mail['html'],'012345')&&str_contains($mail['text'],'012345'),'Leading zero lost');
$cfg=['from_email'=>'sender@example.test','from_name'=>'测试平台'];
$mime=SmtpMailer::message($cfg,'recipient@example.test','注册邮箱验证码',$mail['text'],$mail['html']);
verifyTemplate((bool)preg_match('/boundary="([^"]+)"/',$mime,$match),'Missing multipart boundary');
$parts=explode('--'.$match[1],$mime);
verifyTemplate(count($parts)===4,'Incorrect MIME part count');
foreach([1=>'text',2=>'html'] as $i=>$type){
    $part=explode("\r\n\r\n",$parts[$i],2);
    verifyTemplate(str_contains($part[0],'Content-Type: text/'.($type==='text'?'plain':'html')),'Incorrect content type');
    verifyTemplate(base64_decode(trim($part[1]),true)===$mail[$type],'MIME body did not round-trip');
}
verifyTemplate(!str_contains(SmtpMailer::message($cfg,'recipient@example.test','测试','纯文本'),'multipart/alternative'),'Plain text compatibility broken');
try{RegistrationEmailTemplate::build('<12345');throw new LogicException('Invalid code accepted');}catch(InvalidArgumentException $e){}
echo "PASS: HTML template escaping, leading zero, multipart boundaries, UTF-8 round-trip and plain text fallback; no email sent\n";
