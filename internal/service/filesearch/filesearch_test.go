package filesearch

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/mybox/internal/store"
)

func mustWriteFile(t *testing.T, p string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func TestFileSearchScanQueryExcludesAndColdStartCache(t *testing.T) {
	rootDir := t.TempDir()
	mustWriteFile(t, filepath.Join(rootDir, "研发部", "2026预算方案.docx"), "budget")
	mustWriteFile(t, filepath.Join(rootDir, "研发部", "架构设计.pdf"), "arch")
	mustWriteFile(t, filepath.Join(rootDir, "设计稿", "首页海报.png"), "img")
	mustWriteFile(t, filepath.Join(rootDir, "node_modules", "ignored.js"), "skip")
	mustWriteFile(t, filepath.Join(rootDir, ".git", "config"), "skip")

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(st, Options{
		DefaultRoots: []string{rootDir},
		SkipAutoScan: true,
	})
	if err != nil {
		t.Fatalf("new filesearch: %v", err)
	}
	defer svc.Close()

	if err := svc.RebuildIndex(); err != nil {
		t.Fatalf("rebuild index: %v", err)
	}

	stats := svc.GetStats()
	if stats.TotalFiles != 3 || stats.TotalDirs != 2 {
		t.Fatalf("expected 3 files & 2 dirs (excluding node_modules/.git), got %+v", stats)
	}

	// 1. Pinyin initials search: "ysfa" -> 2026预算方案.docx
	r1 := svc.Search(SearchQuery{Query: "ysfa"})
	if len(r1.Items) != 1 || r1.Items[0].Name != "2026预算方案.docx" {
		t.Fatalf("pinyin abbr search failed: %+v", r1.Items)
	}

	// 2. Everything-style ext filter: "ext:pdf"
	r2 := svc.Search(SearchQuery{Query: "ext:pdf"})
	if len(r2.Items) != 1 || r2.Items[0].Name != "架构设计.pdf" {
		t.Fatalf("ext:pdf search failed: %+v", r2.Items)
	}

	// 3. Kind filter: image -> 首页海报.png
	r3 := svc.Search(SearchQuery{Query: "", Kind: "image"})
	if len(r3.Items) != 1 || r3.Items[0].Name != "首页海报.png" {
		t.Fatalf("kind=image search failed: %+v", r3.Items)
	}

	// 4. Dir-only filter: "dir: 研发"
	r4 := svc.Search(SearchQuery{Query: "dir: 研发"})
	if len(r4.Items) != 1 || !r4.Items[0].IsDir || r4.Items[0].Name != "研发部" {
		t.Fatalf("dir: filter failed: %+v", r4.Items)
	}

	// 5. Incremental event: create + remove without full rescan.
	newFile := filepath.Join(rootDir, "研发部", "月报_2026.xlsx")
	mustWriteFile(t, newFile, "report")
	root := stats.Roots[0]
	svc.ApplyEvents(root, []ChangeEvent{{Op: OpUpsert, Path: newFile}})
	r5 := svc.Search(SearchQuery{Query: "yb"})
	if len(r5.Items) == 0 || r5.Items[0].Name != "月报_2026.xlsx" {
		t.Fatalf("expected incremental upsert to appear immediately, got %+v", r5.Items)
	}
	_ = os.Remove(newFile)
	svc.ApplyEvents(root, []ChangeEvent{{Op: OpRemove, Path: newFile}})
	r6 := svc.Search(SearchQuery{Query: "月报_2026"})
	if len(r6.Items) != 0 {
		t.Fatalf("expected deleted file removed from index, got %+v", r6.Items)
	}

	// 6. Cold-start cache reload: new Service against same SQLite must have entries immediately without rescan.
	svc2, err := New(st, Options{SkipAutoScan: true})
	if err != nil {
		t.Fatalf("reload filesearch: %v", err)
	}
	defer svc2.Close()
	rCached := svc2.Search(SearchQuery{Query: "jgsj"})
	if len(rCached.Items) != 1 || rCached.Items[0].Name != "架构设计.pdf" {
		t.Fatalf("expected cold-start SQLite cache hit for 'jgsj', got %+v", rCached.Items)
	}
}

func TestFileSearch10kLatency(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(st, Options{DefaultRoots: []string{t.TempDir()}, SkipAutoScan: true})
	if err != nil {
		t.Fatalf("new filesearch: %v", err)
	}
	defer svc.Close()

	// Seed 10,000 realistic entries directly into in-memory index to benchmark pure query speed.
	entries := make([]*indexedEntry, 0, 10000)
	byPath := make(map[string]*indexedEntry, 10000)
	for i := range 10000 {
		name := fmt.Sprintf("project_report_%05d.docx", i)
		if i == 7777 {
			name = "年度财务决算_v2.pdf"
		}
		full := fmt.Sprintf("/workspace/dept_%02d/%s", i%20, name)
		e := buildEntry(full, name, filepath.Dir(full), false, int64(1024+i), time.Now().Unix(), "r1")
		entries = append(entries, e)
		byPath[full] = e
	}
	svc.mu.Lock()
	svc.entries = entries
	svc.byPath = byPath
	svc.totalFiles = len(entries)
	svc.mu.Unlock()

	res := svc.Search(SearchQuery{Query: "cwjs ext:pdf"})
	if len(res.Items) != 1 || res.Items[0].Name != "年度财务决算_v2.pdf" {
		t.Fatalf("expected hit for 'cwjs ext:pdf', got %+v", res.Items)
	}
	// Under -race detector overhead is ~3-5x normal; keep generous 100ms bound for race, real runtime is <5ms.
	if res.ElapsedMs > 100 {
		t.Fatalf("10k search too slow: %.2f ms", res.ElapsedMs)
	}
	t.Logf("10,000-entry search latency (with -race if enabled): %.3f ms", res.ElapsedMs)
}
