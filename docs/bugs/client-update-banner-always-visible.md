# 用户端更新黄条一直显示「立即更新 / 稍后」

## 现象

用户端 v1.0.2 顶部有一条黄色提示，只有「立即更新」和「稍后」，没有「发现新版本」文字。点「稍后」也不消失。当时用户端已是最新，不该提示更新。

## 根因

更新条 HTML 用 `hidden` 默认藏起来，CSS 却写了 `.update-banner { display: flex }`。WebView2 里作者样式会盖掉 `hidden` 的 `display: none`，空黄条和两个按钮一直露着。

## 修复

用户端 CSS 增加 `[hidden] { display: none !important; }`。版本 1.0.3。储存端侧栏同样问题在 1.0.8 用同一规则修掉。

## 验证

- 交叉编译并发布绿色版后，检查更新应看到用户端 1.0.3
- Windows 真机：已是最新时不应出现黄条；有新版本时才出现带文字的提示；点「稍后」应隐藏

## 预防

带 `display: flex` 的块如果还用 `hidden` 控制显隐，必须同时写 `[hidden] { display: none !important; }`，或改用 class，不要只靠 HTML `hidden`。
