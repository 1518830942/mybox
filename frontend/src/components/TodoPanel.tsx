import { ChangeEvent, ClipboardEvent, useCallback, useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  Check,
  ClipboardPaste,
  ExternalLink,
  File as FileIcon,
  FolderOpen,
  ImagePlus,
  Link2,
  ListTodo,
  Paperclip,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import {
  isMyGoDesktop,
  TodoAttachment,
  TodoAttachmentInput,
  TodoItem,
  TodoService,
  TodoSummary,
} from "../lib/rpc";

interface Props {
  query: string;
  refreshKey?: number;
  onCountChange?: (todoCount: number) => void;
  onFlash: (kind: "ok" | "error", text: string) => void;
}

type StatusFilter = "all" | "todo" | "done";

const SOURCE_LABELS: Record<string, string> = {
  file: "文件搜索",
  vault: "部门归档",
  clipboard: "剪贴板",
  favorite: "收藏",
  plugin: "插件",
};

function readFileAsDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(new Error("读取图片失败"));
    reader.readAsDataURL(file);
  });
}

export function TodoPanel({ query, refreshKey = 0, onCountChange, onFlash }: Props) {
  const [filter, setFilter] = useState<StatusFilter>("all");
  const [summary, setSummary] = useState<TodoSummary>({ items: [], todoCount: 0, doneCount: 0 });
  const [loading, setLoading] = useState(true);

  // Composer state
  const [titleDraft, setTitleDraft] = useState("");
  const [noteDraft, setNoteDraft] = useState("");
  const [stagedAttachments, setStagedAttachments] = useState<TodoAttachmentInput[]>([]);
  const [showPathInput, setShowPathInput] = useState(false);
  const [pathDraft, setPathDraft] = useState("");
  const [submitting, setSubmitting] = useState(false);

  // Inline attach to existing todo
  const [attachingTodoId, setAttachingTodoId] = useState<string | null>(null);
  const [inlinePathDraft, setInlinePathDraft] = useState("");

  // Image lightbox state
  const [lightbox, setLightbox] = useState<{ url: string; label: string } | null>(null);

  const fileInputRef = useRef<HTMLInputElement>(null);

  const loadTodos = useCallback(
    async (f: StatusFilter, q: string) => {
      setLoading(true);
      try {
        const res = await TodoService.list(f, q);
        setSummary(res);
        onCountChange?.(res.todoCount);
      } catch (err) {
        onFlash("error", err instanceof Error ? err.message : "加载待办失败");
      } finally {
        setLoading(false);
      }
    },
    [onCountChange, onFlash],
  );

  useEffect(() => {
    void loadTodos(filter, query);
  }, [filter, query, refreshKey, loadTodos]);

  useEffect(() => {
    if (!lightbox) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setLightbox(null);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [lightbox]);

  const handlePaste = async (e: ClipboardEvent<HTMLInputElement>) => {
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of Array.from(items)) {
      if (item.type.startsWith("image/")) {
        e.preventDefault();
        const file = item.getAsFile();
        if (!file) continue;
        try {
          const dataUrl = await readFileAsDataURL(file);
          setStagedAttachments((prev) => [
            ...prev,
            { kind: "image", label: file.name || "粘贴截图.png", imageBase64: dataUrl },
          ]);
          onFlash("ok", "已粘贴截图到待办附件");
        } catch {
          onFlash("error", "读取粘贴截图失败");
        }
      }
    }
  };

  const handlePickImage = async (e: ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files;
    if (!files || files.length === 0) return;
    for (const file of Array.from(files)) {
      try {
        const dataUrl = await readFileAsDataURL(file);
        setStagedAttachments((prev) => [
          ...prev,
          { kind: "image", label: file.name, imageBase64: dataUrl },
        ]);
      } catch {
        onFlash("error", `读取图片 ${file.name} 失败`);
      }
    }
    e.target.value = "";
  };

  const handleStagePath = () => {
    const val = pathDraft.trim();
    if (!val) return;
    setStagedAttachments((prev) => [...prev, { target: val }]);
    setPathDraft("");
    setShowPathInput(false);
  };

  const handleCreate = async () => {
    if (!titleDraft.trim() && stagedAttachments.length === 0) {
      onFlash("error", "请输入待办内容，或粘贴/添加至少一个图片或文件");
      return;
    }
    setSubmitting(true);
    try {
      await TodoService.quickAdd({
        title: titleDraft.trim(),
        note: noteDraft.trim(),
        sourceType: "manual",
        attachments: stagedAttachments,
      });
      setTitleDraft("");
      setNoteDraft("");
      setStagedAttachments([]);
      setShowPathInput(false);
      await loadTodos(filter, query);
      onFlash("ok", "已加入待办");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "添加待办失败");
    } finally {
      setSubmitting(false);
    }
  };

  const handleClipboardImport = async () => {
    try {
      const created = await TodoService.quickAddFromClipboard();
      await loadTodos(filter, query);
      onFlash("ok", `已从剪贴板加入待办：「${created.title}」`);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "剪贴板导入失败");
    }
  };

  const handleToggle = async (item: TodoItem) => {
    try {
      await TodoService.toggleStatus(item.id);
      await loadTodos(filter, query);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "更新状态失败");
    }
  };

  const handleDelete = async (item: TodoItem) => {
    try {
      await TodoService.delete(item.id);
      await loadTodos(filter, query);
      onFlash("ok", "已删除待办（磁盘原文件未受影响）");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "删除失败");
    }
  };

  const handleInlineAttach = async (todoId: string) => {
    const val = inlinePathDraft.trim();
    if (!val) return;
    try {
      await TodoService.addAttachment(todoId, { target: val });
      setInlinePathDraft("");
      setAttachingTodoId(null);
      await loadTodos(filter, query);
      onFlash("ok", "已关联附件");
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "关联附件失败");
    }
  };

  const handleRemoveAttachment = async (att: TodoAttachment) => {
    try {
      await TodoService.removeAttachment(att.id);
      await loadTodos(filter, query);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "移除附件失败");
    }
  };

  const handleOpenAttachment = async (att: TodoAttachment) => {
    if (att.kind === "image" && att.previewUrl) {
      setLightbox({ url: att.previewUrl, label: att.label });
      return;
    }
    try {
      await TodoService.openAttachment(att.id);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "打开附件失败");
    }
  };

  const handleRevealAttachment = async (att: TodoAttachment) => {
    try {
      await TodoService.revealAttachment(att.id);
    } catch (err) {
      onFlash("error", err instanceof Error ? err.message : "定位文件失败");
    }
  };

  return (
    <div className="todo-panel">
      <div className="files-toolbar">
        <div className="chip-group" role="tablist" aria-label="待办状态筛选">
          <button
            type="button"
            role="tab"
            aria-selected={filter === "all"}
            className={`filter-chip ${filter === "all" ? "active" : ""}`}
            onClick={() => setFilter("all")}
          >
            全部 ({summary.todoCount + summary.doneCount})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={filter === "todo"}
            className={`filter-chip ${filter === "todo" ? "active" : ""}`}
            onClick={() => setFilter("todo")}
          >
            待做 ({summary.todoCount})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={filter === "done"}
            className={`filter-chip ${filter === "done" ? "active" : ""}`}
            onClick={() => setFilter("done")}
          >
            已完成 ({summary.doneCount})
          </button>
        </div>

        <div className="files-stats">
          {isMyGoDesktop() && (
            <button
              type="button"
              className="text-btn"
              onClick={() => void handleClipboardImport()}
            >
              <ClipboardPaste size={13} />
              <span>剪贴板导入</span>
            </button>
          )}
        </div>
      </div>

      <form
        className="todo-composer"
        onSubmit={(e) => {
          e.preventDefault();
          void handleCreate();
        }}
      >
        <div className="shortcut-form">
          <input
            type="text"
            className="field-input"
            value={titleDraft}
            onChange={(e) => setTitleDraft(e.target.value)}
            onPaste={(e) => void handlePaste(e)}
            placeholder="记录要做的事…（输入框内可直接 Ctrl/Cmd+V 粘贴截图）"
            aria-label="新建待办内容"
          />
          <button type="submit" className="primary-btn" disabled={submitting}>
            <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
              <Plus size={14} />
              {submitting ? "保存中…" : "加入待办"}
            </span>
          </button>
        </div>

        <div className="todo-composer-bar">
          <input
            ref={fileInputRef}
            type="file"
            accept="image/*"
            multiple
            style={{ display: "none" }}
            onChange={(e) => void handlePickImage(e)}
          />
          <button
            type="button"
            className="preset-chip"
            onClick={() => fileInputRef.current?.click()}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
              <ImagePlus size={13} /> 添加图片
            </span>
          </button>
          <button
            type="button"
            className="preset-chip"
            onClick={() => setShowPathInput((v) => !v)}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
              <Paperclip size={13} /> 关联文件 / 链接
            </span>
          </button>
          <input
            type="text"
            className="todo-note-inline"
            value={noteDraft}
            onChange={(e) => setNoteDraft(e.target.value)}
            placeholder="可选补充说明…"
            aria-label="待办备注"
          />
        </div>

        {showPathInput && (
          <div className="shortcut-form">
            <input
              type="text"
              className="field-input"
              value={pathDraft}
              onChange={(e) => setPathDraft(e.target.value)}
              placeholder="输入本地文件路径（如 ~/Documents/报价.xlsx）或 https:// 链接"
              aria-label="关联文件路径或链接"
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  handleStagePath();
                }
              }}
            />
            <button type="button" className="preset-chip" onClick={handleStagePath}>
              确定添加
            </button>
          </div>
        )}

        {stagedAttachments.length > 0 && (
          <div className="staged-att-list">
            {stagedAttachments.map((att, idx) => (
              <div key={idx} className="staged-att-chip">
                {att.imageBase64 ? (
                  <img src={att.imageBase64} alt="" className="staged-thumb" />
                ) : (
                  <Paperclip size={12} />
                )}
                <span className="staged-label">
                  {att.label || att.target || "图片附件"}
                </span>
                <button
                  type="button"
                  className="clear-btn"
                  aria-label="移除待添加附件"
                  onClick={() =>
                    setStagedAttachments((prev) => prev.filter((_, i) => i !== idx))
                  }
                >
                  <X size={12} />
                </button>
              </div>
            ))}
          </div>
        )}
      </form>

      {summary.items.length === 0 && !loading ? (
        <div className="empty-state">
          <ListTodo size={28} />
          <p className="empty-state-title">
            {filter === "done" ? "还没有已完成的待办" : "目前没有待办事项"}
          </p>
          <p className="empty-state-sub">
            在上方直接记下要做的事、粘贴截图，或从「文件搜索」「部门归档」一键加入待办
          </p>
        </div>
      ) : (
        <div className="todo-list">
          {summary.items.map((item) => {
            const isDone = item.status === "done";
            const images = item.attachments.filter((a) => a.kind === "image");
            const filesAndUrls = item.attachments.filter((a) => a.kind !== "image");
            return (
              <article key={item.id} className={`todo-card ${isDone ? "done" : ""}`}>
                <div className="todo-card-top">
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={isDone}
                    aria-label={isDone ? `标为待做：${item.title}` : `标为已完成：${item.title}`}
                    className={`todo-check ${isDone ? "checked" : ""}`}
                    onClick={() => void handleToggle(item)}
                  >
                    {isDone && <Check size={13} />}
                  </button>

                  <div className="todo-body">
                    <div className="todo-title-row">
                      <span className="todo-title">{item.title}</span>
                      {SOURCE_LABELS[item.sourceType] && (
                        <span className="pinyin-tag">{SOURCE_LABELS[item.sourceType]}</span>
                      )}
                    </div>
                    {item.note && <div className="todo-note">{item.note}</div>}
                  </div>

                  <div className="todo-card-actions">
                    <button
                      type="button"
                      className="mini-action-btn"
                      title="追加关联文件或链接"
                      aria-label={`为 ${item.title} 追加附件`}
                      onClick={() =>
                        setAttachingTodoId((cur) => (cur === item.id ? null : item.id))
                      }
                    >
                      <Paperclip size={14} />
                    </button>
                    <button
                      type="button"
                      className="mini-action-btn danger-btn"
                      title="删除待办（不删磁盘原文件）"
                      aria-label={`删除 ${item.title}`}
                      onClick={() => void handleDelete(item)}
                    >
                      <Trash2 size={14} />
                    </button>
                  </div>
                </div>

                {attachingTodoId === item.id && (
                  <div className="shortcut-form todo-inline-attach">
                    <input
                      type="text"
                      className="field-input"
                      value={inlinePathDraft}
                      onChange={(e) => setInlinePathDraft(e.target.value)}
                      placeholder="输入本地文件路径或链接，回车追加"
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          void handleInlineAttach(item.id);
                        }
                      }}
                    />
                    <button
                      type="button"
                      className="primary-btn"
                      onClick={() => void handleInlineAttach(item.id)}
                    >
                      关联
                    </button>
                  </div>
                )}

                {images.length > 0 && (
                  <div className="todo-img-grid">
                    {images.map((img) => (
                      <div key={img.id} className="todo-img-tile">
                        {img.previewUrl ? (
                          <button
                            type="button"
                            className="todo-img-btn"
                            title={`点击查看大图：${img.label}`}
                            onClick={() =>
                              setLightbox({ url: img.previewUrl!, label: img.label })
                            }
                          >
                            <img src={img.previewUrl} alt={img.label} />
                          </button>
                        ) : (
                          <div className="todo-img-missing">
                            <AlertTriangle size={14} />
                            <span>图片已移走</span>
                          </div>
                        )}
                        <button
                          type="button"
                          className="todo-img-del"
                          title="移除图片附件"
                          aria-label={`移除图片 ${img.label}`}
                          onClick={() => void handleRemoveAttachment(img)}
                        >
                          <X size={11} />
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                {filesAndUrls.length > 0 && (
                  <div className="todo-file-list">
                    {filesAndUrls.map((att) => (
                      <div key={att.id} className="todo-file-chip">
                        <button
                          type="button"
                          className="todo-file-main"
                          onClick={() => void handleOpenAttachment(att)}
                          title={att.target}
                        >
                          {att.kind === "url" ? (
                            <Link2 size={13} className="search-icon" />
                          ) : (
                            <FileIcon size={13} className="search-icon" />
                          )}
                          <span className="todo-file-label">{att.label}</span>
                          {!att.exists && (
                            <span className="missing-tag">原文件已移走</span>
                          )}
                        </button>
                        <div className="todo-file-btns">
                          {att.kind === "file" && att.exists && (
                            <button
                              type="button"
                              className="mini-action-btn"
                              title="定位所在文件夹"
                              aria-label={`定位 ${att.label}`}
                              onClick={() => void handleRevealAttachment(att)}
                            >
                              <FolderOpen size={13} />
                            </button>
                          )}
                          {att.kind === "url" && (
                            <button
                              type="button"
                              className="mini-action-btn"
                              title="打开链接"
                              onClick={() => void handleOpenAttachment(att)}
                            >
                              <ExternalLink size={13} />
                            </button>
                          )}
                          <button
                            type="button"
                            className="mini-action-btn"
                            title="移除附件关联"
                            aria-label={`移除附件 ${att.label}`}
                            onClick={() => void handleRemoveAttachment(att)}
                          >
                            <X size={12} />
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}

      {lightbox && (
        <div
          className="lightbox-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="图片大图预览"
          onClick={() => setLightbox(null)}
        >
          <div className="lightbox-box" onClick={(e) => e.stopPropagation()}>
            <div className="lightbox-head">
              <span className="lightbox-title">{lightbox.label}</span>
              <button
                type="button"
                className="icon-btn"
                aria-label="关闭大图预览"
                onClick={() => setLightbox(null)}
              >
                <X size={16} />
              </button>
            </div>
            <img src={lightbox.url} alt={lightbox.label} className="lightbox-img" />
          </div>
        </div>
      )}
    </div>
  );
}
