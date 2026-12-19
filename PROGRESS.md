# MyBox 开发与验收进度（PROGRESS）

## 总览

- **当前版本**：**`v3.0.0`（Super Input 超级输入 · 键盘优先单轴交互 · 去 AI 味纯原生视觉 · 动态岛并发状态栏）**
- **交付状态**：基于 HCI 经典论文与一流桌面工具交互方案形成 [v3 产品交互与设计圣经](docs/v3-product-design-bible.md)，完成全栈 1:1 重构、24 张宽/窄屏与悬浮窗真实渲染视觉审计、8 组真实键盘/鼠标派发 `-race` 对抗回归测试及全量返工打磨，全仓通过 `./scripts/check.sh` 5/5 门禁。

## 阶段里程碑

| 阶段 | 内容 | 状态 | 验收证据 |
| :--- | :--- | :--- | :--- |
| **Phase 0 ~ 8** | WebView 初版完整落地全部 7 大模块与 `v1.0.0` 首次发版 | ✅ 已完成 | `v1.0.0` 已归档发布于 GitHub Releases |
| **v2.0.0 原生重构** | **全面切换至 MyGo 原生 UI（零 WebView、零 Node.js）+ Goja 纯 Go JS 插件引擎 + 原生悬浮窗与系统原生音频流播放** | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿（含零 WebView 守卫）；`ui.NewTester` 覆盖全部 7 模块 + 拖入文件 + 原生 B 站迷你悬浮窗 |
| **v2.1.0 极致提速** | **Trigram CSR 倒排 + 二进制快照/WAL + 零分配拼音 + WAL 读写分离 + 去 N+1 查询 + Goja 直译 + 原生 UI 行级精细重绘与零本地 HTTP 图标直读** | ✅ 已完成 | Apple M1 基准实测：10 万文件搜索 `53.06 ms → 0.011 ms`（**4,803×**）、拼音+后缀 `4.94 ms → 0.00067 ms`（**7,344×**）、200 应用搜索 `220.6 µs → 1.08 µs`（**204×**） |
| **v2.2.0 应用内更新** | **MyGo 原生签名差分自动更新 + 实时进度条 + 崩溃自动回滚 + 设置页/顶部提醒条/托盘入口 + CI 自动签名清单发布** | ✅ 已完成 | `internal/service/updater` 全流程单测 + 原生 UI 宽窄屏深浅色截图验收 |
| **v3.0.0 交互与视觉重做** | **Super Input（`/` 与 `@` + IME 容错 + 胶囊与附件托盘 + 零弹窗智能意图）+ 统一动作面板（`Tab`/`⌘K`）+ 真撤销 `⌘Z` & 300ms 防误触锁 + Alfred 前缀锁定 + 暖灰单色深浅主题 + 动态岛 `1+1+N` 状态栏 + 对抗式审计全量返工** | ✅ 已完成 | 24 张 `780×580` / `390×720` / 悬浮窗深浅色实渲染截图逐张复审通过；12 包 `go test -race -count=1 ./...` 零竞态全绿；80 行列表按键进一步降至 `35.4 µs/op`；`./scripts/check.sh` 5/5 全绿 |

## v2.0.0 原生 UI 架构升级要点（2026-12-17）

1. **彻底去除 WebView**：
   - 删除 `frontend/`、`internal/devbridge/`、`internal/desktop/bindings.go`、内置 HTML 插件页与 `favorites` 嵌入式 `Untrusted` WebView 扫描器；`scripts/check.sh` 新增零 WebView 机械门禁。
   - 主面板与所有悬浮窗统一改用 `mygo.NewWindow(WindowOptions{ ..., Content: ui.View(...) })`，由 MyGo 原生 UI 引擎（Metal / Direct3D 11 / OpenGL）直接绘制，内置完整浅色 / 深色 / 跟随系统主题、窗口拖拽（`DragWindow`）与系统文件拖拽接收（`OnFileDrop`）。
2. **纯 Go Goja JS 插件运行时（`internal/service/plugins`）**：
   - 引入纯 Go（零 CGO）JS 引擎 `github.com/dop251/goja`，沙箱运行 `plugin.json` + `main.js`。
   - 提供同步 `utools.dbStorage`、域名白名单 + 重定向 SSRF 守卫的 `utools.httpRequest`（国内源强制直连）、`utools.addTodo`、`utools.render(...)` 声明式原生界面与 `utools.openFloating(...)` 原生无边框置顶悬浮窗。
   - 内置 `quick-notes`（速记便签 + 置顶悬浮便签）与 `bili-music`（B 站 WBI 搜索 + 迷你悬浮窗 + `mygo/ui/video.OpenURL` 系统原生音频播放）全部迁移为纯 `main.js` 零 WebView 插件。
3. **无头实测与视觉截图验收（`internal/nativeui/nativeui_test.go`）**：
   - 使用 `ui.NewTester` 验证零未追踪信号读取（`Untracked() == 0`），贯通 7 大模块交互、真实文件拖入与 B 站迷你悬浮窗折叠/展开队列（`360×148` ↔ `360×332`）。
   - 通过 `tt.Image()` 渲染 17 张真实 PNG 截图覆盖 `780×580` 深浅色、`390×720` 窄屏深浅色与迷你音乐悬浮窗，发现并修复了聚焦态主按钮背景对比度问题（改用 `ui.PrimaryButton`）与底部 Toast 复用 ID 防叠压问题，复测全部清晰无瑕疵。
