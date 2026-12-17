package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/filesearch"
)

func BenchmarkNativeUIArrowKeyNavFiles80(b *testing.B) {
	// Build a lightweight App with 80 file search items to measure arrow-key frame latency.
	items := make([]filesearch.FileItem, 80)
	for i := range 80 {
		items[i] = filesearch.FileItem{
			Path:    fmt.Sprintf("/workspace/dept/project_report_%03d.pdf", i),
			Name:    fmt.Sprintf("project_report_%03d.pdf", i),
			Dir:     "/workspace/dept",
			Ext:     "pdf",
			Size:    4096 + int64(i)*100,
			ModTime: 1700000000 + int64(i),
			Score:   900 - i,
		}
	}
	app := New(Services{})
	app.tab.Set("files")
	app.fileResult.Set(filesearch.SearchResult{
		Items:        items,
		TotalMatched: 80,
		ElapsedMs:    0.01,
		Stats:        filesearch.IndexStats{TotalEntries: 100000, TotalFiles: 95000, TotalDirs: 5000},
	})

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		app.selectedIdx.Set(i % 80)
		tt.Frame()
	}
}
