import { useCallback, useEffect, useState } from "react";
import { Pin, X } from "lucide-react";
import {
  FloatingWindowState,
  PluginService,
  SettingsService,
} from "../lib/rpc";
import { PluginFrame } from "./PluginFrame";

// FloatingRoute renders the trusted shell for a native MyGo floating window (/floating/:id).
// The drag bar uses --app-region: drag on the trusted top-level document while plugin code
// stays safely sandboxed inside the child iframe.
export function FloatingRoute({ windowId }: { windowId: string }) {
  const [winState, setWinState] = useState<FloatingWindowState | null>(null);
  const [error, setError] = useState<string>("");
  const [theme, setTheme] = useState<string>("light");

  const load = useCallback(async () => {
    try {
      const [st, settings] = await Promise.all([
        PluginService.getFloatingWindow(windowId),
        SettingsService.get(),
      ]);
      setWinState(st);
      const pref = settings.config.theme;
      const resolved =
        pref === "system"
          ? window.matchMedia("(prefers-color-scheme: dark)").matches
            ? "dark"
            : "light"
          : pref;
      document.documentElement.dataset.theme = resolved;
      setTheme(resolved);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载悬浮窗失败");
    }
  }, [windowId]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleClose = async () => {
    await PluginService.closeFloatingWindow(windowId).catch(() => {});
    window.close();
  };

  if (error) {
    return (
      <div className="floating-native-shell">
        <div className="floating-drag-bar">
          <span className="floating-title">悬浮窗</span>
          <button type="button" className="floating-close-btn" onClick={() => void handleClose()}>
            <X size={13} />
          </button>
        </div>
        <div className="empty-state" style={{ padding: 20 }}>
          {error}
        </div>
      </div>
    );
  }

  if (!winState) {
    return <div className="floating-native-shell" />;
  }

  return (
    <div className="floating-native-shell">
      <div className="floating-drag-bar">
        <span className="floating-title">
          <Pin size={11} /> {winState.title}
        </span>
        <button
          type="button"
          className="floating-close-btn"
          aria-label="关闭悬浮窗"
          onClick={() => void handleClose()}
        >
          <X size={13} />
        </button>
      </div>
      <div className="floating-iframe-wrap">
        <PluginFrame
          pluginId={winState.pluginId}
          srcUrl={winState.entryUrl}
          title={winState.title}
          messageTargetId={winState.id}
          theme={theme}
          onFloatingChanged={() => void load()}
        />
      </div>
    </div>
  );
}

// FloatingOverlayCard renders an interactive floating PiP card inside browser preview mode
// (--web-dev) so floating windows are verifiable without needing OS windows.
export function FloatingOverlayCard({
  winState,
  theme,
  onClose,
  onRefresh,
}: {
  winState: FloatingWindowState;
  theme: string;
  onClose: (id: string) => void;
  onRefresh: () => void;
}) {
  const [pos, setPos] = useState({ x: 20, y: 20 });

  const startDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest("button")) return;
    const startX = e.clientX;
    const startY = e.clientY;
    const origX = pos.x;
    const origY = pos.y;

    const onMove = (me: PointerEvent) => {
      setPos({
        x: Math.max(8, origX - (me.clientX - startX)),
        y: Math.max(8, origY - (me.clientY - startY)),
      });
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  return (
    <aside
      className="floating-pip-card"
      aria-label={`悬浮窗：${winState.title}`}
      style={{
        width: Math.min(winState.width, window.innerWidth - 24),
        height: Math.min(winState.height, window.innerHeight - 24),
        right: pos.x,
        bottom: pos.y,
      }}
    >
      <div className="floating-drag-bar pip-draggable" onPointerDown={startDrag}>
        <span className="floating-title">
          <Pin size={11} /> {winState.title}
        </span>
        <button
          type="button"
          className="floating-close-btn"
          aria-label={`关闭悬浮窗 ${winState.title}`}
          onClick={() => onClose(winState.id)}
        >
          <X size={13} />
        </button>
      </div>
      <div className="floating-iframe-wrap">
        <PluginFrame
          pluginId={winState.pluginId}
          srcUrl={winState.entryUrl}
          title={winState.title}
          messageTargetId={winState.id}
          theme={theme}
          onFloatingChanged={onRefresh}
        />
      </div>
    </aside>
  );
}
