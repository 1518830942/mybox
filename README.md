# MyBox — 基于 MyGo 原生 UI 的跨平台类 uTools 效率工具箱（零 WebView）

MyBox 是一个基于 [`github.com/egoist/mygo`](https://github.com/egoist/mygo) **原生 UI 引擎（`mygo/ui`，GPU 硬件渲染，零 WebView、零 Node.js、零 CGO）** 构建的跨平台桌面效率启动器与工具箱，支持 macOS、Windows 与 Linux，默认使用 **`Alt+Space`** 全局唤起主面板并常驻系统托盘。

## v3.0.0 核心体验亮点

- **Super Input 超级输入框（`/` 切功能、`@` 唤插件与项目）**：支持拼音首字母（`/wj` `/gd` `/db` `@bz` `@gw`）与中文输入法顿号 `、` 容错；拖入文件、粘贴截图或分享口令自动转为上下文胶囊并给出一步回车直达推荐，告别繁琐弹窗。
- **全键盘闭环与统一动作面板（`Tab` / `⌘K`）**：`↑↓` 选择、`↵` 主动作、`⌘↵` 次动作、`⌘C` 复制、`⌘⌫` 删除（支持 `⌘Z` 真撤销）、`⌘1–9` 直达、`⌘Esc` 回首页与 `Esc` 逐层退回；应用启动支持 Alfred 式前缀锁定越用越顺手。
- **底部动态岛并发状态栏**：音乐播放、10 万文件索引、应用内差分更新与淡紫完成回执自动按紧急度仲裁为 `1 主 + 1 副`，简洁安静不堆叠。
- **100% 零 WebView 纯原生架构**：纯 Go 单一技术栈（零 Node.js、零 CGO），10 万文件检索低至 `0.00067 ms`，支持 macOS / Windows / Linux 跨平台打包与 Ed25519 签名差分应用内自动更新。

## 已交付核心功能（7 大模块）

1. **Go 极速文件搜索（`f ` 快切）**：纯 Go 并发扫描 + 内存索引 + SQLite 冷启动缓存 + 实时目录变更监听；支持中文拼音/首字母、`ext:pdf` / `dir:` / `file:` 过滤与自定义索引目录管理。
2. **拼音模糊应用启动器**：自动枚举系统已安装应用与原生图标，支持多音字全拼、首字母缩写、模糊匹配与最近常用加权排序。
3. **部门/项目快速归档与平铺多版本（`v ` 快切）**：一键扫描已有「部门/项目」目录或单独绑定项目；所有版本真实文件直接平铺保留在原项目目录（如 `首页改版方案_v1.0.docx`、`首页改版方案_v2.0.docx`），支持直接拖入窗口文件自动填入、自动建议下一版本号、拒绝静默覆盖，自由切换当前版本。
4. **极简万能待办（`t ` 快切）**：聚焦「待做 / 已完成」与图片、文件、链接附件；支持剪贴板一键加待办、拖入文件加待办、原生灯箱大图预览及跨模块一键加入待办，删除待办绝不删除磁盘原文件。
5. **三端收藏与积灰提醒（`c ` 快切）**：面向抖音、知乎、小红书提供零 WebView 收录（一键打开官方网页 + 粘贴分享口令/链接/浏览器书签 HTML 批量导入），自动剥离追踪参数幂等去重、高亮超过 7 天未看的「积灰」内容并一键转待办。
6. **类 uTools 的原生 JS 插件系统**：基于纯 Go Goja 沙箱运行 `plugin.json` + `main.js`，提供 `utools` / `mybox` 兼容接口（独立 SQLite KV `dbStorage`、域名白名单 + 防 SSRF 重定向国内直连 `httpRequest`、写入待办 `addTodo`、声明式原生渲染 `render`、以及原生无边框置顶悬浮窗 `openFloating`），内置「速记便签」插件。
7. **B 站音乐搜索插件 + 原生迷你悬浮窗**：作为内置首方 JS 插件运行，支持主命令栏 `bz 歌名` / `music 歌手` 带参直达或粘贴 BV 号检索，经国内直连 Token 保护回环流式代理 + `mygo/ui/video` 系统原生音频引擎播放，并拉起紧凑无边框置顶原生迷你悬浮窗（`360×148` 折叠态 / `360×332` 可展开播放队列、切歌、进度拖拽、静音与一键转待办）。

## 下载安装包

前往 [GitHub Releases](https://github.com/1518830942/mybox/releases/latest) 直接下载对应平台原生安装包：

- **macOS**：Apple Silicon 下载 `mybox-<ver>-arm64.dmg`，Intel 芯片下载 `mybox-<ver>-amd64.dmg`，拖入「应用程序」即可使用（首次打开如遇未签名提示，在「系统设置 → 隐私与安全性」点「仍要打开」或执行 `xattr -cr /Applications/MyBox.app`）。
- **Windows**：下载 `mybox-setup-<ver>-amd64.exe` 安装向导，或下载免安装便携版 `mybox-<ver>-windows-amd64-portable.zip` 解压运行 `MyBox.exe`。
- **Linux**：提供 `.deb`（Debian/Ubuntu）、`.rpm`（Fedora/RHEL）与 `.tar.gz`（含 `install.sh`）。

## 快速构建与运行

### 环境要求
- 仅需 Go `1.24+`（纯 Go，无需 Node.js、无需 WebView、无需 GCC / CGO）

### 一键全量检查、测试与跨平台编译

```bash
./scripts/check.sh
```

脚本会依次执行：
1. 架构、**零 WebView 守卫**、全量国内直连 `netutil` 守卫与零 CGO 守卫
2. `go vet ./...`
3. 全包无缓存竞态测试（含 `ui.NewTester` 原生界面端到端交互测试）：`go test -race -count=1 ./...`
4. 三端纯 Go 交叉编译产物输出至 `build/`：
   - 本机原生桌面版：`build/mybox`
   - Windows 64 位：`build/mybox-windows-amd64.exe`
   - Linux 64 位：`build/mybox-linux-amd64`
5. OINK 伴生文档站零告警构建检查

### 打包原生安装包

```bash
# 使用 MyGo 打包当前平台及跨平台安装包（输出至 build/release/）
go tool mygo build -version 3.0.0 -platform darwin/arm64,darwin/amd64,windows/amd64,linux/amd64
```

### 直接运行

```bash
# 运行纯原生桌面应用（系统托盘常驻，默认 Alt+Space 唤起）
./build/mybox
```

## 本地 JS 插件目录规范（纯原生声明式）

在「JS 插件 → + 安装本地插件」中导入任意包含 `plugin.json` 与 `main.js` 的目录即可运行。最小示例：

`plugin.json`:
```json
{
  "id": "my-tool",
  "name": "我的小工具",
  "version": "1.0.0",
  "description": "自定义本地原生 JS 插件",
  "main": "main.js",
  "permissions": ["storage", "todo", "floatingWindow"],
  "features": [
    { "code": "main", "explain": "打开我的小工具", "cmds": ["工具", "gj"] }
  ]
}
```

`main.js`:
```js
utools.onPluginEnter(function (ctx) {
  utools.render({
    title: '我的小工具',
    status: '就绪',
    actions: [{ id: 'save', label: '加入待办', primary: true }],
    items: [{ id: '1', title: 'Hello MyBox Native UI', subtitle: '纯 Goja 驱动 · 零 WebView' }]
  });
});
utools.onAction(function (ev) {
  if (ev.actionId === 'save') {
    utools.addTodo({ title: '来自插件的待办' });
  }
});
```

## 项目文档与进度

- v3 产品交互与设计圣经：[docs/v3-product-design-bible.md](docs/v3-product-design-bible.md)
- 需求记录：[docs/content/docs/requirements/_index.md](docs/content/docs/requirements/_index.md)
- 架构与 Spec 方案：[docs/content/docs/spec/_index.md](docs/content/docs/spec/_index.md)
- 方案复审记录：[docs/content/docs/review/_index.md](docs/content/docs/review/_index.md)
- 分阶段开发进度：[PROGRESS.md](PROGRESS.md)
- 变更日志：[CHANGELOG.md](CHANGELOG.md)
