import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  Check,
  FileArchive,
  FolderGit2,
  FolderOpen,
  FolderPlus,
  Layers,
  ListTodo,
  RefreshCw,
  SlidersHorizontal,
  Trash2,
  Upload,
} from "lucide-react";
import {
  VaultDoc,
  VaultProject,
  VaultService,
  VaultVersion,
  VersionSuggestion,
} from "../lib/rpc";

interface Props {
  query: string;
  initialSourcePath?: string;
  onClearInitialSource?: () => void;
  onAddTodoFromVersion?: (doc: VaultDoc, ver: VaultVersion) => void;
  onFlash: (kind: "ok" | "error", text: string) => void;
}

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

export function VaultPanel({
  query,
  initialSourcePath,
  onClearInitialSource,
  onAddTodoFromVersion,
  onFlash,
}: Props) {
  const [projects, setProjects] = useState<VaultProject[]>([]);
  const [selectedProjectId, setSelectedProjectId] = useState<string>("");
  const [docs, setDocs] = useState<VaultDoc[]>([]);
  const [loading, setLoading] = useState(true);

  const [showFileIn, setShowFileIn] = useState(false);
  const [showSetup, setShowSetup] = useState(false);

  // Quick File-In form state
  const [sourcePath, setSourcePath] = useState("");
  const [targetProjectId, setTargetProjectId] = useState("");
  const [docName, setDocName] = useState("");
  const [versionLabel, setVersionLabel] = useState("1.0");
  const [mode, setMode] = useState<"copy" | "move">("copy");
  const [note, setNote] = useState("");
  const [suggestion, setSuggestion] = useState<VersionSuggestion | null>(null);
  const [filing, setFiling] = useState(false);

  // Setup drawer state
  const [baseDirDraft, setBaseDirDraft] = useState("");
  const [deptDraft, setDeptDraft] = useState("");
  const [projDraft, setProjDraft] = useState("");
  const [projDirDraft, setProjDirDraft] = useState("");
  const [scanningBase, setScanningBase] = useState(false);
  const [addingProj, setAddingProj] = useState(false);

  const loadAll = useCallback(
    async (projFilter: string, q: string) => {
      setLoading(true);
      try {
        const [projList, docList] = await Promise.all([
          VaultService.listProjects(),
          VaultService.listDocs(projFilter, q),
        ]);
        setProjects(projList ?? []);
        setDocs(docList ?? []);
        setTargetProjectId((prev) => {
          if (prev && (projList ?? []).some((p) => p.id === prev)) return prev;
          return projList && projList.length > 0 ? projList[0].id : "";
        });
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "加载部门归档失败");
      } finally {
        setLoading(false);
      }
    },
    [onFlash],
  );

  useEffect(() => {
    void loadAll(selectedProjectId, query);
  }, [selectedProjectId, query, loadAll]);

  // Pre-fill source file when triggered from File Search ("归档" button).
  useEffect(() => {
    if (!initialSourcePath) return;
    setSourcePath(initialSourcePath);
    setShowFileIn(true);
    setShowSetup(false);
    onClearInitialSource?.();
  }, [initialSourcePath, onClearInitialSource]);

  // Auto-suggest docName and next version label whenever sourcePath or targetProjectId changes.
  useEffect(() => {
    const trimmed = sourcePath.trim();
    if (!trimmed) {
      setSuggestion(null);
      return;
    }
    let cancelled = false;
    VaultService.suggestVersion(targetProjectId, trimmed)
      .then((sug) => {
        if (cancelled) return;
        setSuggestion(sug);
        setDocName(sug.docName);
        setVersionLabel(sug.suggestedMajor || "1.0");
      })
      .catch(() => {
        // Ignore suggestion errors while typing partial path.
      });
    return () => {
      cancelled = true;
    };
  }, [sourcePath, targetProjectId]);

  const handleScanBaseDir = async () => {
    if (!baseDirDraft.trim()) return;
    setScanningBase(true);
    try {
      const list = await VaultService.scanBaseDir(baseDirDraft.trim());
      setBaseDirDraft("");
      setProjects(list ?? []);
      await loadAll(selectedProjectId, query);
      onFlash("ok", `已扫描并同步 ${list.length} 个部门项目目录`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "扫描目录失败");
    } finally {
      setScanningBase(false);
    }
  };

  const handleAddProject = async () => {
    if (!deptDraft.trim() || !projDraft.trim() || !projDirDraft.trim()) {
      onFlash("error", "请填写部门名称、项目名称和真实目录路径");
      return;
    }
    setAddingProj(true);
    try {
      const p = await VaultService.addProject(
        deptDraft.trim(),
        projDraft.trim(),
        projDirDraft.trim(),
      );
      setDeptDraft("");
      setProjDraft("");
      setProjDirDraft("");
      setTargetProjectId(p.id);
      await loadAll(selectedProjectId, query);
      onFlash("ok", `已绑定「${p.department} / ${p.project}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "绑定项目失败");
    } finally {
      setAddingProj(false);
    }
  };

  const handleRemoveProject = async (p: VaultProject) => {
    try {
      await VaultService.removeProject(p.id);
      const nextFilter = selectedProjectId === p.id ? "" : selectedProjectId;
      setSelectedProjectId(nextFilter);
      await loadAll(nextFilter, query);
      onFlash("ok", `已解除「${p.department} / ${p.project}」索引绑定（磁盘真实文件已保留）`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "解除绑定失败");
    }
  };

  const handleSyncAll = async () => {
    try {
      const targets = selectedProjectId
        ? projects.filter((p) => p.id === selectedProjectId)
        : projects;
      let added = 0;
      for (const p of targets) {
        const rep = await VaultService.syncProject(p.id);
        added += rep.added;
      }
      await loadAll(selectedProjectId, query);
      onFlash("ok", added > 0 ? `已对账磁盘文件，新发现 ${added} 个版本文件` : "磁盘文件与版本索引已同步");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "同步失败");
    }
  };

  const handleFileIn = async () => {
    if (!sourcePath.trim() || !targetProjectId) {
      onFlash("error", "请先填写源文件路径并选择目标部门项目");
      return;
    }
    setFiling(true);
    try {
      const updatedDoc = await VaultService.fileIn({
        sourcePath: sourcePath.trim(),
        projectId: targetProjectId,
        docName: docName.trim(),
        versionLabel: versionLabel.trim() || "1.0",
        mode,
        note: note.trim(),
      });
      setSourcePath("");
      setDocName("");
      setNote("");
      setSuggestion(null);
      setShowFileIn(false);
      await loadAll(selectedProjectId, query);
      const activeVer = updatedDoc.versions.find((v) => v.isActive) ?? updatedDoc.versions[0];
      onFlash("ok", `已归档为「${activeVer?.fileName ?? updatedDoc.docName}」并设为当前版本`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "归档失败");
    } finally {
      setFiling(false);
    }
  };

  const handleSwitchActive = async (doc: VaultDoc, ver: VaultVersion) => {
    try {
      await VaultService.setActiveVersion(doc.id, ver.id);
      await loadAll(selectedProjectId, query);
      onFlash("ok", `「${doc.docName}${doc.ext}」当前版本已切换为 v${ver.versionLabel}`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "切换版本失败");
    }
  };

  const handleOpenVersion = async (ver: VaultVersion) => {
    try {
      await VaultService.openVersion(ver.id);
      onFlash("ok", `已打开「${ver.fileName}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "打开失败");
    }
  };

  const handleRevealVersion = async (ver: VaultVersion) => {
    try {
      await VaultService.revealVersion(ver.id);
      onFlash("ok", `已定位「${ver.fileName}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "定位失败");
    }
  };

  const previewExt = suggestion?.ext ?? "";
  const previewName =
    docName.trim() && versionLabel.trim()
      ? `${docName.trim()}_v${versionLabel.trim().replace(/^[vV]/, "")}${previewExt}`
      : "";

  return (
    <div className="vault-panel">
      <div className="files-toolbar">
        <div className="chip-group" role="tablist" aria-label="部门项目筛选">
          <button
            type="button"
            role="tab"
            aria-selected={selectedProjectId === ""}
            className={`filter-chip ${selectedProjectId === "" ? "active" : ""}`}
            onClick={() => setSelectedProjectId("")}
          >
            全部项目 ({projects.length})
          </button>
          {projects.map((p) => (
            <button
              key={p.id}
              type="button"
              role="tab"
              aria-selected={selectedProjectId === p.id}
              className={`filter-chip ${selectedProjectId === p.id ? "active" : ""}`}
              onClick={() => setSelectedProjectId(p.id)}
            >
              {p.department}/{p.project}
            </button>
          ))}
        </div>

        <div className="files-stats">
          <button
            type="button"
            className={`text-btn ${showFileIn ? "active-link" : ""}`}
            onClick={() => {
              setShowFileIn((v) => !v);
              setShowSetup(false);
            }}
          >
            <Upload size={13} />
            <span>快速归档</span>
          </button>
          <button type="button" className="text-btn" onClick={() => void handleSyncAll()}>
            <RefreshCw size={13} />
            <span>对账</span>
          </button>
          <button
            type="button"
            className={`text-btn ${showSetup ? "active-link" : ""}`}
            onClick={() => {
              setShowSetup((v) => !v);
              setShowFileIn(false);
            }}
          >
            <SlidersHorizontal size={13} />
            <span>部门目录</span>
          </button>
        </div>
      </div>

      {showSetup && (
        <div className="roots-drawer">
          <div className="vault-subhead">方式一：一键扫描已有的「根目录/部门/项目」两级文件夹</div>
          <form
            className="shortcut-form"
            onSubmit={(e) => {
              e.preventDefault();
              void handleScanBaseDir();
            }}
          >
            <input
              type="text"
              className="field-input"
              value={baseDirDraft}
              onChange={(e) => setBaseDirDraft(e.target.value)}
              placeholder="输入包含各部门文件夹的根路径，例如 ~/Documents/公司资料"
              aria-label="部门根目录路径"
            />
            <button type="submit" className="primary-btn" disabled={scanningBase}>
              {scanningBase ? "扫描中…" : "扫描部门目录"}
            </button>
          </form>

          <div className="vault-subhead" style={{ marginTop: 4 }}>
            方式二：单独绑定一个项目文件夹
          </div>
          <form
            className="vault-bind-grid"
            onSubmit={(e) => {
              e.preventDefault();
              void handleAddProject();
            }}
          >
            <input
              type="text"
              className="field-input"
              value={deptDraft}
              onChange={(e) => setDeptDraft(e.target.value)}
              placeholder="部门（如 研发部）"
              aria-label="部门名称"
            />
            <input
              type="text"
              className="field-input"
              value={projDraft}
              onChange={(e) => setProjDraft(e.target.value)}
              placeholder="项目（如 智慧园区）"
              aria-label="项目名称"
            />
            <input
              type="text"
              className="field-input vault-dir-input"
              value={projDirDraft}
              onChange={(e) => setProjDirDraft(e.target.value)}
              placeholder="真实目录路径"
              aria-label="项目目录路径"
            />
            <button type="submit" className="primary-btn" disabled={addingProj}>
              <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
                <FolderPlus size={14} />
                {addingProj ? "绑定中…" : "绑定"}
              </span>
            </button>
          </form>

          {projects.length > 0 && (
            <div className="roots-list">
              {projects.map((p) => (
                <div key={p.id} className="root-row">
                  <FolderGit2 size={14} className="search-icon" />
                  <div className="root-info">
                    <span className="root-name">
                      {p.department} / {p.project}（{p.docCount} 文档 · {p.versionCount} 版本）
                    </span>
                    <span className="root-path">{p.dirPath}</span>
                  </div>
                  <button
                    type="button"
                    className="icon-btn danger-btn"
                    onClick={() => void handleRemoveProject(p)}
                    title="仅解除绑定，不删除磁盘原文件"
                    aria-label={`解绑 ${p.department} ${p.project}`}
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {showFileIn && (
        <div className="roots-drawer">
          <div className="vault-subhead">快速把文件归档到部门项目（所有版本真实文件直接平铺存放）</div>
          {projects.length === 0 ? (
            <div className="roots-empty">
              还没有绑定部门项目目录，请先点击右上角「部门目录」扫描或绑定。
            </div>
          ) : (
            <form
              className="vault-filein-form"
              onSubmit={(e) => {
                e.preventDefault();
                void handleFileIn();
              }}
            >
              <input
                type="text"
                className="field-input"
                value={sourcePath}
                onChange={(e) => setSourcePath(e.target.value)}
                placeholder="输入源文件路径，或从「文件搜索」点击归档按钮一键带入"
                aria-label="归档源文件路径"
              />

              <div className="vault-row-2">
                <select
                  className="field-input"
                  value={targetProjectId}
                  onChange={(e) => setTargetProjectId(e.target.value)}
                  aria-label="目标部门项目"
                >
                  {projects.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.department} / {p.project}
                    </option>
                  ))}
                </select>

                <div className="segmented" role="radiogroup" aria-label="归档方式">
                  <button
                    type="button"
                    className={`seg-btn ${mode === "copy" ? "active" : ""}`}
                    onClick={() => setMode("copy")}
                  >
                    复制进入
                  </button>
                  <button
                    type="button"
                    className={`seg-btn ${mode === "move" ? "active" : ""}`}
                    onClick={() => setMode("move")}
                  >
                    移动进入
                  </button>
                </div>
              </div>

              <div className="vault-row-2">
                <input
                  type="text"
                  className="field-input"
                  value={docName}
                  onChange={(e) => setDocName(e.target.value)}
                  placeholder="文档名称（如 方案）"
                  aria-label="归档文档名称"
                />
                <div className="vault-ver-input-wrap">
                  <input
                    type="text"
                    className="field-input"
                    value={versionLabel}
                    onChange={(e) => setVersionLabel(e.target.value)}
                    placeholder="版本号（如 1.0 / 2.0）"
                    aria-label="归档版本号"
                  />
                  {suggestion && suggestion.existingVersions && suggestion.existingVersions.length > 0 && (
                    <div className="preset-row" style={{ marginTop: 0 }}>
                      <button
                        type="button"
                        className="preset-chip"
                        onClick={() => setVersionLabel(suggestion.suggestedMinor)}
                      >
                        v{suggestion.suggestedMinor}
                      </button>
                      <button
                        type="button"
                        className="preset-chip"
                        onClick={() => setVersionLabel(suggestion.suggestedMajor)}
                      >
                        v{suggestion.suggestedMajor}
                      </button>
                    </div>
                  )}
                </div>
              </div>

              <div className="shortcut-form">
                <input
                  type="text"
                  className="field-input"
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  placeholder="可选备注（如 客户评审修改版）"
                  aria-label="版本备注"
                />
                <button type="submit" className="primary-btn" disabled={filing}>
                  {filing ? "归档中…" : "立即归档"}
                </button>
              </div>

              {previewName && (
                <div className="excludes-note">
                  落盘文件名预览：<strong>{previewName}</strong>（保留真实文件，若同名已存在将自动拦截防覆盖）
                </div>
              )}
            </form>
          )}
        </div>
      )}

      {projects.length === 0 && !showSetup ? (
        <div className="empty-state">
          <FileArchive size={28} />
          <p className="empty-state-title">还没有绑定部门/项目目录</p>
          <p className="empty-state-sub">
            点击右上角「部门目录」一键扫描你已整理好的部门项目文件夹，所有真实版本文件平铺保留在原目录。
          </p>
          <button
            type="button"
            className="primary-btn"
            style={{ marginTop: 14 }}
            onClick={() => setShowSetup(true)}
          >
            立即绑定部门目录
          </button>
        </div>
      ) : docs.length === 0 && !loading ? (
        <div className="empty-state">
          <Layers size={28} />
          <p className="empty-state-title">当前筛选下暂无归档文档</p>
          <p className="empty-state-sub">点击「快速归档」放入文件，或从「文件搜索」中一键归档到项目</p>
        </div>
      ) : (
        <div className="vault-doc-list">
          {docs.map((doc) => {
            const activeVer = doc.versions.find((v) => v.isActive) ?? doc.versions[0];
            return (
              <article key={doc.id} className="vault-doc-card">
                <div className="vault-doc-header">
                  <div className="vault-doc-title-wrap">
                    <span className="vault-doc-name">
                      {doc.docName}
                      {doc.ext}
                    </span>
                    <span className="pinyin-tag">
                      {doc.department} / {doc.project}
                    </span>
                    {activeVer && (
                      <span className="usage-badge">
                        当前：{activeVer.versionLabel === "原版" ? "原版" : `v${activeVer.versionLabel}`}
                      </span>
                    )}
                  </div>

                  {activeVer && (
                    <button
                      type="button"
                      className="launch-pill action-open-btn selected-pill"
                      onClick={() => void handleOpenVersion(activeVer)}
                    >
                      打开当前版
                    </button>
                  )}
                </div>

                <div className="vault-version-list">
                  {doc.versions.map((ver) => (
                    <div
                      key={ver.id}
                      className={`vault-ver-row ${ver.isActive ? "active" : ""} ${!ver.exists ? "missing" : ""}`}
                    >
                      <div className="vault-ver-main">
                        <span className={`ver-chip ${ver.isActive ? "active" : ""}`}>
                          {ver.versionLabel === "原版" ? "原版" : `v${ver.versionLabel}`}
                        </span>
                        <span className="vault-ver-filename">{ver.fileName}</span>
                        {ver.note && <span className="vault-ver-note">{ver.note}</span>}
                        {!ver.exists && (
                          <span className="missing-tag">
                            <AlertTriangle size={11} /> 磁盘文件已移除
                          </span>
                        )}
                      </div>

                      <div className="vault-ver-actions">
                        <span className="file-size">{formatBytes(ver.fileSize)}</span>
                        {!ver.isActive && ver.exists && (
                          <button
                            type="button"
                            className="preset-chip"
                            onClick={() => void handleSwitchActive(doc, ver)}
                          >
                            设为当前
                          </button>
                        )}
                        {ver.isActive && (
                          <span className="active-check" title="当前选用版本">
                            <Check size={14} />
                          </span>
                        )}
                        {onAddTodoFromVersion && ver.exists && (
                          <button
                            type="button"
                            className="mini-action-btn"
                            title="加入待办"
                            aria-label={`将 ${ver.fileName} 加入待办`}
                            onClick={() => onAddTodoFromVersion(doc, ver)}
                          >
                            <ListTodo size={14} />
                          </button>
                        )}
                        <button
                          type="button"
                          className="mini-action-btn"
                          title="定位真实文件"
                          aria-label={`定位 ${ver.fileName}`}
                          disabled={!ver.exists}
                          onClick={() => void handleRevealVersion(ver)}
                        >
                          <FolderOpen size={14} />
                        </button>
                        <button
                          type="button"
                          className="preset-chip"
                          disabled={!ver.exists}
                          onClick={() => void handleOpenVersion(ver)}
                        >
                          打开
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
