import { useEffect, useRef } from "react";
import {
  FloatingWindowOptions,
  PluginHTTPRequest,
  PluginService,
  QuickAddTodoRequest,
  WindowService,
} from "../lib/rpc";

interface Props {
  pluginId: string;
  srcUrl: string;
  title: string;
  messageTargetId: string;
  enterPayload?: { code: string; type: string; payload: string };
  subInputText?: string;
  theme?: string;
  onSubInputChange?: (placeholder: string | null) => void;
  onFloatingChanged?: () => void;
  onTodoAdded?: () => void;
}

export function PluginFrame({
  pluginId,
  srcUrl,
  title,
  messageTargetId,
  enterPayload,
  subInputText,
  theme,
  onSubInputChange,
  onFloatingChanged,
  onTodoAdded,
}: Props) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const lastSeqRef = useRef<number>(0);

  const postToIframe = (type: string, payload: unknown, id?: string, error?: string) => {
    const win = iframeRef.current?.contentWindow;
    if (!win) return;
    win.postMessage(
      { __myboxHostEvent: true, type, id, result: payload, payload, error },
      "*",
    );
  };

  // Push theme changes into the sandboxed plugin page.
  useEffect(() => {
    const activeTheme = theme || document.documentElement.dataset.theme || "light";
    postToIframe("theme-change", { theme: activeTheme });
  }, [theme]);

  // Forward sub-input text changes into plugin.
  useEffect(() => {
    if (subInputText === undefined) return;
    postToIframe("sub-input-change", { text: subInputText });
  }, [subInputText]);

  // Handle all window.utools SDK bridge invocations via postMessage.
  useEffect(() => {
    const onMessage = async (ev: MessageEvent) => {
      if (!iframeRef.current || ev.source !== iframeRef.current.contentWindow) return;
      const msg = ev.data;
      if (!msg || !msg.__myboxPluginSDK) return;

      const { id, action, payload } = msg as {
        id?: string;
        action: string;
        payload?: Record<string, unknown>;
      };

      if (action === "ready") {
        const activeTheme = document.documentElement.dataset.theme || "light";
        postToIframe("theme-change", { theme: activeTheme });
        if (enterPayload) {
          postToIframe("plugin-enter", enterPayload);
        }
        return;
      }

      const replyOK = (res: unknown) => {
        if (id) postToIframe("response", res, id);
      };
      const replyErr = (err: unknown) => {
        if (id) {
          postToIframe(
            "response",
            undefined,
            id,
            err instanceof Error ? err.message : String(err),
          );
        }
      };

      try {
        switch (action) {
          case "setSubInput":
            onSubInputChange?.(String(payload?.placeholder ?? ""));
            replyOK(true);
            break;
          case "removeSubInput":
            onSubInputChange?.(null);
            replyOK(true);
            break;
          case "hideMainWindow":
            await WindowService.hide();
            replyOK(true);
            break;
          case "showMainWindow":
            replyOK(true);
            break;
          case "copyText":
            await navigator.clipboard.writeText(String(payload?.text ?? ""));
            replyOK(true);
            break;
          case "shellOpenExternal":
            await PluginService.openExternalURL(String(payload?.url ?? ""));
            replyOK(true);
            break;
          case "storageGet": {
            const v = await PluginService.storageGet(pluginId, String(payload?.key ?? ""));
            replyOK(v);
            break;
          }
          case "storageSet":
            await PluginService.storageSet(
              pluginId,
              String(payload?.key ?? ""),
              String(payload?.value ?? ""),
            );
            replyOK(true);
            break;
          case "storageRemove":
            await PluginService.storageRemove(pluginId, String(payload?.key ?? ""));
            replyOK(true);
            break;
          case "httpRequest": {
            const res = await PluginService.httpRequest(
              pluginId,
              payload as unknown as PluginHTTPRequest,
            );
            replyOK(res);
            break;
          }
          case "addTodo": {
            const created = await PluginService.addTodo(
              pluginId,
              payload as unknown as QuickAddTodoRequest,
            );
            onTodoAdded?.();
            replyOK(created);
            break;
          }
          case "createFloatingWindow": {
            const st = await PluginService.createFloatingWindow(
              pluginId,
              payload as unknown as FloatingWindowOptions,
            );
            onFloatingChanged?.();
            replyOK(st);
            break;
          }
          case "resizeFloatingWindow": {
            const st = await PluginService.resizeFloatingWindow(
              String(payload?.id ?? ""),
              Number(payload?.width ?? 340),
              Number(payload?.height ?? 180),
            );
            onFloatingChanged?.();
            replyOK(st);
            break;
          }
          case "closeFloatingWindow":
            await PluginService.closeFloatingWindow(String(payload?.id ?? ""));
            onFloatingChanged?.();
            replyOK(true);
            break;
          case "postToWindow": {
            const m = await PluginService.postWindowMessage(
              String(payload?.targetId ?? ""),
              String(payload?.event ?? ""),
              payload?.payload,
            );
            replyOK(m);
            break;
          }
          default:
            replyErr(new Error(`未知插件 SDK 方法：${action}`));
        }
      } catch (err) {
        replyErr(err);
      }
    };

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [pluginId, enterPayload, onSubInputChange, onFloatingChanged, onTodoAdded]);

  // Poll cross-window messages addressed to this plugin frame.
  useEffect(() => {
    let active = true;
    const tick = async () => {
      try {
        const msgs = await PluginService.pollWindowMessages(messageTargetId, lastSeqRef.current);
        if (!active || !msgs || msgs.length === 0) return;
        for (const m of msgs) {
          if (m.seq > lastSeqRef.current) lastSeqRef.current = m.seq;
          postToIframe("window-message", { event: m.event, payload: m.payload });
        }
      } catch {
        // Ignore transient poll errors while closing.
      }
    };
    const timer = window.setInterval(() => void tick(), 450);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [messageTargetId]);

  return (
    <iframe
      ref={iframeRef}
      src={srcUrl}
      title={title}
      className="plugin-iframe"
      sandbox="allow-scripts allow-forms allow-same-origin allow-popups"
    />
  );
}
