"use strict";

const el = (id) => document.getElementById(id);
const video = el("video");
const image = el("image");
const position = el("position");
let camera = null;
let cameraList = [];
let found = null;
let mode = null;
let timeline = null;
let loaded = null;
let playing = false;
let generation = 0;
let pendingSeek = null;

async function api(path, body) {
  const response = await fetch("api/" + path, body === undefined ? {} : {
    method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)
  });
  const data = await response.json();
  if (!response.ok || data.error) throw new Error(data.error || "请求失败");
  return data.data;
}

function action(id, fn, event = "click", notice = "notice") {
  el(id).addEventListener(event, async (e) => {
    e.preventDefault();
    const button = e.submitter || (e.currentTarget.tagName === "BUTTON" ? e.currentTarget : null);
    if (button) button.disabled = true;
    el(notice).textContent = "";
    try { await fn(); }
    catch (error) { el(notice).textContent = error.message; }
    finally { if (button) button.disabled = false; }
  });
}

function selectCamera(value) {
  camera = value.id;
  setMode(null);
  el("empty").hidden = true;
  el("device").hidden = false;
  el("camera-title").textContent = value.name + " · " + value.ip;
  el("status").textContent = value.status;
  el("disk").value = value.disk;
  el("manual").checked = value.manual;
  el("start").value = value.schedule.start || "00:00";
  el("end").value = value.schedule.end || "00:00";
  document.querySelectorAll("#weekdays input").forEach((input) => {
    input.checked = (value.schedule.days || []).includes(Number(input.value));
  });
}

async function cameras(select) {
  const list = await api("cameras");
  cameraList = list;
  const picked = list.find((value) => value.id === (select || camera)) || list[0];
  if (picked && (camera !== picked.id || select)) selectCamera(picked);
  if (picked) el("status").textContent = picked.status;
  const signature = JSON.stringify(list.map(({id, name, ip}) => [id, name, ip]).concat(camera));
  if (el("cameras").dataset.signature === signature) return;
  el("cameras").dataset.signature = signature;
  el("cameras").replaceChildren(...list.map((value) => {
    const button = document.createElement("button");
    button.textContent = value.name + " · " + value.ip;
    button.setAttribute("aria-current", String(value.id === camera));
    button.addEventListener("click", () => {
      const fresh = cameraList.find((entry) => entry.id === value.id);
      if (fresh) selectCamera(fresh);
      cameras().catch(showError);
    });
    return button;
  }));
}

async function routers() {
  const previous = el("routers").value;
  const list = await api("routers");
  el("routers").replaceChildren(new Option("选择现场路由器", ""), ...list.map((router) => {
    const label = router.name + (router.online ? "" : " · 离线") + (router.onvif ? "" : " · 需要 1.1.13 插件");
    const option = new Option(label, String(router.id));
    option.disabled = !router.online || !router.onvif;
    return option;
  }));
  if (list.some((router) => String(router.id) === previous && router.online && router.onvif)) el("routers").value = previous;
}

async function discover(router) {
  const note = el("scan-note");
  note.textContent = router ? "正在等候现场路由器搜索，约需数秒…" : "正在搜索本机网络…";
  el("found").replaceChildren();
  el("add").hidden = true;
  found = null;
  const list = await api("discover", {router});
  note.textContent = list.length ? "找到 " + list.length + " 台摄像机" : "未发现摄像机，请检查设备的 ONVIF 和网络设置";
  el("found").replaceChildren(...list.map((value) => {
    const button = document.createElement("button");
    button.textContent = [value.name || "ONVIF 摄像机", value.ip, value.source].join(" · ");
    button.addEventListener("click", () => {
      found = value.key;
      el("add").reset();
      el("add-title").textContent = button.textContent;
      el("add").hidden = false;
      el("camera-user").focus();
    });
    return button;
  }));
}

function setMode(value) {
  mode = value;
  generation += 1;
  timeline = null;
  loaded = null;
  playing = false;
  pendingSeek = null;
  image.hidden = true;
  image.removeAttribute("src");
  video.pause();
  video.removeAttribute("src");
  video.load();
  video.hidden = true;
  el("recordings").hidden = value !== "playback";
}

function dayString() {
  const now = new Date();
  return [now.getFullYear(), now.getMonth() + 1, now.getDate()]
    .map((part) => String(part).padStart(2, "0")).join("-");
}

function clockString(epoch) {
  return new Date(epoch * 1000).toLocaleTimeString("zh-CN", {hour12: false, hourCycle: "h23"});
}

function showPosition(epoch) {
  position.value = String(Math.max(0, Math.floor(epoch - timeline.start)));
  el("play-time").value = clockString(epoch);
}

function playVideo() {
  video.playbackRate = Math.max(1, Number(el("rate").value));
  video.play().catch((error) => {
    if (error.name === "AbortError") return;
    playing = false;
    el("play-note").textContent = "播放器需要手动开始，或录像文件不可用";
  });
}

function seek(epoch, direction = 1) {
  if (!timeline || !timeline.segments.length) return;
  const list = timeline.segments;
  const hit = list.find((s) => s.start <= epoch && s.end > epoch);
  const segment = hit || (direction > 0 ? list.find((s) => s.start > epoch) : [...list].reverse().find((s) => s.end <= epoch));
  if (!segment) {
    playing = false;
    video.pause();
    el("play-note").textContent = direction > 0 ? "当天后面没有录像" : "当天前面没有录像";
    return;
  }
  const offset = Math.max(0, Math.min(epoch - segment.start, segment.end - segment.start - 0.15));
  showPosition(segment.start + offset);
  el("play-note").textContent = hit ? "" : "所选时间没有录像，已跳到相邻片段";
  video.hidden = false;
  if (loaded?.id !== segment.id) {
    loaded = segment;
    pendingSeek = offset;
    video.src = "media?id=" + segment.id;
  } else if (video.readyState >= 1) {
    video.currentTime = Math.min(offset, Math.max(0, video.duration - 0.08));
    if (playing && direction > 0 && video.paused) playVideo();
  } else {
    pendingSeek = offset;
  }
}

async function recordings() {
  const current = ++generation;
  const day = el("date").value;
  if (!day) return;
  const query = new URLSearchParams({id: camera, date: day});
  const data = await api("segments?" + query);
  if (current !== generation || mode !== "playback") return;
  timeline = data;
  loaded = null;
  pendingSeek = null;
  playing = false;
  video.pause();
  video.removeAttribute("src");
  video.load();
  video.hidden = true;
  const length = data.end - data.start;
  position.max = String(length - 1);
  position.disabled = data.segments.length === 0;
  el("track").replaceChildren(...data.segments.map((segment) => {
    const bar = document.createElement("span");
    const from = Math.max(segment.start, data.start);
    bar.style.left = ((from - data.start) / length * 100) + "%";
    bar.style.width = ((Math.min(segment.end, data.end) - from) / length * 100) + "%";
    return bar;
  }));
  const initial = Math.max(data.start, data.segments[0]?.start || data.start);
  showPosition(initial);
  el("play-note").textContent = data.segments.length ? "点击播放，或拖动时间轴定位" : "所选日期没有已完成的录像";
  if (data.segments.length) {
    el("clip-start").value = clockString(initial);
    el("clip-end").value = clockString(Math.min(initial + 30, data.end - 1));
  }
}

function currentTime() {
  if (!timeline) return 0;
  if (loaded) return loaded.start + (pendingSeek ?? video.currentTime);
  return timeline.start + Number(position.value);
}

function startPlayback() {
  if (!timeline?.segments.length) return;
  playing = true;
  if (Number(el("rate").value) < 0) {
    video.pause();
    if (!loaded) seek(currentTime(), 1);
  } else if (loaded && video.readyState >= 1) playVideo();
  else seek(currentTime(), 1);
}

video.addEventListener("loadedmetadata", () => {
  if (!loaded || !timeline || pendingSeek === null) return;
  video.currentTime = Math.min(pendingSeek, Math.max(0, video.duration - 0.08));
  pendingSeek = null;
  if (playing && Number(el("rate").value) > 0) playVideo();
});
video.addEventListener("timeupdate", () => {
  if (loaded && timeline && pendingSeek === null) showPosition(currentTime());
});
video.addEventListener("play", () => {
  if (!loaded || !timeline) return;
  if (Number(el("rate").value) < 0) video.pause();
  else playing = true;
});
video.addEventListener("pause", () => {
  if (!video.ended && Number(el("rate").value) > 0 && pendingSeek === null) playing = false;
});
video.addEventListener("ended", () => {
  if (loaded && timeline && playing) seek(loaded.end + 0.005, 1);
});
video.addEventListener("error", () => {
  if (loaded) {
    playing = false;
    el("play-note").textContent = "录像不可读，请检查原存储硬盘是否在线";
  }
});
image.addEventListener("error", () => {
  if (mode === "live") el("notice").textContent = "实时画面连接失败，请检查摄像机权限和网络后重试";
});
position.addEventListener("input", () => {
  if (timeline) el("play-time").value = clockString(timeline.start + Number(position.value));
});
position.addEventListener("change", () => {
  if (timeline) seek(timeline.start + Number(position.value), Number(el("rate").value) < 0 ? -1 : 1);
});
setInterval(() => {
  const rate = Number(el("rate").value);
  if (playing && rate < 0 && loaded && pendingSeek === null && !video.seeking) seek(currentTime() + rate * 0.35, -1);
}, 350);

function showError(error) { el("notice").textContent = error.message; }

el("date").value = dayString();
["周一", "周二", "周三", "周四", "周五", "周六", "周日"].forEach((day, index) => {
  const label = document.createElement("label");
  label.className = "check";
  const input = document.createElement("input");
  input.type = "checkbox";
  input.value = String(index);
  label.append(input, day);
  el("weekdays").append(label);
});

action("local", () => discover(null), "click", "scan-note");
action("remote", () => {
  if (!el("routers").value) throw new Error("请先选择在线现场路由器");
  return discover(Number(el("routers").value));
}, "click", "scan-note");
action("login", async () => {
  try { await api("login", {email: el("email").value, password: el("account-password").value}); }
  finally { el("account-password").value = ""; }
  await routers();
  el("scan-note").textContent = "已登录，选择现场路由器后点代搜";
}, "submit", "scan-note");
action("refresh-routers", routers, "click", "scan-note");
action("add", async () => {
  try {
    const saved = await api("add", {key: found, user: el("camera-user").value,
      password: el("camera-password").value, substream: el("substream").checked});
    el("add").hidden = true;
    await cameras(saved.id);
    el("scan-note").textContent = "摄像机已添加";
  } finally {
    el("camera-password").value = "";
  }
}, "submit", "scan-note");

action("settings", async () => {
  const days = [...document.querySelectorAll("#weekdays input:checked")].map((input) => Number(input.value));
  await api("settings", {id: camera, disk: el("disk").value.trim(), manual: el("manual").checked,
    schedule: {days, start: el("start").value, end: el("end").value}});
  el("notice").textContent = "录像设置已保存";
}, "submit");
async function pick(target) {
  const {path} = await api("folder", {});
  if (path) el(target).value = path;
}
action("pick-disk", () => pick("disk"));
action("pick-clip", () => pick("clip-folder"), "click", "export-note");
action("live", () => {
  setMode("live");
  image.hidden = false;
  image.src = "preview?id=" + encodeURIComponent(camera);
});
action("playback", async () => { setMode("playback"); await recordings(); });
action("stop-video", () => setMode(null));
action("date", recordings, "change");
action("reload", recordings);
action("play", startPlayback);
action("pause", () => { playing = false; video.pause(); });
action("rate", () => { if (playing) startPlayback(); }, "change");
action("back", () => seek(currentTime() - 30, -1));
action("forward", () => seek(currentTime() + 30, 1));
action("export", async () => {
  if (!timeline) throw new Error("请先选择录像日期");
  const day = el("date").value;
  const epoch = (id) => new Date(day + "T" + el(id).value).getTime() / 1000;
  const {job} = await api("export", {id: camera, path: el("clip-folder").value.trim(),
    start: epoch("clip-start"), end: epoch("clip-end")});
  el("export-note").textContent = "正在导出，可继续使用监控助手…";
  for (;;) {
    await new Promise((resolve) => setTimeout(resolve, 1000));
    const result = await api("export?job=" + encodeURIComponent(job));
    if (result.error) throw new Error(result.error);
    if (result.path) {
      el("export-note").textContent = "已保存到 " + result.path;
      break;
    }
  }
}, "submit", "export-note");
action("shutdown", async () => {
  if (!window.confirm("退出后，实时预览和录像都会停止。确定退出助手？")) return;
  setMode(null);
  await api("shutdown", {});
  document.body.textContent = "XT 监控助手已退出，可关闭此标签页。";
});

cameras().catch(showError);
setInterval(() => cameras().catch(() => {}), 2500);
