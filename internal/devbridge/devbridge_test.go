package devbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/mybox/internal/desktop"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/vault"
	"github.com/local/mybox/internal/store"
)

type stubAppProvider struct {
	apps []apps.InstalledApp
}

func (s *stubAppProvider) ListInstalled() ([]apps.InstalledApp, error) { return s.apps, nil }
func (s *stubAppProvider) IconPNG(string, int) ([]byte, error)         { return nil, nil }
func (s *stubAppProvider) Launch(apps.InstalledApp) error              { return nil }

func callRPC(t *testing.T, h http.Handler, method string, args ...any) rpcResponse {
	t.Helper()
	rawArgs := make([]json.RawMessage, 0, len(args))
	for _, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatalf("marshal arg: %v", err)
		}
		rawArgs = append(rawArgs, b)
	}
	body, _ := json.Marshal(rpcRequest{Args: rawArgs})
	req := httptest.NewRequest(http.MethodPost, "/api/rpc/"+method, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rpc %s status=%d body=%s", method, rec.Code, rec.Body.String())
	}
	var out rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode rpc %s: %v", method, err)
	}
	return out
}

func TestDevBridgeRPCFlows(t *testing.T) {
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

	settingsSvc, err := settings.New(st, m.BaseURL())
	if err != nil {
		t.Fatalf("new settings: %v", err)
	}
	appsSvc, err := apps.New(st, m, &stubAppProvider{
		apps: []apps.InstalledApp{
			{Name: "微信", ID: "wx", Path: "/Applications/WeChat.app"},
			{Name: "终端", ID: "term", Path: "/System/Applications/Utilities/Terminal.app"},
		},
	})
	if err != nil {
		t.Fatalf("new apps: %v", err)
	}

	sampleRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(sampleRoot, "项目计划.docx"), []byte("plan"), 0o644)
	fileSvc, err := filesearch.New(st, filesearch.Options{
		DefaultRoots: []string{sampleRoot},
		SkipAutoScan: true,
	})
	if err != nil {
		t.Fatalf("new filesearch: %v", err)
	}
	defer fileSvc.Close()

	vaultSvc := vault.New(st)
	todoSvc, err := todo.New(st, m, nil)
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}
	favSvc := favorites.New(st, todoSvc, favorites.Options{DisableMetaFetch: true})
	pluginSvc, err := plugins.New(st, m, todoSvc, plugins.Options{})
	if err != nil {
		t.Fatalf("new plugins: %v", err)
	}

	sh := desktop.NewShell(settingsSvc, appsSvc, "")
	winSvc := desktop.NewWindowService(sh)

	h := New(settingsSvc, appsSvc, fileSvc, vaultSvc, todoSvc, favSvc, pluginSvc, winSvc, nil).Handler()

	// SettingsService.Get
	r1 := callRPC(t, h, "SettingsService.Get")
	if r1.Error != "" {
		t.Fatalf("SettingsService.Get error: %s", r1.Error)
	}

	// AppService.Search with pinyin initials "wx"
	r2 := callRPC(t, h, "AppService.Search", "wx", 10)
	if r2.Error != "" {
		t.Fatalf("AppService.Search error: %s", r2.Error)
	}
	b, _ := json.Marshal(r2.Data)
	var items []apps.AppItem
	if err := json.Unmarshal(b, &items); err != nil || len(items) != 1 || items[0].Name != "微信" {
		t.Fatalf("unexpected search response: %s", string(b))
	}

	// FileSearchService.RebuildIndex + Search via RPC
	if r := callRPC(t, h, "FileSearchService.RebuildIndex"); r.Error != "" {
		t.Fatalf("FileSearchService.RebuildIndex error: %s", r.Error)
	}
	rFile := callRPC(t, h, "FileSearchService.Search", filesearch.SearchQuery{Query: "xmjh"})
	if rFile.Error != "" {
		t.Fatalf("FileSearchService.Search error: %s", rFile.Error)
	}

	// VaultService.AddProject + FileIn via RPC
	projDir := t.TempDir()
	rProj := callRPC(t, h, "VaultService.AddProject", "研发部", "测试项目", projDir)
	if rProj.Error != "" {
		t.Fatalf("VaultService.AddProject error: %s", rProj.Error)
	}
	pb, _ := json.Marshal(rProj.Data)
	var proj vault.VaultProject
	_ = json.Unmarshal(pb, &proj)

	srcFile := filepath.Join(t.TempDir(), "方案.docx")
	_ = os.WriteFile(srcFile, []byte("v1"), 0o644)
	rIn := callRPC(t, h, "VaultService.FileIn", vault.FileInRequest{
		SourcePath:   srcFile,
		ProjectID:    proj.ID,
		DocName:      "方案",
		VersionLabel: "1.0",
		Mode:         "copy",
	})
	if rIn.Error != "" {
		t.Fatalf("VaultService.FileIn error: %s", rIn.Error)
	}
	if _, err := os.Stat(filepath.Join(projDir, "方案_v1.0.docx")); err != nil {
		t.Fatalf("expected flat file 方案_v1.0.docx on disk: %v", err)
	}

	// TodoService.QuickAdd + List via RPC
	rTodo := callRPC(t, h, "TodoService.QuickAdd", todo.QuickAddRequest{
		Title:       "复核方案 v1.0",
		Attachments: []todo.AttachmentInput{{Target: filepath.Join(projDir, "方案_v1.0.docx")}},
	})
	if rTodo.Error != "" {
		t.Fatalf("TodoService.QuickAdd error: %s", rTodo.Error)
	}
	rList := callRPC(t, h, "TodoService.List", "todo", "")
	if rList.Error != "" {
		t.Fatalf("TodoService.List error: %s", rList.Error)
	}

	// FavoritesService.ImportTextOrLinks + List via RPC
	rFav := callRPC(t, h, "FavoritesService.ImportTextOrLinks", "效率指南 https://www.zhihu.com/question/556677")
	if rFav.Error != "" {
		t.Fatalf("FavoritesService.ImportTextOrLinks error: %s", rFav.Error)
	}
	rFavList := callRPC(t, h, "FavoritesService.List", favorites.ListFilter{Status: "unread"})
	if rFavList.Error != "" {
		t.Fatalf("FavoritesService.List error: %s", rFavList.Error)
	}

	// WindowService.SetPinned
	if r3 := callRPC(t, h, "WindowService.SetPinned", true); r3.Error != "" {
		t.Fatalf("WindowService.SetPinned error: %s", r3.Error)
	}
}
