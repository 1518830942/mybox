package todo

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/store"
)

// Attachment represents an associated image, local file, or URL attached to a TodoItem.
type Attachment struct {
	ID         string `json:"id"`
	TodoID     string `json:"todoId"`
	Kind       string `json:"kind"` // "image" | "file" | "url"
	Label      string `json:"label"`
	Target     string `json:"target"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Managed    bool   `json:"managed"`
	Exists     bool   `json:"exists"`
	CreatedAt  int64  `json:"createdAt"`
}

// TodoItem is a minimal, distraction-free todo record with attached images and files.
type TodoItem struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Note        string       `json:"note"`
	Status      string       `json:"status"` // "todo" | "done"
	SourceType  string       `json:"sourceType"`
	SourceRef   string       `json:"sourceRef"`
	CreatedAt   int64        `json:"createdAt"`
	CompletedAt int64        `json:"completedAt"`
	Attachments []Attachment `json:"attachments"`
}

// AttachmentInput specifies a new attachment to add (local path, URL, or pasted image base64/dataURL).
type AttachmentInput struct {
	Kind        string `json:"kind,omitempty"` // auto-detected if empty
	Label       string `json:"label,omitempty"`
	Target      string `json:"target,omitempty"`      // local path or http(s) URL
	ImageBase64 string `json:"imageBase64,omitempty"` // optional raw base64 or data:image/...;base64,...
}

// QuickAddRequest creates a todo from any entry point (manual, file search, vault, clipboard, favorite, plugin).
type QuickAddRequest struct {
	Title       string            `json:"title"`
	Note        string            `json:"note"`
	SourceType  string            `json:"sourceType"` // "manual"|"clipboard"|"file"|"vault"|"favorite"|"plugin"
	SourceRef   string            `json:"sourceRef"`
	Attachments []AttachmentInput `json:"attachments"`
}

// Summary wraps todo list and status counts.
type Summary struct {
	Items     []TodoItem `json:"items"`
	TodoCount int        `json:"todoCount"`
	DoneCount int        `json:"doneCount"`
}

// ClipboardReader abstracts OS clipboard reading for desktop mode and tests.
type ClipboardReader interface {
	ReadFiles() ([]string, error)
	ReadPNG() ([]byte, error)
	ReadText() (string, error)
}

// Service manages simple todos, managed screenshot storage, and allowlisted attachment previews.
type Service struct {
	mu           sync.Mutex
	store        *store.Store
	media        *media.Server
	attachDir    string
	clipboard    ClipboardReader
	onOpenAction func()
}

var imageExts = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {}, ".bmp": {}, ".svg": {},
}

// New constructs TodoService and mounts the token-protected /attachments/ route on mediaSrv.
func New(st *store.Store, mediaSrv *media.Server, clip ClipboardReader) (*Service, error) {
	attachDir := filepath.Join(st.DataDir(), "attachments")
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		return nil, fmt.Errorf("create attachments dir: %w", err)
	}
	s := &Service{
		store:     st,
		media:     mediaSrv,
		attachDir: attachDir,
		clipboard: clip,
	}
	if mediaSrv != nil {
		mediaSrv.HandleTokenized("/attachments/", s.handleServeAttachment)
	}
	return s, nil
}

// SetOnOpenAction registers an optional hook called before opening an attachment file.
func (s *Service) SetOnOpenAction(fn func()) {
	s.mu.Lock()
	s.onOpenAction = fn
	s.mu.Unlock()
}

// QuickAdd creates a new todo item with optional image/file/url attachments.
func (s *Service) QuickAdd(req QuickAddRequest) (TodoItem, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" && len(req.Attachments) > 0 {
		first := req.Attachments[0]
		if strings.TrimSpace(first.Label) != "" {
			title = strings.TrimSpace(first.Label)
		} else if strings.TrimSpace(first.Target) != "" {
			title = filepath.Base(strings.TrimSpace(first.Target))
		} else if first.ImageBase64 != "" {
			title = "截图待办"
		}
	}
	if title == "" {
		return TodoItem{}, errors.New("请输入待办内容，或附带至少一个图片/文件")
	}

	sourceType := strings.TrimSpace(req.SourceType)
	if sourceType == "" {
		sourceType = "manual"
	}

	now := time.Now().Unix()
	id := newID("todo")

	s.mu.Lock()
	_, err := s.store.DB().Exec(`
INSERT INTO todos(id, title, note, status, source_type, source_ref, created_at, completed_at)
VALUES (?, ?, ?, 'todo', ?, ?, ?, 0)`,
		id, title, strings.TrimSpace(req.Note), sourceType, strings.TrimSpace(req.SourceRef), now)
	s.mu.Unlock()
	if err != nil {
		return TodoItem{}, err
	}

	for _, att := range req.Attachments {
		if _, err := s.AddAttachment(id, att); err != nil {
			return TodoItem{}, err
		}
	}
	return s.getByID(id)
}

// QuickAddFromClipboard inspects the system clipboard (files -> image -> text) and creates a todo.
func (s *Service) QuickAddFromClipboard() (TodoItem, error) {
	if s.clipboard == nil {
		return TodoItem{}, errors.New("当前环境暂不支持直接读取系统剪贴板，可在待办输入框内直接 Ctrl/Cmd+V 粘贴文字或截图")
	}

	if files, err := s.clipboard.ReadFiles(); err == nil && len(files) > 0 {
		atts := make([]AttachmentInput, 0, len(files))
		for _, p := range files {
			if strings.TrimSpace(p) != "" {
				atts = append(atts, AttachmentInput{Target: p})
			}
		}
		if len(atts) > 0 {
			title := fmt.Sprintf("处理文件：%s", filepath.Base(atts[0].Target))
			if len(atts) > 1 {
				title = fmt.Sprintf("处理 %d 个文件（%s 等）", len(atts), filepath.Base(atts[0].Target))
			}
			return s.QuickAdd(QuickAddRequest{
				Title:       title,
				SourceType:  "clipboard",
				Attachments: atts,
			})
		}
	}

	if pngBytes, err := s.clipboard.ReadPNG(); err == nil && len(pngBytes) > 0 {
		b64 := base64.StdEncoding.EncodeToString(pngBytes)
		return s.QuickAdd(QuickAddRequest{
			Title:      fmt.Sprintf("截图待办 %s", time.Now().Format("15:04")),
			SourceType: "clipboard",
			Attachments: []AttachmentInput{
				{Kind: "image", Label: "剪贴板截图.png", ImageBase64: b64},
			},
		})
	}

	if text, err := s.clipboard.ReadText(); err == nil && strings.TrimSpace(text) != "" {
		trimmed := strings.TrimSpace(text)
		req := QuickAddRequest{
			Title:      trimmed,
			SourceType: "clipboard",
		}
		if isURL(trimmed) {
			req.Title = "查看链接：" + trimmed
			req.Attachments = []AttachmentInput{{Kind: "url", Label: trimmed, Target: trimmed}}
		}
		return s.QuickAdd(req)
	}

	return TodoItem{}, errors.New("剪贴板为空，请先复制文字、截图或文件后再试")
}

// List returns todos filtered by status ("all" | "todo" | "done") and optional fuzzy/pinyin query.
// Uses single-pass attachment batch loading (zero N+1 queries) via the WAL reader pool.
func (s *Service) List(filter, query string) (Summary, error) {
	rdb := s.store.ReadDB()
	var todoCnt, doneCnt int
	if cRows, err := rdb.Query(`SELECT status, COUNT(1) FROM todos GROUP BY status`); err == nil {
		for cRows.Next() {
			var st string
			var cnt int
			if cRows.Scan(&st, &cnt) == nil {
				if st == "todo" {
					todoCnt = cnt
				} else if st == "done" {
					doneCnt = cnt
				}
			}
		}
		_ = cRows.Close()
	}

	sqlStr := `
SELECT id, title, note, status, source_type, source_ref, created_at, completed_at
FROM todos`
	var args []any
	switch filter {
	case "todo", "done":
		sqlStr += ` WHERE status = ?`
		args = append(args, filter)
	}
	sqlStr += ` ORDER BY CASE status WHEN 'todo' THEN 0 ELSE 1 END, created_at DESC`

	rows, err := rdb.Query(sqlStr, args...)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()

	all := make([]TodoItem, 0)
	for rows.Next() {
		var item TodoItem
		if err := rows.Scan(&item.ID, &item.Title, &item.Note, &item.Status, &item.SourceType, &item.SourceRef, &item.CreatedAt, &item.CompletedAt); err != nil {
			return Summary{}, err
		}
		all = append(all, item)
	}
	if err := rows.Err(); err != nil {
		return Summary{}, err
	}

	attByTodo := make(map[string][]Attachment, len(all))
	if len(all) > 0 {
		aRows, err := rdb.Query(`
SELECT id, todo_id, kind, label, target, managed, created_at
FROM todo_attachments
ORDER BY created_at ASC`)
		if err != nil {
			return Summary{}, err
		}
		for aRows.Next() {
			var a Attachment
			var managedInt int
			if err := aRows.Scan(&a.ID, &a.TodoID, &a.Kind, &a.Label, &a.Target, &managedInt, &a.CreatedAt); err != nil {
				_ = aRows.Close()
				return Summary{}, err
			}
			a.Managed = managedInt == 1
			attByTodo[a.TodoID] = append(attByTodo[a.TodoID], s.hydrateAttachment(a))
		}
		if err := aRows.Err(); err != nil {
			_ = aRows.Close()
			return Summary{}, err
		}
		_ = aRows.Close()
	}

	qLower, qCompact := pinyin.NormalizeQuery(query)
	out := make([]TodoItem, 0, len(all))
	for i := range all {
		atts := attByTodo[all[i].ID]
		if atts == nil {
			atts = []Attachment{}
		}
		all[i].Attachments = atts
		if qLower != "" {
			var sb strings.Builder
			sb.WriteString(all[i].Title)
			sb.WriteByte(' ')
			sb.WriteString(all[i].Note)
			for _, a := range atts {
				sb.WriteByte(' ')
				sb.WriteString(a.Label)
			}
			built := pinyin.Build(sb.String())
			if pinyin.MatchScoreNormalized(&built, qLower, qCompact) == 0 {
				continue
			}
		}
		out = append(out, all[i])
	}

	return Summary{
		Items:     out,
		TodoCount: todoCnt,
		DoneCount: doneCnt,
	}, nil
}

// ToggleStatus flips a todo between "todo" and "done".
func (s *Service) ToggleStatus(id string) (TodoItem, error) {
	var curStatus string
	if err := s.store.DB().QueryRow(`SELECT status FROM todos WHERE id = ?`, id).Scan(&curStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TodoItem{}, errors.New("未找到指定待办")
		}
		return TodoItem{}, err
	}
	nextStatus := "done"
	completedAt := time.Now().Unix()
	if curStatus == "done" {
		nextStatus = "todo"
		completedAt = 0
	}

	s.mu.Lock()
	_, err := s.store.DB().Exec(`UPDATE todos SET status = ?, completed_at = ? WHERE id = ?`, nextStatus, completedAt, id)
	s.mu.Unlock()
	if err != nil {
		return TodoItem{}, err
	}
	return s.getByID(id)
}

// AddAttachment attaches a pasted image, real local file, or URL to an existing todo.
func (s *Service) AddAttachment(todoID string, req AttachmentInput) (Attachment, error) {
	var exists int
	if err := s.store.DB().QueryRow(`SELECT COUNT(1) FROM todos WHERE id = ?`, todoID).Scan(&exists); err != nil || exists == 0 {
		return Attachment{}, errors.New("未找到对应待办")
	}

	attID := newID("att")
	now := time.Now().Unix()
	var kind, label, target string
	managed := 0

	if strings.TrimSpace(req.ImageBase64) != "" {
		rawBytes, ext, err := decodeImageBase64(req.ImageBase64)
		if err != nil {
			return Attachment{}, err
		}
		if len(rawBytes) > 15*1024*1024 {
			return Attachment{}, errors.New("单张粘贴图片不能超过 15 MB")
		}
		filePath := filepath.Join(s.attachDir, attID+ext)
		if err := os.WriteFile(filePath, rawBytes, 0o644); err != nil {
			return Attachment{}, fmt.Errorf("保存截图失败：%w", err)
		}
		kind = "image"
		label = strings.TrimSpace(req.Label)
		if label == "" {
			label = "图片_" + time.Now().Format("150405") + ext
		}
		target = filePath
		managed = 1
	} else {
		rawTarget := strings.TrimSpace(req.Target)
		if rawTarget == "" {
			return Attachment{}, errors.New("附件路径或链接不能为空")
		}
		if isURL(rawTarget) || req.Kind == "url" {
			if !isURL(rawTarget) {
				return Attachment{}, errors.New("链接附件仅支持 http:// 或 https:// 协议")
			}
			kind = "url"
			target = rawTarget
			label = strings.TrimSpace(req.Label)
			if label == "" {
				label = rawTarget
			}
		} else {
			if strings.HasPrefix(rawTarget, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					rawTarget = filepath.Join(home, rawTarget[2:])
				}
			}
			abs, err := filepath.Abs(rawTarget)
			if err != nil {
				return Attachment{}, fmt.Errorf("无效文件路径：%w", err)
			}
			if _, err := os.Stat(abs); err != nil {
				return Attachment{}, fmt.Errorf("文件不存在或无法访问：%w", err)
			}
			target = filepath.Clean(abs)
			label = strings.TrimSpace(req.Label)
			if label == "" {
				label = filepath.Base(target)
			}
			kind = strings.TrimSpace(req.Kind)
			if kind == "" {
				if _, isImg := imageExts[strings.ToLower(filepath.Ext(target))]; isImg {
					kind = "image"
				} else {
					kind = "file"
				}
			}
		}
	}

	s.mu.Lock()
	_, err := s.store.DB().Exec(`
INSERT INTO todo_attachments(id, todo_id, kind, label, target, managed, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		attID, todoID, kind, label, target, managed, now)
	s.mu.Unlock()
	if err != nil {
		if managed == 1 {
			_ = os.Remove(target)
		}
		return Attachment{}, err
	}

	return s.hydrateAttachment(Attachment{
		ID:        attID,
		TodoID:    todoID,
		Kind:      kind,
		Label:     label,
		Target:    target,
		Managed:   managed == 1,
		CreatedAt: now,
	}), nil
}

// RemoveAttachment deletes one attachment record; only removes managed screenshot copies,
// NEVER deleting real user disk files (managed=0).
func (s *Service) RemoveAttachment(attachmentID string) error {
	var target string
	var managed int
	err := s.store.DB().QueryRow(`SELECT target, managed FROM todo_attachments WHERE id = ?`, attachmentID).Scan(&target, &managed)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("未找到指定附件")
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	_, err = s.store.DB().Exec(`DELETE FROM todo_attachments WHERE id = ?`, attachmentID)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if managed == 1 && target != "" {
		_ = os.Remove(target)
	}
	return nil
}

// Delete removes a todo item and cleans up only its managed screenshot copies (never user files).
func (s *Service) Delete(id string) error {
	atts, _ := s.listAttachments(id)

	s.mu.Lock()
	res, err := s.store.DB().Exec(`DELETE FROM todos WHERE id = ?`, id)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("未找到指定待办")
	}
	for _, a := range atts {
		if a.Managed && a.Target != "" {
			_ = os.Remove(a.Target)
		}
	}
	return nil
}

// OpenAttachment opens the attached file or URL via the OS default handler.
func (s *Service) OpenAttachment(attachmentID string) error {
	var kind, target string
	if err := s.store.DB().QueryRow(`SELECT kind, target FROM todo_attachments WHERE id = ?`, attachmentID).Scan(&kind, &target); err != nil {
		return errors.New("未找到指定附件")
	}
	if kind != "url" {
		if _, err := os.Stat(target); err != nil {
			return fmt.Errorf("关联文件已不在原路径：%s", target)
		}
	}
	s.mu.Lock()
	hook := s.onOpenAction
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return openOS(target)
}

// RevealAttachment highlights a local file attachment inside Finder / Explorer.
func (s *Service) RevealAttachment(attachmentID string) error {
	var kind, target string
	if err := s.store.DB().QueryRow(`SELECT kind, target FROM todo_attachments WHERE id = ?`, attachmentID).Scan(&kind, &target); err != nil {
		return errors.New("未找到指定附件")
	}
	if kind == "url" {
		return openOS(target)
	}
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("关联文件已不在原路径：%s", target)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", target).Start()
	case "windows":
		return exec.Command("explorer", "/select,", target).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(target)).Start()
	}
}

// AttachmentBytesByURL reads registered local attachment image bytes straight from disk
// without loopback HTTP round-trips (enforcing the same database ID allowlist).
func (s *Service) AttachmentBytesByURL(previewURL string) ([]byte, bool) {
	const marker = "/attachments/"
	pos := strings.Index(previewURL, marker)
	if pos < 0 {
		return nil, false
	}
	attID := previewURL[pos+len(marker):]
	if q := strings.IndexByte(attID, '?'); q >= 0 {
		attID = attID[:q]
	}
	attID = strings.TrimSpace(attID)
	if attID == "" || strings.ContainsAny(attID, "/\\.") {
		return nil, false
	}
	var kind, target string
	err := s.store.ReadDB().QueryRow(`SELECT kind, target FROM todo_attachments WHERE id = ?`, attID).Scan(&kind, &target)
	if err != nil || kind == "url" {
		return nil, false
	}
	data, err := os.ReadFile(target)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// handleServeAttachment serves ONLY registered image/file attachments by database ID
// (strictly preventing arbitrary filesystem path reads).
func (s *Service) handleServeAttachment(w http.ResponseWriter, r *http.Request) {
	attID := strings.TrimPrefix(r.URL.Path, "/attachments/")
	attID = strings.TrimSpace(attID)
	if attID == "" || strings.ContainsAny(attID, "/\\.") {
		http.NotFound(w, r)
		return
	}
	var kind, target string
	err := s.store.ReadDB().QueryRow(`SELECT kind, target FROM todo_attachments WHERE id = ?`, attID).Scan(&kind, &target)
	if err != nil || kind == "url" {
		http.NotFound(w, r)
		return
	}
	if _, err := os.Stat(target); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, target)
}

func (s *Service) getByID(id string) (TodoItem, error) {
	var item TodoItem
	err := s.store.DB().QueryRow(`
SELECT id, title, note, status, source_type, source_ref, created_at, completed_at
FROM todos WHERE id = ?`, id).Scan(
		&item.ID, &item.Title, &item.Note, &item.Status, &item.SourceType, &item.SourceRef, &item.CreatedAt, &item.CompletedAt,
	)
	if err != nil {
		return TodoItem{}, err
	}
	atts, err := s.listAttachments(item.ID)
	if err != nil {
		return TodoItem{}, err
	}
	item.Attachments = atts
	return item, nil
}

func (s *Service) listAttachments(todoID string) ([]Attachment, error) {
	rows, err := s.store.DB().Query(`
SELECT id, todo_id, kind, label, target, managed, created_at
FROM todo_attachments
WHERE todo_id = ?
ORDER BY created_at ASC`, todoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Attachment, 0)
	for rows.Next() {
		var a Attachment
		var managedInt int
		if err := rows.Scan(&a.ID, &a.TodoID, &a.Kind, &a.Label, &a.Target, &managedInt, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Managed = managedInt == 1
		out = append(out, s.hydrateAttachment(a))
	}
	return out, rows.Err()
}

func (s *Service) hydrateAttachment(a Attachment) Attachment {
	if a.Kind == "url" {
		a.Exists = true
		return a
	}
	_, err := os.Stat(a.Target)
	a.Exists = err == nil
	if a.Kind == "image" && a.Exists && s.media != nil {
		a.PreviewURL = fmt.Sprintf("%s/attachments/%s?token=%s", s.media.BaseURL(), a.ID, s.media.Token())
	}
	return a
}

func decodeImageBase64(input string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(input)
	ext := ".png"
	if strings.HasPrefix(trimmed, "data:") {
		parts := strings.SplitN(trimmed, ",", 2)
		if len(parts) != 2 {
			return nil, "", errors.New("图片数据格式无效")
		}
		meta := strings.ToLower(parts[0])
		switch {
		case strings.Contains(meta, "image/jpeg"), strings.Contains(meta, "image/jpg"):
			ext = ".jpg"
		case strings.Contains(meta, "image/webp"):
			ext = ".webp"
		case strings.Contains(meta, "image/gif"):
			ext = ".gif"
		}
		trimmed = parts[1]
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("解析图片内容失败：%w", err)
	}
	if len(raw) == 0 {
		return nil, "", errors.New("图片内容为空")
	}
	return raw, ext, nil
}

func isURL(s string) bool {
	ls := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(ls, "http://") || strings.HasPrefix(ls, "https://")
}

func openOS(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// MyGoClipboard reads files, PNG images, or text via MyGo's native clipboard module.
type MyGoClipboard struct{}

func (MyGoClipboard) ReadFiles() ([]string, error) {
	return mygo.Clipboard.ReadFiles()
}

func (MyGoClipboard) ReadPNG() ([]byte, error) {
	return mygo.Clipboard.ReadFormat(transfer.PNG)
}

func (MyGoClipboard) ReadText() (string, error) {
	b, err := mygo.Clipboard.ReadFormat(transfer.Text)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
