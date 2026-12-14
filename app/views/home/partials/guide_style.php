<?php // 使用说明页共用样式：排版 + 界面示意图（.mk-*） ?>
<style>
/* —— 说明书排版 —— */
.gd-toc { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; margin: 0; padding: 0; list-style: none; counter-reset: gd; }
.gd-toc a { display: flex; align-items: center; gap: 10px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 12px; background: var(--card); text-decoration: none; color: var(--ink-2); font-size: 14px; font-weight: 600; }
.gd-toc a:hover { border-color: var(--accent); color: var(--accent); }
.gd-toc .step { width: 26px; height: 26px; font-size: 13px; flex: none; }
.gd-step { display: grid; grid-template-columns: minmax(0, 5fr) minmax(0, 6fr); gap: 36px; align-items: start; scroll-margin-top: 90px; }
.gd-step + .gd-step { padding-top: 48px; border-top: 1px solid var(--line); }
.gd-text { display: flex; flex-direction: column; gap: 14px; min-width: 0; }
.gd-text h2 { margin: 0; font-size: 26px; line-height: 36px; display: flex; align-items: center; gap: 12px; }
.gd-text p { margin: 0; font-size: 15px; line-height: 26px; color: var(--text); }
.gd-list { margin: 0; padding-left: 22px; font-size: 15px; line-height: 26px; color: var(--ink-3); }
.gd-list li + li { margin-top: 6px; }
.gd-list b, .gd-text p b { color: var(--ink); }
.gd-tip { padding: 12px 14px; border-radius: 12px; background: var(--accent-soft); color: var(--ink-2); font-size: 14px; line-height: 23px; }
.gd-warn { padding: 12px 14px; border-radius: 12px; background: var(--amber-bg); color: var(--ink-2); font-size: 14px; line-height: 23px; }
.gd-figs { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
.gd-cap { font-size: 13px; color: var(--muted); text-align: center; margin-top: 8px; }
.gd-n { display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 20px; border-radius: 999px; background: #E5484D; color: #fff; font-size: 12px; font-weight: 700; line-height: 1; vertical-align: 1px; margin: 0 2px; flex: none; }
.gd-course { padding: 24px; display: flex; flex-direction: row; flex-wrap: wrap; align-items: center; gap: 20px 32px; }
.gd-course-text { flex: 1 1 420px; display: flex; flex-direction: column; gap: 8px; min-width: 0; }
.gd-course-text p { margin: 0; }
.gd-course-btns { display: flex; flex-wrap: wrap; gap: 12px; }
.gd-viewer { flex: 1 1 100%; width: 100%; display: flex; flex-direction: column; gap: 12px; outline: none; }
.gd-viewer-stage { position: relative; aspect-ratio: 16 / 9; background: #f2f4f7; border: 1px solid rgba(0,0,0,.08); border-radius: 10px; overflow: hidden; }
.gd-viewer-stage canvas { display: block; width: 100%; height: auto; cursor: pointer; }
.gd-viewer-msg { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; color: #667085; font-size: 15px; text-align: center; padding: 16px; }
.gd-viewer-msg[hidden] { display: none; }
.gd-viewer-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 10px; }
.gd-viewer-num { display: inline-flex; align-items: center; gap: 6px; font-size: 15px; color: #475467; }
.gd-viewer-num input { width: 56px; height: 36px; text-align: center; border: 1px solid rgba(0,0,0,.15); border-radius: 8px; font: inherit; }
.gd-viewer:fullscreen { background: #111; justify-content: center; padding: 16px; }
.gd-viewer:fullscreen .gd-viewer-stage { aspect-ratio: auto; max-height: calc(100vh - 90px); background: #111; border: 0; display: flex; align-items: center; justify-content: center; }
.gd-viewer:fullscreen .gd-viewer-stage canvas { width: auto !important; max-width: 100%; max-height: calc(100vh - 90px); }
.gd-viewer:fullscreen .gd-viewer-num { color: #ddd; }
.gd-req { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 16px; }
.gd-req .card { padding: 20px; gap: 8px; }
.gd-flow { width: 100%; height: auto; display: block; }
.gd-flow-wrap { overflow-x: auto; margin: 0 -4px; padding: 0 4px; }
@media (max-width: 720px) { .gd-flow-wrap .gd-flow { min-width: 640px; } }

/* —— 界面示意图（照软件和网站的样子画的，不是截图） —— */
.mk { --mb: #1a6fb5; --mbs: #eaf2fa; --mline: #e3e8ef; --mtext: #1f2733; --mmuted: #6b7785; --mok: #1a7f5a; --moks: #e8f5ef; --mwarn: #b7791f; --mwarns: #fdf5e6;
    border: 1px solid #cfd6e0; border-radius: 10px; overflow: hidden; background: #f5f7fa; box-shadow: 0 10px 30px rgba(17, 24, 39, .08); font-size: 12px; line-height: 1.5; color: var(--mtext); }
.mk-bar { height: 30px; display: flex; align-items: center; gap: 8px; padding: 0 10px; background: #fff; border-bottom: 1px solid var(--mline); font-size: 12px; color: var(--mmuted); }
.mk-bar .t { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.mk-bar .wc { letter-spacing: 8px; color: #9aa4b2; }
.mk-bar .url { flex: 1; min-width: 0; height: 20px; border-radius: 6px; background: #f1f4f8; padding: 0 10px; display: flex; align-items: center; white-space: nowrap; overflow: hidden; }
.mk-app { display: flex; min-height: 250px; }
.mk-side { width: 150px; flex: none; background: #fff; border-right: 1px solid var(--mline); padding: 12px 10px; display: flex; flex-direction: column; gap: 10px; }
.mk-brand { display: flex; align-items: center; gap: 8px; font-weight: 700; font-size: 13px; }
.mk-logo { width: 24px; height: 24px; border-radius: 6px; background: var(--mb); color: #fff; display: inline-flex; align-items: center; justify-content: center; font-size: 13px; }
.mk-brand small { display: block; font-weight: 400; color: var(--mmuted); font-size: 11px; }
.mk-nav { display: flex; flex-direction: column; gap: 2px; }
.mk-nav span { padding: 6px 8px; border-radius: 6px; color: var(--mtext); }
.mk-nav span.on { background: var(--mbs); color: var(--mb); font-weight: 600; }
.mk-foot { margin-top: auto; display: flex; flex-direction: column; gap: 3px; padding-top: 8px; border-top: 1px solid var(--mline); font-size: 11px; }
.mk-kv { display: flex; justify-content: space-between; gap: 6px; }
.mk-kv span { color: var(--mmuted); }
.mk-kv b { font-weight: 600; text-align: right; white-space: nowrap; }
.mk-link { color: var(--mb); }
.mk-main { flex: 1; min-width: 0; padding: 12px; display: flex; flex-direction: column; gap: 10px; }
.mk-card { background: #fff; border: 1px solid var(--mline); border-radius: 8px; padding: 10px 12px; display: flex; flex-direction: column; gap: 7px; }
.mk-card h4 { margin: 0; font-size: 13px; }
.mk-hint { color: var(--mmuted); font-size: 11px; }
.mk-row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.mk-in { flex: 1 1 120px; min-width: 0; height: 26px; border: 1px solid #cfd6e0; border-radius: 6px; padding: 0 8px; display: flex; align-items: center; color: var(--mmuted); background: #fff; white-space: nowrap; overflow: hidden; }
.mk-in.val { color: var(--mtext); }
.mk-btn { height: 26px; padding: 0 12px; border-radius: 6px; background: var(--mb); color: #fff; display: inline-flex; align-items: center; white-space: nowrap; font-weight: 600; }
.mk-btn.ghost { background: #fff; color: var(--mb); border: 1px solid #b9cfe6; }
.mk-btn.sm { height: 22px; padding: 0 9px; font-size: 11px; }
.mk-pill { display: inline-block; padding: 0 7px; border-radius: 999px; font-size: 10.5px; line-height: 18px; background: #eef1f5; color: var(--mmuted); margin-left: 6px; font-weight: 500; }
.mk-pill.ok { background: var(--moks); color: var(--mok); }
.mk-pill.warn { background: var(--mwarns); color: var(--mwarn); }
.mk-msg { font-size: 11px; color: var(--mok); }
.mk-msg.busy { color: var(--mb); }
.mk-tbl { width: 100%; border-collapse: collapse; font-size: 11px; }
.mk-tbl th { text-align: left; font-weight: 600; color: var(--mmuted); padding: 5px 6px; border-bottom: 1px solid var(--mline); white-space: nowrap; }
.mk-tbl td { padding: 6px; border-bottom: 1px solid var(--mline); vertical-align: middle; }
.mk-tbl tr.warn td { background: #fffaf0; }
.mk-tbl .mono, .mk .mono { font-family: Consolas, Menlo, monospace; }
.mk-box { width: 13px; height: 13px; border-radius: 3px; border: 1.5px solid #9aa4b2; display: inline-block; vertical-align: -2px; }
.mk-box.on { background: var(--mb); border-color: var(--mb); position: relative; }
.mk-box.on::after { content: ""; position: absolute; left: 3.5px; top: 0.5px; width: 3px; height: 7px; border: solid #fff; border-width: 0 2px 2px 0; transform: rotate(45deg); }
.mk-sw { width: 28px; height: 16px; border-radius: 999px; background: #cfd6e0; display: inline-block; position: relative; vertical-align: middle; }
.mk-sw::after { content: ""; position: absolute; top: 2px; left: 2px; width: 12px; height: 12px; border-radius: 999px; background: #fff; }
.mk-sw.on { background: #2457D6; }
.mk-sw.on::after { left: 14px; }
.mk-chip { display: inline-flex; align-items: center; height: 22px; padding: 0 9px; border-radius: 999px; border: 1px solid var(--mline); background: #fff; font-size: 11px; }
.mk-chip.on { border-color: #2457D6; color: #2457D6; background: #e6edfd; font-weight: 600; }
.mk-host { border: 1px solid var(--mline); border-radius: 8px; padding: 8px 10px; display: flex; flex-direction: column; gap: 6px; }
.mk-host .hn { font-weight: 700; }
.mk-host .ha { color: var(--mmuted); margin-left: 8px; font-size: 11px; }
.mk-prn { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; padding-top: 6px; border-top: 1px dashed var(--mline); }
.mk-prn .pn { flex: 1 1 140px; min-width: 0; }
.mk-prn small { display: block; color: var(--mmuted); font-size: 10.5px; }
.mk-remote { display: flex; align-items: center; gap: 10px; }
.mk-remote .ico { width: 30px; height: 30px; border-radius: 8px; background: var(--mbs); display: inline-flex; align-items: center; justify-content: center; flex: none; color: var(--mb); }
.mk-remote .body { flex: 1; min-width: 0; }
.mk-remote .sub { color: var(--mmuted); font-size: 11px; }
.mk-web { background: #fff; }
.mk-web .mk-main { background: #f7f9fc; }
.mk-hi { outline: 2px solid #E5484D; outline-offset: 2px; border-radius: 6px; position: relative; }
.mk-hi > .gd-n { position: absolute; top: -11px; right: -11px; z-index: 1; }
.mk-hi.mk-inline { display: inline-flex; }
.mk-bar .mk-hi { outline-offset: 0; }
.mk-bar .mk-hi > .gd-n { position: static; margin-left: 4px; }
.mk-pill { white-space: nowrap; }
.mk-in.mk-hi, .mk-select.mk-hi { overflow: visible; }
.mk-msg.mk-hi { display: block; min-width: 0; overflow-wrap: anywhere; }
.mk-dialog { background: #fff; padding: 14px; display: flex; flex-direction: column; gap: 10px; }
.mk-field { display: grid; grid-template-columns: 70px minmax(0, 1fr); gap: 8px; align-items: center; }
.mk-field > span { color: var(--mmuted); }
.mk-select { height: 28px; border: 1px solid #cfd6e0; border-radius: 6px; padding: 0 8px; display: flex; align-items: center; justify-content: space-between; gap: 8px; background: #fff; white-space: nowrap; overflow: hidden; }
.mk-drop { border: 1px solid #cfd6e0; border-radius: 6px; box-shadow: 0 8px 20px rgba(17, 24, 39, .12); background: #fff; overflow: hidden; }
.mk-drop div { padding: 6px 10px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.mk-drop div.on { background: var(--mb); color: #fff; }

@media (max-width: 900px) {
    .gd-step { grid-template-columns: minmax(0, 1fr); gap: 24px; }
}
@media (max-width: 560px) {
    .mk-app { flex-direction: column; }
    .mk-side { width: auto; border-right: 0; border-bottom: 1px solid var(--mline); }
    .mk-nav { flex-direction: row; flex-wrap: wrap; }
    .mk-foot { margin-top: 0; }
    .gd-text h2 { font-size: 22px; line-height: 30px; }
    .mk-tbl .hide-sm { display: none; }
}
</style>
