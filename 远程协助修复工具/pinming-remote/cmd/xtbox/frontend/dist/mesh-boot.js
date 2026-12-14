/* Mount Mesh in a shadow tree so its DOM and styles stay independent of XTBox. */
(() => {
  "use strict";

  let pending = null;
  let mounted = false;
  let activated = false;
  const loadedScripts = new Set();
  const host = document.getElementById("meshHost");
  const notice = document.getElementById("meshNotice");
  const title = document.getElementById("meshNoticeTitle");
  const details = document.getElementById("meshNoticeDetail");
  const recheck = document.getElementById("meshRecheck");
  const box = () => window.go.main.App;

  window.xtMeshOnLoad = (fn) => {
    if (document.readyState === "complete") fn();
    else window.addEventListener("load", fn, { once: true });
  };

  function showNotice(heading, text = "") {
    host.hidden = true;
    notice.hidden = false;
    title.textContent = heading;
    details.textContent = text;
    details.hidden = !text;
    recheck.hidden = !text;
  }

  async function loadPanel() {
    const root = host.shadowRoot || host.attachShadow({ mode: "open" });
    if (!root.getElementById("meshFrame")) {
      const response = await fetch("mesh/panel.html");
      if (!response.ok) throw new Error("无法读取组网面板");
      const frame = document.createElement("div");
      frame.id = "meshFrame";
      frame.innerHTML = await response.text();
      const css = document.createElement("link");
      css.rel = "stylesheet";
      css.href = "mesh/style.css";
      root.append(css, frame);
    }
    window.meshGet = (id) => root.getElementById(id);
    window.meshQuery = (selector) => root.querySelector(selector);
    window.meshQueryAll = (selector) => root.querySelectorAll(selector);
    const scripts = ["app.js", "application-policy.js", "timezone.js", "dns-policy.js",
      "clash-coordination.js", "program-traffic.js"];
    for (const name of scripts) {
      if (loadedScripts.has(name)) continue;
      await new Promise((resolve, reject) => {
        const script = document.createElement("script");
        script.src = "mesh/" + name;
        script.onload = resolve;
        script.onerror = () => {
          script.remove();
          reject(new Error("无法加载组网组件"));
        };
        document.body.appendChild(script);
      });
      loadedScripts.add(name);
    }
    if (typeof window.xtStartMesh !== "function") throw new Error("组网组件未初始化");
    window.xtStartMesh();
    mounted = true;
  }

  async function checkAndShowMesh() {
    showNotice("正在检查本机组网组件…");
    try {
      if (await box().StandaloneMeshInstalled()) {
        activated = false;
        showNotice("已安装独立版 XT组网助手", "请先卸载独立版，再使用 XT盒子内置组网。");
        return;
      }
    } catch {
      showNotice("无法检查本机组网组件", "请重新检测。");
      return;
    }
    try {
      if (!activated) {
        const error = await box().StartEmbeddedMesh();
        if (error) throw new Error(error);
        activated = true;
      }
      if (!mounted) await loadPanel();
      else if (typeof window.xtRefreshMesh === "function") await window.xtRefreshMesh();
      host.hidden = false;
      notice.hidden = true;
    } catch (error) {
      showNotice("组网暂时无法打开", error.message || "请重新检测。");
    }
  }

  window.xtMountMesh = () => {
    if (!pending) pending = checkAndShowMesh().finally(() => { pending = null; });
    return pending;
  };
  recheck.addEventListener("click", window.xtMountMesh);
})();
