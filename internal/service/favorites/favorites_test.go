package favorites

import (
	"testing"
	"time"

	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

type stubScanner struct {
	opened map[string]string
	items  map[string][]RawScannedItem
}

func (s *stubScanner) Open(platform, targetURL, title string) error {
	if s.opened == nil {
		s.opened = make(map[string]string)
	}
	s.opened[platform] = targetURL
	return nil
}

func (s *stubScanner) Scan(platform, extractorJS string) ([]RawScannedItem, error) {
	return s.items[platform], nil
}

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

	sc := &stubScanner{
		items: map[string][]RawScannedItem{
			"zhihu": {
				{Title: "Go 并发调度原理深度解析", Author: "知乎作者A", URL: "https://www.zhihu.com/question/123456?utm_source=share"},
			},
		},
	}

	svc := New(st, todoSvc, Options{
		Scanner:          sc,
		DisableMetaFetch: true,
	})

	// 1. Import mixed Douyin + Xiaohongshu share text.
	rawText := `
周末一定要学的极简收纳技巧 https://v.douyin.com/iAbCdEf/?enter_from=share
Mac 效率神器配置指南 https://www.xiaohongshu.com/explore/65abc123?xsec_token=temp123
`
	imp, err := svc.ImportTextOrLinks(rawText)
	if err != nil || imp.Added != 2 || imp.Skipped != 0 {
		t.Fatalf("ImportTextOrLinks failed: %+v err=%v", imp, err)
	}

	// 2. Re-importing same Xiaohongshu link with DIFFERENT tracking token must deduplicate cleanly.
	impDup, err := svc.ImportTextOrLinks("https://www.xiaohongshu.com/explore/65abc123?xsec_token=another_token")
	if err != nil || impDup.Added != 0 || impDup.Skipped != 1 {
		t.Fatalf("expected idempotent dedup (added=0, skipped=1), got %+v err=%v", impDup, err)
	}

	// 3. Simulated WebView DOM scan for Zhihu.
	if err := svc.OpenScanner("zhihu"); err != nil {
		t.Fatalf("OpenScanner zhihu: %v", err)
	}
	scanRes, err := svc.ScanActiveWindow("zhihu")
	if err != nil || scanRes.Added != 1 {
		t.Fatalf("ScanActiveWindow zhihu failed: %+v err=%v", scanRes, err)
	}

	// 4. Bookmark HTML import with platform filtering.
	bmHTML := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
  <DT><A HREF="https://zhuanlan.zhihu.com/p/998877">SQLite WAL 模式源码笔记</A>
  <DT><A HREF="https://news.ycombinator.com/">Hacker News</A>
</DL>`
	bmRes, err := svc.ImportBookmarkHTML(bmHTML, true)
	if err != nil || bmRes.Added != 1 {
		t.Fatalf("ImportBookmarkHTML (onlyCN=true) expected 1, got %+v err=%v", bmRes, err)
	}

	// 5. Simulate 10 days passing -> items become stale (吃灰).
	svc.nowFunc = func() time.Time { return time.Now().Add(10 * 24 * time.Hour) }
	listRes, err := svc.List(ListFilter{Status: "stale"})
	if err != nil || listRes.StaleCount != 4 || len(listRes.Items) != 4 || listRes.Spotlight == nil {
		t.Fatalf("expected 4 stale favorites + spotlight, got %+v err=%v", listRes, err)
	}

	// 6. Mark one read and confirm re-scanning does NOT reset read status back to unread.
	zhItem := scanRes.Items[0]
	if _, err := svc.MarkStatus(zhItem.ID, "read"); err != nil {
		t.Fatalf("MarkStatus read: %v", err)
	}
	if reScan, err := svc.ScanActiveWindow("zhihu"); err != nil || reScan.Skipped != 1 {
		t.Fatalf("expected re-scan skip, got %+v err=%v", reScan, err)
	}
	after, err := svc.getByID(zhItem.ID)
	if err != nil || after.Status != "read" {
		t.Fatalf("read status must be preserved across re-scan, got %+v", after)
	}

	// 7. Convert an unread favorite directly into a Todo item with URL attachment.
	createdTodo, err := svc.SendToTodo(imp.Items[0].ID)
	if err != nil || len(createdTodo.Attachments) != 1 || createdTodo.Attachments[0].Kind != "url" {
		t.Fatalf("SendToTodo failed: %+v err=%v", createdTodo, err)
	}
}
