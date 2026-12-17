package nativeui

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/media"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/updater"
	"github.com/local/mybox/internal/service/vault"
	"github.com/local/mybox/internal/store"
)

type stubAppProvider struct{}

func (stubAppProvider) ListInstalled() ([]apps.InstalledApp, error) {
	return []apps.InstalledApp{
		{Name: "微信", ID: "com.tencent.xinWeChat", Path: "/Applications/WeChat.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: "VS Code", ID: "com.microsoft.VSCode", Path: "/Applications/Visual Studio Code.app"},
		{Name: "网易云音乐", ID: "com.netease.163music", Path: "/Applications/NeteaseMusic.app"},
	}, nil
}

func (stubAppProvider) IconPNG(path string, size int) ([]byte, error) { return makeTestPNG(), nil }
func (stubAppProvider) Launch(app apps.InstalledApp) error            { return nil }

type stubUpdatePending struct {
	ver   string
	notes string
}

func (s stubUpdatePending) Version() string { return s.ver }
func (s stubUpdatePending) Notes() string   { return s.notes }
func (s stubUpdatePending) Install(_ context.Context, progress func(downloaded, total int64)) error {
	if progress != nil {
		progress(1024, 1024)
	}
	return nil
}

type stubUpdaterBackend struct {
	pending updater.PendingUpdate
}

func (s *stubUpdaterBackend) Enabled() bool          { return true }
func (s *stubUpdaterBackend) CurrentVersion() string { return "2.2.0" }
func (s *stubUpdaterBackend) ConfirmStart()          {}
func (s *stubUpdaterBackend) RolledBack() string     { return "" }
func (s *stubUpdaterBackend) Check(_ context.Context) (updater.PendingUpdate, error) {
	return s.pending, nil
}
func (s *stubUpdaterBackend) Relaunch() {}

func makeTestPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: uint8(40 + x*2), G: uint8(110 + y), B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func setupNativeUITest(t *testing.T) (*App, string, func()) {
	t.Helper()
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "data"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	mediaSrv, err := media.Start()
	if err != nil {
		st.Close()
		t.Fatalf("start media: %v", err)
	}

	settingsSvc, err := settings.New(st, mediaSrv.BaseURL())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	settingsSvc.SetShortcutStatus("Alt+Space", true, "")

	appsSvc, err := apps.New(st, mediaSrv, stubAppProvider{})
	if err != nil {
		t.Fatalf("apps: %v", err)
	}
	_, _ = appsSvc.Refresh()

	// Seed real files for Everything-style file search
	filesDir := filepath.Join(tmp, "workspace")
	_ = os.MkdirAll(filepath.Join(filesDir, "产品部", "官网改版"), 0o755)
	_ = os.WriteFile(filepath.Join(filesDir, "Q4季度复盘报告.pdf"), []byte("pdf-demo"), 0o644)
	_ = os.WriteFile(filepath.Join(filesDir, "需求评审纪要.md"), []byte("# meeting"), 0o644)
	srcDoc := filepath.Join(filesDir, "需求方案.docx")
	_ = os.WriteFile(srcDoc, []byte("v1 content"), 0o644)

	fileSvc, err := filesearch.New(st, filesearch.Options{
		DefaultRoots: []string{filesDir},
		SkipAutoScan: false,
	})
	if err != nil {
		t.Fatalf("filesearch: %v", err)
	}
	_ = fileSvc.RebuildIndex()

	// Seed Vault department/project with v1.0 & v2.0 flat versions
	vaultSvc := vault.New(st)
	projDir := filepath.Join(filesDir, "产品部", "官网改版")
	proj, err := vaultSvc.AddProject("产品部", "官网改版", projDir)
	if err != nil {
		t.Fatalf("vault add project: %v", err)
	}
	if _, err := vaultSvc.FileIn(vault.FileInRequest{
		SourcePath: srcDoc, ProjectID: proj.ID, DocName: "首页改版方案", VersionLabel: "v1.0", Note: "初版评审稿",
	}); err != nil {
		t.Fatalf("vault filein v1.0: %v", err)
	}
	if _, err := vaultSvc.FileIn(vault.FileInRequest{
		SourcePath: srcDoc, ProjectID: proj.ID, DocName: "首页改版方案", VersionLabel: "v2.0", Note: "采纳设计意见定稿",
	}); err != nil {
		t.Fatalf("vault filein v2.0: %v", err)
	}

	// Seed Todo with image attachment + file attachment
	todoSvc, err := todo.New(st, mediaSrv, nil)
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if _, err := todoSvc.QuickAdd(todo.QuickAddRequest{
		Title: "核对官网改版 v2.0 视觉规范",
		Note:  "发给前端和设计同事确认",
		Attachments: []todo.AttachmentInput{
			{Kind: "image", ImageBase64: base64.StdEncoding.EncodeToString(makeTestPNG()), Label: "首页截图.png"},
			{Kind: "file", Target: filepath.Join(filesDir, "Q4季度复盘报告.pdf"), Label: "Q4季度复盘报告.pdf"},
		},
	}); err != nil {
		t.Fatalf("todo add: %v", err)
	}
	if _, err := todoSvc.QuickAdd(todo.QuickAddRequest{
		Title: "整理周五同步会议议程",
	}); err != nil {
		t.Fatalf("todo add 2: %v", err)
	}

	// Seed Favorites with 12-day stale item + recent item
	favSvc := favorites.New(st, todoSvc, favorites.Options{})
	_, _ = favSvc.ImportTextOrLinks("7.42 复制打开抖音，看看【极客架构】的作品 Go 桌面性能实战 https://www.douyin.com/video/739000111222333444\n知乎深度长文：纯原生桌面渲染管线演进 https://zhuanlan.zhihu.com/p/680012345\n小红书效率工作流笔记 https://www.xiaohongshu.com/explore/65f9a1b2c3d4e5f6")
	staleTS := time.Now().Add(-12 * 24 * time.Hour).Unix()
	_, _ = st.DB().Exec(`UPDATE favorites SET collected_at = ? WHERE platform = 'douyin'`, staleTS)

	// Seed Plugins with real builtin-plugins (quick-notes & bili-music)
	pluginSvc, err := plugins.New(st, mediaSrv, todoSvc, plugins.Options{
		BuiltinFS: os.DirFS("../../builtin-plugins"),
	})
	if err != nil {
		t.Fatalf("plugins: %v", err)
	}

	// Preload two tracks into music queue for mini floating player testing
	pluginSvc.UpdateMusicState(plugins.MusicState{
		Index:   0,
		Playing: true,
		Queue: []plugins.MusicTrack{
			{BVID: "BV1BZbSzZEGT", Title: "晴天 - 现场高清修复版", Author: "周杰伦音乐馆", Duration: "04:29"},
			{BVID: "BV1xx411c7mD", Title: "浮夸 - 红馆演唱会 Live", Author: "陈奕迅现场收录", Duration: "04:51"},
		},
	}, false)

	updaterSvc := updater.New(updater.Options{
		Backend: &stubUpdaterBackend{
			pending: stubUpdatePending{
				ver:   "2.3.0",
				notes: "新增应用内一键签名差分更新、下载进度条与启动异常自动回滚保护。",
			},
		},
	})

	app := New(Services{
		Settings:  settingsSvc,
		Apps:      appsSvc,
		Files:     fileSvc,
		Vault:     vaultSvc,
		Todo:      todoSvc,
		Favorites: favSvc,
		Plugins:   pluginSvc,
		Updater:   updaterSvc,
	})

	cleanup := func() {
		fileSvc.Close()
		_ = mediaSrv.Close(context.Background())
		st.Close()
	}
	return app, srcDoc, cleanup
}

func saveShot(t *testing.T, dir, name string, img *image.RGBA) {
	if dir == "" || img == nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir shots: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create shot %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode shot %s: %v", name, err)
	}
}

func TestNativeUIEndToEndAndSnapshots(t *testing.T) {
	app, srcDoc, cleanup := setupNativeUITest(t)
	defer cleanup()

	shotDir := os.Getenv("MYBOX_SNAPSHOT_DIR")

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// 1. Verify initial Apps tab & zero untracked signal reads
	if !tt.HasText("微信") {
		t.Fatalf("expected seeded app '微信' in Apps tab, texts=%v", tt.Texts())
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", untracked)
	}
	// Verify arrow-key navigation updates selection cleanly with zero untracked reads
	app.moveSelection(1)
	tt.Frame()
	if app.selectedIdx.Peek() != 1 {
		t.Fatalf("expected selectedIdx=1 after moveSelection(1), got %d", app.selectedIdx.Peek())
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("unexpected untracked signal reads after arrow key nav: %v", untracked)
	}
	app.moveSelection(-1)
	tt.Frame()
	saveShot(t, shotDir, "01_apps_light.png", tt.Image())

	// Dark theme snapshot for Apps
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "02_apps_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Frame()

	// 2. Switch to File Search tab
	if err := tt.Click("文件搜索"); err != nil {
		t.Fatalf("click 文件搜索: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Q4季度复盘报告.pdf") {
		t.Fatalf("expected indexed file in File Search tab, texts=%v", tt.Texts())
	}
	// Verify arrow-key selection in File Search tab (fine-grained DynamicOn rows)
	app.moveSelection(1)
	tt.Frame()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("unexpected untracked signal reads in Files tab: %v", untracked)
	}
	saveShot(t, shotDir, "03_files_light.png", tt.Image())

	// 3. Switch to Department Vault tab & verify flat multi-version switching
	if err := tt.Click("部门归档"); err != nil {
		t.Fatalf("click 部门归档: %v", err)
	}
	tt.Frame()
	if !tt.HasText("首页改版方案.docx") || !tt.HasText("v1.0") {
		t.Fatalf("expected vault doc with versions, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "04_vault_light.png", tt.Image())

	// Switch active version from v2.0 back to v1.0
	if err := tt.Click("v1.0"); err != nil {
		t.Fatalf("click v1.0 chip: %v", err)
	}
	tt.Frame()
	if !tt.HasText("● v1.0 (当前)") {
		t.Fatalf("expected v1.0 to become active version, texts=%v", tt.Texts())
	}
	tt.Advance(3 * time.Second)
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "05_vault_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Frame()

	// 4. Switch to Todo tab
	if err := tt.Click("待办 2"); err != nil {
		t.Fatalf("click 待办: %v", err)
	}
	tt.Frame()
	if !tt.HasText("核对官网改版 v2.0 视觉规范") {
		t.Fatalf("expected seeded todo item, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "06_todo_light.png", tt.Image())

	// 5. Switch to Favorites tab & verify Stale Spotlight
	if err := tt.Click("收藏 1!"); err != nil {
		t.Fatalf("click 收藏: %v", err)
	}
	tt.Frame()
	if !tt.HasText("积灰提醒") || !tt.HasText("知乎") {
		t.Fatalf("expected stale spotlight and favorites, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "07_favorites_light.png", tt.Image())
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "08_favorites_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Frame()

	// 6. Switch to JS Plugins tab & open built-in Bili Music Goja plugin
	if err := tt.Click("JS 插件"); err != nil {
		t.Fatalf("click JS 插件: %v", err)
	}
	tt.Frame()
	if !tt.HasText("B 站音乐") || !tt.HasText("速记便签") {
		t.Fatalf("expected builtin plugins in JS 插件 tab, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "09_plugins_light.png", tt.Image())

	// Enter bili-music Goja plugin directly and verify native plugin renderer
	view, err := app.svc.Plugins.EnterPlugin("bili-music", "bili-music", "")
	if err != nil {
		t.Fatalf("enter bili-music: %v", err)
	}
	app.runningPluginID.Set("bili-music")
	app.pluginView.Set(view)
	app.pluginBusy.Set(false)
	tt.Frame()
	if !tt.HasText("B 站音乐") || !tt.HasText("迷你悬浮窗") {
		t.Fatalf("expected running bili-music native plugin UI, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "10_bili_plugin_light.png", tt.Image())
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "11_bili_plugin_dark.png", tt.Image())
	tt.SetDark(false)

	// Return from plugin & check Settings tab
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click ← 返回: %v", err)
	}
	tt.Frame()
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Alt+Space") || !tt.HasText("零 WebView") || !tt.HasText("检查更新") {
		t.Fatalf("expected Alt+Space, native UI info and updater card in Settings, texts=%v", tt.Texts())
	}
	saveShot(t, shotDir, "12_settings_light.png", tt.Image())

	// Verify in-app update discovery -> available banner + notes -> install -> ready to relaunch
	if _, err := app.svc.Updater.Check(context.Background()); err != nil {
		t.Fatalf("updater check: %v", err)
	}
	tt.Frame()
	if !tt.HasText("新版 v2.3.0") || !tt.HasText("立即更新") {
		t.Fatalf("expected available update banner and button, texts=%v", tt.Texts())
	}
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "19_update_available_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Resize(390, 720)
	tt.Frame()
	saveShot(t, shotDir, "20_narrow_update_light.png", tt.Image())
	tt.Resize(780, 580)
	tt.Frame()

	if _, err := app.svc.Updater.Install(context.Background()); err != nil {
		t.Fatalf("updater install: %v", err)
	}
	tt.Frame()
	if !tt.HasText("立即重启升级") {
		t.Fatalf("expected relaunch button after update install, texts=%v", tt.Texts())
	}
	app.updateBannerHide.Set(true)
	tt.Frame()

	// 7. Test native OS File Drop directly onto the window
	tt.DropFiles(ui.Point{X: 300, Y: 300}, srcDoc)
	tt.Frame()
	if !tt.HasText("归档到部门项目") || !tt.HasText("全部加入待办") {
		t.Fatalf("expected file drop quick action bar, texts=%v", tt.Texts())
	}

	// 8. Responsive Narrow viewport checks (390x720 Light & Dark)
	app.droppedPaths.Set(nil)
	tt.Advance(3 * time.Second)
	app.switchTab("apps")
	tt.Resize(390, 720)
	tt.Frame()
	saveShot(t, shotDir, "13_narrow_apps_light.png", tt.Image())
	app.switchTab("vault")
	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "14_narrow_vault_dark.png", tt.Image())
	app.switchTab("files")
	tt.Frame()
	saveShot(t, shotDir, "18_narrow_files_dark.png", tt.Image())

	// 9. Native Bilibili Mini Music Floating Window (360x148 collapsed & 360x332 expanded)
	resizedH := musicCollapsedH
	mt := ui.NewTester(func() {
		MusicFloatingView(app, func(w, h int) {
			resizedH = h
		}, nil, false)
	}, musicCollapsedW, musicCollapsedH)
	defer mt.Close()
	mt.SetDark(true)
	mt.Frame()
	if !mt.HasText("晴天 - 现场高清修复版") || !mt.HasText("队列 2") {
		t.Fatalf("expected track title and queue badge in mini floating window, texts=%v", mt.Texts())
	}
	saveShot(t, shotDir, "15_music_mini_collapsed_dark.png", mt.Image())

	if err := mt.Click("队列 2"); err != nil {
		t.Fatalf("click 队列 2: %v", err)
	}
	if resizedH != musicExpandedH {
		t.Fatalf("expected floating window height resize to %d, got %d", musicExpandedH, resizedH)
	}
	mt.Resize(musicCollapsedW, musicExpandedH)
	mt.Frame()
	if !mt.HasText("浮夸 - 红馆演唱会 Live") {
		t.Fatalf("expected second queue item visible when expanded, texts=%v", mt.Texts())
	}
	saveShot(t, shotDir, "16_music_mini_expanded_dark.png", mt.Image())
	mt.SetDark(false)
	mt.Frame()
	saveShot(t, shotDir, "17_music_mini_expanded_light.png", mt.Image())
}
