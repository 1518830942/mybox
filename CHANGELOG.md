# 变更日志（CHANGELOG）

所有面向使用体验与功能交付的重要变化均记录于此。

## [2.0.0] - 2026-12-17

### 重大架构升级：100% 纯原生 UI（零 WebView）
- **全面迁移至 MyGo 原生 UI（`mygo/ui`）**：主面板与所有插件悬浮窗改由 MyGo 原生 GPU 引擎（Metal / Direct3D 11 / OpenGL）直接渲染，彻底移除 WebView、React/Vite 与 Node.js 构建依赖，支持浅色 / 深色 / 跟随系统主题、无边框毛玻璃拖拽与原生系统文件拖入（`OnFileDrop`）。
- **纯 Go Goja JS 插件引擎**：引入纯 Go（零 CGO）`goja` 运行时直接执行 `plugin.json` + `main.js` 插件，兼容 `utools.onPluginEnter` / `dbStorage` / `httpRequest`（域名白名单 + 防 SSRF 重定向 + 国内直连）/ `addTodo` / 声明式原生渲染 `render` / 原生置顶悬浮窗 `openFloating`。
- **原生 B 站迷你音乐悬浮窗与系统原生音频播放**：`bili-music` 插件迁移为纯 JS 声明式渲染，悬浮窗使用 MyGo 原生无边框置顶窗口（`360×148` 折叠态 ↔ `360×332` 展开队列），并通过 `mygo/ui/video.OpenURL` 驱动系统原生媒体框架（AVFoundation / Media Foundation / GStreamer）直接流式播放回环 `/media/bili/audio`。
- **三端收藏零 WebView 化**：支持一键使用系统默认浏览器打开抖音/知乎/小红书收藏页，搭配分享口令/链接粘贴、剪贴板导入与浏览器书签 HTML 批量导入、追踪参数去重与 7 天积灰提醒。
- **质量门禁升级**：`scripts/check.sh` 新增零 WebView 机械守卫；新增 `ui.NewTester` 原生界面端到端交互与深浅色渲染测试；GitHub Actions 发布流水线精简为纯 Go 构建。

## [1.0.0] - 2026-12-17

### 新增
- 首次交付涵盖 7 大核心模块的跨平台桌面效率工具箱（Go 极速文件搜索、拼音模糊应用启动、部门/项目平铺多版本归档、极简万能待办、三端收藏与积灰提醒、类 uTools JS 插件系统、B 站音乐搜索与迷你悬浮窗）及 macOS / Windows / Linux 跨平台安装包。
