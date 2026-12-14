<?php
require_once APP_DIR . '/modules/admin/controllers/BaseAdminController.php';
require_once APP_DIR . '/common/helpers/Schema.php';
require_once APP_DIR . '/common/helpers/ServerEnroll.php';
require_once APP_DIR . '/modules/cron/helpers/CronToken.php';
require_once APP_DIR . '/common/helpers/MailSettings.php';
require_once APP_DIR . '/modules/router/helpers/RouterAiSettings.php';
require_once APP_DIR . '/common/services/SmtpMailer.php';

use App\Helpers\Schema;
use App\Helpers\ServerEnroll;
use App\Helpers\CronToken;

class SettingsAdminController extends BaseAdminController {
    public function __construct() {
        parent::__construct();
        $this->checkLogin();
    }

    public function settings() {
        Schema::ensure($this->db);
        $csrfToken = $this->generateCsrfToken();
        $routerAiSettings = (new \App\Helpers\RouterAiSettings($this->db))->publicConfig();
        $mailSettings = (new \App\Helpers\MailSettings($this->db))->publicConfig();
        $panelSettings = ServerEnroll::getPanelSettings($this->db);
        $resolvedPanelIps = ServerEnroll::resolvePanelIps($this->db);
        $cronUrls = CronToken::urls($this->db, ServerEnroll::panelBase());

        include APP_DIR . '/modules/admin/views/admin/settings.php';
    }

    public function settingsPost() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {
            $this->redirect('/admin/settings', '无效的请求', 'error');
        }

        Schema::ensure($this->db);

        $panelPublicIp = trim((string) ($_POST['panel_public_ip'] ?? ''));
        $panelExtraIps = trim((string) ($_POST['panel_extra_ips'] ?? ''));
        $ztDownloadBase = trim((string) ($_POST['zt_download_base'] ?? ''));

        if ($panelPublicIp !== '' && ServerEnroll::normalizeIp($panelPublicIp) === null) {
            $this->redirect('/admin/settings', '面板公网 IP 无效，且不能填写 0.0.0.0', 'error');
        }

        $extraClean = [];
        foreach (preg_split('/[\s,;]+/', $panelExtraIps) as $part) {
            $part = trim($part);
            if ($part === '') {
                continue;
            }
            $ip = ServerEnroll::normalizeIp($part);
            if ($ip === null) {
                $this->redirect('/admin/settings', '附加 IP 无效：' . $part, 'error');
            }
            $extraClean[] = $ip;
        }

        if ($ztDownloadBase !== '' && !preg_match('#^https?://#i', $ztDownloadBase)) {
            $this->redirect('/admin/settings', 'ZeroTier 下载镜像需以 http:// 或 https:// 开头', 'error');
        }

        try {
            ServerEnroll::saveSetting($this->db, 'panel_public_ip', $panelPublicIp !== '' ? (ServerEnroll::normalizeIp($panelPublicIp) ?? '') : '');
            ServerEnroll::saveSetting($this->db, 'panel_extra_ips', implode(', ', array_unique($extraClean)));
            ServerEnroll::saveSetting($this->db, 'zt_download_base', rtrim($ztDownloadBase, '/'));
            $this->log('管理员更新面板接入设置');
            $this->redirect('/admin/settings', '设置更新成功！');
        } catch (Exception $e) {
            $this->log('更新设置失败: ' . $e->getMessage(), 'error');
            $this->redirect('/admin/settings', '更新设置失败: ' . $e->getMessage(), 'error');
        }
    }
    public function routerAiSave() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {$this->redirect('/admin/settings#router-ai','页面已过期，请刷新','error');return;}
        try {(new \App\Helpers\RouterAiSettings($this->db))->save($_POST);$this->log('管理员更新路由器 DeepSeek 自检设置');$this->redirect('/admin/settings#router-ai','AI 自检配置已保存');}
        catch (\InvalidArgumentException $e) {$this->redirect('/admin/settings#router-ai',$e->getMessage(),'error');}
        catch (\Throwable $e) {$this->redirect('/admin/settings#router-ai','保存失败，请检查 AI 加密密钥文件权限','error');}
    }
    private function mailRedirect($message,$type='success') {
        $_SESSION['mail_feedback']=['message'=>$message,'type'=>$type];
        $this->redirect('/admin/settings#mail',$message,$type);
    }
    public function mailSave() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {$this->mailRedirect('页面已过期，请刷新后重试','error');}
        try {
            (new \App\Helpers\MailSettings($this->db))->save($_POST);
            $this->log('管理员更新邮件发送配置');
            $this->mailRedirect('邮件发送配置已保存');
        } catch (\InvalidArgumentException $e) {$this->mailRedirect($e->getMessage(),'error');}
        catch (\Throwable $e) {$this->log('保存邮件配置失败','error');$this->mailRedirect('保存失败，请检查配置目录写入权限后重试','error');}
    }
    public function mailTest() {
        if (!$this->verifyCsrfToken($_POST['csrf_token'] ?? '')) {$this->mailRedirect('页面已过期，请刷新后重试','error');}
        if (time()-(int)($_SESSION['mail_test_at']??0)<60) {$this->mailRedirect('测试邮件每 60 秒可发送一次','error');}
        try {
            $recipient=\App\Helpers\MailSettings::address($_POST['test_email']??'');
            $cfg=(new \App\Helpers\MailSettings($this->db))->sendingConfig();
            $_SESSION['mail_test_at']=time();
            $this->log('测试邮件开始 SMTP主机='.$cfg['host'].' 端口='.(int)$cfg['port'].' 加密='.$cfg['security']);
            (new \App\Services\SmtpMailer())->send($cfg,$recipient,'邮件发送配置测试','这是一封系统设置测试邮件。收到此邮件表示 SMTP 发送配置可用。发送时间：'.date('Y-m-d H:i:s'));
            $this->log('管理员发送邮件配置测试');
            $this->mailRedirect('测试邮件已提交，请检查收件箱和垃圾邮件');
        } catch (\InvalidArgumentException|\RuntimeException $e) {$this->log('测试邮件失败: '.$e->getMessage(),'error');$this->mailRedirect($e->getMessage(),'error');}
        catch (\Throwable $e) {$this->log('测试邮件发送失败','error');$this->mailRedirect('测试发送失败，请检查邮件配置后重试','error');}
    }
}
