(function () {
    'use strict';
    var button = document.getElementById('copy-clash-subscription');
    var field = document.getElementById('clash-subscription-url');
    var status = document.getElementById('clash-copy-status');
    if (!button || !field || !status) return;
    button.addEventListener('click', async function () {
        try {
            if (navigator.clipboard && window.isSecureContext) {
                await navigator.clipboard.writeText(field.value);
            } else {
                field.focus();
                field.select();
                if (!document.execCommand('copy')) throw new Error('copy failed');
            }
            status.textContent = '已复制，可粘贴到 Clash Verge 的订阅地址中。';
        } catch (error) {
            field.focus();
            field.select();
            status.textContent = '请复制已选中的订阅链接。';
        }
    });
}());
