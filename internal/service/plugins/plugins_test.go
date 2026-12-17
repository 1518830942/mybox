package plugins

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/store"
)

func TestPluginSystemLifecyclePermissionsKVAndFloating(t *testing.T) {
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

	todoSvc, err := todo.New(st, m, nil)
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}

	builtin := fstest.MapFS{
		"demo-note/plugin.json": {Data: []byte(`{
			"id": "demo-note",
			"name": "示例便签",
			"version": "1.0.0",
			"description": "测试内置插件",
			"main": "index.html",
			"permissions": ["storage", "floatingWindow", "todo", "http:127.0.0.1"],
			"features": [{"code": "note", "explain": "打开示例便签", "cmds": ["便签", "bq"]}]
		}`)},
		"demo-note/index.html": {Data: []byte(`<!doctype html><html><head><title>Demo</title></head><body>ok</body></html>`)},
	}

	svc, err := New(st, m, todoSvc, Options{BuiltinFS: builtin})
	if err != nil {
		t.Fatalf("new plugins service: %v", err)
	}

	// 1. Builtin plugin loaded & matches pinyin/cmd "bq" and "bianqian".
	list := svc.List()
	if len(list) != 1 || list[0].Manifest.ID != "demo-note" {
		t.Fatalf("unexpected plugin list: %+v", list)
	}
	if matches := svc.SearchCommands("bq"); len(matches) != 1 || matches[0].PluginID != "demo-note" {
		t.Fatalf("expected command match for 'bq', got %+v", matches)
	}

	// 2. HTML asset automatically injects plugin-sdk.js and enforces token + blocks traversal.
	resp, err := http.Get(list[0].MainURL)
	if err != nil {
		t.Fatalf("fetch plugin html: %v", err)
	}
	htmlBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(htmlBody), "/plugin-sdk.js?token=") {
		t.Fatalf("expected injected SDK script in plugin HTML, status=%d body=%s", resp.StatusCode, string(htmlBody))
	}

	respTrav, err := http.Get(m.BaseURL() + "/plugins/demo-note/..%2F..%2Fmybox.db?token=" + m.Token())
	if err != nil {
		t.Fatalf("traversal req: %v", err)
	}
	respTrav.Body.Close()
	if respTrav.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on traversal, got %d", respTrav.StatusCode)
	}

	// 3. Per-plugin isolated KV storage.
	if err := svc.StorageSet("demo-note", "draft", "hello-plugin"); err != nil {
		t.Fatalf("StorageSet: %v", err)
	}
	gotVal, err := svc.StorageGet("demo-note", "draft")
	if err != nil || gotVal != "hello-plugin" {
		t.Fatalf("StorageGet got %q err=%v", gotVal, err)
	}

	// 4. HTTP permission allowlist: 127.0.0.1 allowed, example.com blocked.
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxy-ok"))
	}))
	defer echoSrv.Close()

	httpRes, err := svc.PluginHTTPRequest("demo-note", HTTPRequest{URL: echoSrv.URL, DirectCN: true})
	if err != nil || httpRes.Body != "proxy-ok" {
		t.Fatalf("allowed PluginHTTPRequest failed: %+v err=%v", httpRes, err)
	}
	if _, err := svc.PluginHTTPRequest("demo-note", HTTPRequest{URL: "https://example.com"}); err == nil {
		t.Fatalf("expected unpermitted host example.com to be rejected")
	}

	// 5. Floating window lifecycle + cross-window messaging.
	fw, err := svc.CreateFloatingWindow("demo-note", FloatingWindowOptions{
		ID: "demo-float", Entry: "index.html", Title: "悬浮便签", Width: 320, Height: 180, AlwaysOnTop: true,
	})
	if err != nil || fw.ID != "demo-float" || fw.Width != 320 {
		t.Fatalf("CreateFloatingWindow failed: %+v err=%v", fw, err)
	}
	msg := svc.PostWindowMessage("demo-float", "sync-note", map[string]string{"text": "hi"})
	polled := svc.PollWindowMessages("demo-float", 0)
	if len(polled) != 1 || polled[0].Seq != msg.Seq {
		t.Fatalf("expected 1 polled message, got %+v", polled)
	}

	// 6. Install external plugin from local folder, then disable & uninstall.
	extDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(extDir, "plugin.json"), []byte(`{
		"id": "ext-calc",
		"name": "外部计算器",
		"version": "1.0.0",
		"description": "测试外部安装",
		"main": "index.html",
		"permissions": ["storage"],
		"features": [{"code": "calc", "explain": "快捷计算", "cmds": ["calc"]}]
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(extDir, "index.html"), []byte("<html><body>calc</body></html>"), 0o644)

	installed, err := svc.InstallFromDir(extDir)
	if err != nil || installed.Manifest.ID != "ext-calc" || installed.IsBuiltin {
		t.Fatalf("InstallFromDir failed: %+v err=%v", installed, err)
	}
	// Permission denial for ext-calc trying floatingWindow (undeclared).
	if _, err := svc.CreateFloatingWindow("ext-calc", FloatingWindowOptions{ID: "x", Entry: "index.html"}); err == nil {
		t.Fatalf("expected undeclared floatingWindow permission to be rejected")
	}
	if err := svc.Uninstall("ext-calc"); err != nil {
		t.Fatalf("Uninstall external plugin failed: %v", err)
	}
	if err := svc.Uninstall("demo-note"); err == nil {
		t.Fatalf("expected builtin plugin uninstall to be rejected")
	}
}
