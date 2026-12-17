import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  AppWindow,
  ArrowLeft,
  Bookmark,
  CheckCircle2,
  FolderArchive,
  FolderSearch,
  ListTodo,
  Monitor,
  Moon,
  Pin,
  PinOff,
  Puzzle,
  RefreshCw,
  Search,
  Settings as SettingsIcon,
  Sun,
  X,
} from "lucide-react";
import {
  AppItem,
  AppService,
  FavoritesService,
  FileItem,
  FloatingWindowState,
  isMyGoDesktop,
  PluginCommandMatch,
  PluginInfo,
  PluginService,
  SettingsService,
  SettingsView,
  subscribeNativeFileDrop,
  TodoService,
  VaultDoc,
  VaultVersion,
  WindowService,
} from "./lib/rpc";
import { FileSearchPanel } from "./components/FileSearchPanel";
import { VaultPanel } from "./components/VaultPanel";
import { TodoPanel } from "./components/TodoPanel";
import { FavoritesPanel } from "./components/FavoritesPanel";
import { PluginsPanel } from "./components/PluginsPanel";
import { PluginFrame } from "./components/PluginFrame";
import { FloatingOverlayCard } from "./components/FloatingShell";

type ActiveTab = "apps" | "files" | "vault" | "todo" | "favorites" | "plugins" | "settings";

const SHORTCUT_PRESETS = ["Alt+Space", "Ctrl+Alt+Space", "CmdOrCtrl+Shift+Space"];

const AVATAR_GRADIENTS = [
  "linear-gradient(135deg, #2563eb, #4f46e5)",
  "linear-gradient(135deg, #0891b2, #2563eb)",
  "linear-gradient(135deg, #059669, #0d9488)",
  "linear-gradient(135deg, #d97706, #ea580c)",
  "linear-gradient(135deg, #7c3aed, #db2777)",
];

function avatarGradient(name: string): string {
  let hash = 0;
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
  }
  return AVATAR_GRADIENTS[hash % AVATAR_GRADIENTS.length];
}

function initialsOf(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return "?";
  return Array.from(trimmed)[0].toUpperCase();
}

function resolveTheme(pref: "system" | "light" | "dark"): "light" | "dark" {
  if (pref === "system") {
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  return pref;
}

function applyTheme(pref: "system" | "light" | "dark"): "light" | "dark" {
  const resolved = resolveTheme(pref);
  document.documentElement.dataset.theme = resolved;
  return resolved;
}

export function App() {
  const [tab, setTab] = useState<ActiveTab>("apps");
  const [query, setQuery] = useState("");
  const [apps, setApps] = useState<AppItem[]>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [loadingApps, setLoadingApps] = useState(true);
  const [refreshing, setRefreshing] = useState(false);

  const [settings, setSettings] = useState<SettingsView | null>(null);
  const [resolvedTheme, setResolvedTheme] = useState<"light" | "dark">(() => resolveTheme("system"));
  const [shortcutDraft, setShortcutDraft] = useState("Alt+Space");
  const [savingShortcut, setSavingShortcut] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [pendingArchivePath, setPendingArchivePath] = useState("");
  const [droppedPaths, setDroppedPaths] = useState<string[]>([]);
  const [dragOver, setDragOver] = useState(false);
  const [todoRefreshKey, setTodoRefreshKey] = useState(0);
  const [todoCount, setTodoCount] = useState(0);
  const [favUnreadCount, setFavUnreadCount] = useState(0);

  // Plugin command matches + active plugin runner + preview floating windows
  const [pluginMatches, setPluginMatches] = useState<PluginCommandMatch[]>([]);
  const [runningPlugin, setRunningPlugin] = useState<{
    plugin: PluginInfo;
    featureCode: string;
    payload: string;
  } | null>(null);
  const [pluginSubPlaceholder, setPluginSubPlaceholder] = useState<string | null>(null);
  const [pluginSubText, setPluginSubText] = useState("");
  const [floatingWindows, setFloatingWindows] = useState<FloatingWindowState[]>([]);

  const [feedback, setFeedback] = useState<{ kind: "ok" | "error"; text: string } | null>(null);

  const inputRef = useRef<HTMLInputElement>(null);
  const rowRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const embedded = useMemo(() => isMyGoDesktop(), []);

  const flash = useCallback((kind: "ok" | "error", text: string) => {
    setFeedback({ kind, text });
  }, []);

  useEffect(() => {
    if (!feedback) return;
    const timer = window.setTimeout(() => setFeedback(null), 3200);
    return () => window.clearTimeout(timer);
  }, [feedback]);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const [view, winState, todoSum, favSum] = await Promise.all([
          SettingsService.get(),
          WindowService.getState(),
          TodoService.list("todo", ""),
          FavoritesService.list({ status: "unread", platform: "all", query: "" }),
        ]);
        if (!active) return;
        setSettings(view);
        setShortcutDraft(view.config.shortcut);
        setPinned(winState.pinned);
        setTodoCount(todoSum.todoCount);
        setFavUnreadCount(favSum.unreadCount);
        setResolvedTheme(applyTheme(view.config.theme));
      } catch (err) {
        if (active) {
          flash("error", err instanceof Error ? err.message : "加载设置失败");
        }
      }
    })();
    return () => {
      active = false;
    };
  }, [flash]);

  useEffect(() => {
    const pref = settings?.config.theme ?? "system";
    setResolvedTheme(applyTheme(pref));
    if (pref !== "system") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const listener = () => setResolvedTheme(applyTheme("system"));
    mq.addEventListener("change", listener);
    return () => mq.removeEventListener("change", listener);
  }, [settings?.config.theme]);

  const refreshFloatingWindows = useCallback(async () => {
    if (embedded) return; // Desktop mode opens native MyGo windows directly
    try {
      const list = await PluginService.listFloatingWindows();
      setFloatingWindows(list ?? []);
    } catch {
      // ignore
    }
  }, [embedded]);

  useEffect(() => {
    void refreshFloatingWindows();
  }, [refreshFloatingWindows]);

  useEffect(() => {
    if (tab !== "apps" || runningPlugin) return;
    let cancelled = false;
    setLoadingApps(true);
    Promise.all([
      AppService.search(query, 50),
      query.trim() ? PluginService.searchCommands(query) : Promise.resolve([]),
    ])
      .then(([list, pMatches]) => {
        if (cancelled) return;
        setApps(list ?? []);
        setPluginMatches(pMatches ?? []);
        setSelectedIndex(0);
      })
      .catch((err) => {
        if (!cancelled) {
          flash("error", err instanceof Error ? err.message : "应用检索失败");
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingApps(false);
      });
    return () => {
      cancelled = true;
    };
  }, [query, tab, runningPlugin, flash]);

  const openPlugin = useCallback(
    async (pluginId: string, featureCode = "", payload = "") => {
      try {
        const list = await PluginService.list();
        const found = (list ?? []).find((p) => p.manifest.id === pluginId);
        if (!found || !found.enabled) {
          flash("error", "插件未启用或不存在");
          return;
        }
        setPluginSubPlaceholder(null);
        setPluginSubText("");
        setRunningPlugin({
          plugin: found,
          featureCode: featureCode || found.manifest.features[0]?.code || "",
          payload,
        });
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "启动插件失败");
      }
    },
    [flash],
  );

  useEffect(() => {
    const el = rowRefs.current[selectedIndex];
    if (el) {
      el.scrollIntoView({ block: "nearest" });
    }
  }, [selectedIndex]);

  const handleLaunch = useCallback(
    async (item: AppItem) => {
      try {
        await AppService.launch(item.path);
        flash("ok", `已启动「${item.name}」`);
        const refreshed = await AppService.search(query, 50);
        setApps(refreshed ?? []);
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "启动应用失败");
      }
    },
    [flash, query],
  );

  const handleRefreshApps = useCallback(async () => {
    setRefreshing(true);
    try {
      const count = await AppService.refresh();
      const list = await AppService.search(query, 50);
      setApps(list ?? []);
      setSelectedIndex(0);
      flash("ok", `已刷新 ${count} 个本机应用`);
    } catch (err) {
      flash("error", err instanceof Error ? err.message : "刷新失败");
    } finally {
      setRefreshing(false);
    }
  }, [flash, query]);

  const handleThemeChange = useCallback(
    async (next: "system" | "light" | "dark") => {
      setResolvedTheme(applyTheme(next));
      try {
        const view = await SettingsService.updateTheme(next);
        setSettings(view);
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "保存主题失败");
      }
    },
    [flash],
  );

  const cycleTheme = useCallback(() => {
    const cur = settings?.config.theme ?? "system";
    const next = cur === "light" ? "dark" : cur === "dark" ? "system" : "light";
    void handleThemeChange(next);
  }, [settings?.config.theme, handleThemeChange]);

  const handleTogglePin = useCallback(async () => {
    try {
      const next = await WindowService.setPinned(!pinned);
      setPinned(next.pinned);
      flash("ok", next.pinned ? "已锁定窗口，点击外部不会自动隐藏" : "已取消窗口锁定");
    } catch (err) {
      flash("error", err instanceof Error ? err.message : "切换锁定状态失败");
    }
  }, [pinned, flash]);

  const handleDropToTodo = useCallback(
    async (paths: string[]) => {
      if (paths.length === 0) return;
      const firstName = paths[0].split(/[\\/]/).pop() || paths[0];
      const title =
        paths.length === 1
          ? `处理文件：${firstName}`
          : `处理 ${paths.length} 个文件（${firstName} 等）`;
      try {
        await TodoService.quickAdd({
          title,
          sourceType: "file",
          sourceRef: paths[0],
          attachments: paths.map((p) => ({
            target: p,
            label: p.split(/[\\/]/).pop() || p,
          })),
        });
        setDroppedPaths([]);
        setTodoCount((c) => c + 1);
        setTodoRefreshKey((k) => k + 1);
        flash("ok", `已将 ${paths.length} 个拖入文件加入待办`);
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "拖入加入待办失败");
      }
    },
    [flash],
  );

  const handleDropToVault = useCallback(
    (paths: string[]) => {
      if (paths.length === 0) return;
      setDroppedPaths([]);
      setRunningPlugin(null);
      setPendingArchivePath(paths[0]);
      setQuery("");
      setTab("vault");
      const name = paths[0].split(/[\\/]/).pop() || paths[0];
      flash("ok", `已载入待归档文件「${name}」，请选择目标部门/项目并确认版本`);
    },
    [flash],
  );

  // Listen for MyGo native OS file-drop events (real absolute filesystem paths) and synthetic dev drops.
  useEffect(() => {
    return subscribeNativeFileDrop(({ paths }) => {
      setDragOver(false);
      if (paths.length === 0) return;
      if (tab === "vault" && !runningPlugin) {
        handleDropToVault(paths);
        return;
      }
      if (tab === "todo" && !runningPlugin) {
        void handleDropToTodo(paths);
        return;
      }
      setDroppedPaths(paths);
    });
  }, [tab, runningPlugin, handleDropToVault, handleDropToTodo]);

  // Provide visual drag-over feedback and HTML5 image-drop fallback in browser preview mode.
  useEffect(() => {
    let depth = 0;
    const hasFiles = (e: DragEvent) =>
      Array.from(e.dataTransfer?.types ?? []).includes("Files");

    const onDragEnter = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      depth += 1;
      setDragOver(true);
    };
    const onDragOver = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
    };
    const onDragLeave = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setDragOver(false);
    };
    const onDrop = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      depth = 0;
      setDragOver(false);
      // In MyGo desktop mode, real absolute paths arrive via "mygo:file-drop".
      if (embedded) return;
      // In browser preview mode, support dropping image files directly into Todo.
      const files = Array.from(e.dataTransfer?.files ?? []);
      const imgFile = files.find((f) => f.type.startsWith("image/"));
      if (imgFile) {
        const reader = new FileReader();
        reader.onload = async () => {
          try {
            await TodoService.quickAdd({
              title: `图片待办：${imgFile.name}`,
              sourceType: "manual",
              attachments: [{ kind: "image", label: imgFile.name, imageBase64: String(reader.result || "") }],
            });
            setTodoCount((c) => c + 1);
            setTodoRefreshKey((k) => k + 1);
            flash("ok", `已将拖入图片「${imgFile.name}」加入待办`);
          } catch (err) {
            flash("error", err instanceof Error ? err.message : "拖入图片失败");
          }
        };
        reader.readAsDataURL(imgFile);
      }
    };

    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("drop", onDrop);
    };
  }, [embedded, flash]);

  const handleSaveShortcut = useCallback(
    async (value?: string) => {
      const target = (value ?? shortcutDraft).trim();
      setSavingShortcut(true);
      try {
        const view = await SettingsService.updateShortcut(target);
        setSettings(view);
        setShortcutDraft(view.config.shortcut);
        flash("ok", `全局唤起快捷键已更新为 ${view.config.shortcut}`);
      } catch (err) {
        const view = await SettingsService.get().catch(() => null);
        if (view) setSettings(view);
        flash("error", err instanceof Error ? err.message : "快捷键更新失败");
      } finally {
        setSavingShortcut(false);
      }
    },
    [shortcutDraft, flash],
  );

  const handleToggleHideOnBlur = useCallback(async () => {
    if (!settings) return;
    try {
      const view = await SettingsService.updateHideOnBlur(!settings.config.hideOnBlur);
      setSettings(view);
    } catch (err) {
      flash("error", err instanceof Error ? err.message : "更新设置失败");
    }
  }, [settings, flash]);

  const handleAddTodoFromFile = useCallback(
    async (item: FileItem) => {
      try {
        await TodoService.quickAdd({
          title: `处理：${item.name}`,
          sourceType: "file",
          sourceRef: item.path,
          attachments: [{ target: item.path, label: item.name }],
        });
        setTodoCount((c) => c + 1);
        flash("ok", `已将「${item.name}」加入待办`);
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "加入待办失败");
      }
    },
    [flash],
  );

  const handleAddTodoFromVersion = useCallback(
    async (doc: VaultDoc, ver: VaultVersion) => {
      try {
        const verTag = ver.versionLabel === "原版" ? "原版" : `v${ver.versionLabel}`;
        await TodoService.quickAdd({
          title: `跟进 ${doc.department}/${doc.project} · ${doc.docName} ${verTag}`,
          note: ver.note,
          sourceType: "vault",
          sourceRef: ver.filePath,
          attachments: [{ target: ver.filePath, label: ver.fileName }],
        });
        setTodoCount((c) => c + 1);
        flash("ok", `已将「${ver.fileName}」加入待办`);
      } catch (err) {
        flash("error", err instanceof Error ? err.message : "加入待办失败");
      }
    },
    [flash],
  );

  const handleQueryChange = (val: string) => {
    if (tab === "apps" && (val.startsWith("f ") || val.startsWith("F "))) {
      setTab("files");
      setQuery(val.slice(2));
      return;
    }
    if (tab === "apps" && (val.startsWith("v ") || val.startsWith("V "))) {
      setTab("vault");
      setQuery(val.slice(2));
      return;
    }
    if (tab === "apps" && (val.startsWith("t ") || val.startsWith("T "))) {
      setTab("todo");
      setQuery(val.slice(2));
      return;
    }
    if (tab === "apps" && (val.startsWith("c ") || val.startsWith("C "))) {
      setTab("favorites");
      setQuery(val.slice(2));
      return;
    }
    setQuery(val);
    if (tab === "settings") {
      setTab("apps");
    }
  };

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (runningPlugin) {
          setRunningPlugin(null);
          setPluginSubPlaceholder(null);
          setPluginSubText("");
          inputRef.current?.focus();
          return;
        }
        if (query !== "") {
          setQuery("");
          inputRef.current?.focus();
          return;
        }
        if (tab === "settings") {
          setTab("apps");
          inputRef.current?.focus();
          return;
        }
        if (embedded) {
          void WindowService.hide();
        }
        return;
      }

      if (tab !== "apps" || runningPlugin) return;

      const totalCount = pluginMatches.length + apps.length;
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((prev) => (totalCount === 0 ? 0 : Math.min(prev + 1, totalCount - 1)));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((prev) => Math.max(prev - 1, 0));
      } else if (e.key === "Enter") {
        if (selectedIndex < pluginMatches.length) {
          const pm = pluginMatches[selectedIndex];
          if (pm) {
            e.preventDefault();
            void openPlugin(pm.pluginId, pm.featureCode, query);
          }
        } else {
          const appItem = apps[selectedIndex - pluginMatches.length];
          if (appItem) {
            e.preventDefault();
            void handleLaunch(appItem);
          }
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [tab, query, embedded, apps, pluginMatches, runningPlugin, selectedIndex, handleLaunch, openPlugin]);

  const themePref = settings?.config.theme ?? "system";
  const shortcutStatus = settings?.shortcutStatus;
  const hasConflict = Boolean(shortcutStatus && !shortcutStatus.registered && shortcutStatus.error);

  const placeholder =
    tab === "files"
      ? "输入文件名、拼音、路径或 ext:pdf / dir: 秒搜本机文件…"
      : tab === "vault"
        ? "输入文档名、部门、项目或拼音筛选已归档的多版本文件…"
        : tab === "todo"
          ? "输入关键词或拼音筛选待办与关联附件…"
          : tab === "favorites"
            ? "输入标题、作者、平台或拼音筛选抖音/知乎/小红书收藏…"
            : tab === "plugins"
              ? "筛选已安装 JS 插件或触发词…"
              : "输入应用名、插件词或拼音启动…（f 文件 · v 归档 · t 待办 · c 收藏）";

  return (
    <div className={`viewport-frame ${embedded ? "desktop-embedded" : ""}`}>
      <main className="launcher-shell" aria-label="MyBox 命令面板">
        <header className="command-header">
          {runningPlugin ? (
            <div className="command-input-wrap">
              <button
                type="button"
                className="preset-chip"
                onClick={() => {
                  setRunningPlugin(null);
                  setPluginSubPlaceholder(null);
                  setPluginSubText("");
                }}
              >
                <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                  <ArrowLeft size={13} /> 返回
                </span>
              </button>
              <span className="running-plugin-pill">
                <Puzzle size={13} /> {runningPlugin.plugin.manifest.name}
              </span>
              {pluginSubPlaceholder !== null && (
                <input
                  type="text"
                  className="command-input"
                  value={pluginSubText}
                  onChange={(e) => setPluginSubText(e.target.value)}
                  placeholder={pluginSubPlaceholder || "输入插件搜索关键词…"}
                  autoFocus
                  aria-label="插件子输入框"
                />
              )}
            </div>
          ) : (
            <div className="command-input-wrap">
              <Search size={19} className="search-icon" aria-hidden="true" />
              <input
                ref={inputRef}
                type="text"
                className="command-input"
                value={query}
                onChange={(e) => handleQueryChange(e.target.value)}
                placeholder={placeholder}
                autoFocus
                aria-label={tab === "files" ? "搜索本机文件" : "搜索应用"}
              />
              {query && (
                <button
                  type="button"
                  className="clear-btn"
                  onClick={() => {
                    setQuery("");
                    inputRef.current?.focus();
                  }}
                  aria-label="清空搜索"
                >
                  <X size={16} />
                </button>
              )}
            </div>
          )}

          <div className="header-actions">
            <button
              type="button"
              className={`shortcut-pill ${hasConflict ? "conflict" : ""}`}
              onClick={() => setTab("settings")}
              title={hasConflict ? `快捷键冲突：${shortcutStatus?.error}` : "点击修改全局快捷键"}
            >
              {hasConflict && <AlertTriangle size={13} />}
              <span>{settings?.config.shortcut ?? "Alt+Space"}</span>
            </button>

            <button
              type="button"
              className="icon-btn"
              onClick={cycleTheme}
              title={`切换外观（当前：${
                themePref === "light" ? "浅色" : themePref === "dark" ? "深色" : "跟随系统"
              }）`}
              aria-label="切换主题"
            >
              {themePref === "light" ? (
                <Sun size={16} />
              ) : themePref === "dark" ? (
                <Moon size={16} />
              ) : (
                <Monitor size={16} />
              )}
            </button>

            <button
              type="button"
              className={`icon-btn ${pinned ? "active" : ""}`}
              onClick={handleTogglePin}
              title={pinned ? "已锁定面板" : "锁定面板（失焦不自动隐藏）"}
              aria-label={pinned ? "取消锁定面板" : "锁定面板"}
            >
              {pinned ? <Pin size={16} /> : <PinOff size={16} />}
            </button>

            <button
              type="button"
              className={`icon-btn ${tab === "settings" ? "active" : ""}`}
              onClick={() => setTab((cur) => (cur === "settings" ? "apps" : "settings"))}
              title="偏好设置"
              aria-label="打开设置"
            >
              <SettingsIcon size={16} />
            </button>
          </div>
        </header>

        {!runningPlugin && (
        <nav className="mode-bar" aria-label="功能切换">
          <div className="mode-tabs">
            <button
              type="button"
              className={`mode-tab ${tab === "apps" ? "active" : ""}`}
              onClick={() => {
                setTab("apps");
                inputRef.current?.focus();
              }}
            >
              <AppWindow size={14} />
              <span>应用启动</span>
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "files" ? "active" : ""}`}
              onClick={() => {
                setTab("files");
                inputRef.current?.focus();
              }}
            >
              <FolderSearch size={14} />
              <span>文件搜索</span>
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "vault" ? "active" : ""}`}
              onClick={() => {
                setTab("vault");
                inputRef.current?.focus();
              }}
            >
              <FolderArchive size={14} />
              <span>部门归档</span>
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "todo" ? "active" : ""}`}
              onClick={() => {
                setTab("todo");
              }}
            >
              <ListTodo size={14} />
              <span>待办</span>
              {todoCount > 0 && <span className="tab-badge">{todoCount}</span>}
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "favorites" ? "active" : ""}`}
              onClick={() => {
                setTab("favorites");
              }}
            >
              <Bookmark size={14} />
              <span>收藏</span>
              {favUnreadCount > 0 && <span className="tab-badge">{favUnreadCount}</span>}
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "plugins" ? "active" : ""}`}
              onClick={() => {
                setTab("plugins");
              }}
            >
              <Puzzle size={14} />
              <span>插件</span>
            </button>
            <button
              type="button"
              className={`mode-tab ${tab === "settings" ? "active" : ""}`}
              onClick={() => setTab("settings")}
            >
              <SettingsIcon size={14} />
              <span>偏好设置</span>
            </button>
          </div>

          {tab === "apps" && (
            <div className="mode-meta">
              <span>{loadingApps ? "检索中…" : `共 ${pluginMatches.length + apps.length} 项`}</span>
              <button
                type="button"
                className="text-btn"
                onClick={handleRefreshApps}
                disabled={refreshing}
              >
                <RefreshCw size={13} />
                <span>{refreshing ? "刷新中" : "刷新"}</span>
              </button>
            </div>
          )}
        </nav>
        )}

        {hasConflict && tab !== "settings" && (
          <div className="banner warn" role="status">
            <span>
              快捷键 <strong>{shortcutStatus?.shortcut}</strong> 已被其他程序占用，请前往设置修改。
            </span>
            <button type="button" className="text-btn" onClick={() => setTab("settings")}>
              去修改
            </button>
          </div>
        )}

        {droppedPaths.length > 0 && (
          <div className="banner drop-banner" role="status">
            <span className="drop-banner-text">
              已拖入 <strong>{droppedPaths.length}</strong> 个文件：
              {droppedPaths[0].split(/[\\/]/).pop() || droppedPaths[0]}
              {droppedPaths.length > 1 ? ` 等` : ""}
            </span>
            <div className="drop-banner-actions">
              <button
                type="button"
                className="primary-btn drop-action-btn"
                onClick={() => handleDropToVault(droppedPaths)}
              >
                归档到部门项目
              </button>
              <button
                type="button"
                className="preset-chip"
                onClick={() => void handleDropToTodo(droppedPaths)}
              >
                直接加入待办
              </button>
              <button
                type="button"
                className="clear-btn"
                onClick={() => setDroppedPaths([])}
                aria-label="取消拖入"
              >
                <X size={14} />
              </button>
            </div>
          </div>
        )}

        {feedback && (
          <div className={`banner ${feedback.kind}`} role="status">
            <span>{feedback.text}</span>
            <button type="button" className="clear-btn" onClick={() => setFeedback(null)} aria-label="关闭提示">
              <X size={14} />
            </button>
          </div>
        )}

        <section className={`main-body ${runningPlugin ? "plugin-runner-body" : ""}`}>
          {runningPlugin ? (
            <PluginFrame
              pluginId={runningPlugin.plugin.manifest.id}
              srcUrl={runningPlugin.plugin.mainUrl}
              title={runningPlugin.plugin.manifest.name}
              messageTargetId={`plugin:${runningPlugin.plugin.manifest.id}`}
              enterPayload={{
                code: runningPlugin.featureCode,
                type: "text",
                payload: runningPlugin.payload,
              }}
              subInputText={pluginSubPlaceholder !== null ? pluginSubText : undefined}
              theme={resolvedTheme}
              onSubInputChange={setPluginSubPlaceholder}
              onFloatingChanged={() => void refreshFloatingWindows()}
              onTodoAdded={() => setTodoCount((c) => c + 1)}
            />
          ) : tab === "apps" ? (
            apps.length === 0 && pluginMatches.length === 0 && !loadingApps ? (
              <div className="empty-state">
                <Search size={28} />
                <p className="empty-state-title">没有找到匹配的应用或插件</p>
                <p className="empty-state-sub">试试输入中文名、全拼（如 weixin / bianqian）或首字母缩写（如 wx / bq）</p>
              </div>
            ) : (
              <div className="app-list" role="listbox" aria-label="应用与插件列表">
                {pluginMatches.map((pm, idx) => {
                  const selected = idx === selectedIndex;
                  return (
                    <button
                      key={`plugin-${pm.pluginId}-${pm.featureCode}`}
                      ref={(el) => {
                        rowRefs.current[idx] = el;
                      }}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      className={`app-row ${selected ? "selected" : ""}`}
                      onMouseEnter={() => setSelectedIndex(idx)}
                      onClick={() => void openPlugin(pm.pluginId, pm.featureCode, query)}
                    >
                      <div className="app-avatar" style={{ background: "linear-gradient(135deg, #7c3aed, #2563eb)" }}>
                        <Puzzle size={18} />
                      </div>
                      <div className="app-info">
                        <div className="app-name-line">
                          <span className="app-name">{pm.pluginName}</span>
                          <span className="usage-badge">插件 · {pm.matchedCmd}</span>
                        </div>
                        <div className="app-path">{pm.explain}</div>
                      </div>
                      <div className="app-trailing">
                        <span className="launch-pill">运行</span>
                      </div>
                    </button>
                  );
                })}
                {apps.map((item, rawIdx) => {
                  const idx = pluginMatches.length + rawIdx;
                  const selected = idx === selectedIndex;
                  return (
                    <button
                      key={item.path}
                      ref={(el) => {
                        rowRefs.current[idx] = el;
                      }}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      className={`app-row ${selected ? "selected" : ""}`}
                      onMouseEnter={() => setSelectedIndex(idx)}
                      onClick={() => void handleLaunch(item)}
                    >
                      <div
                        className="app-avatar"
                        style={item.iconUrl ? { background: "transparent" } : { background: avatarGradient(item.name) }}
                      >
                        {item.iconUrl ? (
                          <img src={item.iconUrl} alt="" loading="lazy" />
                        ) : (
                          <span>{initialsOf(item.name)}</span>
                        )}
                      </div>

                      <div className="app-info">
                        <div className="app-name-line">
                          <span className="app-name">{item.name}</span>
                          {item.pinyinAbbr && (
                            <span className="pinyin-tag">{item.pinyinAbbr}</span>
                          )}
                        </div>
                        <div className="app-path">{item.path}</div>
                      </div>

                      <div className="app-trailing">
                        {item.launchCount > 0 && (
                          <span className="usage-badge">常用 ×{item.launchCount}</span>
                        )}
                        <span className="launch-pill">启动</span>
                      </div>
                    </button>
                  );
                })}
              </div>
            )
          ) : tab === "files" ? (
            <FileSearchPanel
              query={query}
              onArchiveFile={(filePath) => {
                setPendingArchivePath(filePath);
                setQuery("");
                setTab("vault");
              }}
              onAddTodoFromFile={(item) => void handleAddTodoFromFile(item)}
              onFlash={flash}
            />
          ) : tab === "vault" ? (
            <VaultPanel
              query={query}
              initialSourcePath={pendingArchivePath}
              onClearInitialSource={() => setPendingArchivePath("")}
              onAddTodoFromVersion={(doc, ver) => void handleAddTodoFromVersion(doc, ver)}
              onFlash={flash}
            />
          ) : tab === "todo" ? (
            <TodoPanel
              query={query}
              refreshKey={todoRefreshKey}
              onCountChange={setTodoCount}
              onFlash={flash}
            />
          ) : tab === "favorites" ? (
            <FavoritesPanel
              query={query}
              onUnreadCountChange={setFavUnreadCount}
              onTodoAdded={() => setTodoCount((c) => c + 1)}
              onFlash={flash}
            />
          ) : tab === "plugins" ? (
            <PluginsPanel
              query={query}
              onRunPlugin={(plugin, code) => void openPlugin(plugin.manifest.id, code, "")}
              onPluginsChanged={() => void refreshFloatingWindows()}
              onFlash={flash}
            />
          ) : (
            <div className="settings-grid">
              <div className="setting-card">
                <h2 className="setting-title">全局唤起快捷键</h2>
                <p className="setting-desc">
                  在任意窗口下按下该组合键即可唤起或隐藏 MyBox。默认使用 <strong>Alt+Space</strong>，若与其他启动器冲突可随时改绑。
                </p>

                <form
                  className="shortcut-form"
                  onSubmit={(e) => {
                    e.preventDefault();
                    void handleSaveShortcut();
                  }}
                >
                  <input
                    type="text"
                    className="field-input"
                    value={shortcutDraft}
                    onChange={(e) => setShortcutDraft(e.target.value)}
                    placeholder="例如 Alt+Space 或 Ctrl+Alt+Space"
                    aria-label="快捷键输入"
                  />
                  <button type="submit" className="primary-btn" disabled={savingShortcut}>
                    {savingShortcut ? "保存中…" : "保存快捷键"}
                  </button>
                </form>

                <div className="preset-row">
                  <span style={{ fontSize: "12px", color: "var(--text-muted)" }}>常用预设：</span>
                  {SHORTCUT_PRESETS.map((preset) => (
                    <button
                      key={preset}
                      type="button"
                      className="preset-chip"
                      onClick={() => {
                        setShortcutDraft(preset);
                        void handleSaveShortcut(preset);
                      }}
                    >
                      {preset}
                    </button>
                  ))}
                </div>

                {shortcutStatus && (
                  <div className={`status-line ${shortcutStatus.registered ? "ok" : "warn"}`}>
                    {shortcutStatus.registered ? (
                      <>
                        <CheckCircle2 size={15} />
                        <span>当前已生效：{shortcutStatus.shortcut}</span>
                      </>
                    ) : (
                      <>
                        <AlertTriangle size={15} />
                        <span>未生效：{shortcutStatus.error || "快捷键可能被占用"}</span>
                      </>
                    )}
                  </div>
                )}
              </div>

              <div className="setting-card">
                <h2 className="setting-title">界面外观</h2>
                <p className="setting-desc">支持浅色、深色或自动跟随系统深浅色切换，修改即时落库保存。</p>
                <div className="segmented" role="radiogroup" aria-label="外观主题">
                  <button
                    type="button"
                    className={`seg-btn ${themePref === "system" ? "active" : ""}`}
                    onClick={() => void handleThemeChange("system")}
                  >
                    <Monitor size={14} />
                    <span>跟随系统</span>
                  </button>
                  <button
                    type="button"
                    className={`seg-btn ${themePref === "light" ? "active" : ""}`}
                    onClick={() => void handleThemeChange("light")}
                  >
                    <Sun size={14} />
                    <span>浅色</span>
                  </button>
                  <button
                    type="button"
                    className={`seg-btn ${themePref === "dark" ? "active" : ""}`}
                    onClick={() => void handleThemeChange("dark")}
                  >
                    <Moon size={14} />
                    <span>深色</span>
                  </button>
                </div>
              </div>

              <div className="setting-card">
                <div className="toggle-row">
                  <div>
                    <h2 className="setting-title">失焦自动隐藏面板</h2>
                    <p className="setting-desc" style={{ marginBottom: 0 }}>
                      点击桌面其他窗口时自动收起主面板；需要临时保持打开时可点击右上角锁定图标。
                    </p>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={settings?.config.hideOnBlur ?? true}
                    aria-label="失焦自动隐藏面板"
                    className={`switch ${settings?.config.hideOnBlur ? "checked" : ""}`}
                    onClick={() => void handleToggleHideOnBlur()}
                  >
                    <span className="switch-thumb" />
                  </button>
                </div>
              </div>

              {settings && (
                <div className="setting-card">
                  <h2 className="setting-title">本机环境</h2>
                  <div className="meta-table">
                    <span className="meta-label">运行平台</span>
                    <span className="meta-val">{settings.platform}</span>
                    <span className="meta-label">本地数据目录</span>
                    <span className="meta-val">{settings.dataDir}</span>
                  </div>
                </div>
              )}
            </div>
          )}
        </section>

        <footer className="footer-bar">
          <div className="kbd-hints">
            <span>
              <kbd className="kbd">↑↓</kbd>选择
            </span>
            <span>
              <kbd className="kbd">Enter</kbd>{tab === "files" ? "打开" : "启动"}
            </span>
            <span>
              <kbd className="kbd">Esc</kbd>清空 / 隐藏
            </span>
          </div>
          <span>MyBox</span>
        </footer>
      </main>

      {dragOver && (
        <div className="drop-overlay" aria-live="polite">
          <div className="drop-overlay-card">
            <FolderArchive size={28} />
            <strong>释放文件以快速归档或加入待办</strong>
            <span>在「部门归档」页将自动填入新版本归档；在「待办」页将直接关联为待办附件</span>
          </div>
        </div>
      )}

      {!embedded &&
        floatingWindows.map((fw) => (
          <FloatingOverlayCard
            key={fw.id}
            winState={fw}
            theme={resolvedTheme}
            onClose={(id) => {
              void PluginService.closeFloatingWindow(id).then(() => refreshFloatingWindows());
            }}
            onRefresh={() => void refreshFloatingWindows()}
          />
        ))}
    </div>
  );
}
