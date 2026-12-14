<?php $ai=$routerAiSettings??['enabled'=>false,'auto_repair'=>false,'key_configured'=>false,'model'=>'deepseek-flash','daily_limit'=>6]; ?>
<section id="router-ai" class="pa-card pa-card-body">
    <h2 class="admin-card-title">路由器 AI 自检 · DeepSeek</h2>
    <p class="pa-muted">候选版插件支持。常规自检发现异常后才请求 AI 分析；仅上传状态、故障类型和资源信息，密钥保留在网站端。API 按 DeepSeek 实际调用计费。</p>
    <form action="/admin/settings/router-ai/save" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $h($csrfToken); ?>">
        <div class="pa-set-row"><div class="pa-set-lab"><b>启用 AI 分析</b><span>关闭时保留现有常规自动修复</span></div><div class="pa-set-val"><label><input type="checkbox" name="enabled" value="1" <?php echo $ai['enabled']?'checked':''; ?>> 启用</label></div></div>
        <div class="pa-set-row"><div class="pa-set-lab"><b>DeepSeek API Key</b><span><?php echo $ai['key_configured']?'已配置，留空保留原密钥':'尚未配置'; ?></span></div><div class="pa-set-val"><input class="form-control" type="password" name="api_key" maxlength="512" autocomplete="new-password" placeholder="填写 API Key，保存后不回显"><label><input type="checkbox" name="clear_key" value="1"> 清除已保存密钥</label></div></div>
        <div class="pa-set-row"><div class="pa-set-lab"><b>分析模型</b></div><div class="pa-set-val"><select class="form-control" name="model"><option value="deepseek-flash" <?php echo $ai['model']==='deepseek-flash'?'selected':''; ?>>DeepSeek Flash</option><option value="deepseek-v4-pro" <?php echo $ai['model']==='deepseek-v4-pro'?'selected':''; ?>>DeepSeek V4 Pro</option></select></div></div>
        <div class="pa-set-row"><div class="pa-set-lab"><b>自动执行允许的修复</b><span>仅重新同步 XT 配置或恢复缺失组件；低置信度、身份异常、内存不足、冲突等情况只提供建议</span></div><div class="pa-set-val"><label><input type="checkbox" name="auto_repair" value="1" <?php echo $ai['auto_repair']?'checked':''; ?>> 允许自动修复</label></div></div>
        <div class="pa-set-row"><div class="pa-set-lab"><b>每台每日调用上限</b><span>每台至少间隔 15 分钟，失败请求也计入次数；首次接入建议设为 6 次</span></div><div class="pa-set-val"><input class="form-control" type="number" name="daily_limit" min="1" max="24" value="<?php echo (int)$ai['daily_limit']; ?>"></div></div>
        <button class="btn btn-primary" type="submit">保存 AI 自检设置</button>
    </form>
</section>
