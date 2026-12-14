"use strict";
(() => {
  let working = false;
  let ready = false;
  let refreshing = false;
  let service = false;

  function say(text) { $("remoteMessage").textContent = text || ""; }
  function controls() {
    ["remotePrepare", "remoteImport", "remoteRefresh"].forEach(id => $(id).disabled = working || refreshing);
    ["remoteOpen", "remoteConnect", "remoteEnable"].forEach(id => $(id).disabled = working || !ready);
    $("remotePasswordReset").disabled = working || !service;
    $("remoteCopy").disabled = working || !$("remoteLocalID").value;
    $("remotePasswordCopy").disabled = working || !$("remoteLocalPassword").value;
  }
  async function refresh(keepMessage = false) {
    if (refreshing) return;
    refreshing = true;
    controls();
    try {
      const r = await backend().RemoteStatus();
      $("remoteNav").hidden = !r.enabled;
      if (!r.enabled) return;
      ready = !!r.ready;
      $("remoteLocalID").value = r.id || "";
      service = !!r.service;
      $("remoteLocalPassword").value = r.password || "";
      $("remoteEnable").hidden = service && !!r.password;
      $("remoteVersion").textContent = `XT远程 ${r.version}`;
      $("remotePill").textContent = r.id ? "已读取设备码" : ready ? "组件已校验" : "未准备";
      $("remotePrepare").textContent = ready ? "重新检查组件" : "准备远程组件";
      if (!keepMessage) say(r.message);
    } catch (e) {
      ready = false;
      service = false;
      $("remoteLocalID").value = "";
      $("remoteLocalPassword").value = "";
      $("remotePill").textContent = "检查失败";
      if (!keepMessage) say("检查远程组件失败：" + e);
    } finally {
      refreshing = false;
      controls();
    }
  }
  async function act(fn, pending, refreshAfter = false) {
    if (working) return;
    working = true;
    controls();
    say(pending);
    try {
      const r = await fn();
      say(r.message || (r.ok ? "已完成" : "操作未完成"));
      if (!r.ok) toast(r.message || "操作未完成", 6000);
      if (refreshAfter) await refresh(true);
    } catch (e) { say("操作失败：" + e); }
    finally {
      working = false;
      $("remoteProgressBox").hidden = true;
      controls();
    }
  }

  window.addEventListener("DOMContentLoaded", () => {
    $("remoteRefresh").onclick = () => { if (!working) refresh(); };
    $("remotePrepare").onclick = () => act(() => backend().PrepareRemote(), "正在清理官方 RustDesk 并下载XT远程组件，请稍候…（如弹出管理员确认请点「是」）", true);
    $("remoteImport").onclick = () => act(() => backend().ImportRemote(), "请选择XT远程组件包（.zip）…", true);
    $("remoteOpen").onclick = () => act(() => backend().OpenRemote(), "正在打开远程协助窗口…（首次会清理官方 RustDesk）");
    $("remoteEnable").onclick = () => act(() => backend().EnableRemote(), "正在安装后台服务并生成连接密码…（弹出管理员确认请点「是」）", true);
    $("remotePasswordReset").onclick = () => {
      if (!confirm("更换连接密码后，旧密码立即失效。继续？")) return;
      act(() => backend().ResetRemotePassword(), "正在更换连接密码…（弹出管理员确认请点「是」）", true);
    };
    $("remoteDownload").onclick = () => backend().RemoteOfficialPage();
    $("remoteSource").onclick = () => backend().RemoteSourcePage();
    async function copy(text, done) {
      if (!text) return;
      try {
        const result = await backend().CopyText(text);
        if (result && result.startsWith("复制失败")) { say(result); return; }
        toast(done);
      }
      catch (e) { say("复制失败：" + e); }
    }
    $("remoteCopy").onclick = () => copy($("remoteLocalID").value, "设备码已复制");
    $("remotePasswordCopy").onclick = () => copy(
      `设备码：${$("remoteLocalID").value}\n连接密码：${$("remoteLocalPassword").value}`, "设备码和密码已复制");
    document.querySelectorAll('input[name="remoteMode"]').forEach(el => el.onchange = () => {
      $("remoteConnect").textContent = el.value === "password" ? "连接" : "申请远程协助";
      $("remotePeerPasswordBox").hidden = el.value !== "password";
    });
    $("remoteForm").onsubmit = e => {
      e.preventDefault();
      if (working || !ready) return;
      const code = $("remotePeerID").value.trim();
      const mode = document.querySelector('input[name="remoteMode"]:checked').value;
      const password = mode === "password" ? $("remotePeerPassword").value.trim() : "";
      if (mode === "password" && !password) { say("请输入对方的连接密码"); return; }
      act(() => backend().ConnectRemote(code, mode, password), "正在连接对方…");
    };
    $("remoteNav").addEventListener("click", () => { if (!working) refresh(); });
    if (window.runtime && window.runtime.EventsOn) window.runtime.EventsOn("remote:progress", p => {
      if (!working || !p) return;
      $("remoteProgressBox").hidden = false;
      if (p.total > 0) {
        const pct = Math.min(100, Math.floor(p.done / p.total * 100));
        $("remoteProgress").value = pct;
        $("remoteProgressText").textContent = pct >= 100 ? "下载完成，正在校验…" : `下载 ${pct}%`;
      } else {
        $("remoteProgress").removeAttribute("value");
        $("remoteProgressText").textContent = `已下载 ${(p.done / 1048576).toFixed(1)} MB`;
      }
    });
    refresh();
  });
})();
