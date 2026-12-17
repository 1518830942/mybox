# MyBox — 基于 MyGo 的跨平台类 uTools 效率工具箱

MyBox 是一个基于 [`github.com/egoist/mygo`](https://github.com/egoist/mygo) 构建的**纯 Go（零 CGO）**跨平台桌面效率启动器与工具箱，支持 macOS、Windows 与 Linux，默认使用 **`Alt+Space`** 全局唤起主面板并常驻系统托盘。

## 已交付核心功能（7 大模块）

1. **Go 极速文件搜索（`f ` 快切）**：纯 Go 并发扫描 + 内存索引 + SQLite 冷启动缓存 + 实时目录变更监听；支持中文拼音/首字母、`ext:pdf` / `dir:` / `file:` 过滤与自定义索引目录及噪音排除规则。
2. **拼音模糊应用启动器**：自动枚举系统已安装应用与图标，支持多音字全拼、首字母缩写、模糊匹配与最近常用加权排序。
3. **部门/项目快速归档与平铺多版本（`v ` 快切）**：一键扫描已有「部门/项目」目录或单独绑定项目；所有版本真实文件直接平铺保留在原项目目录（如 `总体方案_v1.0.docx`、`总体方案_v2.0.docx`），自动建议下一版本号、拒绝静默覆盖，并通过索引自由切换当前选用版本。
4. **极简万能待办（`t ` 快切）**：聚焦「待做 / 已完成」与图片、文件、链接附件；支持 `Ctrl/Cmd+V` 粘贴截图、灯箱大图预览及跨模块一键加入待办，删除待办绝不删除磁盘原文件。
5. **三端收藏扫描与吃灰提醒（`c ` 快切）**：面向抖音、知乎、小红书提供合规双通道采集（独立官方网页窗口扫码提取 + 分享文案/链接/浏览器书签 HTML 批量导入），自动剥离追踪参数幂等去重、提醒超过 7 天未看的「吃灰」内容并一键转待办。
6. **类 uTools 的 JS 插件系统**：支持内置与用户本地目录加载 `plugin.json` + HTML/JS 插件，自动注入兼容层 `window.utools` / `window.mybox`（含独立 SQLite KV、域名白名单国内直连请求、写入待办、以及受信任原生置顶悬浮窗与双向消息），内置「快捷便签」示例插件。
7. **B 站音乐搜索插件 + 迷你悬浮窗**：作为首个内置首方 JS 插件运行，支持主命令栏 `bz 歌名` / `music 歌手` 带参直达或粘贴 BV 号检索，经国内直连 Token 保护回环流式代理播放（支持 `Range` 拖拽），并可拉起紧凑置顶迷你音乐悬浮窗与可展开播放队列。

## 下载安装包

前往 [GitHub Releases](https://github.com/1518830942/mybox/releases/latest) 直接下载对应平台安装包：

- **macOS**：Apple Silicon 下载 `mybox-<ver>-arm64.dmg`，Intel 芯片下载 `mybox-<ver>-amd64.dmg`，拖入「应用程序」即可使用（首次打开如遇未签名提示，在「系统设置 → 隐私与安全性」点「仍要打开」或执行 `xattr -cr /Applications/MyBox.app`）。
- **Windows**：下载 `mybox-setup-<ver>-amd64.exe` 安装向导，或下载免安装便携版 `mybox-<ver>-windows-amd64-portable.zip` 解压运行 `MyBox.exe`。
- **Linux**：提供 `.deb`（Debian/Ubuntu）、`.rpm`（Fedora/RHEL）与 `.tar.gz`（含 `install.sh`）。

## 快速构建与运行

### 环境要求
- Go `1.24+`（纯 Go，无需 GCC / Xcode Command Line C 编译器）
- Node.js `20+`（仅用于构建前端资源）

### 一键全量构建、测试与跨平台编译

```bash
./scripts/check.sh
```

脚本会依次执行：
1. 架构与规范机械守卫（零研发术语泄露、全量国内直连封装、零 CGO）
2. 前端 TypeScript 类型检查与 Vite 生产构建
3. `go vet ./...`
4. 全包无缓存竞态测试（`go test -race -count=1 ./...`）
5. 三端纯 Go 交叉编译产物输出至 `build/`：
   - 本机桌面版：`build/mybox`
   - Windows 64 位：`build/mybox-windows-amd64.exe`
   - Linux 64 位：`build/mybox-linux-amd64`
6. 伴生文档站零告警构建检查

### 直接运行

```bash
# 运行原生桌面应用（系统托盘常驻，默认 Alt+Space 唤起）
./build/mybox

# 或启动浏览器预览调试模式（指定自定义端口与数据目录）
./build/mybox --web-dev --addr 127.0.0.1:18420 --data-dir ~/.mybox-dev
```

## 本地插件目录规范

在「插件 → 安装本地插件」中导入任意包含 `plugin.json` 与入口 HTML 的目录即可运行。最小清单示例：

```json
{
  "id": "my-tool",
  "name": "我的小工具",
  "version": "1.0.0",
  "description": "自定义本地 JS 插件",
  "main": "index.html",
  "permissions": ["storage", "todo", "floatingWindow"],
  "features": [
    { "code": "main", "explain": "打开我的小工具", "cmds": ["工具", "gj"] }
  ]
}
```

## 项目文档与进度

- 需求记录：[docs/content/docs/requirements/_index.md](docs/content/docs/requirements/_index.md)
- 架构与 Spec 方案：[docs/content/docs/spec/_index.md](docs/content/docs/spec/_index.md)
- 方案复审记录：[docs/content/docs/review/_index.md](docs/content/docs/review/_index.md)
- 分阶段开发进度：[PROGRESS.md](PROGRESS.md)
- 变更日志：[CHANGELOG.md](CHANGELOG.md)

```bash
# 本地预览 OINK 伴生文档站
cd docs && hugo server
```
