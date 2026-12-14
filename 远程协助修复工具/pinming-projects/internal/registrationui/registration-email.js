// Shared by the client and storage registration dialogs; bundled into app.js.
(() => {
  'use strict';
  window.createRegistrationEmail = ({ api, onError }) => {
    const el = id => document.getElementById(id);
    const emailInput = el('regEmail'), codeInput = el('regEmailCode');
    const sendButton = el('regEmailSend'), status = el('regEmailStatus');
    const defaultMessage = '验证码 5 分钟有效，请先验证注册邮箱。';
    let active = false, submitting = false, sending = false, generation = 0;
    let token = '', issuedEmail = '', expiresAt = 0, resendAt = 0, timer = null;
    const email = () => emailInput.value.trim().toLowerCase();
    const message = value => { status.textContent = value; };
    function render() {
      if (timer !== null) window.clearTimeout(timer);
      timer = null;
      const seconds = Math.max(0, Math.ceil((resendAt - Date.now()) / 1000));
      sendButton.disabled = !active || submitting || sending || seconds > 0;
      sendButton.textContent = sending ? '正在发送…' : seconds > 0 ? `${seconds} 秒后重发` : '获取验证码';
      if (active && seconds > 0) timer = window.setTimeout(render, 1000);
    }
    function reset() {
      generation++;
      token = ''; issuedEmail = ''; expiresAt = 0; resendAt = 0; sending = false;
      codeInput.value = '';
      for (const id of ['regPass', 'regPass2']) if (el(id)) el(id).value = '';
      message(defaultMessage); render();
    }
    emailInput.addEventListener('input', () => {
      // Keep entered passwords, but invalidate any code and pending response for the old email.
      generation++; token = ''; issuedEmail = ''; expiresAt = 0; resendAt = 0; sending = false;
      codeInput.value = ''; message(defaultMessage); render();
    });
    sendButton.onclick = async () => {
      if (sendButton.disabled || !active || submitting || sending) return;
      const target = email();
      if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(target) || target.length > 100) {
        onError('请输入有效的注册邮箱'); return;
      }
      const revision = generation;
      const binding = issuedEmail === target ? token : '';
      sending = true; render(); onError(''); message('正在发送验证码，请稍候…');
      try {
        const result = await api().RegistrationEmailCode(target, binding);
        if (revision !== generation || !active || email() !== target) return;
        const retry = Math.min(3600, Math.max(0, Number(result?.retry_after) || 0));
        if (retry > 0) resendAt = Date.now() + retry * 1000;
        if (result?.error) throw new Error(result.error);
        if (!/^[a-f0-9]{64}$/.test(result?.verification_token || '')) throw new Error('验证码服务返回异常，请重试');
        token = result.verification_token; issuedEmail = target; expiresAt = Date.now() + 300000;
        codeInput.value = '';
        if (!retry) resendAt = Date.now() + 60000;
        message(result.message || '验证码已发送，请查收邮箱及垃圾邮件；5 分钟内有效。');
        codeInput.focus();
      } catch (error) {
        if (revision === generation && active && email() === target) {
          const text = String(error?.message || error);
          message(text); onError(text);
        }
      } finally {
        if (revision === generation) { sending = false; render(); }
      }
    };
    const dialog = el('dlgAcct') || el('acctMask');
    if (dialog) new MutationObserver(() => {
      if (dialog.hidden && active) { active = false; reset(); }
    }).observe(dialog, { attributes: true, attributeFilter: ['hidden'] });
    window.addEventListener('pagehide', () => { active = false; reset(); });
    render();
    return {
      activate(value) { active = !!value; if (!active) reset(); else render(); },
      setSubmitting(value) {
        submitting = !!value;
        for (const input of document.querySelectorAll('#acctReg input, #acctReg select')) input.disabled = submitting;
        render();
      },
      credentials() {
        if (sending) throw new Error('验证码正在发送，请稍候');
        if (!active || issuedEmail !== email() || !token) throw new Error('请先为当前邮箱获取验证码');
        if (Date.now() >= expiresAt) throw new Error('验证码已过期，请重新获取');
        const code = codeInput.value.trim();
        if (!/^[0-9]{6}$/.test(code)) throw new Error('请输入 6 位邮箱验证码');
        return { emailCode: code, verificationToken: token };
      },
    };
  };
})();
