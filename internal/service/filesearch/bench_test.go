package filesearch

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/mybox/internal/store"
)

func seedBenchService(b *testing.B, count int, persist bool) (*Service, *store.Store) {
	b.Helper()
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatalf("open store: %v", err)
	}
	svc, err := New(st, Options{
		DefaultRoots: []string{b.TempDir()},
		SkipAutoScan: true,
	})
	if err != nil {
		st.Close()
		b.Fatalf("new service: %v", err)
	}

	exts := []string{"go", "ts", "md", "pdf", "docx", "xlsx", "png", "jpg", "json", "yaml"}
	depts := []string{"研发部", "产品部", "财务部", "市场部", "设计中心", "ops", "backend", "mobile"}
	now := time.Now().Unix()

	entries := make([]*indexedEntry, 0, count)
	for i := range count {
		ext := exts[i%len(exts)]
		dept := depts[i%len(depts)]
		var name string
		switch {
		case i == count-77:
			name = "年度财务决算_v2.pdf"
		case i%5 == 0:
			name = fmt.Sprintf("季度项目方案_%06d.%s", i, ext)
		case i%7 == 0:
			name = fmt.Sprintf("会议纪要_%s_%06d.%s", dept, i, ext)
		default:
			name = fmt.Sprintf("service_module_%02d_handler_%06d.%s", i%30, i, ext)
		}
		dir := fmt.Sprintf("/workspace/%s/sub_%03d", dept, i%200)
		full := filepath.Join(dir, name)
		entries = append(entries, buildEntry(full, name, dir, false, int64(1024+i), now-int64(i%100000), "r1"))
	}

	svc.installEntriesForBench(entries)
	if persist {
		if err := svc.saveSnapshotForBench("r1", entries); err != nil {
			b.Fatalf("persist bench entries: %v", err)
		}
	}
	return svc, st
}

// installEntriesForBench replaces the in-memory index cleanly (updated as index structures evolve).
func (s *Service) installEntriesForBench(entries []*indexedEntry) {
	s.replaceAllEntries(entries)
}

func (s *Service) saveSnapshotForBench(rootID string, entries []*indexedEntry) error {
	s.mu.RLock()
	idx := s.idx
	s.mu.RUnlock()
	return s.writeIndexSnapshot(idx)
}

func BenchmarkSearch100k_ASCII(b *testing.B) {
	svc, st := seedBenchService(b, 100_000, false)
	defer st.Close()
	defer svc.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		res := svc.Search(SearchQuery{Query: "handler_0999", Limit: 80})
		if len(res.Items) == 0 {
			b.Fatal("expected hits")
		}
	}
}

func BenchmarkSearch100k_PinyinAndExt(b *testing.B) {
	svc, st := seedBenchService(b, 100_000, false)
	defer st.Close()
	defer svc.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		res := svc.Search(SearchQuery{Query: "cwjs ext:pdf", Limit: 80})
		if len(res.Items) != 1 {
			b.Fatalf("expected 1 hit, got %d", len(res.Items))
		}
	}
}

func BenchmarkSearch100k_EmptyQuery(b *testing.B) {
	svc, st := seedBenchService(b, 100_000, false)
	defer st.Close()
	defer svc.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		res := svc.Search(SearchQuery{Query: "", Limit: 80})
		if len(res.Items) != 80 {
			b.Fatalf("expected 80 hits, got %d", len(res.Items))
		}
	}
}

func BenchmarkDeleteSinglePath100k(b *testing.B) {
	svc, st := seedBenchService(b, 100_000, false)
	defer st.Close()
	defer svc.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		p := fmt.Sprintf("/workspace/bench_del_%d.txt", i)
		e := buildEntry(p, filepath.Base(p), "/workspace", false, 100, 1000, "r1")
		svc.mu.Lock()
		svc.idx.upsert(e)
		svc.mu.Unlock()

		svc.deletePath(p)
	}
}

func BenchmarkColdStartLoad20k(b *testing.B) {
	svc, st := seedBenchService(b, 20_000, true)
	svc.Close()
	defer st.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		reloaded, err := New(st, Options{SkipAutoScan: true})
		if err != nil {
			b.Fatalf("reload: %v", err)
		}
		if reloaded.GetStats().TotalEntries != 20_000 {
			b.Fatalf("expected 20000, got %d", reloaded.GetStats().TotalEntries)
		}
		reloaded.Close()
	}
}
