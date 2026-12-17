import { useCallback, useEffect, useState } from "react";
import {
  FolderPlus,
  Play,
  Puzzle,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import { PluginInfo, PluginService } from "../lib/rpc";

interface Props {
  query: string;
  onRunPlugin: (plugin: PluginInfo, featureCode?: string) => void;
  onPluginsChanged?: () => void;
  onFlash: (kind: "ok" | "error", text: string) => void;
}

const PERM_LABELS: Record<string, string> = {
  storage: "独立存储",
  floatingWindow: "悬浮窗口",
  todo: "写入待办",
  clipboard: "剪贴板",
};

function formatPerm(p: string): string {
  if (PERM_LABELS[p]) return PERM_LABELS[p];
  if (p.startsWith("http:")) return `网络 ${p.slice(5)}`;
  return p;
}

export function PluginsPanel({ query, onRunPlugin, onPluginsChanged, onFlash }: Props) {
  const [plugins, setPlugins] = useState<PluginInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [showInstall, setShowInstall] = useState(false);
  const [dirDraft, setDirDraft] = useState("");
  const [installing, setInstalling] = useState(false);
  const [reloading, setReloading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await PluginService.list();
      setPlugins(list ?? []);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "加载插件列表失败");
    } finally {
      setLoading(false);
    }
  }, [onFlash]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleReload = async () => {
    setReloading(true);
    try {
      const list = await PluginService.reload();
      setPlugins(list ?? []);
      onFlash("ok", `已重新加载 ${list.length} 个插件`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "重载失败");
    } finally {
      setReloading(false);
    }
  };

  const handleInstall = async () => {
    if (!dirDraft.trim()) return;
    setInstalling(true);
    try {
      const installed = await PluginService.installFromDir(dirDraft.trim());
      setDirDraft("");
      setShowInstall(false);
      await load();
      onFlash("ok", `已安装插件「${installed.manifest.name}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "安装插件失败");
    } finally {
      setInstalling(false);
    }
  };

  const handleToggle = async (p: PluginInfo) => {
    try {
      await PluginService.setEnabled(p.manifest.id, !p.enabled);
      await load();
      onPluginsChanged?.();
      onFlash("ok", p.enabled ? `已停用「${p.manifest.name}」` : `已启用「${p.manifest.name}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "切换插件状态失败");
    }
  };

  const handleUninstall = async (p: PluginInfo) => {
    try {
      await PluginService.uninstall(p.manifest.id);
      await load();
      onPluginsChanged?.();
      onFlash("ok", `已卸载插件「${p.manifest.name}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "卸载失败");
    }
  };

  const q = query.trim().toLowerCase();
  const visible = plugins.filter((p) => {
    if (!q) return true;
    const text = [
      p.manifest.name,
      p.manifest.id,
      p.manifest.description,
      ...p.manifest.features.flatMap((f) => [f.explain, ...f.cmds]),
    ]
      .join(" ")
      .toLowerCase();
    return text.includes(q);
  });

  return (
    <div className="plugins-panel">
      <div className="files-toolbar">
        <div className="mode-meta">
          <span>已加载 {plugins.length} 个 JS 插件（兼容类 uTools 清单与 SDK）</span>
        </div>

        <div className="files-stats">
          <button
            type="button"
            className="text-btn"
            disabled={reloading}
            onClick={() => void handleReload()}
          >
            <RefreshCw size={13} />
            <span>{reloading ? "重载中" : "重载"}</span>
          </button>
          <button
            type="button"
            className={`text-btn ${showInstall ? "active-link" : ""}`}
            onClick={() => setShowInstall((v) => !v)}
          >
            <FolderPlus size={13} />
            <span>安装本地插件</span>
          </button>
        </div>
      </div>

      {showInstall && (
        <div className="roots-drawer">
          <div className="vault-subhead">
            从本地目录安装 JS 插件（目录内需包含 plugin.json 与入口 HTML）
          </div>
          <form
            className="shortcut-form"
            onSubmit={(e) => {
              e.preventDefault();
              void handleInstall();
            }}
          >
            <input
              type="text"
              className="field-input"
              value={dirDraft}
              onChange={(e) => setDirDraft(e.target.value)}
              placeholder="输入插件目录路径，例如 ~/my-plugins/hello-plugin"
              aria-label="本地插件目录路径"
            />
            <button type="submit" className="primary-btn" disabled={installing}>
              {installing ? "安装中…" : "安装插件"}
            </button>
          </form>
        </div>
      )}

      {visible.length === 0 && !loading ? (
        <div className="empty-state">
          <Puzzle size={28} />
          <p className="empty-state-title">没有匹配的插件</p>
          <p className="empty-state-sub">可点击右上角「安装本地插件」导入外部 JS 插件目录</p>
        </div>
      ) : (
        <div className="plugin-list">
          {visible.map((p) => (
            <article key={p.manifest.id} className={`plugin-card ${!p.enabled ? "disabled" : ""}`}>
              <div className="plugin-card-head">
                <div className="plugin-title-wrap">
                  <span className="plugin-name">{p.manifest.name}</span>
                  <span className="pinyin-tag">v{p.manifest.version}</span>
                  <span className="usage-badge">{p.isBuiltin ? "内置" : "外部"}</span>
                </div>

                <div className="plugin-actions">
                  <button
                    type="button"
                    className="primary-btn scanner-scan-btn"
                    disabled={!p.enabled}
                    onClick={() => onRunPlugin(p, p.manifest.features[0]?.code)}
                  >
                    <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                      <Play size={12} /> 运行
                    </span>
                  </button>
                  <button
                    type="button"
                    className="preset-chip"
                    onClick={() => void handleToggle(p)}
                  >
                    {p.enabled ? "停用" : "启用"}
                  </button>
                  {!p.isBuiltin && (
                    <button
                      type="button"
                      className="mini-action-btn danger-btn"
                      title="卸载外部插件"
                      aria-label={`卸载 ${p.manifest.name}`}
                      onClick={() => void handleUninstall(p)}
                    >
                      <Trash2 size={14} />
                    </button>
                  )}
                </div>
              </div>

              <div className="plugin-desc">{p.manifest.description}</div>

              <div className="plugin-meta-row">
                <div className="plugin-cmds">
                  <span className="meta-label">触发词：</span>
                  {p.manifest.features
                    .flatMap((f) => f.cmds)
                    .slice(0, 6)
                    .map((cmd) => (
                      <span key={cmd} className="pinyin-tag">
                        {cmd}
                      </span>
                    ))}
                </div>
                {p.manifest.permissions && p.manifest.permissions.length > 0 && (
                  <div className="plugin-perms">
                    <ShieldCheck size={12} />
                    <span>{p.manifest.permissions.map(formatPerm).join(" · ")}</span>
                  </div>
                )}
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
