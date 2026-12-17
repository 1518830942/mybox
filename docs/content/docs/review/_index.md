---
title: 方案复审记录
linkTitle: 方案复审
description: 对照 MyGo v1.0.0-beta.13 真实源码、跨平台边界与合规红线的逐项审查及修订结论
weight: 40
---

## 复审结论摘要 {#summary}

**结论：通过（修订后可进入 Phase 1 实现）**

在动工编写任何业务代码之前，已逐项核对 `github.com/egoist/mygo@v1.0.0-beta.13` 真实源码接口、跨平台差异、安全隔离边界与第三方平台风控约束。复审共发现 **6 项需要在编码前锁死的关键细节**，已全部转化为设计修订项并纳入各阶段验收约束。

---

## 逐项复审发现与修订 {#findings}

### 复审项 1：无边框悬浮窗拖拽与 `Untrusted` 沙箱冲突（高危，已修订）
- **实证核对**：查阅 `mygo@v1.0.0-beta.13/docs/frontend.md` 发现，MyGo 中无边框窗口依赖 CSS `--app-region: drag` 实现拖拽，但当窗口标记为 `PageOptions.Untrusted: true` 时，MyGo 会强制**禁用其拖拽区域与窗口控制能力**。
- **潜在故障**：若直接将 B 站音乐插件的 `floating.html` 作为 `Untrusted` 顶层窗口加载，迷你音乐悬浮窗将无法拖动，也无法动态展开/收起高度。
- **修订方案**：
  - 所有插件创建的原生悬浮窗均加载主程序受信任壳页面 `/floating/:windowId`（自带极简 `--app-region: drag` 拖拽条、置顶/收起/关闭按钮及 `SetSize` 能力）；
  - 插件自身的 `floating.html` 嵌套在壳页面内的沙箱 `iframe` 中，通过 `postMessage` 调用 `window.utools` SDK（含 `resizeFloatingWindow(w, h)`）。既守住安全隔离，又保证无边框拖拽与高度伸缩丝滑可用。

### 复审项 2：`Alt+Space` 全局热键在 macOS / Windows 上的冲突处理（中危，已修订）
- **实证核对**：`mygo.GlobalShortcut.Register("Alt+Space", fn)` 在 Windows 上若被 PowerToys Run 占用会返回错误；在 macOS 上若被 Raycast 等工具占用，Carbon 热键可能出现双响应。
- **修订方案**：
  - 遵循用户明确指定，默认快捷键固定为 **`Alt+Space`**；
  - 启动时记录热键注册状态；若注册失败，不崩溃也不静默失败，在主面板顶栏与系统托盘菜单明确标注冲突原因，并在设置页提供实时改键（`Unregister` → `Register`）与冲突即时检测。

### 复审项 3：文件搜索实时监听无需额外引入 `fsnotify`（简化架构，已修订）
- **实证核对**：查阅 `mygo@v1.0.0-beta.13/watch.go` 确认 MyGo 原生内置 `WatchFiles` 及 `FileWatchOptions{Recursive: true}`，自带跨平台递归监听与事件防抖合并（`FileCreate / FileWrite / FileRemove / FileRename / FileHint`）。
- **修订方案**：Phase 2 直接基于 MyGo 原生 `WatchFiles` 实现增量监听，减少三方依赖并降低 macOS/Linux 文件句柄泄漏风险；仅对用户勾选的根目录开启监听，排除 `.git`/`node_modules` 等高频噪音目录。

### 复审项 4：剪贴板与文件拖入的真实路径获取（确认可行）
- **实证核对**：
  - 查阅 `mygo@v1.0.0-beta.13/window.go` 确认 `win.OnFileDrop` 与前端 `onFileDrop` 均直接返回操作系统真实绝对路径列表（`Paths []string`），不存在浏览器 `<input type="file">` 拿不到真实路径的问题；
  - 查阅 `mygo@v1.0.0-beta.13/clipboard.go` 确认 `mygo.Clipboard.ReadFiles()` 可直接读取剪贴板复制的文件路径，`Read(transfer.Format...)` 可读取剪贴板文本与 PNG 图片字节。
- **修订方案**：Phase 3（部门归档）与 Phase 4（万能待办）直接接入 `OnFileDrop` + `Clipboard.ReadFiles / Read`，实现真正的一拖即归档、一按即把截图或文件送入待办。

### 复审项 5：部门/项目平铺多版本文件的命名冲突与外部变更对账（中危，已修订）
- **风险点**：多版本真实文件全部平铺在项目目录内（如 `方案_v1.0.docx`、`方案_v2.0.docx`），用户可能直接在访达/资源管理器手动改名、删掉某个旧版本，或归档时填入已存在的版本号。
- **修订方案**：
  - **禁止静默覆盖**：归档写入前检测目标路径是否已存在，若冲突则直接拒绝并提示用户换版本号（如 `v2.1`）；
  - **只写安全文件名**：严格清洗文档名与版本号中的非法路径字符（`/`、`\`、`..`、`:`、`*`、`?` 等），确保无法越出项目目录；
  - **打开前校验 + 懒对账**：列表加载与打开文件时校验磁盘文件存在性；若当前选用版本被外部删除，自动提示并允许一键重选其他仍存在的真实版本。

### 复审项 6：B 站公开搜索 WBI 签名与三端国内直连路由（高危，已修订）
- **风险点**：
  1. 当开发机开启本地代理（`HTTP_PROXY` / `HTTPS_PROXY`）时，国内源（B 站、抖音、知乎、小红书）若误走代理极易触发风控或断流；
  2. B 站公开搜索（`/x/web-interface/wbi/search/type`）与音频播放地址接口需要匿名 `buvid3` Cookie（`/x/frontend/finger/spi`）与 WBI `w_rid/wts` 公共参数，否则会返回 `-412`。
- **修订方案**：
  - Phase 1 即建立 `internal/netutil.DirectClient()`（显式 `Proxy: nil`），并编写自动化单测强制校验：即使进程环境变量存在 `HTTPS_PROXY`，直连客户端也绝不经过代理；
  - Phase 7 的 `builtin-plugins/bili-music` 插件使用纯 JS 实现 WBI 公共参数计算并通过 `utools.httpRequest({ directCN: true })` 调用，同时音频流经由本机回环 `/media/bili` 透传 `Range` 与 `Referer: https://www.bilibili.com`，既保持核心插件引擎纯净无 B 站硬编码，又确保跨平台音频流畅播放与进度拖拽。

---

## 复审后技术栈与守卫清单 {#guardrails}

- **自动化守卫（`./scripts/check.sh`，从 Phase 1 起随阶段递增）**：
  1. `go vet ./...` + `go test -race ./...`
  2. 国内直连绕过代理单测守卫
  3. 前端 `tsc --noEmit` + `vite build`
  4. OINK 伴生文档 `hugo --minify --printPathWarnings` 零告警校验
  5. Phase 8 增加 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build` 交叉编译门禁
- **界面实测门禁**：每阶段涉及前端界面改动时，必须自主通过浏览器完成 PC（`1280×800`、`1080×800`）与窄屏（`390×844`、`375×667`）及深浅色主题实测，发现问题当场修复后再关闭预览标签页并更新进度台账。
