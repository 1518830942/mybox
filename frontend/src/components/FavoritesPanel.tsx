import { ChangeEvent, useCallback, useEffect, useRef, useState } from "react";
import {
  Bookmark,
  CheckCircle2,
  Clock,
  ExternalLink,
  FileUp,
  Globe,
  Link2,
  ListTodo,
  RotateCcw,
  ScanSearch,
  Sparkles,
  Trash2,
} from "lucide-react";
import {
  FavoriteItem,
  FavoritesListResult,
  FavoritesService,
  isMyGoDesktop,
} from "../lib/rpc";

interface Props {
  query: string;
  onUnreadCountChange?: (count: number) => void;
  onTodoAdded?: () => void;
  onFlash: (kind: "ok" | "error", text: string) => void;
}

type StatusTab = "unread" | "stale" | "read" | "all";

const PLATFORMS = [
  { id: "all", label: "全部平台" },
  { id: "douyin", label: "抖音" },
  { id: "zhihu", label: "知乎" },
  { id: "xiaohongshu", label: "小红书" },
  { id: "other", label: "其他" },
];

const SCAN_PLATFORMS = [
  { id: "douyin", name: "抖音收藏", hint: "扫码登录抖音并切换到「收藏」页后点击扫描" },
  { id: "zhihu", name: "知乎收藏", hint: "登录知乎打开我的收藏夹列表后点击扫描" },
  { id: "xiaohongshu", name: "小红书收藏", hint: "登录小红书进入个人主页「收藏」后点击扫描" },
];

function platformLabel(p: string): string {
  switch (p) {
    case "douyin":
      return "抖音";
    case "zhihu":
      return "知乎";
    case "xiaohongshu":
      return "小红书";
    default:
      return "网页";
  }
}

export function FavoritesPanel({
  query,
  onUnreadCountChange,
  onTodoAdded,
  onFlash,
}: Props) {
  const [status, setStatus] = useState<StatusTab>("unread");
  const [platform, setPlatform] = useState<string>("all");
  const [data, setData] = useState<FavoritesListResult>({
    items: [],
    unreadCount: 0,
    staleCount: 0,
    readCount: 0,
  });
  const [loading, setLoading] = useState(true);

  const [showScanner, setShowScanner] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [rawLinks, setRawLinks] = useState("");
  const [onlyCNBookmarks, setOnlyCNBookmarks] = useState(true);
  const [importing, setImporting] = useState(false);
  const [scanningPlat, setScanningPlat] = useState<string | null>(null);

  const bmInputRef = useRef<HTMLInputElement>(null);
  const desktop = isMyGoDesktop();

  const loadList = useCallback(
    async (st: StatusTab, plat: string, q: string) => {
      setLoading(true);
      try {
        const res = await FavoritesService.list({ status: st, platform: plat, query: q });
        setData(res);
        onUnreadCountChange?.(res.unreadCount);
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "加载收藏列表失败");
      } finally {
        setLoading(false);
      }
    },
    [onUnreadCountChange, onFlash],
  );

  useEffect(() => {
    void loadList(status, platform, query);
  }, [status, platform, query, loadList]);

  const handleOpenScanner = async (platId: string, name: string) => {
    try {
      await FavoritesService.openScanner(platId);
      onFlash("ok", `已打开「${name}」官方登录扫描窗，加载收藏列表后回来点「扫描当前页」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "打开扫描窗失败");
    }
  };

  const handleScanWindow = async (platId: string, name: string) => {
    setScanningPlat(platId);
    try {
      const res = await FavoritesService.scanActiveWindow(platId);
      await loadList(status, platform, query);
      onFlash("ok", `「${name}」扫描完成：新增 ${res.added} 条，跳过重复 ${res.skipped} 条`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "扫描当前页失败");
    } finally {
      setScanningPlat(null);
    }
  };

  const handleImportLinks = async () => {
    if (!rawLinks.trim()) return;
    setImporting(true);
    try {
      const res = await FavoritesService.importTextOrLinks(rawLinks);
      setRawLinks("");
      setShowImport(false);
      await loadList(status, platform, query);
      onFlash("ok", `导入完成：新增 ${res.added} 条收藏，跳过重复 ${res.skipped} 条`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "导入链接失败");
    } finally {
      setImporting(false);
    }
  };

  const handleBookmarkFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setImporting(true);
    try {
      const text = await file.text();
      const res = await FavoritesService.importBookmarkHTML(text, onlyCNBookmarks);
      setShowImport(false);
      await loadList(status, platform, query);
      onFlash("ok", `书签导入完成：新增 ${res.added} 条，跳过重复 ${res.skipped} 条`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "书签导入失败");
    } finally {
      setImporting(false);
      e.target.value = "";
    }
  };

  const handleOpenURL = async (item: FavoriteItem) => {
    try {
      await FavoritesService.openURL(item.url);
    } catch {
      window.open(item.url, "_blank", "noopener,noreferrer");
    }
  };

  const handleMarkStatus = async (item: FavoriteItem, next: "unread" | "read") => {
    try {
      await FavoritesService.markStatus(item.id, next);
      await loadList(status, platform, query);
      onFlash("ok", next === "read" ? `已标记「${item.title}」为已看` : "已恢复为未看");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "更新状态失败");
    }
  };

  const handleSendToTodo = async (item: FavoriteItem) => {
    try {
      await FavoritesService.sendToTodo(item.id);
      onTodoAdded?.();
      onFlash("ok", `已将「${item.title}」转入待办`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "转入待办失败");
    }
  };

  const handleDelete = async (item: FavoriteItem) => {
    try {
      await FavoritesService.delete(item.id);
      await loadList(status, platform, query);
      onFlash("ok", "已移除该收藏条目");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "删除失败");
    }
  };

  const spotlight = data.spotlight;

  return (
    <div className="fav-panel">
      <div className="files-toolbar">
        <div className="chip-group" role="tablist" aria-label="收藏阅读状态">
          <button
            type="button"
            role="tab"
            aria-selected={status === "unread"}
            className={`filter-chip ${status === "unread" ? "active" : ""}`}
            onClick={() => setStatus("unread")}
          >
            未看 ({data.unreadCount})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={status === "stale"}
            className={`filter-chip ${status === "stale" ? "active" : ""}`}
            onClick={() => setStatus("stale")}
          >
            吃灰 ({data.staleCount})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={status === "read"}
            className={`filter-chip ${status === "read" ? "active" : ""}`}
            onClick={() => setStatus("read")}
          >
            已看 ({data.readCount})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={status === "all"}
            className={`filter-chip ${status === "all" ? "active" : ""}`}
            onClick={() => setStatus("all")}
          >
            全部
          </button>
        </div>

        <div className="files-stats">
          <button
            type="button"
            className={`text-btn ${showScanner ? "active-link" : ""}`}
            onClick={() => {
              setShowScanner((v) => !v);
              setShowImport(false);
            }}
          >
            <ScanSearch size={13} />
            <span>网页扫描</span>
          </button>
          <button
            type="button"
            className={`text-btn ${showImport ? "active-link" : ""}`}
            onClick={() => {
              setShowImport((v) => !v);
              setShowScanner(false);
            }}
          >
            <Link2 size={13} />
            <span>导入链接/书签</span>
          </button>
        </div>
      </div>

      <div className="fav-plat-bar">
        {PLATFORMS.map((p) => (
          <button
            key={p.id}
            type="button"
            className={`preset-chip ${platform === p.id ? "plat-selected" : ""}`}
            onClick={() => setPlatform(p.id)}
          >
            {p.label}
          </button>
        ))}
      </div>

      {showScanner && (
        <div className="roots-drawer">
          <div className="vault-subhead">
            合规官方网页扫描（正常扫码/浏览器登录，不破解签名、不存密码）
          </div>
          {!desktop && (
            <div className="excludes-note">
              提示：独立网页扫描窗需在原生桌面版 MyBox 中打开；当前浏览器预览模式可直接使用「导入链接/书签」。
            </div>
          )}
          <div className="scanner-grid">
            {SCAN_PLATFORMS.map((sp) => (
              <div key={sp.id} className="scanner-card">
                <div className="scanner-title">{sp.name}</div>
                <div className="scanner-hint">{sp.hint}</div>
                <div className="scanner-btns">
                  <button
                    type="button"
                    className="preset-chip"
                    onClick={() => void handleOpenScanner(sp.id, sp.name)}
                  >
                    <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                      <Globe size={12} /> 打开扫描窗
                    </span>
                  </button>
                  <button
                    type="button"
                    className="primary-btn scanner-scan-btn"
                    disabled={scanningPlat === sp.id}
                    onClick={() => void handleScanWindow(sp.id, sp.name)}
                  >
                    {scanningPlat === sp.id ? "提取中…" : "扫描当前页"}
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {showImport && (
        <div className="roots-drawer">
          <div className="vault-subhead">
            粘贴抖音 / 知乎 / 小红书分享文案或链接（每行一条，自动识别平台并去重）
          </div>
          <textarea
            className="fav-textarea"
            rows={3}
            value={rawLinks}
            onChange={(e) => setRawLinks(e.target.value)}
            placeholder={`示例：\n周末必学效率技巧 https://v.douyin.com/xxx/\nhttps://www.zhihu.com/question/123456\nhttps://www.xiaohongshu.com/explore/abc123`}
            aria-label="粘贴分享链接"
          />
          <div className="fav-import-actions">
            <button
              type="button"
              className="primary-btn"
              disabled={importing || !rawLinks.trim()}
              onClick={() => void handleImportLinks()}
            >
              {importing ? "导入中…" : "导入粘贴链接"}
            </button>

            <input
              ref={bmInputRef}
              type="file"
              accept=".html,.htm"
              style={{ display: "none" }}
              onChange={(e) => void handleBookmarkFile(e)}
            />
            <button
              type="button"
              className="preset-chip"
              disabled={importing}
              onClick={() => bmInputRef.current?.click()}
            >
              <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                <FileUp size={13} /> 导入浏览器书签 HTML
              </span>
            </button>

            <label className="fav-checkbox">
              <input
                type="checkbox"
                checked={onlyCNBookmarks}
                onChange={(e) => setOnlyCNBookmarks(e.target.checked)}
              />
              <span>书签仅导入抖音/知乎/小红书</span>
            </label>
          </div>
        </div>
      )}

      {spotlight && status !== "read" && !query && (
        <div className="spotlight-card">
          <div className="spotlight-head">
            <span className="spotlight-badge">
              <Sparkles size={13} />
              {spotlight.isStale
                ? `吃灰提醒 · 已放了 ${spotlight.staleDays} 天还没看`
                : "顺手清一条想看收藏"}
            </span>
            <span className={`plat-pill plat-${spotlight.platform}`}>
              {platformLabel(spotlight.platform)}
            </span>
          </div>
          <div className="spotlight-title">{spotlight.title}</div>
          <div className="spotlight-actions">
            <button
              type="button"
              className="primary-btn spotlight-open-btn"
              onClick={() => void handleOpenURL(spotlight)}
            >
              马上打开看
            </button>
            <button
              type="button"
              className="preset-chip"
              onClick={() => void handleSendToTodo(spotlight)}
            >
              转成待办
            </button>
            <button
              type="button"
              className="preset-chip"
              onClick={() => void handleMarkStatus(spotlight, "read")}
            >
              标为已看
            </button>
          </div>
        </div>
      )}

      {data.items.length === 0 && !loading ? (
        <div className="empty-state">
          <Bookmark size={28} />
          <p className="empty-state-title">
            {status === "stale"
              ? "太棒了，暂时没有超过 7 天未看的吃灰收藏"
              : "这里还没有收藏条目"}
          </p>
          <p className="empty-state-sub">
            点击上方「网页扫描」登录同步抖音/知乎/小红书收藏，或点击「导入链接/书签」批量导入想看内容
          </p>
          <button
            type="button"
            className="primary-btn"
            style={{ marginTop: 14 }}
            onClick={() => setShowImport(true)}
          >
            导入第一条想看收藏
          </button>
        </div>
      ) : (
        <div className="fav-list">
          {data.items.map((item) => (
            <article key={item.id} className={`fav-card ${item.status === "read" ? "read" : ""}`}>
              <div className="fav-card-main">
                <div className="fav-title-line">
                  <span className={`plat-pill plat-${item.platform}`}>
                    {platformLabel(item.platform)}
                  </span>
                  <span className="fav-title">{item.title}</span>
                  {item.isStale && (
                    <span className="stale-pill">
                      <Clock size={11} /> 吃灰 {item.staleDays} 天
                    </span>
                  )}
                </div>
                <div className="fav-sub-line">
                  {item.author && <span className="fav-author">{item.author}</span>}
                  <span className="fav-url">{item.url}</span>
                </div>
              </div>

              <div className="fav-card-actions">
                <button
                  type="button"
                  className="mini-action-btn"
                  title="打开原页面"
                  aria-label={`打开 ${item.title}`}
                  onClick={() => void handleOpenURL(item)}
                >
                  <ExternalLink size={14} />
                </button>
                <button
                  type="button"
                  className="mini-action-btn"
                  title="一键转入待办"
                  aria-label={`转待办 ${item.title}`}
                  onClick={() => void handleSendToTodo(item)}
                >
                  <ListTodo size={14} />
                </button>
                {item.status === "unread" ? (
                  <button
                    type="button"
                    className="preset-chip"
                    onClick={() => void handleMarkStatus(item, "read")}
                  >
                    <span style={{ display: "inline-flex", alignItems: "center", gap: 3 }}>
                      <CheckCircle2 size={12} /> 已看
                    </span>
                  </button>
                ) : (
                  <button
                    type="button"
                    className="preset-chip"
                    onClick={() => void handleMarkStatus(item, "unread")}
                  >
                    <span style={{ display: "inline-flex", alignItems: "center", gap: 3 }}>
                      <RotateCcw size={12} /> 重看
                    </span>
                  </button>
                )}
                <button
                  type="button"
                  className="mini-action-btn danger-btn"
                  title="删除收藏"
                  aria-label={`删除 ${item.title}`}
                  onClick={() => void handleDelete(item)}
                >
                  <Trash2 size={14} />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
