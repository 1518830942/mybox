# MyBox 分阶段开发与验收进度（PROGRESS）

> 严格执行：**单阶段实现 → 自动化测试 → 界面/交互实测调试 → 更新本文件与伴生文档 → 再进入下一阶段**。

## 总览

- **当前已完成**：**全部 8 个阶段（Phase 0 ~ Phase 8，完整覆盖全部 7 项核心需求）已实现并通过全量门禁与真实浏览器端到端验收**
- **发布状态**：`v1.0.0` Ready（macOS / Windows / Linux 纯 Go 零 CGO 均可直接编译交付）

## 阶段清单

| 阶段 | 内容 | 状态 | 验收证据 |
| :--- | :--- | :--- | :--- |
| **Phase 0** | 工程目录、原始需求、架构与模块 Spec、方案复审 | ✅ 已完成 | 需求/Spec/复审文档齐备；OINK 文档站零告警构建通过 |
| **Phase 1** | 桌面底座（`Alt+Space`/托盘/SQLite/国内直连）+ 命令面板 + 应用启动（需求 2） | ✅ 已完成 | `./scripts/check.sh` 全绿；实测本机 112 应用拼音检索、设置持久化与四套视口深浅色零溢出 |
| **Phase 2** | Go 类 Everything 文件搜索（需求 1） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；10,000 条索引实测检索 **0.025 ms**；实测拼音/过滤/目录持久化与四套视口零溢出 |
| **Phase 3** | 部门/项目快速归档与平铺多版本切换（需求 3） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；实测平铺双真实文件留存、自由切换当前版并重启持久化、四套视口深浅色零溢出 |
| **Phase 4** | 极简万能待办与图片/文件附件（需求 4） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；实测跨模块一键加待办、Token 白名单缩略图与灯箱大图预览、删除待办不删原文件 |
| **Phase 5** | 抖音/知乎/小红书收藏扫描与吃灰提醒（需求 5） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；实测三端分享文案导入、追踪参数规范化幂等去重（`added=0, skipped=1`）、吃灰抽签、一键转待办（角标联动）及四套视口深浅色零溢出 |
| **Phase 6** | 类 uTools JS 插件系统与悬浮窗 SDK（需求 6） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；实测输入 `bq` 唤起内置 `quick-notes` 插件、独立 KV 持久化、一键转待办（角标联动）、拉起并实时同步 `悬浮便签` 悬浮窗、本地目录安装外部插件及四套视口深浅色零溢出 |
| **Phase 7** | B 站音乐搜索插件 + 迷你音乐悬浮窗（需求 7） | ✅ 已完成 | `./scripts/check.sh` 5/5 全绿；实测 `bz 晴天` 命中并自动检索出 19 条 B 站公开音视频、回环 `/media/bili/audio` 真流式播放推进至 `0:54 / 4:29`、悬浮窗队列展开（`146px → 326px`）与重启持久化、四套视口深浅色零溢出 |
| **Phase 8** | 全量门禁、跨平台交叉编译（macOS/Windows/Linux）与收口验收 | ✅ 已完成 | 升级 `./scripts/check.sh` 6 步机械守卫全部通过；修复文件搜索并发启动与新增目录竞态覆盖；7 大需求端到端 + 4 视口 × 7 页签（28 项矩阵）全零溢出零报错；三端纯 Go 产物齐全 |

## 阶段推进记录

### Phase 8 — 2026-12-17
- **架构守卫与全量门禁加固（`scripts/check.sh`）**：
  - 升级为 6 步机械化门禁：新增前端/插件零研发术语守卫、全仓生产 HTTP 客户端强制收口 `internal/netutil` 守卫、零 CGO 守卫、全包无缓存竞态测试（`go test -race -count=1 ./...`）、`darwin` + `windows/amd64` + `linux/amd64` 三端纯 Go 交叉编译以及 OINK 文档站零告警检查。
- **并发缺陷修复（`internal/service/filesearch/filesearch.go`）**：
  - 端到端压测中捕获真实竞态：冷启动后台 `RebuildIndex()` 扫描期间若并发调用 `AddRoot()`，重建收尾阶段会整表覆盖导致新增目录条目被误清；已重构为按活跃 `root_id` 合并与分根落库，同时保留并发新增目录并清理并发移除目录，彻底消除丢更新问题。
- **全量端到端与 28 矩阵验收**：
  - 单轮自动化端到端实测贯通 7 项核心需求：默认热键 `Alt+Space`、应用索引启动、文件搜索（0.201 ms）、部门归档平铺双真实文件、删除待办不删原文件、三端收藏导入+追踪参数去重+转待办、内置 `bili-music` & `quick-notes` 插件加载与 `bz 晴天` 匹配；同步在 `1280×800` 浅色、`1080×800` 深色、`390×844` 深色、`375×667` 浅色下遍历全部 7 个功能页签（28 项视口矩阵），全部零溢出、零控制台异常。
- **文档与交付收口**：完善 [README.md](README.md)、[CHANGELOG.md](CHANGELOG.md)（v1.0.0）与伴生文档进度台账。

### Phase 7 — 2026-12-17
- **回环 B 站音视频与封面代理（`internal/service/plugins/bili_media.go`）**：
  - 在独立回环媒体端口挂载 Token 鉴权的 `/media/bili/audio` 与 `/media/bili/cover` 路由，所有国内上游请求严格经 `netutil.DirectClient()` 绕过本机代理。
  - `/media/bili/audio` 仅接受正则校验通过的 `BV` 号（杜绝 SSRF），自动解析公开 `view` + DASH 音频流（`fnval=16&try_look=1`，失败自动回退 HTML5 MP4）并按 `(bvid, cid)` 缓存 10 分钟；透传 `Referer: https://www.bilibili.com/`、完整 HTTP `Range` / `206 Partial Content` 字节拖拽，并将 `application/octet-stream` 规范化为 `audio/mp4` 以兼容 macOS/Windows/Linux 全端 WebView `<audio>`。
  - `/media/bili/cover` 仅白名单放行 `*.hdslb.com`，彻底消除专辑封面防盗链裂图。
- **内置首方 B 站音乐 JS 插件（`builtin-plugins/bili-music/`）**：
  - 完整构建于 Phase 6 插件系统与悬浮窗 SDK 之上（`plugin.json` 声明 `http:bilibili.com`、`floatingWindow`、`storage`、`todo`），主命令栏支持 `bz 晴天` / `music 周杰伦` 带参直达自动搜索，同时支持直接粘贴 BV 号、热搜快捷词、加入播放队列与一键转待办。
  - 迷你音乐悬浮窗（`floating.html`）默认紧凑态 `344×146`（封面、歌名、UP 主、上一首/播放暂停/下一首、可拖拽进度条、静音与队列数），点击「队列」可平滑展开至 `344×326` 管理歌单、跳转原视频，并持久化队列状态与展开态。
- **测试与实测验收**：
  - `./scripts/check.sh` 5/5 全绿（单测覆盖 Token 鉴权、非法 BV 号与非 `hdslb.com` 拦截、`Range: bytes=0-9` 返回 `206` + `audio/mp4` + 缓存命中、`bili-music` 清单加载与 `bz 晴天` 带参匹配 + macOS/Windows 纯 Go 交叉编译）。
  - 浏览器与 Chrome CDP 实测：排查并修复纯 JS MD5 64 位长度高 32 位移位回绕缺陷，随后主框输入 `bz 晴天` 直接检索出 19 条真实 B 站结果并加载封面；点击播放拉起 `B 站音乐 · 迷你悬浮窗`，实测真音频流连续播放至 `0:54 / 4:29`；点击「队列 2」平滑展开歌单抽屉；发现重启重载时 326px 展开态窗口内部抽屉未自动同步展开，已补齐高度自适应恢复并完成 `1280×800`、`1080×800`、`390×844`、`375×667` 深浅色全量复测（零溢出、零报错）。

### Phase 6 — 2026-12-17
- **类 uTools JS 插件系统与悬浮窗宿主（`internal/service/plugins`、`internal/media`）**：
  - 支持 `plugin.json` 清单校验、内置插件（`go:embed all:builtin-plugins`）与用户本地目录外部插件安装/重载/启停/卸载，以及主面板全局搜索直接按触发词匹配并运行插件。
  - 独立回环媒体端口提供 `/plugin-sdk.js` 与 `/plugins/<id>/*` 托管，自动向插件 HTML 注入兼容层 `window.utools` / `window.mybox`（支持 `onPluginEnter`、`dbStorage` 独立 SQLite KV、`httpRequest` 域名白名单 + 国内直连代理、`addTodo`、`createFloatingWindow` / `resizeFloatingWindow` / `closeFloatingWindow` / `postToWindow` / `onWindowMessage`），并严格拦截路径穿越与未授权外域请求。
  - 悬浮窗采用受信任壳页 `/floating/:windowId`（桌面端 `MyGoFloatingDriver` 创建无边框置顶窗口并保留 `--app-region: drag`，浏览器模式降级为可拖拽置顶画中画卡片）+ 独立沙箱 `<iframe>` 承载插件页面。
  - 内置首个验证插件 `builtin-plugins/quick-notes/`（快捷便签），完整走通 `onPluginEnter`、独立存储、一键转待办与主窗/悬浮窗双向实时同步。
- **前端插件运行器与管理面板（`PluginFrame.tsx`、`FloatingShell.tsx`、`PluginsPanel.tsx`）**：
  - 主命令面板新增「插件」页签及沙箱插件运行视图；支持本地目录导入外部插件、启用/停用、卸载外部插件及画中画悬浮窗管理。
- **测试与实测验收**：
  - `./scripts/check.sh` 5/5 全绿（单测覆盖内置/外部插件加载、触发词匹配、插件间 KV 严格隔离、HTTP 权限域名白名单拒绝与放行、插件转待办、悬浮窗生命周期与双向消息通道、路径穿越拒绝 + macOS/Windows 纯 Go 编译）。
  - 浏览器与 Chrome CDP 实测：主输入框输入 `bq` 直接匹配并运行 `快捷便签`，写入文本后一键「转入待办」与「拉起悬浮便签窗」，确认悬浮窗实时显示同步内容且顶栏 `待办 1` 角标联动；在「插件」页安装本地外部插件目录并验证进程重启后插件与 SQLite `plugin_kv` 均完整持久化；实测中发现手机端 `.pinyin-tag` 全局隐藏导致插件版本号与触发词消失，已收紧为 `.app-row .pinyin-tag` 并重新通过 `1280×800`、`1080×800`、`390×844`、`375×667` 深浅色全量复测（零溢出、零报错）。

### Phase 5 — 2026-12-17
- **三端收藏扫描与吃灰提醒 Go 服务（`internal/service/favorites`）**：
  - 严格守住平台合规红线，采用双通道采集：① 桌面端 `MyGoScanner` 开启 `PageOptions{Untrusted: true}` 独立官方网页窗口正常扫码登录，点击「扫描当前页」经 `mygo.EvalAs` 只读提取渲染列表；② 支持粘贴抖音/知乎/小红书分享文案、链接列表以及浏览器导出的书签 HTML 批量导入（国内源元数据抓取强制走 `netutil.DirectClient()` 绕过本机代理）。
  - 链接规范化剥离 `utm_*`/`xsec_token`/`enter_from` 等追踪参数，按 `(platform, canonical_url)` 严格幂等去重，重复扫描不覆盖「已看」状态。
  - 内置 7 天未看「吃灰」筛选与顶部 Spotlight 提醒卡片，支持一键打开原页面、标为已看/重看及一键转入「待办」。
- **前端收藏收件箱（`FavoritesPanel.tsx`）**：
  - 主命令面板新增「收藏」页签（带未看计数角标）与 `c ` 快切；提供状态筛选、平台筛选、网页扫描抽屉、链接/书签导入抽屉及与「待办」角标联动。
- **测试与实测验收**：
  - `./scripts/check.sh` 5/5 全绿（单测覆盖三端口令解析、不同追踪参数去重、书签 HTML 过滤、10 天吃灰筛选、重扫保留已看态及一键转待办 + macOS/Windows 纯 Go 编译）。
  - 浏览器与 Chrome CDP 实测：一次导入抖音/知乎/小红书三条分享链接并正确分类展示；重导含不同 `xsec_token` 的小红书链接验证 `added=0, skipped=1`；点击吃灰提醒「转成待办」后顶栏待办角标即时更新；`1280×800`、`1080×800`、`390×844`、`375×667` 深浅色均零溢出、零报错。

### Phase 4 — 2026-12-17
- 完成极简万能待办服务、Token 白名单回环图片预览与跨模块一键加入待办，通过全量单测与四套视口实测验收。

### Phase 3 — 2026-12-17
- 完成部门/项目平铺多版本归档引擎与前端视图，通过全量单测、真实磁盘留存核实与四套视口深浅色验收。

### Phase 2 — 2026-12-17
- 完成 Go 并发文件搜索引擎、实时监听、SQLite 缓存与文件搜索界面，10,000 条查询 0.025 ms。

### Phase 1 — 2026-12-17
- 完成 MyGo 桌面底座、默认 `Alt+Space` 热键、托盘、SQLite 迁移、国内直连网络层与多音字拼音模糊应用启动器。

### Phase 0 — 2026-12-17
- 新建工程目录 `mybox`、落盘 7 项需求、架构与模块 Spec 及方案复审修订。
