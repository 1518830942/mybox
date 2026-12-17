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
