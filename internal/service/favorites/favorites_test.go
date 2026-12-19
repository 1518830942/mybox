package favorites

import (
	"testing"
	"time"

	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

func TestFavoritesImportDedupStaleAndSendToTodo(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	todoSvc, err := todo.New(st, nil, nil)
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}

	svc := New(st, todoSvc, Options{
		DisableMetaFetch: true,
	})

	// 1. Import mixed Douyin + Xiaohongshu + Zhihu share text.
	rawText := `
周末一定要学的极简收纳技巧 https://v.douyin.com/iAbCdEf/?enter_from=share
Mac 效率神器配置指南 https://www.xiaohongshu.com/explore/65abc123?xsec_token=temp123
Go 并发调度原理深度解析 https://www.zhihu.com/question/123456?utm_source=share
`
	imp, err := svc.ImportTextOrLinks(rawText)
	if err != nil || imp.Added != 3 || imp.Skipped != 0 {
		t.Fatalf("ImportTextOrLinks failed: %+v err=%v", imp, err)
	}

	// 2. Re-importing same Xiaohongshu link with DIFFERENT tracking token must deduplicate cleanly.
	impDup, err := svc.ImportTextOrLinks("https://www.xiaohongshu.com/explore/65abc123?xsec_token=another_token")
	if err != nil || impDup.Added != 0 || impDup.Skipped != 1 {
		t.Fatalf("expected idempotent dedup (added=0, skipped=1), got %+v err=%v", impDup, err)
	}

	// 3. Bookmark HTML import with platform filtering.
	bmHTML := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
  <DT><A HREF="https://zhuanlan.zhihu.com/p/998877">SQLite WAL 模式源码笔记</A>
  <DT><A HREF="https://news.ycombinator.com/">Hacker News</A>
</DL>`
	bmRes, err := svc.ImportBookmarkHTML(bmHTML, true)
	if err != nil || bmRes.Added != 1 {
		t.Fatalf("ImportBookmarkHTML (onlyCN=true) expected 1, got %+v err=%v", bmRes, err)
	}

	// 4. Simulate 10 days passing -> items become stale (吃灰).
	svc.nowFunc = func() time.Time { return time.Now().Add(10 * 24 * time.Hour) }
	listRes, err := svc.List(ListFilter{Status: "stale"})
	if err != nil || listRes.StaleCount != 4 || len(listRes.Items) != 4 || listRes.Spotlight == nil {
		t.Fatalf("expected 4 stale favorites + spotlight, got %+v err=%v", listRes, err)
	}

	// 5. Mark one read and confirm re-importing does NOT reset read status back to unread.
	zhItem := bmRes.Items[0]
	if _, err := svc.MarkStatus(zhItem.ID, "read"); err != nil {
		t.Fatalf("MarkStatus read: %v", err)
	}
	if reImp, err := svc.ImportBookmarkHTML(bmHTML, true); err != nil || reImp.Skipped != 1 {
		t.Fatalf("expected re-import skip, got %+v err=%v", reImp, err)
	}
	after, err := svc.getByID(zhItem.ID)
	if err != nil || after.Status != "read" {
		t.Fatalf("read status must be preserved across re-import, got %+v", after)
	}

	// 6. Convert an unread favorite directly into a Todo item with URL attachment.
	createdTodo, err := svc.SendToTodo(imp.Items[0].ID)
	if err != nil || len(createdTodo.Attachments) != 1 || createdTodo.Attachments[0].Kind != "url" {
		t.Fatalf("SendToTodo failed: %+v err=%v", createdTodo, err)
	}
}

func TestFavoritesDeleteAndRestoreRoundTrip(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, Options{DisableMetaFetch: true})

	imp, err := svc.ImportTextOrLinks("Go 调度器源码解析 https://www.zhihu.com/question/556677?utm_source=test")
	if err != nil || len(imp.Items) != 1 {
		t.Fatalf("import failed: %+v err=%v", imp, err)
	}
	orig := imp.Items[0]

	// Populate rich fields to verify full column preservation across Delete -> Restore.
	orig.Author = "Go 内核研习社"
	orig.CoverURL = "https://picx.zhimg.com/cover.png"
	orig.Note = "周末精读"
	orig.Status = "read"
	orig.CollectedAt = 1700000000
	orig.LastRemindedAt = 1700500000
	if _, err := st.DB().Exec(`
UPDATE favorites
SET author = ?, cover_url = ?, note = ?, status = ?, collected_at = ?, last_reminded_at = ?
WHERE id = ?`,
		orig.Author, orig.CoverURL, orig.Note, orig.Status, orig.CollectedAt, orig.LastRemindedAt, orig.ID); err != nil {
		t.Fatalf("update test fields: %v", err)
	}

	if err := svc.Delete(orig.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := svc.getByID(orig.ID); err == nil {
		t.Fatalf("expected deleted favorite to be missing before restore")
	}

	restored, err := svc.Restore(orig)
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.ID != orig.ID ||
		restored.Platform != orig.Platform ||
		restored.Title != orig.Title ||
		restored.Author != orig.Author ||
		restored.URL != orig.URL ||
		restored.CanonicalURL != orig.CanonicalURL ||
		restored.CoverURL != orig.CoverURL ||
		restored.Note != orig.Note ||
		restored.Status != orig.Status ||
		restored.CollectedAt != orig.CollectedAt ||
		restored.LastRemindedAt != orig.LastRemindedAt {
		t.Fatalf("restored favorite mismatch:\ngot:  %+v\nwant: %+v", restored, orig)
	}
}
