export interface AppConfig {
  shortcut: string;
  theme: "system" | "light" | "dark";
  hideOnBlur: boolean;
  openAtLogin: boolean;
}

export interface ShortcutStatus {
  shortcut: string;
  registered: boolean;
  error?: string;
}

export interface SettingsView {
  config: AppConfig;
  shortcutStatus: ShortcutStatus;
  platform: string;
  version: string;
  dataDir: string;
  mediaBaseUrl: string;
}

export interface AppItem {
  name: string;
  id: string;
  path: string;
  pinyinFull: string;
  pinyinAbbr: string;
  iconUrl?: string;
  launchCount: number;
  lastUsedAt: number;
  score: number;
}

export interface IndexRoot {
  id: string;
  name: string;
  path: string;
}

export interface FileItem {
  path: string;
  name: string;
  dir: string;
  ext: string;
  isDir: boolean;
  size: number;
  modTime: number;
  rootId: string;
  score: number;
}

export interface IndexStats {
  totalEntries: number;
  totalFiles: number;
  totalDirs: number;
  indexing: boolean;
  lastIndexedAt: number;
  lastScanMs: number;
  roots: IndexRoot[];
  excludes: string[];
}

export type FileKindFilter = "all" | "file" | "dir" | "doc" | "image";

export interface FileSearchQuery {
  query: string;
  kind: FileKindFilter;
  limit?: number;
}

export interface FileSearchResult {
  items: FileItem[];
  totalMatched: number;
  elapsedMs: number;
  stats: IndexStats;
}

export interface VaultProject {
  id: string;
  department: string;
  project: string;
  dirPath: string;
  docCount: number;
  versionCount: number;
  createdAt: number;
}

export interface VaultVersion {
  id: string;
  docId: string;
  versionLabel: string;
  fileName: string;
  filePath: string;
  note: string;
  fileSize: number;
  createdAt: number;
  isActive: boolean;
  exists: boolean;
}

export interface VaultDoc {
  id: string;
  projectId: string;
  department: string;
  project: string;
  dirPath: string;
  docName: string;
  ext: string;
  activeVersionId: string;
  updatedAt: number;
  versions: VaultVersion[];
}

export interface FileInRequest {
  sourcePath: string;
  projectId: string;
  docName: string;
  versionLabel: string;
  mode: "copy" | "move";
  note: string;
}

export interface VersionSuggestion {
  docName: string;
  ext: string;
  suggestedMajor: string;
  suggestedMinor: string;
  existingVersions?: string[];
}

export interface SyncReport {
  projectId: string;
  added: number;
  missing: number;
  totalActive: number;
}

export interface TodoAttachment {
  id: string;
  todoId: string;
  kind: "image" | "file" | "url";
  label: string;
  target: string;
  previewUrl?: string;
  managed: boolean;
  exists: boolean;
  createdAt: number;
}

export interface TodoItem {
  id: string;
  title: string;
  note: string;
  status: "todo" | "done";
  sourceType: string;
  sourceRef: string;
  createdAt: number;
  completedAt: number;
  attachments: TodoAttachment[];
}

export interface TodoAttachmentInput {
  kind?: "image" | "file" | "url";
  label?: string;
  target?: string;
  imageBase64?: string;
}

export interface QuickAddTodoRequest {
  title: string;
  note?: string;
  sourceType?: string;
  sourceRef?: string;
  attachments?: TodoAttachmentInput[];
}

export interface TodoSummary {
  items: TodoItem[];
  todoCount: number;
  doneCount: number;
}

export type FavoritePlatform = "douyin" | "zhihu" | "xiaohongshu" | "other";

export interface FavoriteItem {
  id: string;
  platform: FavoritePlatform;
  title: string;
  author: string;
  url: string;
  canonicalUrl: string;
  coverUrl: string;
  note: string;
  status: "unread" | "read";
  collectedAt: number;
  lastRemindedAt: number;
  staleDays: number;
  isStale: boolean;
}

export interface FavoritesFilter {
  status: "all" | "unread" | "stale" | "read";
  platform: string;
  query: string;
}

export interface FavoritesListResult {
  items: FavoriteItem[];
  unreadCount: number;
  staleCount: number;
  readCount: number;
  spotlight?: FavoriteItem;
}

export interface FavoritesImportResult {
  added: number;
  skipped: number;
  items: FavoriteItem[];
}

export interface PluginFeature {
  code: string;
  explain: string;
  cmds: string[];
}

export interface PluginManifest {
  id: string;
  name: string;
  version: string;
  description: string;
  logo?: string;
  main: string;
  permissions?: string[];
  features: PluginFeature[];
}

export interface PluginInfo {
  manifest: PluginManifest;
  enabled: boolean;
  isBuiltin: boolean;
  installPath: string;
  mainUrl: string;
  logoUrl?: string;
  installedAt: number;
}

export interface PluginCommandMatch {
  pluginId: string;
  pluginName: string;
  logoUrl?: string;
  featureCode: string;
  explain: string;
  matchedCmd: string;
  score: number;
}

export interface PluginHTTPRequest {
  url: string;
  method?: string;
  headers?: Record<string, string>;
  body?: string;
  directCN?: boolean;
}

export interface PluginHTTPResponse {
  status: number;
  headers: Record<string, string>;
  body: string;
}

export interface FloatingWindowOptions {
  id: string;
  entry: string;
  title?: string;
  width?: number;
  height?: number;
  alwaysOnTop?: boolean;
  data?: unknown;
}

export interface FloatingWindowState {
  id: string;
  pluginId: string;
  pluginName: string;
  title: string;
  entry: string;
  entryUrl: string;
  width: number;
  height: number;
  alwaysOnTop: boolean;
  data?: unknown;
  updatedAt: number;
}

export interface WindowMessage {
  seq: number;
  targetId: string;
  event: string;
  payload: unknown;
}

export interface WindowState {
  pinned: boolean;
}

export interface NativeFileDrop {
  paths: string[];
  x: number;
  y: number;
}

interface MyGoRuntime {
  call<T = unknown>(method: string, ...args: unknown[]): Promise<T>;
  on?<T = unknown>(name: string, listener: (payload: T) => void): () => void;
}

declare global {
  interface Window {
    mygo?: MyGoRuntime;
  }
}

export function isMyGoDesktop(): boolean {
  return typeof window !== "undefined" && typeof window.mygo?.call === "function";
}

// subscribeNativeFileDrop listens to MyGo's trusted "mygo:file-drop" OS drop event
// (delivering real absolute filesystem paths on macOS/Windows/Linux) and also accepts
// synthetic "mybox:file-drop" CustomEvents for browser testing & verification.
export function subscribeNativeFileDrop(handler: (drop: NativeFileDrop) => void): () => void {
  const cleanups: Array<() => void> = [];
  if (typeof window !== "undefined" && typeof window.mygo?.on === "function") {
    const off = window.mygo.on<NativeFileDrop>("mygo:file-drop", (payload) => {
      if (payload && Array.isArray(payload.paths) && payload.paths.length > 0) {
        handler(payload);
      }
    });
    if (typeof off === "function") cleanups.push(off);
  }
  if (typeof window !== "undefined") {
    const onCustom = (ev: Event) => {
      const detail = (ev as CustomEvent<Partial<NativeFileDrop>>).detail;
      if (detail && Array.isArray(detail.paths) && detail.paths.length > 0) {
        handler({
          paths: detail.paths.map((p) => String(p)),
          x: Number(detail.x ?? 0),
          y: Number(detail.y ?? 0),
        });
      }
    };
    window.addEventListener("mybox:file-drop", onCustom);
    cleanups.push(() => window.removeEventListener("mybox:file-drop", onCustom));
  }
  return () => {
    for (const fn of cleanups) fn();
  };
}

async function rpcCall<T>(method: string, ...args: unknown[]): Promise<T> {
  if (isMyGoDesktop()) {
    return window.mygo!.call<T>(method, ...args);
  }
  const resp = await fetch(`/api/rpc/${encodeURIComponent(method)}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ args }),
  });
  if (!resp.ok) {
    throw new Error(`服务请求失败 (${resp.status})`);
  }
  const payload = (await resp.json()) as { data?: T; error?: string };
  if (payload.error) {
    throw new Error(payload.error);
  }
  return payload.data as T;
}

export const SettingsService = {
  get: () => rpcCall<SettingsView>("SettingsService.Get"),
  updateShortcut: (shortcut: string) =>
    rpcCall<SettingsView>("SettingsService.UpdateShortcut", shortcut),
  updateTheme: (theme: "system" | "light" | "dark") =>
    rpcCall<SettingsView>("SettingsService.UpdateTheme", theme),
  updateHideOnBlur: (enabled: boolean) =>
    rpcCall<SettingsView>("SettingsService.UpdateHideOnBlur", enabled),
};

export const AppService = {
  search: (query: string, limit = 40) =>
    rpcCall<AppItem[]>("AppService.Search", query, limit),
  refresh: () => rpcCall<number>("AppService.Refresh"),
  launch: (appPath: string) => rpcCall<void>("AppService.Launch", appPath),
};

export const FileSearchService = {
  search: (req: FileSearchQuery) =>
    rpcCall<FileSearchResult>("FileSearchService.Search", req),
  getStats: () => rpcCall<IndexStats>("FileSearchService.GetStats"),
  addRoot: (dirPath: string) =>
    rpcCall<IndexStats>("FileSearchService.AddRoot", dirPath),
  removeRoot: (rootId: string) =>
    rpcCall<IndexStats>("FileSearchService.RemoveRoot", rootId),
  updateExcludes: (excludes: string[]) =>
    rpcCall<IndexStats>("FileSearchService.UpdateExcludes", excludes),
  rebuildIndex: () => rpcCall<IndexStats>("FileSearchService.RebuildIndex"),
  openFile: (path: string) => rpcCall<void>("FileSearchService.OpenFile", path),
  revealFile: (path: string) => rpcCall<void>("FileSearchService.RevealFile", path),
};

export const VaultService = {
  scanBaseDir: (baseDir: string) =>
    rpcCall<VaultProject[]>("VaultService.ScanBaseDir", baseDir),
  addProject: (department: string, project: string, dirPath: string) =>
    rpcCall<VaultProject>("VaultService.AddProject", department, project, dirPath),
  removeProject: (projectId: string) =>
    rpcCall<void>("VaultService.RemoveProject", projectId),
  listProjects: () => rpcCall<VaultProject[]>("VaultService.ListProjects"),
  syncProject: (projectId: string) =>
    rpcCall<SyncReport>("VaultService.SyncProject", projectId),
  suggestVersion: (projectId: string, sourcePath: string) =>
    rpcCall<VersionSuggestion>("VaultService.SuggestVersion", projectId, sourcePath),
  fileIn: (req: FileInRequest) => rpcCall<VaultDoc>("VaultService.FileIn", req),
  setActiveVersion: (docId: string, versionId: string) =>
    rpcCall<VaultDoc>("VaultService.SetActiveVersion", docId, versionId),
  listDocs: (projectId: string, query: string) =>
    rpcCall<VaultDoc[]>("VaultService.ListDocs", projectId, query),
  openVersion: (versionId: string) =>
    rpcCall<void>("VaultService.OpenVersion", versionId),
  revealVersion: (versionId: string) =>
    rpcCall<void>("VaultService.RevealVersion", versionId),
};

export const TodoService = {
  quickAdd: (req: QuickAddTodoRequest) =>
    rpcCall<TodoItem>("TodoService.QuickAdd", req),
  quickAddFromClipboard: () =>
    rpcCall<TodoItem>("TodoService.QuickAddFromClipboard"),
  list: (filter: "all" | "todo" | "done" = "all", query = "") =>
    rpcCall<TodoSummary>("TodoService.List", filter, query),
  toggleStatus: (id: string) =>
    rpcCall<TodoItem>("TodoService.ToggleStatus", id),
  addAttachment: (todoId: string, input: TodoAttachmentInput) =>
    rpcCall<TodoAttachment>("TodoService.AddAttachment", todoId, input),
  removeAttachment: (attachmentId: string) =>
    rpcCall<void>("TodoService.RemoveAttachment", attachmentId),
  delete: (id: string) => rpcCall<void>("TodoService.Delete", id),
  openAttachment: (attachmentId: string) =>
    rpcCall<void>("TodoService.OpenAttachment", attachmentId),
  revealAttachment: (attachmentId: string) =>
    rpcCall<void>("TodoService.RevealAttachment", attachmentId),
};

export const FavoritesService = {
  openScanner: (platform: string) =>
    rpcCall<void>("FavoritesService.OpenScanner", platform),
  scanActiveWindow: (platform: string) =>
    rpcCall<FavoritesImportResult>("FavoritesService.ScanActiveWindow", platform),
  importTextOrLinks: (rawText: string) =>
    rpcCall<FavoritesImportResult>("FavoritesService.ImportTextOrLinks", rawText),
  importBookmarkHTML: (htmlOrPath: string, onlyCNPlatforms = true) =>
    rpcCall<FavoritesImportResult>(
      "FavoritesService.ImportBookmarkHTML",
      htmlOrPath,
      onlyCNPlatforms,
    ),
  list: (filter: FavoritesFilter) =>
    rpcCall<FavoritesListResult>("FavoritesService.List", filter),
  markStatus: (id: string, status: "unread" | "read") =>
    rpcCall<FavoriteItem>("FavoritesService.MarkStatus", id, status),
  sendToTodo: (id: string) =>
    rpcCall<TodoItem>("FavoritesService.SendToTodo", id),
  openURL: (rawUrl: string) =>
    rpcCall<void>("FavoritesService.OpenURL", rawUrl),
  delete: (id: string) => rpcCall<void>("FavoritesService.Delete", id),
};

export const PluginService = {
  list: () => rpcCall<PluginInfo[]>("PluginService.List"),
  reload: () => rpcCall<PluginInfo[]>("PluginService.Reload"),
  searchCommands: (query: string) =>
    rpcCall<PluginCommandMatch[]>("PluginService.SearchCommands", query),
  installFromDir: (srcDir: string) =>
    rpcCall<PluginInfo>("PluginService.InstallFromDir", srcDir),
  setEnabled: (pluginId: string, enabled: boolean) =>
    rpcCall<PluginInfo>("PluginService.SetEnabled", pluginId, enabled),
  uninstall: (pluginId: string) =>
    rpcCall<void>("PluginService.Uninstall", pluginId),
  storageGet: (pluginId: string, key: string) =>
    rpcCall<string>("PluginService.StorageGet", pluginId, key),
  storageSet: (pluginId: string, key: string, value: string) =>
    rpcCall<void>("PluginService.StorageSet", pluginId, key, value),
  storageRemove: (pluginId: string, key: string) =>
    rpcCall<void>("PluginService.StorageRemove", pluginId, key),
  httpRequest: (pluginId: string, req: PluginHTTPRequest) =>
    rpcCall<PluginHTTPResponse>("PluginService.PluginHTTPRequest", pluginId, req),
  addTodo: (pluginId: string, req: QuickAddTodoRequest) =>
    rpcCall<TodoItem>("PluginService.PluginAddTodo", pluginId, req),
  openExternalURL: (rawUrl: string) =>
    rpcCall<void>("PluginService.OpenExternalURL", rawUrl),
  createFloatingWindow: (pluginId: string, opts: FloatingWindowOptions) =>
    rpcCall<FloatingWindowState>("PluginService.CreateFloatingWindow", pluginId, opts),
  resizeFloatingWindow: (windowId: string, width: number, height: number) =>
    rpcCall<FloatingWindowState>("PluginService.ResizeFloatingWindow", windowId, width, height),
  closeFloatingWindow: (windowId: string) =>
    rpcCall<void>("PluginService.CloseFloatingWindow", windowId),
  listFloatingWindows: () =>
    rpcCall<FloatingWindowState[]>("PluginService.ListFloatingWindows"),
  getFloatingWindow: (windowId: string) =>
    rpcCall<FloatingWindowState>("PluginService.GetFloatingWindow", windowId),
  postWindowMessage: (targetId: string, event: string, payload: unknown) =>
    rpcCall<WindowMessage>("PluginService.PostWindowMessage", targetId, event, payload),
  pollWindowMessages: (targetId: string, afterSeq: number) =>
    rpcCall<WindowMessage[]>("PluginService.PollWindowMessages", targetId, afterSeq),
};

export const WindowService = {
  hide: () => rpcCall<void>("WindowService.Hide"),
  setPinned: (pinned: boolean) =>
    rpcCall<WindowState>("WindowService.SetPinned", pinned),
  getState: () => rpcCall<WindowState>("WindowService.GetState"),
};
