package todo

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/store"
)

type fakeClipboard struct {
	files []string
	png   []byte
	text  string
}

func (f *fakeClipboard) ReadFiles() ([]string, error) { return f.files, nil }
func (f *fakeClipboard) ReadPNG() ([]byte, error)     { return f.png, nil }
func (f *fakeClipboard) ReadText() (string, error)    { return f.text, nil }

// 1x1 transparent PNG bytes.
var tinyPNG = []byte{
	0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
	0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T',
	0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01,
	0x0d, 0x0a, 0x2d, 0xb4,
	0x00, 0x00, 0x00, 0x00, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,
}

func TestTodoLifecycleAttachmentsPreviewAndSafeDelete(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	m, err := media.Start()
	if err != nil {
		t.Fatalf("start media: %v", err)
	}
	defer m.Close(context.Background())

	userFile := filepath.Join(t.TempDir(), "合同终稿.pdf")
	if err := os.WriteFile(userFile, []byte("pdf-data"), 0o644); err != nil {
		t.Fatalf("write user file: %v", err)
	}

	clip := &fakeClipboard{text: "跟进客户验收清单"}
	svc, err := New(st, m, clip)
	if err != nil {
		t.Fatalf("new todo service: %v", err)
	}

	// 1. QuickAdd with pasted PNG screenshot + real local file reference.
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	item, err := svc.QuickAdd(QuickAddRequest{
		Title:      "核对报价单与现场照片",
		Note:       "下班前发邮件",
		SourceType: "manual",
		Attachments: []AttachmentInput{
			{Label: "现场截图.png", ImageBase64: dataURL},
			{Target: userFile},
		},
	})
	if err != nil {
		t.Fatalf("QuickAdd failed: %v", err)
	}
	if len(item.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %+v", item.Attachments)
	}
	imgAtt := item.Attachments[0]
	fileAtt := item.Attachments[1]
	if imgAtt.Kind != "image" || !imgAtt.Managed || imgAtt.PreviewURL == "" {
		t.Fatalf("unexpected image attachment: %+v", imgAtt)
	}
	if fileAtt.Kind != "file" || fileAtt.Managed || !fileAtt.Exists {
		t.Fatalf("unexpected file attachment: %+v", fileAtt)
	}

	// 2. Preview endpoint requires valid token and rejects path traversal.
	respUnauth, err := http.Get(m.BaseURL() + "/attachments/" + imgAtt.ID)
	if err != nil {
		t.Fatalf("unauth preview get: %v", err)
	}
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", respUnauth.StatusCode)
	}

	respTrav, err := http.Get(m.BaseURL() + "/attachments/..%2Fmybox.db?token=" + m.Token())
	if err != nil {
		t.Fatalf("traversal get: %v", err)
	}
	respTrav.Body.Close()
	if respTrav.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on traversal id, got %d", respTrav.StatusCode)
	}

	respOK, err := http.Get(imgAtt.PreviewURL)
	if err != nil {
		t.Fatalf("valid preview get: %v", err)
	}
	defer respOK.Body.Close()
	body, _ := io.ReadAll(respOK.Body)
	if respOK.StatusCode != http.StatusOK || len(body) != len(tinyPNG) {
		t.Fatalf("expected valid PNG preview, status=%d len=%d", respOK.StatusCode, len(body))
	}

	// 3. Toggle status todo -> done -> verify counts.
	doneItem, err := svc.ToggleStatus(item.ID)
	if err != nil || doneItem.Status != "done" || doneItem.CompletedAt == 0 {
		t.Fatalf("ToggleStatus failed: %+v err=%v", doneItem, err)
	}

	// 4. QuickAddFromClipboard creates a second active todo.
	clipItem, err := svc.QuickAddFromClipboard()
	if err != nil || clipItem.Title != "跟进客户验收清单" {
		t.Fatalf("QuickAddFromClipboard failed: %+v err=%v", clipItem, err)
	}

	sum, err := svc.List("all", "")
	if err != nil || sum.TodoCount != 1 || sum.DoneCount != 1 || len(sum.Items) != 2 {
		t.Fatalf("unexpected summary: %+v err=%v", sum, err)
	}

	// 5. Delete first todo -> cleans up managed screenshot, MUST NOT delete user's original PDF!
	if err := svc.Delete(item.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := os.Stat(imgAtt.Target); !os.IsNotExist(err) {
		t.Fatalf("expected managed screenshot copy to be cleaned up")
	}
	if _, err := os.Stat(userFile); err != nil {
		t.Fatalf("user's real file MUST NEVER be deleted: %v", err)
	}
}

type formatAwareClipboard struct {
	formats []string
	files   []string
	png     []byte
	text    string
	reads   int
}

func (f *formatAwareClipboard) AvailableFormats() []string { return f.formats }
func (f *formatAwareClipboard) ReadFiles() ([]string, error) {
	f.reads++
	return f.files, nil
}
func (f *formatAwareClipboard) ReadPNG() ([]byte, error) {
	f.reads++
	return f.png, nil
}
func (f *formatAwareClipboard) ReadText() (string, error) {
	f.reads++
	return f.text, nil
}

func TestTodoRestoreUndoAcrossTextFileURLAndManagedImage(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	m, err := media.Start()
	if err != nil {
		t.Fatalf("start media: %v", err)
	}
	defer m.Close(context.Background())

	userFile := filepath.Join(t.TempDir(), "需求说明书.md")
	if err := os.WriteFile(userFile, []byte("# spec"), 0o644); err != nil {
		t.Fatalf("write user file: %v", err)
	}

	svc, err := New(st, m, nil)
	if err != nil {
		t.Fatalf("new todo service: %v", err)
	}

	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	orig, err := svc.QuickAdd(QuickAddRequest{
		Title:      "评审核心方案",
		Note:       "附带截图、文档和参考链接",
		SourceType: "vault",
		SourceRef:  "doc_123",
		Attachments: []AttachmentInput{
			{Label: "架构图.png", ImageBase64: dataURL},
			{Target: userFile},
			{Kind: "url", Label: "参考规范", Target: "https://example.com/rfc"},
		},
	})
	if err != nil {
		t.Fatalf("QuickAdd failed: %v", err)
	}
	orig, err = svc.ToggleStatus(orig.ID)
	if err != nil {
		t.Fatalf("ToggleStatus failed: %v", err)
	}
	imgTarget := orig.Attachments[0].Target

	// Delete removes the row and managed file from disk.
	if err := svc.Delete(orig.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := os.Stat(imgTarget); !os.IsNotExist(err) {
		t.Fatalf("expected managed screenshot removed on delete")
	}

	// Restore brings back identical metadata, status, timestamps, and all 3 attachments (including PNG bytes).
	restored, err := svc.Restore(orig)
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.ID != orig.ID || restored.Title != orig.Title || restored.Note != orig.Note ||
		restored.Status != "done" || restored.SourceType != "vault" || restored.SourceRef != "doc_123" ||
		restored.CreatedAt != orig.CreatedAt || restored.CompletedAt != orig.CompletedAt {
		t.Fatalf("restored todo metadata mismatch:\ngot:  %+v\nwant: %+v", restored, orig)
	}
	if len(restored.Attachments) != 3 {
		t.Fatalf("expected all 3 attachments restored, got %+v", restored.Attachments)
	}
	if !restored.Attachments[0].Exists || restored.Attachments[0].PreviewURL == "" {
		t.Fatalf("expected managed image attachment restored and previewable: %+v", restored.Attachments[0])
	}
	restoredBytes, err := os.ReadFile(imgTarget)
	if err != nil || len(restoredBytes) != len(tinyPNG) {
		t.Fatalf("expected managed image bytes restored on disk, len=%d err=%v", len(restoredBytes), err)
	}
	if !restored.Attachments[1].Exists || restored.Attachments[2].Kind != "url" {
		t.Fatalf("expected file and URL attachments restored: %+v", restored.Attachments)
	}
}

func TestIsConcealedClipboardFormats(t *testing.T) {
	concealedCases := [][]string{
		{"org.nspasteboard.ConcealedType", "public.utf8-plain-text"},
		{"org.nspasteboard.TransientType"},
		{"org.nspasteboard.AutoGeneratedType"},
		{"com.1password.item"},
		{"com.agilebits.onepassword7"},
		{"com.bitwarden.desktop.secret"},
		{"application/x-keepassxc-secret"},
		{"ExcludeClipboardContentFromMonitorProcessing"},
		{"CanIncludeInClipboardHistory"},
	}
	for _, fmts := range concealedCases {
		if !IsConcealedClipboardFormats(fmts) {
			t.Fatalf("expected concealed=true for formats %v", fmts)
		}
	}

	safeCases := [][]string{
		nil,
		{},
		{"public.utf8-plain-text", "public.html"},
		{"public.png", "public.tiff"},
		{"public.file-url"},
	}
	for _, fmts := range safeCases {
		if IsConcealedClipboardFormats(fmts) {
			t.Fatalf("expected concealed=false for formats %v", fmts)
		}
	}
}

func TestPeekClipboardPrivacyGuardAndClassification(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 1. Password-manager concealed clipboard MUST NOT read any content.
	secretClip := &formatAwareClipboard{
		formats: []string{"org.nspasteboard.ConcealedType", "public.utf8-plain-text"},
		text:    "super-secret-master-password",
	}
	svcSecret, err := New(st, nil, secretClip)
	if err != nil {
		t.Fatalf("new todo service: %v", err)
	}
	snap := svcSecret.PeekClipboard()
	if snap.Kind != "empty" || !snap.Concealed || snap.Text != "" {
		t.Fatalf("expected empty concealed snapshot, got %+v", snap)
	}
	if secretClip.reads != 0 {
		t.Fatalf("privacy violation: clipboard payload was read %d times despite concealed format", secretClip.reads)
	}

	// 2. Files take highest priority.
	clip := &formatAwareClipboard{
		formats: []string{"public.file-url", "public.utf8-plain-text"},
		files:   []string{"/tmp/report.pdf", "/tmp/budget.xlsx"},
		text:    "ignored when files present",
	}
	svc, err := New(st, nil, clip)
	if err != nil {
		t.Fatalf("new todo service: %v", err)
	}
	fSnap := svc.PeekClipboard()
	if fSnap.Kind != "files" || len(fSnap.Files) != 2 || fSnap.Fingerprint == "" || fSnap.Concealed {
		t.Fatalf("unexpected files snapshot: %+v", fSnap)
	}

	// 3. Image PNG when no files.
	clip.files = nil
	clip.png = tinyPNG
	imgSnap := svc.PeekClipboard()
	if imgSnap.Kind != "image" || len(imgSnap.ImagePNG) != len(tinyPNG) || imgSnap.Fingerprint == "" {
		t.Fatalf("unexpected image snapshot: %+v", imgSnap)
	}

	// 4. Share links (Douyin, Zhihu, Xiaohongshu).
	clip.png = nil
	for _, shareText := range []string{
		"极简桌面分享 https://v.douyin.com/iAbCdEf/",
		"深度好文 https://www.zhihu.com/question/123456",
		"笔记推荐 http://xhslink.com/a/xyz123",
	} {
		clip.text = shareText
		sSnap := svc.PeekClipboard()
		if sSnap.Kind != "share" || sSnap.Text != shareText || sSnap.Fingerprint == "" {
			t.Fatalf("expected share snapshot for %q, got %+v", shareText, sSnap)
		}
	}

	// 5. Generic http(s) URL.
	clip.text = "https://github.com/1518830942/mybox"
	uSnap := svc.PeekClipboard()
	if uSnap.Kind != "url" || uSnap.Fingerprint == "" {
		t.Fatalf("expected url snapshot, got %+v", uSnap)
	}
	uSnap2 := svc.PeekClipboard()
	if uSnap.Fingerprint != uSnap2.Fingerprint {
		t.Fatalf("expected deterministic fingerprint, got %q vs %q", uSnap.Fingerprint, uSnap2.Fingerprint)
	}

	// 6. Plain text.
	clip.text = "周三下午三点同步 v3.0.0 验收清单"
	tSnap := svc.PeekClipboard()
	if tSnap.Kind != "text" || tSnap.Fingerprint == "" || tSnap.Fingerprint == uSnap.Fingerprint {
		t.Fatalf("expected distinct text snapshot, got %+v", tSnap)
	}

	// 7. Empty clipboard.
	clip.text = "   "
	eSnap := svc.PeekClipboard()
	if eSnap.Kind != "empty" || eSnap.Concealed {
		t.Fatalf("expected empty snapshot, got %+v", eSnap)
	}
}
