import { useCallback, useEffect, useRef, useState } from "react";
import {
  Archive,
  Copy,
  File as FileIcon,
  FileCode,
  FileImage,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  HardDrive,
  ListTodo,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Trash2,
} from "lucide-react";
import {
  FileItem,
  FileKindFilter,
  FileSearchResult,
  FileSearchService,
  IndexStats,
} from "../lib/rpc";

interface Props {
  query: string;
  onArchiveFile?: (filePath: string) => void;
  onAddTodoFromFile?: (item: FileItem) => void;
  onFlash: (kind: "ok" | "error", text: string) => void;
}

const KIND_TABS: Array<{ id: FileKindFilter; label: string }> = [
  { id: "all", label: "全部" },
  { id: "file", label: "文件" },
  { id: "dir", label: "文件夹" },
  { id: "doc", label: "文档" },
  { id: "image", label: "图片" },
];

const DOC_EXTS = new Set(["pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt", "md", "csv"]);
const IMG_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "heic"]);
const CODE_EXTS = new Set(["go", "ts", "tsx", "js", "jsx", "py", "rs", "java", "json", "yaml", "yml", "sql", "sh", "css", "html"]);

function formatBytes(bytes: number): string {
  if (bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let val = bytes;
  let u = 0;
  while (val >= 1024 && u < units.length - 1) {
    val /= 1024;
    u++;
  }
  return u === 0 ? `${val} B` : `${val.toFixed(1)} ${units[u]}`;
}

function formatDate(unixSec: number): string {
  if (!unixSec) return "";
  const d = new Date(unixSec * 1000);
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${d.getFullYear()}-${m}-${day} ${hh}:${mm}`;
}

function renderKindIcon(item: FileItem) {
  if (item.isDir) return <Folder size={18} />;
  if (IMG_EXTS.has(item.ext)) return <FileImage size={18} />;
  if (DOC_EXTS.has(item.ext)) return <FileText size={18} />;
  if (CODE_EXTS.has(item.ext)) return <FileCode size={18} />;
  return <FileIcon size={18} />;
}

function iconClass(item: FileItem): string {
  if (item.isDir) return "file-icon dir";
  if (IMG_EXTS.has(item.ext)) return "file-icon img";
  if (DOC_EXTS.has(item.ext)) return "file-icon doc";
  if (CODE_EXTS.has(item.ext)) return "file-icon code";
  return "file-icon";
}

export function FileSearchPanel({ query, onArchiveFile, onAddTodoFromFile, onFlash }: Props) {
  const [kind, setKind] = useState<FileKindFilter>("all");
  const [result, setResult] = useState<FileSearchResult | null>(null);
  const [loading, setLoading] = useState(true);
  const [rebuilding, setRebuilding] = useState(false);
  const [selectedIndex, setSelectedIndex] = useState(0);

  const [showManager, setShowManager] = useState(false);
  const [rootDraft, setRootDraft] = useState("");
  const [addingRoot, setAddingRoot] = useState(false);

  const rowRefs = useRef<Array<HTMLDivElement | null>>([]);

  const runSearch = useCallback(
    async (q: string, k: FileKindFilter) => {
      setLoading(true);
      try {
        const res = await FileSearchService.search({ query: q, kind: k, limit: 80 });
        setResult(res);
        setSelectedIndex(0);
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "文件搜索失败");
      } finally {
        setLoading(false);
      }
    },
    [onFlash],
  );

  useEffect(() => {
    void runSearch(query, kind);
  }, [query, kind, runSearch]);

  // Poll briefly if background indexing is still in progress.
  useEffect(() => {
    if (!result?.stats.indexing) return;
    const timer = window.setInterval(() => {
      void runSearch(query, kind);
    }, 1200);
    return () => window.clearInterval(timer);
  }, [result?.stats.indexing, query, kind, runSearch]);

  const items = result?.items ?? [];
  const stats: IndexStats | undefined = result?.stats;

  useEffect(() => {
    const el = rowRefs.current[selectedIndex];
    if (el) el.scrollIntoView({ block: "nearest" });
  }, [selectedIndex]);

  const handleOpen = useCallback(
    async (item: FileItem) => {
      try {
        await FileSearchService.openFile(item.path);
        onFlash("ok", `已打开「${item.name}」`);
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "打开失败");
      }
    },
    [onFlash],
  );

  const handleReveal = useCallback(
    async (item: FileItem) => {
      try {
        await FileSearchService.revealFile(item.path);
        onFlash("ok", `已在文件夹中定位「${item.name}」`);
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "定位目录失败");
      }
    },
    [onFlash],
  );

  const handleCopyPath = useCallback(
    async (item: FileItem) => {
      try {
        await navigator.clipboard.writeText(item.path);
        onFlash("ok", "已复制完整路径");
      } catch {
        onFlash("error", "复制路径失败，请检查剪贴板权限");
      }
    },
    [onFlash],
  );

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (showManager) return;
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((prev) => (items.length === 0 ? 0 : Math.min(prev + 1, items.length - 1)));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((prev) => Math.max(prev - 1, 0));
      } else if (e.key === "Enter" && items[selectedIndex]) {
        e.preventDefault();
        void handleOpen(items[selectedIndex]);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [items, selectedIndex, showManager, handleOpen]);

  const handleRebuild = async () => {
    setRebuilding(true);
    try {
      const nextStats = await FileSearchService.rebuildIndex();
      await runSearch(query, kind);
      onFlash("ok", `索引重建完成：共 ${nextStats.totalEntries} 项（耗时 ${nextStats.lastScanMs} ms）`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "重建索引失败");
    } finally {
      setRebuilding(false);
    }
  };

  const handleAddRoot = async () => {
    const trimmed = rootDraft.trim();
    if (!trimmed) return;
    setAddingRoot(true);
    try {
      const nextStats = await FileSearchService.addRoot(trimmed);
      setRootDraft("");
      await runSearch(query, kind);
      onFlash("ok", `已加入索引目录，当前共 ${nextStats.totalEntries} 项`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "添加目录失败");
    } finally {
      setAddingRoot(false);
    }
  };

  const handleRemoveRoot = async (rootId: string, name: string) => {
    try {
      await FileSearchService.removeRoot(rootId);
      await runSearch(query, kind);
      onFlash("ok", `已移除索引目录「${name}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "移除目录失败");
    }
  };

  return (
    <div className="files-panel">
      <div className="files-toolbar">
        <div className="chip-group" role="tablist" aria-label="文件类型筛选">
          {KIND_TABS.map((t) => (
            <button
              key={t.id}
              type="button"
              role="tab"
              aria-selected={kind === t.id}
              className={`filter-chip ${kind === t.id ? "active" : ""}`}
              onClick={() => setKind(t.id)}
            >
              {t.label}
            </button>
          ))}
        </div>

        <div className="files-stats">
          <span className="stats-text">
            {stats?.indexing
              ? "正在扫描目录…"
              : result
                ? `命中 ${result.totalMatched} / ${stats?.totalEntries ?? 0} 项 · ${result.elapsedMs.toFixed(1)} ms`
                : "准备就绪"}
          </span>
          <button
            type="button"
            className="text-btn"
            onClick={() => void handleRebuild()}
            disabled={rebuilding || stats?.indexing}
          >
            <RefreshCw size={13} />
            <span>{rebuilding ? "重建中" : "重建"}</span>
          </button>
          <button
            type="button"
            className={`text-btn ${showManager ? "active-link" : ""}`}
            onClick={() => setShowManager((v) => !v)}
          >
            <SlidersHorizontal size={13} />
            <span>索引目录</span>
          </button>
        </div>
      </div>

      {showManager && (
        <div className="roots-drawer">
          <form
            className="shortcut-form"
            onSubmit={(e) => {
              e.preventDefault();
              void handleAddRoot();
            }}
          >
            <input
              type="text"
              className="field-input"
              value={rootDraft}
              onChange={(e) => setRootDraft(e.target.value)}
              placeholder="输入要索引的文件夹路径，例如 ~/Documents 或 /Users/..."
              aria-label="新增索引目录路径"
            />
            <button type="submit" className="primary-btn" disabled={addingRoot}>
              <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                <FolderPlus size={14} />
                {addingRoot ? "扫描中…" : "添加目录"}
              </span>
            </button>
          </form>

          <div className="roots-list">
            {(stats?.roots ?? []).length === 0 ? (
              <div className="roots-empty">暂未配置索引目录，请在上方添加文件夹。</div>
            ) : (
              (stats?.roots ?? []).map((r) => (
                <div key={r.id} className="root-row">
                  <HardDrive size={14} className="search-icon" />
                  <div className="root-info">
                    <span className="root-name">{r.name}</span>
                    <span className="root-path">{r.path}</span>
                  </div>
                  <button
                    type="button"
                    className="icon-btn danger-btn"
                    onClick={() => void handleRemoveRoot(r.id, r.name)}
                    title={`移除目录 ${r.name}`}
                    aria-label={`移除目录 ${r.name}`}
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
              ))
            )}
          </div>

          {stats?.excludes && stats.excludes.length > 0 && (
            <div className="excludes-note">
              已自动排除噪音目录：{stats.excludes.slice(0, 8).join("、")}
              {stats.excludes.length > 8 ? ` 等 ${stats.excludes.length} 项` : ""}
            </div>
          )}
        </div>
      )}

      {items.length === 0 && !loading ? (
        <div className="empty-state">
          <Search size={28} />
          <p className="empty-state-title">没有找到匹配的文件</p>
          <p className="empty-state-sub">
            支持多词空格与检索、中文拼音/首字母、扩展名（如 ext:pdf）及 dir: 仅看文件夹
          </p>
        </div>
      ) : (
        <div className="file-list" role="listbox" aria-label="文件搜索结果">
          {items.map((item, idx) => {
            const selected = idx === selectedIndex;
            return (
              <div
                key={item.path}
                ref={(el) => {
                  rowRefs.current[idx] = el;
                }}
                role="option"
                aria-selected={selected}
                className={`file-row ${selected ? "selected" : ""}`}
                onMouseEnter={() => setSelectedIndex(idx)}
                onClick={() => setSelectedIndex(idx)}
                onDoubleClick={() => void handleOpen(item)}
              >
                <div className={iconClass(item)}>{renderKindIcon(item)}</div>

                <div className="app-info">
                  <div className="app-name-line">
                    <span className="app-name">{item.name}</span>
                    {!item.isDir && item.ext && (
                      <span className="pinyin-tag">{item.ext}</span>
                    )}
                  </div>
                  <div className="file-meta-line">
                    <span className="file-dir">{item.dir}</span>
                    {!item.isDir && (
                      <span className="file-size">{formatBytes(item.size)}</span>
                    )}
                    <span className="file-date">{formatDate(item.modTime)}</span>
                  </div>
                </div>

                <div className="file-actions">
                  {onAddTodoFromFile && (
                    <button
                      type="button"
                      className="mini-action-btn"
                      title="一键加入待办"
                      aria-label={`加入待办 ${item.name}`}
                      onClick={(e) => {
                        e.stopPropagation();
                        onAddTodoFromFile(item);
                      }}
                    >
                      <ListTodo size={14} />
                    </button>
                  )}
                  {!item.isDir && onArchiveFile && (
                    <button
                      type="button"
                      className="mini-action-btn"
                      title="快速归档到部门项目"
                      aria-label={`归档 ${item.name}`}
                      onClick={(e) => {
                        e.stopPropagation();
                        onArchiveFile(item.path);
                      }}
                    >
                      <Archive size={14} />
                    </button>
                  )}
                  <button
                    type="button"
                    className="mini-action-btn"
                    title="在文件夹中显示"
                    aria-label={`定位 ${item.name}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleReveal(item);
                    }}
                  >
                    <FolderOpen size={14} />
                  </button>
                  <button
                    type="button"
                    className="mini-action-btn"
                    title="复制路径"
                    aria-label={`复制 ${item.name} 路径`}
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleCopyPath(item);
                    }}
                  >
                    <Copy size={14} />
                  </button>
                  <button
                    type="button"
                    className={`launch-pill action-open-btn ${selected ? "selected-pill" : ""}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleOpen(item);
                    }}
                  >
                    打开
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
