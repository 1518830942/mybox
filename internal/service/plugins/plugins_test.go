package plugins

import (
	"context"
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

func TestPluginSystemGojaLifecyclePermissionsKVAndFloating(t *testing.T) {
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
			"version": "2.0.0",
			"description": "测试内置 Goja 插件",
			"main": "main.js",
			"permissions": ["storage", "floatingWindow", "todo", "http:127.0.0.1"],
			"features": [{"code": "note", "explain": "打开示例便签", "cmds": ["便签", "bq"]}]
		}`)},
		"demo-note/main.js": {Data: []byte(`
			var text = '';
			utools.onPluginEnter(function(ctx) {
				text = utools.dbStorage.getItem('draft') || (ctx.payload || '');
				utools.render({ title: '示例便签', status: 'ready', editor: { value: text } });
			});
			utools.onInput(function(v) {
				text = String(v || '');
				utools.dbStorage.setItem('draft', text);
				utools.render({ title: '示例便签', status: 'saved:' + text.length, editor: { value: text } });
			});
			utools.onAction(function(ev) {
				if (ev.actionId === 'to-todo') {
					utools.addTodo({ title: text || 'empty' });
					utools.render({ title: '示例便签', status: 'todo-added', editor: { value: text } });
				} else if (ev.actionId === 'float') {
					utools.openFloating({ id: 'demo-float', kind: 'editor', title: '悬浮便签', width: 320, height: 180, alwaysOnTop: true, text: text });
				}
			});
		`)},
	}

	svc, err := New(st, m, todoSvc, Options{BuiltinFS: builtin})
	if err != nil {
		t.Fatalf("new plugins service: %v", err)
	}

	// 1. Builtin plugin loaded & matches cmd "bq".
	list := svc.List()
	if len(list) != 1 || list[0].Manifest.ID != "demo-note" {
		t.Fatalf("unexpected plugin list: %+v", list)
	}
	if matches := svc.SearchCommands("bq"); len(matches) != 1 || matches[0].PluginID != "demo-note" {
		t.Fatalf("expected command match for 'bq', got %+v", matches)
	}

	// 2. Execute Goja JS plugin: enter -> input -> storage persistence -> addTodo -> openFloating.
	view, err := svc.EnterPlugin("demo-note", "note", "初始想法")
	if err != nil || view.Editor == nil || view.Editor.Value != "初始想法" {
		t.Fatalf("EnterPlugin failed: view=%+v err=%v", view, err)
	}

	view, err = svc.DispatchInput("demo-note", "已修改便签内容")
	if err != nil || !strings.HasPrefix(view.Status, "saved:") {
		t.Fatalf("DispatchInput failed: view=%+v err=%v", view, err)
	}
	gotVal, err := svc.StorageGet("demo-note", "draft")
	if err != nil || gotVal != "已修改便签内容" {
		t.Fatalf("StorageGet got %q err=%v", gotVal, err)
	}

	view, err = svc.DispatchAction("demo-note", "to-todo", "", "")
	if err != nil || view.Status != "todo-added" {
		t.Fatalf("DispatchAction to-todo failed: view=%+v err=%v", view, err)
	}
	todos, err := todoSvc.List("all", "")
	if err != nil || len(todos.Items) != 1 || todos.Items[0].Title != "已修改便签内容" {
		t.Fatalf("expected plugin-added todo, got %+v err=%v", todos, err)
	}

	if _, err := svc.DispatchAction("demo-note", "float", "", ""); err != nil {
		t.Fatalf("DispatchAction float failed: %v", err)
	}
	wins := svc.ListFloatingWindows()
	if len(wins) != 1 || wins[0].ID != "demo-float" || wins[0].Kind != "editor" {
		t.Fatalf("expected 1 editor floating window, got %+v", wins)
	}

	// 3. HTTP permission allowlist: 127.0.0.1 allowed, example.com blocked.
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

	// 4. Install external local JS plugin folder, verify permission isolation & uninstall.
	extDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(extDir, "plugin.json"), []byte(`{
		"id": "ext-calc",
		"name": "外部计算器",
		"version": "2.0.0",
		"description": "测试外部 JS 插件安装",
		"main": "main.js",
		"permissions": ["storage"],
		"features": [{"code": "calc", "explain": "快捷计算", "cmds": ["calc"]}]
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(extDir, "main.js"), []byte(`
		utools.onPluginEnter(function() {
			utools.render({ title: '外部计算器', status: 'ok', items: [{ id: '1', title: '1+1=2' }] });
		});
	`), 0o644)

	installed, err := svc.InstallFromDir(extDir)
	if err != nil || installed.Manifest.ID != "ext-calc" || installed.IsBuiltin {
		t.Fatalf("InstallFromDir failed: %+v err=%v", installed, err)
	}
	extView, err := svc.EnterPlugin("ext-calc", "calc", "")
	if err != nil || len(extView.Items) != 1 || extView.Items[0].Title != "1+1=2" {
		t.Fatalf("external plugin EnterPlugin failed: %+v err=%v", extView, err)
	}
	if _, err := svc.CreateFloatingWindow("ext-calc", FloatingWindowOptions{ID: "x", Kind: "view"}); err == nil {
		t.Fatalf("expected undeclared floatingWindow permission to be rejected")
	}
	if err := svc.Uninstall("ext-calc"); err != nil {
		t.Fatalf("Uninstall external plugin failed: %v", err)
	}
	if err := svc.Uninstall("demo-note"); err == nil {
		t.Fatalf("expected builtin plugin uninstall to be rejected")
	}
}

func TestBuiltinQuickNotesAndBiliMusicGojaPlugins(t *testing.T) {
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

	svc, err := New(st, m, todoSvc, Options{BuiltinFS: os.DirFS("../../../builtin-plugins")})
	if err != nil {
		t.Fatalf("new plugins with real builtin-plugins: %v", err)
	}

	// Quick-notes real JS execution
	qnView, err := svc.EnterPlugin("quick-notes", "quick-notes", "bq 周五下午评审方案")
	if err != nil {
		t.Fatalf("enter quick-notes: %v", err)
	}
	if qnView.Editor == nil || qnView.Editor.Value != "周五下午评审方案" {
		t.Fatalf("unexpected quick-notes editor value: %+v", qnView)
	}
	if _, err := svc.DispatchAction("quick-notes", "open-float", "", ""); err != nil {
		t.Fatalf("quick-notes open-float: %v", err)
	}
	if _, err := svc.DispatchAction("quick-notes", "to-todo", "", ""); err != nil {
		t.Fatalf("quick-notes to-todo: %v", err)
	}

	// Bili-music real JS execution (offline enter + open-mini floating window)
	bmView, err := svc.EnterPlugin("bili-music", "bili-music", "")
	if err != nil {
		t.Fatalf("enter bili-music: %v", err)
	}
	if bmView.Search == nil || len(bmView.Search.Chips) == 0 {
		t.Fatalf("expected bili-music search bar with chips, got %+v", bmView)
	}
	if _, err := svc.DispatchAction("bili-music", "open-mini", "", ""); err != nil {
		t.Fatalf("bili-music open-mini: %v", err)
	}
	fw, err := svc.GetFloatingWindow("bili-music-mini")
	if err != nil || fw.Kind != "music" || fw.Width != 360 || fw.Height != 146 {
		t.Fatalf("expected bili-music-mini floating window, got %+v err=%v", fw, err)
	}
}
