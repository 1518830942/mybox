package plugins

import (
	"context"
	"os"
	"testing"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

func BenchmarkPluginDispatchActionRender(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	m, err := media.Start()
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close(context.Background())
	td, err := todo.New(st, m, nil)
	if err != nil {
		b.Fatal(err)
	}
	svc, err := New(st, m, td, Options{
		BuiltinFS: os.DirFS("../../../builtin-plugins"),
	})
	if err != nil {
		b.Fatal(err)
	}
	if _, err := svc.EnterPlugin("quick-notes", "quick-notes", ""); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := svc.DispatchInput("quick-notes", "hello world benchmark note"); err != nil {
			b.Fatal(err)
		}
	}
}
