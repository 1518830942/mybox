---
title: 7 大模块详细设计 & 8 阶段交付计划
linkTitle: 模块 Spec 与交付计划
description: 逐个定义 7 大功能模块的接口契约、交互流、JS 插件协议与 8 阶段渐进验收标准
weight: 35
---

## 一、7 大功能模块详细 Spec {#modules-spec}

### 模块 1：桌面宿主与统一命令面板（底座）
- **唤起热键**：默认 **`Alt+Space`**（通过 `mygo.GlobalShortcut.Register("Alt+Space", toggle)` 注册）；若已被系统或其他启动器占用，自动记录冲突状态并在面板顶栏与托盘菜单给出「修改快捷键」入口，支持实时 `Unregister` + `Register` 生效。
- **窗口形态**：
  - 主面板：`Panel: true`、`Frameless: true`、`Transparent: true`、`Vibrancy: mygo.VibrancyGlass`、`CornerRadius: 16`、`Width: 760`、`Height: 540`；显示在鼠标所在显示器水平居中、垂直偏上 1/3 处。
  - `Esc` 优先清空搜索词或退出当前插件，搜索框为空时隐藏面板；点击外部失焦（可配置「失焦自动隐藏」开关，默认开启，进入待办/归档拖拽时可临时锁定图钉防失焦）。
  - 系统托盘：常驻菜单提供「打开 MyBox (`Alt+Space`)」「快速记待办」「打开音乐悬浮窗（运行中）」「开机自启」「退出」。
- **统一搜索路由**：
  - 空输入：展示最近使用应用、快速入口胶囊（文件搜索 / 归档 / 待办 / 收藏 / 插件）与未完成待办计数提示；
  - 输入关键词：聚合匹配 **应用 + 插件触发词 + 归档文档 + 极速文件结果**，支持前缀快切（如 `f ` 仅搜文件、`t ` 快速加待办、`v ` 部门归档、`m ` B 站音乐）与 `↑/↓/Enter/Tab` 全键盘操作。

---

### 模块 2：应用启动器（需求 2）
- **数据源**：`mygo.Shell.InstalledApps()` 跨平台枚举应用，`mygo.Shell.FileIcon(path, 64)` 按需提取 PNG 图标并缓存于内存 + 磁盘缓存，经本地回环 `/icons/<hash>.png` 渲染。
- **拼音与模糊匹配**：
  - 内置轻量纯 Go 汉字转拼音表（支持常用 2 万+ 汉字多音字主读音），预计算每个应用的 `nameLower`、`pinyinFull`、`pinyinAbbr`；
  - 打分权重：`精确前缀 > 首字母简拼命中 > 全拼命中 > 连续子串 > 模糊子序列 + 常用频次加分（log2(launch_count+1)）`。
- **Go 绑定接口（`AppService`）**：
  - `SearchApps(query string, limit int) ([]AppItem, error)`
  - `RefreshApps() (int, error)`
  - `LaunchApp(appPath string) error`

---

### 模块 3：Go 类 Everything 文件搜索（需求 1）
- **索引引擎**：
  - 启动时先从 SQLite `file_index` 装载内存切片（目标：10 万条目 < 300ms 完成装载），随后后台协程并发扫描已配置的根路径（默认用户主目录常用文件夹，用户可一键添加整盘/任意目录）；
  - 默认内置噪音排除表（`.git`、`node_modules`、`.cache`、`Library/Caches`、`$RECYCLE.BIN`、`System Volume Information`、`AppData/Local/Temp` 等，可在设置中增删）；
  - 实时增量更新：监听已索引根目录的创建/删除/重命名事件，防抖合并后同步更新内存索引与 SQLite。
- **查询语法**：
  - 支持多关键词空格与逻辑（`2026 预算 pdf`）、扩展名过滤（`ext:docx` 或 `.pdf`）、仅文件夹（`dir:`）、大小写不敏感、中文全拼/首字母匹配；
  - 查询响应目标：10 万文件内存检索 < 20ms，返回 Top 80（按「文件名精确 > 前缀 > 路径匹配 > 最近修改时间」排序）。
- **快捷动作**：回车直接打开、右键/快捷键「在访达/资源管理器显示」「复制路径」「快速归档到部门项目」「一键加入待办」。
- **Go 绑定接口（`FileSearchService`）**：
  - `Search(req FileSearchQuery) (FileSearchResult, error)`
  - `GetIndexStats() IndexStats`
  - `AddRoot(dirPath string) error` / `RemoveRoot(dirPath string) error`
  - `RebuildIndex() error`
  - `OpenFile(path string) error` / `RevealFile(path string) error`

---

### 模块 4：部门/项目快速归档与平铺多版本（需求 3）
- **目录模型与平铺命名规范**：
  - 用户可配置一个或多个「部门根路径」（自动扫描 `根路径/部门/项目` 二级目录），也可直接手工登记任意已有目录为 `(部门, 项目)`；
  - **平铺版本命名**：所有版本真实文件直接位于项目文件夹中，标准格式为 `<文档名>_v<版本号><扩展名>`（如 `需求评审_v1.0.docx`、`需求评审_v2.0.docx`、`报价单_v2.1.xlsx`）；
  - 对项目中**原本已存在的历史文件**，扫描器自动识别正则 `^(.+?)[_\-\s]v(\d+(?:\.\d+)*)(\.[^.]+)$` 并自动归入同一逻辑文档组；不含版本号的存量文件也可一键纳入版本组或直接追加新版本。
- **快速放进去（Quick File-In）**：
  - 支持文件拖拽、系统文件选择器、剪贴板文件路径、以及从模块 3 文件搜索结果一键触发「归档到部门项目」；
  - 选择「部门 → 项目」后，若同名逻辑文档已存在，自动预填递增版本号（如已有 `1.0` 则建议 `2.0` 或 `1.1`，可任意手改）与版本备注；
  - 支持选择 **「复制进入（默认，保留源文件）」** 或 **「移动进入」**；
  - 若目标文件名已存在，拒绝静默覆盖并提示修改版本号。
- **版本自由选择**：
  - 每个逻辑文档在界面折叠/展开展示所有版本（`v1.0`、`v2.0`...），清晰高亮「当前选用」标记；
  - 点击「设为当前版本」仅更新 SQLite `active_version_id` 索引，不改动或隐藏任何磁盘真实文件；
  - 任意版本均可一键打开真实文件、定位到所在目录、或一键加入待办。
- **Go 绑定接口（`VaultService`）**：
  - `ScanBaseDir(baseDir string) ([]VaultProject, error)`
  - `AddProject(department, project, dirPath string) (VaultProject, error)`
  - `ListProjects() ([]VaultProject, error)`
  - `ListDocs(projectID string, query string) ([]VaultDocWithVersions, error)`
  - `FileIn(req FileInRequest) (VaultVersion, error)`
  - `SetActiveVersion(docID, versionID string) error`
  - `SyncProject(projectID string) (SyncReport, error)`

---

### 模块 5：极简万能待办（需求 4）
- **设计原则**：零多余字段、零复杂排期，聚焦「待做 / 已完成」+「关联图片与文件」。
- **任意入口加入待办**：
  - 主搜索栏输入 `t <内容>` 秒建；
  - 面板内任意位置按快捷键「把当前剪贴板加入待办」（自动识别剪贴板纯文本、截图图片或复制的文件路径）；
  - 拖入图片/文件直接新建或附加到已有待办；
  - 文件搜索项、部门归档版本、收藏夹条目、JS 插件均调用统一的 `TodoService.QuickAdd`。
- **附件处理**：
  - 粘贴的剪贴板截图保存为 PNG 到 `~/.mybox/attachments/<id>.png`（标记 `managed=1`，删除待办时同步清理）；
  - 本地图片/文件仅保存真实绝对路径（`managed=0`，删除待办绝不删用户原文件）；
  - 图片附件通过本机回环媒体服务渲染高清缩略图，支持点击灯箱大图预览；文件附件点击直接用系统默认应用打开或定位目录。
- **Go 绑定接口（`TodoService`）**：
  - `List(filter string) ([]TodoItem, error)`（`all` | `todo` | `done`）
  - `QuickAdd(req QuickAddTodoRequest) (TodoItem, error)`
  - `QuickAddFromClipboard() (TodoItem, error)`
  - `ToggleStatus(id string) (TodoItem, error)`
  - `AddAttachment(todoID string, req AttachmentInput) (TodoAttachment, error)`
  - `RemoveAttachment(attachmentID string) error`
  - `Delete(id string) error`

---

### 模块 6：多平台收藏扫描与吃灰提醒（需求 5）
- **平台支持**：`douyin`（抖音）、`zhihu`（知乎）、`xiaohongshu`（小红书），并兼容 `other` 通用网页收藏。
- **双通道采集（严格合规）**：
  1. **内置扫描窗口（WebView DOM 提取）**：
     - 点击「扫描抖音收藏 / 知乎收藏 / 小红书收藏」，Go 层开启一个独立、带 `PageOptions{Untrusted: true}` 的标准窗口并导航至对应官方收藏页面；
     - 用户正常扫码登录并滚动加载想要扫描的收藏页；
     - 用户点击浮动工具条或主面板上的「扫描当前页」，Go 调用 `mygo.EvalAs[[]RawFavorite]` 在页面内执行只读 DOM 解析脚本，提取当前已渲染的标题、作者、链接、封面图，去重写入 SQLite。
  2. **分享链接 / 剪贴板 / 浏览器书签批量导入**：
     - 支持粘贴单条或多条混合分享文案（如抖音口令/短链、小红书分享文本、知乎回答/专栏链接），正则提取 URL 并自动识别所属平台；
     - 支持导入标准 Chrome/Edge/Safari 导出的 HTML 书签文件（自动筛选并分类三大平台链接）；
     - 元数据补全使用 `netutil.DirectClient()`（国内直连绕过本机代理）温和抓取公开页面 `<title>` 与 `og:image`，失败时优雅回退为原始链接标题，绝不阻塞入库。
- **防遗忘（吃灰提醒）机制**：
  - 默认筛选视图：「未看」「吃灰（收藏超过 7 天未看）」「全部」「已看」；
  - 主面板首页或收藏标签提供「今天挑 1 条吃灰收藏看看」随机抽签卡片；
  - 每条收藏支持「打开原链接」「标为已看」「一键转待办（保留链接与封面图）」。
- **Go 绑定接口（`FavoritesService`）**：
  - `OpenScanner(platform string) error`
  - `ScanActiveWindow(platform string) (ScanResult, error)`
  - `ImportTextOrLinks(rawText string) (ImportResult, error)`
  - `ImportBookmarkHTML(filePath string) (ImportResult, error)`
  - `List(filter FavoritesFilter) ([]FavoriteItem, error)`
  - `MarkStatus(id, status string) error`
  - `SendToTodo(id string) (TodoItem, error)`
  - `Delete(id string) error`

---

### 模块 7：类 uTools 的 JS 插件系统（需求 6）
- **插件包结构（Grade 1 契约）**：

```json
{
  "id": "bili-music",
  "name": "B站音乐搜索",
  "version": "1.0.0",
  "description": "搜索B站音乐并拉起迷你悬浮播放窗",
  "logo": "logo.svg",
  "main": "index.html",
  "permissions": ["http:bilibili.com", "floatingWindow", "storage", "todo"],
  "features": [
    {
      "code": "bili-music-search",
      "explain": "搜索 B 站音乐并播放",
      "cmds": ["b站音乐", "bilibili", "听歌", "music"]
    }
  ]
}
```

- **沙箱运行与 SDK 注入**：
  - 插件页面由本机回环媒体服务以独立子路径 `/plugins/<pluginId>/<file>` 提供，并在前端沙箱 `iframe`（或独立悬浮窗）中加载；
  - 宿主自动向插件页面注入 `plugin-sdk.js`，暴露 **`window.utools`（与 `window.mybox` 同义别名）**，通过 `postMessage` 与宿主通信、由 Go 层按 `plugin.json` 的 `permissions` 鉴权执行：
    - 生命周期：`onPluginEnter(cb)`、`onPluginOut(cb)`
    - 搜索栏控制：`setSubInput(onChange, placeholder)`、`removeSubInput()`、`hideMainWindow()`、`showMainWindow()`
    - 隔离存储：`dbStorage.getItem(k)`、`dbStorage.setItem(k, v)`、`dbStorage.removeItem(k)`
    - 系统与互联：`copyText(text)`、`shellOpenExternal(url)`、`addTodo(payload)`
    - 无 CORS 网络请求：`httpRequest({ url, method, headers, body, directCN })`（受 `permissions` 域名白名单限制）
    - **原生悬浮窗**：`createFloatingWindow({ id, entry, width, height, alwaysOnTop, title, data })`、`postToWindow(winId, event, payload)`、`closeFloatingWindow(winId)`
- **插件管理能力**：
  - 启动自动扫描 `builtin-plugins/`（内置首方插件）与 `~/.mybox/plugins/`（用户安装插件）；
  - 支持从本地目录导入插件、启停开关、热重载清单、卸载外部插件。

---

### 模块 8：B 站音乐搜索插件 + 迷你音乐悬浮窗（需求 7）
- **首方插件身份**：完整实现于 `builtin-plugins/bili-music/`，零特权硬编码，完全通过模块 7 的 `window.utools` SDK 运行。
- **核心能力**：
  1. **搜索**：通过 `utools.httpRequest`（走 Go 国内直连客户端 + 必要公共请求头/匿名 Cookie 预热与 WBI 签名工具服务）调用 B 站公开搜索接口，展示封面、标题、UP 主、时长与播放量；
  2. **音频流解析与本地代理播放**：获取指定 `bvid` 的分 P 音频流（DASH audio 优先，回退 durl），由本机回环 `/media/bili` 代理流式传输（自动附带 `Referer: https://www.bilibili.com` 并透传 `Range` 字节区间），支持流畅拖拽进度；
  3. **迷你音乐悬浮窗口**：
     - 点击歌曲或「悬浮窗播放」调用 `utools.createFloatingWindow({ id: "bili-music-mini", entry: "floating.html", width: 340, height: 112, alwaysOnTop: true })`；
     - 窗口无边框、圆角、半透明毛玻璃、始终置顶、任意拖动；
     - 迷你态（`340×112`）：封面旋转/静态展示、歌名与 UP 主、播放/暂停、上一首/下一首、进度条、音量开关、展开播放队列按钮、关闭按钮；
     - 展开态（点击队列按钮高度平滑扩展至 `340×320`）：显示当前待播列表、单曲循环/列表循环切换、清空/移除曲目；
     - 主搜索面板隐藏后，迷你悬浮窗独立常驻运行并持续播放；再次打开 B 站音乐插件搜索新歌，点击「播放/加入队列」实时同步至正在运行的悬浮窗。

---

## 二、8 阶段渐进实现与独立验收计划 {#phased-plan}

每个阶段严格执行：**「本阶段编码 → 自动化单测/架构守卫 → 本阶段功能与 UI 实测调试（PC + 窄屏 + 深浅色） → 更新 `PROGRESS.md` 与 `CHANGELOG.md`」**，确认零缺陷后再进入下一阶段。

| 阶段 | 名称 | 核心交付内容 | 独立验收标准（Done Definition） |
| :--- | :--- | :--- | :--- |
| **Phase 1** | **桌面底座 + 命令面板 + 应用启动（需求 2）** | MyGo 工程初始化、`Alt+Space` 全局热键与冲突提示、托盘常驻、SQLite 迁移框架、`netutil` 国内直连层、拼音与模糊匹配引擎、`AppService`、前端统一命令面板（深浅色主题 + 键盘导航） | `go test ./...` 通过；`mygo` 编译通过；前端构建零错；浏览器实测 PC/窄屏深浅色界面无溢出；拼音/首字母搜本机应用并准确排序启动 |
| **Phase 2** | **Go 类 Everything 文件搜索（需求 1）** | `filesearch` 并发扫描器、内存索引、SQLite 快照缓存、目录增删与噪音排除、实时文件变更监听、主面板文件搜索视图与快捷动作 | 单测覆盖并发扫描/过滤/拼音/增量更新；实测万级文件检索 < 20ms；新增/重命名本地文件可自动刷新索引；前端交互与深浅色走查通过 |
| **Phase 3** | **部门/项目快速归档与平铺多版本（需求 3）** | `vault` 服务、部门/项目目录扫描与绑定、平铺版本号命名（`文件名_v1.0.ext`）识别与归档、复制/移动模式、当前选用版本切换、文件搜索联动一键归档 | 单测覆盖版本解析/冲突拦截/平铺落盘/对账；实测归档 `v1.0` 和 `v2.0` 后磁盘均保留真实文件，切换选用版本不损坏原文件；UI 实测通过 |
| **Phase 4** | **极简万能待办（需求 4）** | `todo` 服务、本机回环附件预览服务（随机 Token + ID 白名单）、极简待办视图、图片缩略图与大图预览、文件一键打开、剪贴板/搜索/归档一键加待办 | 单测覆盖待办 CRUD/附件托管清理/路径越权拦截；实测粘贴截图与关联真实文件后刷新持久化不丢失、删待办不删用户原文件；UI 实测通过 |
| **Phase 5** | **三端收藏扫描与吃灰提醒（需求 5）** | `favorites` 服务、独立 `Untrusted` WebView 扫描窗 + DOM 提取脚本（抖音/知乎/小红书）、分享链接/书签 HTML 批量导入（国内直连元数据抓取）、吃灰提醒与一键转待办 | 单测覆盖三端 URL 识别/幂等去重/书签解析/直连代理绕过；实测导入多平台分享文本与书签、标为已看、一键转待办；UI 实测通过 |
| **Phase 6** | **类 uTools JS 插件系统（需求 6）** | `plugins` 清单解析器、沙箱宿主与 `window.utools` SDK（含 `dbStorage`、`httpRequest`、`createFloatingWindow`、`addTodo`）、插件管理界面、示例验证插件 | 单测覆盖清单校验/权限白名单拦截/KV 隔离/路径穿越防护；实测外部示例插件安装、触发词唤起、持久化存储与拉起悬浮窗；UI 实测通过 |
| **Phase 7** | **B 站音乐搜索插件 + 迷你悬浮窗（需求 7）** | 首方插件 `builtin-plugins/bili-music/`、B 站搜索与音频流解析、本地回环 `/media/bili` `Range` 代理、迷你置顶无边框可拖拽音乐悬浮窗（含播放队列） | 单测覆盖 B 站响应解析与代理头/Range 处理；实测搜索真实歌曲、音频流畅播放与拖拽进度、拉起独立迷你悬浮窗并在主面板隐藏后持续控制；UI 实测通过 |
| **Phase 8** | **全量门禁固化、跨平台构建验证与发版收口** | 补齐 `./scripts/check.sh` 全栈架构守卫与回归测试、验证 macOS 与 Windows (`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`) 交叉编译、全量双端深浅色验收与 `v1.0.0` 文档收口 | `./scripts/check.sh` 全绿；macOS & Windows 编译零错；OINK 文档站零告警构建；全部 7 项需求端到端实测通过 |
{.wide}
