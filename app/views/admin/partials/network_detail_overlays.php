<div id="authorization-modal" class="admin-modal" hidden aria-hidden="true">
    <div class="admin-modal-dialog">
        <h3><i class="bi bi-shield-check"></i> 选择授权时间</h3>
        <div class="admin-radio-group">
            <label><input type="radio" name="auth-days" value="30" checked> 30 天</label>
            <label><input type="radio" name="auth-days" value="90"> 90 天</label>
            <label><input type="radio" name="auth-days" value="365"> 365 天</label>
            <label><input type="radio" name="auth-days" value="0"> 永久</label>
        </div>
        <div class="admin-modal-actions">
            <button type="button" id="cancel-auth" class="btn btn-outline">取消</button>
            <button type="button" id="confirm-auth" class="btn btn-primary">确认授权</button>
        </div>
    </div>
</div>
<div id="auth-info-tooltip" class="admin-auth-tooltip" hidden aria-hidden="true"></div>
