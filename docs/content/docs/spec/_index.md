---
title: 系统架构与核心 Spec
linkTitle: 方案 Spec
description: MyBox 架构裁决、承重主干、数据 Schema、接口契约分级、安全与网络边界
weight: 30
---

## 一、架构决策总览（Keel Decision） {#architecture-decision}

### 1.1 技术选型与关键取舍

| 决策项 | 选定方案 | 放弃的备选 | 取舍理由 |
| :--- | :--- | :--- | :--- |
| **桌面框架与渲染形态** | `github.com/egoist/mygo v1.0.0-beta.13` + **系统原生 WebView（React + TypeScript + Vite）** | 纯 MyGo Native UI（`package ui`） | 需求 6/7 要求**类 uTools 的 JS 插件系统**与 HTML/JS 音乐悬浮窗；WebView 模式天然承载 JS 插件、富图片预览、双主题 CSS 与浏览器实测闭环，同时保持纯 Go 零 CGO 单二进制与跨平台能力。 |
| **本地数据库** | **纯 Go SQLite（`modernc.org/sqlite` + `database/sql`）** | `mygo/plugins/sqlite`（需外部 Zig 预编译动态库） | `modernc.org/sqlite` 零 CGO、无需下载额外 native 动态库、`go test ./...` 与离线跨平台编译零依赖；数据量在个人桌面工具级（万级～十万级记录），性能充裕。 |
| **音频与本地资源分发** | **本地回环 HTTP 媒体服务（`127.0.0.1:<随机端口>` + 启动期随机 Token）** | 自定义协议 `mygo.Protocol.Handle` 直接吐音频流 | MyGo 官方文档明确指出 Linux WebKitGTK 不支持自定义协议播放 `<audio>`，且 B 站音频流需服务端代挂 `Referer` 与 `Range` 分片转发；统一走带随机 Token 的本机回环服务可保证三端行为完全一致。 |
| **文件搜索实现** | **Go 并发目录扫描 + 内存紧凑索引（名称/路径/拼音）+ 实时目录监听 + SQLite 快照** | 仅 Windows NTFS MFT 读取 | 无需管理员权限，macOS / Windows / Linux 统一体验；冷启动直接加载 SQLite 快照秒开，后台增量补齐与实时监听保持新鲜。 |
| **部门/项目多版本落盘** | **所有版本真实文件直接平铺在目标项目目录内**（如 `方案_v1.0.docx`、`方案_v2.0.docx`），SQLite 仅保存逻辑文档组与当前选用版本指针 | 隐藏目录 `.versions/` 轮换 | 符合用户明确拍板：零黑盒、零文件搬运风险，访达/资源管理器随时可见全部真实版本文件。 |
| **收藏扫描方式** | **独立 Untrusted WebView 正常登录 + `mygo.EvalAs` 页面 DOM 提取** + **链接/书签批量导入** | 逆向签名/无头爬虫 | 严守平台风控与账号安全红线，不破解加密签名、不反代、不存账号密码；真实登录态由系统 WebView Cookie 隔离持久化。 |
| **开发与验收双通道** | MyGo 原生绑定（`mygo.Bind`）为主；开发/测试模式附带同契约本地 HTTP JSON-RPC 适配层 | 仅能在原生窗口内人工点测 | 保证主 Agent 在每阶段既能运行 `go test` / `apptest` 验证桌面能力，又能用预览浏览器全自动走查 PC/窄屏与深浅色 UI。 |
{.wide}

---

## 二、极简承重主干（The Spine） {#spine}

系统仅保留 **5 个承重分层**，严格单向依赖（上层调用下层，禁止反向循环引用）：

```mermaid
flowchart TD
    UI["WebView 前端 (React + TS + Vite)\n主面板 / | 悬浮窗 /floating/:id | 插件沙箱"]
    Bridge["IPC 与桥接层\nmygo.Bind 强类型服务 + 开发态 JSON-RPC + 本地回环媒体服务"]
    Services["7 个领域服务 (internal/service/*)\napps | filesearch | vault | todo | favorites | plugins | settings"]
    Infra["基础设施层\ninternal/store (SQLite) | internal/pinyin | internal/netutil (国内直连/代理分流)"]
    Shell["桌面宿主壳 (internal/desktop)\nMyGo App | Alt+Space 全局热键 | 托盘 | Panel | 悬浮窗 | Untrusted 扫描窗"]

    UI --> Bridge
    Bridge --> Services
    Services --> Infra
    Services --> Shell
    Shell --> UI
```

### 各层明确权责与「不拥有」边界

| 模块 | 拥有（Owns） | 不拥有（Does Not Own） |
| :--- | :--- | :--- |
| **`internal/desktop`** | 单实例锁、托盘图标菜单、`Alt+Space` 全局热键、主面板显隐与屏幕定位、插件悬浮窗生命周期、收藏扫描独立窗口（`Untrusted: true`） | 任何业务 SQL、文件扫描算法、第三方平台解析规则 |
| **`internal/store`** | 唯一 SQLite 连接池、表结构版本迁移（`schema_migrations`）、事务辅助与健康检查 | HTTP 请求、文件系统搬运、窗口控制 |
| **`internal/netutil`** | 国内源直连客户端（`Proxy: nil`，绕过本机代理）、海外/系统代理客户端、统一超时与合规 UA | 业务 JSON 解析与落库 |
| **`internal/media`** | 本机 `127.0.0.1:0` 随机端口服务、随机启动 Token 校验、附件白名单预览、图标缓存、插件静态托管、B 站音频 `Range` 转发 | 任意路径裸读（严禁暴露未登记磁盘路径） |
| **`internal/service/*`** | 7 大核心领域逻辑、内存索引维护、状态校验与并发锁 | 直接拼装 HTML 或绕过 `store`/`netutil` 直连外网 |
| **`frontend/`** | 统一命令面板、快捷键交互、深浅色视觉、6 大内置功能视图、插件沙箱宿主与迷你悬浮窗容器 | 直接操作 SQLite 或跨域直连第三方平台接口 |
{.wide}

---

## 三、唯一真相源与写入权责 {#authority}

| 事实域 | 唯一真相源（Fact Authority） | 写入入口 | 失败恢复策略 |
| :--- | :--- | :--- | :--- |
| **磁盘文件索引** | 真实磁盘文件系统（SQLite `file_index` 仅为派生缓存投影） | `filesearch` 扫描器与文件监听器 | 索引损坏或漂移时可一键清空并后台全量重建，不影响任何真实文件 |
| **应用列表与使用频次** | 系统已安装应用（`mygo.Shell.InstalledApps`）+ SQLite `app_usage` | `appservice` | 每次唤起异步刷新已安装应用；启动失败弹窗提示且不破坏历史频次 |
| **部门/项目文件与版本号** | **真实磁盘文件**（平铺存放）；SQLite `vault_roots / vault_docs / vault_versions` 记录目录绑定、逻辑归组与**当前选用版本** | `vault` 服务 | 打开前自动校验真实文件是否存在；若用户在访达外部删除/改名，标记 `missing` 并提供一键重新扫描对账 |
| **极简待办与附件** | SQLite `todos` + `todo_attachments`；截图副本存 `~/.mybox/attachments/`，本地文件仅存真实路径引用 | `todo` 服务（统一 `QuickAdd` 入口） | 关联本地文件若被移走，保留待办记录并提示「原文件已移动/不存在」 |
| **收藏条目（抖音/知乎/小红书）** | SQLite `favorites`（以 `platform + canonical_url` 去重幂等） | `favorites` 服务（扫描页提取 / 链接与书签导入） | 重复扫描自动幂等合并，不覆盖用户已标记的「已看」状态与备注 |
| **插件清单与插件 KV 数据** | 插件目录 `plugin.json`（清单真相源）+ SQLite `plugin_kv`（按 `plugin_id` 命名空间隔离） | `plugins` 服务 | 单个插件清单解析失败或运行报错仅隔离该插件，绝不拖垮主程序 |
| **应用设置与热键** | SQLite `settings` 表（JSON KV） | `settings` 服务 | 若 `Alt+Space` 注册被系统/其他软件占用，保留主托盘入口并在顶栏醒目提示，允许一键改绑 |
{.wide}

---

## 四、契约分级与持久化 Schema {#contracts-and-schema}

### 4.1 契约分级（Surface Grading）

- **Grade 1（对外稳定契约）**：
  - 外部 JS 插件规范（`plugin.json` 字段格式 + `window.utools` / `window.mybox` 插件 SDK 方法签名）；
  - 磁盘平铺版本文件命名规范（`<base>_v<version><ext>`，例如 `方案_v1.0.docx`）。
- **Grade 2（跨栈内部契约）**：
  - Go `mygo.Bind` 暴露给前端的服务方法与 DTO 结构（自动生成 `frontend/src/mygo.ts`，附带跨栈一致性检查）；
  - SQLite 表结构迁移（仅向前增量迁移，不静默破坏已有用户数据）。
- **Grade 3（模块私有实现）**：
  - 内存搜索索引结构、拼音词典编码、DOM 扫描提取脚本内部选择器。

### 4.2 核心 SQLite Schema（`~/.mybox/mybox.db`）

```sql
-- 1. 应用设置
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

-- 2. 文件索引缓存（派生投影）
CREATE TABLE IF NOT EXISTS file_index (
  path TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  name_lower TEXT NOT NULL,
  pinyin_full TEXT NOT NULL DEFAULT '',
  pinyin_abbr TEXT NOT NULL DEFAULT '',
  ext TEXT NOT NULL DEFAULT '',
  dir TEXT NOT NULL,
  is_dir INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL DEFAULT 0,
  mod_time INTEGER NOT NULL DEFAULT 0,
  root_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_file_name_lower ON file_index(name_lower);
CREATE INDEX IF NOT EXISTS idx_file_ext ON file_index(ext);
CREATE INDEX IF NOT EXISTS idx_file_root ON file_index(root_id);

-- 3. 应用启动频次
CREATE TABLE IF NOT EXISTS app_usage (
  app_path TEXT PRIMARY KEY,
  launch_count INTEGER NOT NULL DEFAULT 0,
  last_used_at INTEGER NOT NULL DEFAULT 0
);

-- 4. 部门/项目归档目录与多版本索引
CREATE TABLE IF NOT EXISTS vault_projects (
  id TEXT PRIMARY KEY,
  department TEXT NOT NULL,
  project TEXT NOT NULL,
  dir_path TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS vault_docs (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES vault_projects(id) ON DELETE CASCADE,
  doc_name TEXT NOT NULL,            -- 逻辑文档名，如 "方案"
  ext TEXT NOT NULL,                 -- 如 ".docx"
  active_version_id TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  UNIQUE(project_id, doc_name, ext)
);

CREATE TABLE IF NOT EXISTS vault_versions (
  id TEXT PRIMARY KEY,
  doc_id TEXT NOT NULL REFERENCES vault_docs(id) ON DELETE CASCADE,
  version_label TEXT NOT NULL,       -- 如 "1.0", "2.0"
  file_path TEXT NOT NULL UNIQUE,    -- 真实平铺文件路径，如 "/.../方案_v2.0.docx"
  note TEXT NOT NULL DEFAULT '',
  file_size INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

-- 5. 极简万能待办
CREATE TABLE IF NOT EXISTS todos (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'todo', -- 'todo' | 'done'
  source_type TEXT NOT NULL DEFAULT 'manual', -- 'manual'|'clipboard'|'file'|'vault'|'favorite'|'plugin'
  source_ref TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  completed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS todo_attachments (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL REFERENCES todos(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,                -- 'image' | 'file' | 'url'
  label TEXT NOT NULL,
  target TEXT NOT NULL,              -- 本地绝对路径（image/file）或 URL
  managed INTEGER NOT NULL DEFAULT 0,-- 1 表示托管在 ~/.mybox/attachments/ 的粘贴截图
  created_at INTEGER NOT NULL
);

-- 6. 多平台收藏收件箱
CREATE TABLE IF NOT EXISTS favorites (
  id TEXT PRIMARY KEY,
  platform TEXT NOT NULL,            -- 'douyin' | 'zhihu' | 'xiaohongshu' | 'other'
  title TEXT NOT NULL,
  author TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,
  canonical_url TEXT NOT NULL,
  cover_url TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'unread', -- 'unread' | 'read'
  collected_at INTEGER NOT NULL,
  last_reminded_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(platform, canonical_url)
);

-- 7. 插件状态与隔离 KV
CREATE TABLE IF NOT EXISTS plugins_state (
  plugin_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  install_path TEXT NOT NULL,
  is_builtin INTEGER NOT NULL DEFAULT 0,
  installed_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_kv (
  plugin_id TEXT NOT NULL,
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (plugin_id, key)
);
```

---

## 五、安全、合规与网络边界 {#security-and-network}

1. **国内源强制直连绕过本机代理**：
   - `internal/netutil.DirectClient()` 显式设置 `Transport.Proxy = nil`，所有 B 站、抖音、知乎、小红书请求必须通过该客户端发起，避免本机全局代理导致风控异常或音频限速。
2. **第三方页面与插件零特权隔离**：
   - 收藏扫描窗口必须使用 `mygo.PageOptions{Untrusted: true}`，第三方网页无法调用任何 Go 绑定方法；
   - 外部 JS 插件运行在受控沙箱 `iframe` / 受限悬浮窗中，**不能直接访问 `window.mygo` 底层绑定**，所有宿主能力必须经过插件桥接层按插件 `permissions` 白名单鉴权后转发。
3. **本机回环媒体服务防越权**：
   - 绑定地址严格锁定 `127.0.0.1:0`（不监听 `0.0.0.0`）；
   - 每次启动生成 32 字节加密随机 Token，所有媒体与预览接口必须校验 Token，且附件接口仅允许按数据库 `attachment_id` 查询已登记文件，杜绝路径穿越。
4. **跨平台工程目录结构**：

```text
mybox/
├── main.go                    # MyGo 入口：装配服务、注册热键/托盘/窗口
├── mygo.config.ts             # MyGo 构建与跨平台打包配置
├── go.mod / go.sum
├── internal/
│   ├── desktop/               # 窗口、Panel、悬浮窗、托盘、Alt+Space 热键
│   ├── store/                 # SQLite 初始化、迁移与公共查询辅助
│   ├── netutil/               # 国内直连 / 系统代理分流 HTTP 客户端
│   ├── media/                 # 本地回环媒体服务（附件预览/图标/插件静态/B站音频流）
│   ├── pinyin/                # 纯 Go 中文全拼/首字母转换与模糊匹配打分
│   ├── devbridge/             # 仅开发/测试模式启用的 HTTP JSON-RPC 适配层
│   └── service/
│       ├── settings/          # 配置与热键设置
│       ├── apps/              # 需求 2：应用启动器
│       ├── filesearch/        # 需求 1：Go 类 Everything 文件搜索
│       ├── vault/             # 需求 3：部门/项目多版本平铺归档
│       ├── todo/              # 需求 4：极简万能待办
│       ├── favorites/         # 需求 5：三端收藏扫描与吃灰提醒
│       └── plugins/           # 需求 6：类 uTools JS 插件引擎与桥接
├── builtin-plugins/
│   └── bili-music/            # 需求 7：B 站音乐搜索与迷你悬浮窗（首方 JS 插件）
│       ├── plugin.json
│       ├── index.html         # 主搜索面板内插件界面
│       └── floating.html      # 独立迷你音乐悬浮窗界面
├── frontend/                  # React + TypeScript + Vite 主界面与悬浮窗宿主
├── scripts/
│   └── check.sh               # 一键架构守卫、单测、类型检查与构建门禁
├── docs/                      # OINK 伴生文档站
├── PROGRESS.md                # 分阶段开发与验收进度台账
└── CHANGELOG.md               # 用户视角变更日志
```
