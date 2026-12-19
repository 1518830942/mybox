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
	"slices"
	"strings"
	"sync"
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

type stubAppProvider struct {
	mu       sync.Mutex
	launched []apps.InstalledApp
}

func (p *stubAppProvider) ListInstalled() ([]apps.InstalledApp, error) {
	return []apps.InstalledApp{
		{Name: "微信", ID: "com.tencent.xinWeChat", Path: "/Applications/WeChat.app"},
		{Name: "Safari 浏览器", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: "VS Code", ID: "com.microsoft.VSCode", Path: "/Applications/Visual Studio Code.app"},
		{Name: "网易云音乐", ID: "com.netease.163music", Path: "/Applications/NeteaseMusic.app"},
	}, nil
}

func (p *stubAppProvider) IconPNG(path string, size int) ([]byte, error) { return makeTestPNG(), nil }

func (p *stubAppProvider) Launch(app apps.InstalledApp) error {
	p.mu.Lock()
	p.launched = append(p.launched, app)
	p.mu.Unlock()
	return nil
}

func (p *stubAppProvider) Launched() []apps.InstalledApp {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.launched)
}

type stubClipboard struct {
	mu      sync.Mutex
	formats []string
	files   []string
	png     []byte
	text    string
}

func (c *stubClipboard) SetText(text string, formats ...string) {
	c.mu.Lock()
	c.text = text
	c.files = nil
	c.png = nil
	c.formats = slices.Clone(formats)
	c.mu.Unlock()
}

func (c *stubClipboard) SetPNG(png []byte, formats ...string) {
	c.mu.Lock()
	c.text = ""
	c.files = nil
	c.png = slices.Clone(png)
	c.formats = slices.Clone(formats)
	c.mu.Unlock()
}

func (c *stubClipboard) SetFiles(files []string, formats ...string) {
	c.mu.Lock()
	c.text = ""
	c.files = slices.Clone(files)
	c.png = nil
	c.formats = slices.Clone(formats)
	c.mu.Unlock()
}

func (c *stubClipboard) Clear() {
	c.mu.Lock()
	c.text = ""
	c.files = nil
	c.png = nil
	c.formats = nil
	c.mu.Unlock()
}

func (c *stubClipboard) AvailableFormats() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.formats)
}

func (c *stubClipboard) ReadFiles() ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.files), nil
}

func (c *stubClipboard) ReadPNG() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.png), nil
}

func (c *stubClipboard) ReadText() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}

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
func (s *stubUpdaterBackend) CurrentVersion() string { return "3.0.0" }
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

type nativeUITestEnv struct {
	app         *App
	store       *store.Store
	srcDoc      string
	projDir     string
	appProvider *stubAppProvider
	clipboard   *stubClipboard
	cleanup     func()
}

func setupNativeUITestEnv(t *testing.T) *nativeUITestEnv {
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

	appProv := &stubAppProvider{}
	appsSvc, err := apps.New(st, mediaSrv, appProv)
	if err != nil {
		t.Fatalf("apps: %v", err)
	}
	_, _ = appsSvc.Refresh()

	// Seed real files for Everything-style file search
	filesDir := filepath.Join(tmp, "workspace")
	projDir := filepath.Join(filesDir, "产品部", "官网改版")
	_ = os.MkdirAll(projDir, 0o755)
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
	clip := &stubClipboard{}
	todoSvc, err := todo.New(st, mediaSrv, clip)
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

	// Seed Favorites with 12-day stale item + recent items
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

	// Preload two tracks into music queue for Dynamic Island & mini floating player testing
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
				ver:   "3.1.0",
				notes: "v3.1.0 带来 Super Input 上下文胶囊、统一动作面板、动态岛 1+1 并发仲裁与零死胡同兜底。",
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
	return &nativeUITestEnv{
		app:         app,
		store:       st,
		srcDoc:      srcDoc,
		projDir:     projDir,
		appProvider: appProv,
		clipboard:   clip,
		cleanup:     cleanup,
	}
}

func setupNativeUITest(t *testing.T) (*App, string, func()) {
	t.Helper()
	env := setupNativeUITestEnv(t)
	return env.app, env.srcDoc, env.cleanup
}

func saveShot(t *testing.T, dir, name string, img *image.RGBA) {
	t.Helper()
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

func assertNoUntracked(t *testing.T, tt *ui.Tester, phase string) {
	t.Helper()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("[%s] unexpected untracked signal reads: %v", phase, untracked)
	}
}

func clearReceiptForShot(app *App) {
	app.receiptText.Set("")
	app.receiptAt = time.Time{}
	app.islandTick.Set(app.islandTick.Peek() + 1)
}

func TestNativeUIV3EndToEndAndSnapshots(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app
	srcDoc := env.srcDoc

	shotDir := os.Getenv("MYBOX_SNAPSHOT_DIR")

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// 1. Initial Apps root (Light & Dark): pinned shortcuts + installed apps + Dynamic Island + 3-slot footer
	for _, want := range []string{"B 站音乐", "速记便签", "微信", "晴天", "启动", "更多动作"} {
		if !tt.HasText(want) {
			t.Fatalf("Apps root missing %q, texts=%v", want, tt.Texts())
		}
	}
	assertNoUntracked(t, tt, "apps_initial")

	app.moveSelection(1)
	tt.Frame()
	if app.selectedIdx.Peek() != 1 {
		t.Fatalf("expected selectedIdx=1 after moveSelection(1), got %d", app.selectedIdx.Peek())
	}
	assertNoUntracked(t, tt, "apps_arrow_nav")
	app.moveSelection(-1)
	tt.Frame()
	saveShot(t, shotDir, "01_apps_light.png", tt.Image())

	tt.SetDark(true)
	tt.Frame()
	assertNoUntracked(t, tt, "apps_dark")
	saveShot(t, shotDir, "02_apps_dark.png", tt.Image())

	// 2. Slash command menu ("/" + Chinese dunhao "、" + "/wj" submit -> Files)
	app.query.Set("/")
	app.handleQueryChanged()
	tt.Frame()
	for _, cmd := range []string{"/file", "/vault", "/todo", "/fav", "/plugins", "/update"} {
		if !tt.HasText(cmd) {
			t.Fatalf("slash menu missing %q, texts=%v", cmd, tt.Texts())
		}
	}
	assertNoUntracked(t, tt, "slash_menu")
	saveShot(t, shotDir, "03_slash_menu_dark.png", tt.Image())

	// Chinese dunhao "、" opens slash menu; non-command Chinese text "、苹果" auto-dismisses cleanly
	app.query.Set("、")
	app.handleQueryChanged()
	tt.Frame()
	if !tt.HasText("/file") {
		t.Fatalf("expected Chinese dunhao '、' to open slash menu, texts=%v", tt.Texts())
	}
	app.query.Set("、苹果")
	app.handleQueryChanged()
	tt.Frame()
	if tt.HasText("/file") {
		t.Fatalf("expected '、苹果' to auto-dismiss slash menu, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "slash_dunhao")

	// Type "/wj" -> submit -> switches directly to Files
	app.query.Set("/wj")
	app.handleQueryChanged()
	tt.Frame()
	app.handleQuerySubmit()
	tt.Frame()
	if app.tab.Peek() != "files" {
		t.Fatalf("expected '/wj' submit to switch to 'files', got %q", app.tab.Peek())
	}
	assertNoUntracked(t, tt, "slash_wj_submit")

	// Return to Apps root and test "@" menu
	app.switchTab("apps")
	tt.Frame()

	// 3. "@" context/plugin menu + applying "@产品部 / 官网改版" chip
	app.query.Set("@")
	app.handleQueryChanged()
	tt.Frame()
	if !tt.HasText("@B 站音乐") || !tt.HasText("@产品部 / 官网改版") {
		t.Fatalf("expected '@B 站音乐' and '@产品部 / 官网改版' in @ menu, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "at_menu")
	saveShot(t, shotDir, "04_at_menu_dark.png", tt.Image())

	if err := tt.Click("@产品部 / 官网改版"); err != nil {
		t.Fatalf("click @产品部 / 官网改版: %v", err)
	}
	tt.Frame()
	if len(app.chips.Peek()) != 1 || app.chips.Peek()[0].Kind != "project" {
		t.Fatalf("expected 1 project chip after applying @target, got %+v", app.chips.Peek())
	}
	if !tt.HasText("产品部 / 官网改版") {
		t.Fatalf("expected project chip label in UI, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "at_chip_applied")

	// 4. Native File Drop -> Attachment Tray + zero-modal Smart Intents + Two-Step Backspace + 1-Enter Archive
	tt.DropFiles(ui.Point{X: 300, Y: 300}, srcDoc)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("需求方案.docx") || !tt.HasText("归档为 需求方案_v1.0.docx") {
		t.Fatalf("expected Attachment Tray & Smart Intent for dropped file, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "chips_intents_dark")
	saveShot(t, shotDir, "06_chips_intents_dark.png", tt.Image())

	tt.SetDark(false)
	tt.Frame()
	saveShot(t, shotDir, "05_chips_intents_light.png", tt.Image())

	// Two-Step Backspace: 1st arms chip, typing unarms without deletion, 2nd removes chip
	chipsBefore := app.chips.Peek()
	if len(chipsBefore) != 2 {
		t.Fatalf("expected 2 chips (project + file), got %d", len(chipsBefore))
	}
	lastChipID := chipsBefore[len(chipsBefore)-1].ID

	if !app.handleChipBackspace() {
		t.Fatalf("expected 1st handleChipBackspace to arm chip")
	}
	tt.Frame()
	if app.armedChipID.Peek() != lastChipID || len(app.chips.Peek()) != 2 {
		t.Fatalf("1st backspace should arm %q without removing, armed=%q len=%d", lastChipID, app.armedChipID.Peek(), len(app.chips.Peek()))
	}

	app.unarmChip()
	tt.Frame()
	if app.armedChipID.Peek() != "" || len(app.chips.Peek()) != 2 {
		t.Fatalf("unarmChip on typing must NOT delete chip, armed=%q len=%d", app.armedChipID.Peek(), len(app.chips.Peek()))
	}

	app.handleChipBackspace() // arm again
	app.handleChipBackspace() // 2nd removes
	tt.Frame()
	if len(app.chips.Peek()) != 1 || app.armedChipID.Peek() != "" {
		t.Fatalf("2nd backspace should remove armed file chip leaving 1 project chip, got len=%d armed=%q", len(app.chips.Peek()), app.armedChipID.Peek())
	}
	assertNoUntracked(t, tt, "two_step_backspace")

	// Re-drop file and submit (1-Enter zero-modal archive) -> real disk file + purple receipt
	tt.DropFiles(ui.Point{X: 300, Y: 300}, srcDoc)
	tt.Frame()
	tt.Frame()
	app.handleQuerySubmit()
	tt.Frame()

	archivedPath := filepath.Join(env.projDir, "需求方案_v1.0.docx")
	if _, err := os.Stat(archivedPath); err != nil {
		t.Fatalf("expected 1-Enter zero-modal archive to create real file %s: %v", archivedPath, err)
	}
	if app.vaultFileInOpen.Peek() {
		t.Fatalf("expected zero modal form on 1-Enter smart archive")
	}
	if !strings.Contains(app.receiptText.Peek(), "已归档") || !tt.HasText("已归档") {
		t.Fatalf("expected purple receipt after archive, receipt=%q texts=%v", app.receiptText.Peek(), tt.Texts())
	}
	assertNoUntracked(t, tt, "smart_archive_submit")

	// 5. Files tab + Unified Action Panel (Tab / Cmd+K) + Esc close
	clearReceiptForShot(app)
	if err := tt.Click("文件搜索"); err != nil {
		t.Fatalf("click 文件搜索: %v", err)
	}
	tt.Frame()
	tt.SetDark(true)
	tt.Frame()

	app.openActionPanel()
	tt.Frame()
	for _, want := range []string{"动作面板", "默认程序打开", "在访达中定位", "归档到部门项目…", "一键加入待办", "复制完整路径"} {
		if !tt.HasText(want) {
			t.Fatalf("Action Panel missing %q, texts=%v", want, tt.Texts())
		}
	}
	assertNoUntracked(t, tt, "action_panel_open")
	saveShot(t, shotDir, "07_action_panel_dark.png", tt.Image())

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.actionOpen.Peek() {
		t.Fatalf("expected Esc to close Action Panel")
	}
	assertNoUntracked(t, tt, "action_panel_esc")

	// 6. Files tab (Light): flat file rows (zero 4-button walls) + arrow navigation
	tt.SetDark(false)
	tt.Frame()
	if !tt.HasText("Q4季度复盘报告.pdf") {
		t.Fatalf("expected 'Q4季度复盘报告.pdf' in Files tab, texts=%v", tt.Texts())
	}
	for _, bannedBtn := range []string{"定位", "加待办"} {
		if tt.HasExactText(bannedBtn) {
			t.Fatalf("expected flat file rows without row-end button wall (%q), texts=%v", bannedBtn, tt.Texts())
		}
	}
	app.moveSelection(1)
	tt.Frame()
	assertNoUntracked(t, tt, "files_arrow_nav")
	saveShot(t, shotDir, "08_files_light.png", tt.Image())

	// 7. Department Vault tab (Light & Dark): flat rows + switch active version v1.0 -> ● v1.0 (当前)
	if err := tt.Click("部门归档"); err != nil {
		t.Fatalf("click 部门归档: %v", err)
	}
	tt.Frame()
	if !tt.HasText("首页改版方案.docx") || !tt.HasText("v1.0") {
		t.Fatalf("expected vault doc '首页改版方案.docx' with v1.0, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "vault_light")
	saveShot(t, shotDir, "09_vault_light.png", tt.Image())

	if err := tt.Click("v1.0"); err != nil {
		t.Fatalf("click v1.0 chip: %v", err)
	}
	tt.Frame()
	if !tt.HasText("● v1.0 (当前)") {
		t.Fatalf("expected '● v1.0 (当前)' after switching version, texts=%v", tt.Texts())
	}
	foundHomepageV1 := false
	for _, doc := range app.vaultDocs.Peek() {
		if doc.DocName == "首页改版方案" {
			for _, ver := range doc.Versions {
				if ver.ID == doc.ActiveVersionID && strings.TrimPrefix(strings.ToLower(ver.VersionLabel), "v") == "1.0" {
					foundHomepageV1 = true
				}
			}
		}
	}
	if !foundHomepageV1 {
		t.Fatalf("expected '首页改版方案' active version to switch to v1.0, docs=%+v", app.vaultDocs.Peek())
	}
	clearReceiptForShot(app)
	tt.SetDark(true)
	tt.Frame()
	assertNoUntracked(t, tt, "vault_dark")
	saveShot(t, shotDir, "10_vault_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Frame()

	// 8. Todo tab (Light): flat rows + toggle done + Tier-1 True Undo (Cmd+Z)
	if err := tt.Click("待办"); err != nil {
		t.Fatalf("click 待办: %v", err)
	}
	tt.Frame()
	if !tt.HasText("核对官网改版 v2.0 视觉规范") {
		t.Fatalf("expected seeded todo item, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "todo_light")
	saveShot(t, shotDir, "11_todo_light.png", tt.Image())

	// Toggle done on first item and verify
	todoItemsBefore := app.todoSummary.Peek().Items
	if len(todoItemsBefore) < 2 {
		t.Fatalf("expected at least 2 seeded todos, got %d", len(todoItemsBefore))
	}
	firstTodoID := todoItemsBefore[0].ID
	app.executePrimaryAt(0)
	tt.Frame()
	toggled := false
	for _, it := range app.todoSummary.Peek().Items {
		if it.ID == firstTodoID && it.Status == "done" {
			toggled = true
		}
	}
	if !toggled {
		t.Fatalf("expected first todo %q to toggle to done", firstTodoID)
	}

	// Tier-1 True Undo: deleteTodoWithUndo -> removed -> performUndo -> restored
	targetTodo := todoItemsBefore[1]
	app.deleteTodoWithUndo(targetTodo)
	tt.Frame()
	for _, it := range app.todoSummary.Peek().Items {
		if it.ID == targetTodo.ID {
			t.Fatalf("expected todo %q to be deleted before undo", targetTodo.ID)
		}
	}
	app.performUndo()
	tt.Frame()
	restoredTodo := false
	for _, it := range app.todoSummary.Peek().Items {
		if it.ID == targetTodo.ID {
			restoredTodo = true
		}
	}
	if !restoredTodo {
		t.Fatalf("expected performUndo() to restore deleted todo %q", targetTodo.Title)
	}
	tt.Advance(8 * time.Second)
	tt.Frame()
	assertNoUntracked(t, tt, "todo_undo")

	// 9. Favorites tab (Light & Dark): refined Stale Spotlight + flat rows + Tier-1 True Undo
	clearReceiptForShot(app)
	if err := tt.Click("收藏"); err != nil {
		t.Fatalf("click 收藏: %v", err)
	}
	tt.Frame()
	if !tt.HasText("积灰提醒") || !tt.HasText("知乎") {
		t.Fatalf("expected stale spotlight ('积灰提醒') and favorites ('知乎'), texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "favorites_light")
	saveShot(t, shotDir, "12_favorites_light.png", tt.Image())

	tt.SetDark(true)
	tt.Frame()
	saveShot(t, shotDir, "13_favorites_dark.png", tt.Image())
	tt.SetDark(false)
	tt.Frame()

	favItemsBefore := app.favResult.Peek().Items
	if len(favItemsBefore) == 0 {
		t.Fatalf("expected seeded favorite items")
	}
	targetFav := favItemsBefore[0]
	app.deleteFavoriteWithUndo(targetFav)
	tt.Frame()
	for _, it := range app.favResult.Peek().Items {
		if it.ID == targetFav.ID {
			t.Fatalf("expected favorite %q to be deleted before undo", targetFav.ID)
		}
	}
	app.performUndo()
	tt.Frame()
	restoredFav := false
	for _, it := range app.favResult.Peek().Items {
		if it.ID == targetFav.ID {
			restoredFav = true
		}
	}
	if !restoredFav {
		t.Fatalf("expected performUndo() to restore deleted favorite %q", targetFav.Title)
	}
	tt.Advance(8 * time.Second)
	tt.Frame()
	assertNoUntracked(t, tt, "favorites_undo")

	// 10. JS Plugins tab (Light) & running bili-music plugin (Dark)
	clearReceiptForShot(app)
	if err := tt.Click("JS 插件"); err != nil {
		t.Fatalf("click JS 插件: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"JS 插件中心", "B 站音乐", "速记便签"} {
		if !tt.HasText(want) {
			t.Fatalf("Plugins tab missing %q, texts=%v", want, tt.Texts())
		}
	}
	for _, banned := range []string{"打开运行", "卸载"} {
		if tt.HasExactText(banned) {
			t.Fatalf("expected flat plugin rows without 3-button row-end wall (%q), texts=%v", banned, tt.Texts())
		}
	}
	app.moveSelection(1)
	tt.Frame()
	assertNoUntracked(t, tt, "plugins_arrow_nav")
	app.moveSelection(-1)
	tt.Frame()
	saveShot(t, shotDir, "14_plugins_light.png", tt.Image())

	view, err := app.svc.Plugins.EnterPlugin("bili-music", "bili-music", "")
	if err != nil {
		t.Fatalf("enter bili-music: %v", err)
	}
	app.runningPluginID.Set("bili-music")
	app.pluginView.Set(view)
	app.pluginBusy.Set(false)
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("B 站音乐") || !tt.HasText("迷你悬浮窗") || !tt.HasText("返回主面板") {
		t.Fatalf("expected running bili-music native plugin UI and plugin footer hint, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "bili_plugin_dark")
	saveShot(t, shotDir, "15_bili_plugin_dark.png", tt.Image())

	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click ← 返回: %v", err)
	}
	tt.Frame()

	// 11. Settings tab (Dark): v3 toggles + Updater Check v3.1.0 + Dynamic Island 1+1 + Install -> Relaunch
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if !tt.HasText("检查更新") {
		t.Fatalf("expected '检查更新' in Settings tab, texts=%v", tt.Texts())
	}

	if _, err := app.svc.Updater.Check(context.Background()); err != nil {
		t.Fatalf("updater check: %v", err)
	}
	clearReceiptForShot(app)
	tt.Frame()
	tt.Frame()

	// Verify v3.1.0 update available + new v3 toggles
	for _, want := range []string{"v3.1.0", "立即更新", "极简紧凑空态", "剪贴板"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings view missing %q, texts=%v", want, tt.Texts())
		}
	}
	if !tt.HasText("Pop to Root") && !tt.HasText("失焦自动回首页") {
		t.Fatalf("Settings view missing Pop to Root / 失焦自动回首页 toggle, texts=%v", tt.Texts())
	}

	// Verify Dynamic Island 1+1 concurrency: Music primary ("晴天") + Update secondary bubble ("新版")
	iv := ArbitrateIsland(app.buildIslandInput())
	if iv.Primary == nil || iv.Primary.Kind != IslandKindMusic {
		t.Fatalf("expected Dynamic Island primary to be music, got %+v", iv.Primary)
	}
	if iv.Secondary == nil || iv.Secondary.Kind != IslandKindUpdater {
		t.Fatalf("expected Dynamic Island secondary bubble to be updater, got %+v", iv.Secondary)
	}
	if !tt.HasText("晴天") || !tt.HasText("新版") {
		t.Fatalf("expected Dynamic Island 1+1 ('晴天' + '新版') in footer, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "settings_update_dark")
	saveShot(t, shotDir, "16_settings_update_dark.png", tt.Image())

	if _, err := app.svc.Updater.Install(context.Background()); err != nil {
		t.Fatalf("updater install: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("立即重启升级") {
		t.Fatalf("expected '立即重启升级' after update install, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "settings_relaunch")

	// 12. Narrow viewport responsive suite (390x720)
	tt.Resize(390, 720)

	app.switchTab("apps")
	tt.SetDark(false)
	tt.Frame()
	if !tt.HasText("晴天") || !tt.HasText("启动") || !tt.HasText("更多动作") {
		t.Fatalf("expected narrow 390x720 footer to retain active island pill + keyboard hints, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "narrow_apps_light")
	saveShot(t, shotDir, "17_narrow_apps_light.png", tt.Image())

	app.query.Set("/")
	app.handleQueryChanged()
	tt.SetDark(true)
	tt.Frame()
	assertNoUntracked(t, tt, "narrow_slash_dark")
	saveShot(t, shotDir, "18_narrow_slash_dark.png", tt.Image())

	app.query.Set("")
	app.switchTab("files")
	tt.Frame()
	assertNoUntracked(t, tt, "narrow_files_dark")
	saveShot(t, shotDir, "19_narrow_files_dark.png", tt.Image())

	app.switchTab("vault")
	tt.SetDark(false)
	tt.Frame()
	assertNoUntracked(t, tt, "narrow_vault_light")
	saveShot(t, shotDir, "20_narrow_vault_light.png", tt.Image())

	app.switchTab("settings")
	tt.SetDark(true)
	tt.Frame()
	assertNoUntracked(t, tt, "narrow_settings_dark")
	saveShot(t, shotDir, "21_narrow_settings_dark.png", tt.Image())

	// 13. Mini Music Floating Window (360x148 collapsed & 360x332 expanded, Dark & Light)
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
	assertNoUntracked(t, mt, "music_mini_collapsed_dark")
	saveShot(t, shotDir, "22_music_mini_collapsed_dark.png", mt.Image())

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
	assertNoUntracked(t, mt, "music_mini_expanded_dark")
	saveShot(t, shotDir, "23_music_mini_expanded_dark.png", mt.Image())

	mt.SetDark(false)
	mt.Frame()
	assertNoUntracked(t, mt, "music_mini_expanded_light")
	saveShot(t, shotDir, "24_music_mini_expanded_light.png", mt.Image())
}

func TestNativeUIV3KeyboardAndClipboardFlows(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// 1. Alfred Prefix Latching via UI submit ("wx" launches & latches "微信")
	app.query.Set("wx")
	app.handleQueryChanged()
	tt.Frame()
	if items := app.appItems.Peek(); len(items) == 0 || items[0].Name != "微信" {
		t.Fatalf("expected '微信' as top result for 'wx', got %+v", items)
	}
	app.handleQuerySubmit()
	tt.Frame()

	launched := env.appProvider.Launched()
	if len(launched) != 1 || launched[0].Name != "微信" {
		t.Fatalf("expected UI submit on 'wx' to launch '微信', got %+v", launched)
	}
	latchedRes, err := app.svc.Apps.Search("wx", 10)
	if err != nil || len(latchedRes) == 0 || latchedRes[0].Name != "微信" || latchedRes[0].Score < 50000 {
		t.Fatalf("expected prefix 'wx' to be latched for '微信' (score >= 50000), got %+v err=%v", latchedRes, err)
	}

	// Also verify prefix latching promotes a lower-ranked selection under shared prefix "w"
	app.query.Set("w")
	app.handleQueryChanged()
	tt.Frame()
	wItems := app.appItems.Peek()
	if len(wItems) < 2 {
		t.Fatalf("expected at least 2 apps matching 'w', got %+v", wItems)
	}
	secondApp := wItems[1]
	app.selectedIdx.Set(1)
	app.handleQuerySubmit()
	tt.Frame()
	wAfter, err := app.svc.Apps.Search("w", 10)
	if err != nil || len(wAfter) == 0 || wAfter[0].Path != secondApp.Path {
		t.Fatalf("expected prefix 'w' to latch %q to rank 0, got %+v err=%v", secondApp.Name, wAfter, err)
	}
	assertNoUntracked(t, tt, "prefix_latching")

	// 2. Non-intrusive clipboard suggestion: appears on show, hides immediately when user types;
	// concealed password-manager formats are silently ignored.
	app.query.Set("")
	app.handleQueryChanged()
	tt.Frame()

	env.clipboard.SetText("https://go.dev/blog/go1.24", "org.nspasteboard.ConcealedType")
	app.OnWindowShow()
	tt.Frame()
	tt.Frame()
	if app.clipSuggestion.Peek() != nil {
		t.Fatalf("concealed password-manager clipboard must NOT trigger suggestion, got %+v", app.clipSuggestion.Peek())
	}

	env.clipboard.SetText("https://go.dev/blog/go1.24")
	app.OnWindowShow()
	tt.Frame()
	tt.Frame()
	if app.clipSuggestion.Peek() == nil {
		t.Fatalf("expected non-intrusive clipboard suggestion for URL on OnWindowShow")
	}
	if !tt.HasText("剪贴板检测到：") || !tt.HasText("设为上下文") {
		t.Fatalf("expected clipboard suggestion banner in UI, texts=%v", tt.Texts())
	}

	// User starts typing -> suggestion immediately disappears without hijacking query
	app.query.Set("sa")
	app.handleQueryChanged()
	tt.Frame()
	if app.clipSuggestion.Peek() != nil {
		t.Fatalf("expected clipboard suggestion to disappear immediately on typing")
	}
	if app.query.Peek() != "sa" {
		t.Fatalf("expected typed query 'sa' untouched, got %q", app.query.Peek())
	}
	if tt.HasText("剪贴板检测到：") {
		t.Fatalf("clipboard suggestion bar should be hidden after typing, texts=%v", tt.Texts())
	}
	assertNoUntracked(t, tt, "clipboard_non_intrusive")

	// 3. Cmd+Z (performUndo) reverts auto-chipped URL paste back to raw text
	app.query.Set("")
	app.clearContextChips()
	tt.Frame()

	const rawURL = "https://github.com/egoist/mygo"
	if !app.handlePasteText(rawURL) {
		t.Fatalf("expected handlePasteText(%q) to auto-chip URL", rawURL)
	}
	tt.Frame()
	if chips := app.chips.Peek(); len(chips) != 1 || chips[0].Kind != "url" || chips[0].Target != rawURL {
		t.Fatalf("expected 1 url chip for %q, got %+v", rawURL, chips)
	}
	if app.query.Peek() != "" {
		t.Fatalf("expected query empty while URL is chipped, got %q", app.query.Peek())
	}

	app.performUndo()
	tt.Frame()
	if len(app.chips.Peek()) != 0 {
		t.Fatalf("expected URL chip removed after Cmd+Z undo, got %+v", app.chips.Peek())
	}
	if app.query.Peek() != rawURL {
		t.Fatalf("expected Cmd+Z to restore raw URL %q in query, got %q", rawURL, app.query.Peek())
	}
	assertNoUntracked(t, tt, "paste_url_undo")

	// 4. Raycast-style Pop to Root: OnWindowHide() + elapsed >60s -> OnWindowShow() resets to root "apps"
	env.clipboard.Clear()
	app.switchTab("files")
	app.query.Set("复盘")
	app.handleQueryChanged()
	tt.Frame()
	if app.tab.Peek() != "files" {
		t.Fatalf("expected tab='files' before hide, got %q", app.tab.Peek())
	}

	// Elapsed < 60s -> stays on current tab & query
	app.OnWindowHide()
	tt.Frame()
	app.autoReset.MarkHidden(time.Now().Add(-30 * time.Second))
	app.OnWindowShow()
	tt.Frame()
	tt.Frame()
	if app.tab.Peek() != "files" || app.query.Peek() != "复盘" {
		t.Fatalf("expected <60s hide to preserve tab='files' & query='复盘', got tab=%q query=%q", app.tab.Peek(), app.query.Peek())
	}

	// Elapsed > 60s -> pops to root "apps" with cleared query & chips
	app.OnWindowHide()
	tt.Frame()
	app.autoReset.MarkHidden(time.Now().Add(-65 * time.Second))
	app.OnWindowShow()
	tt.Frame()
	tt.Frame()
	if app.tab.Peek() != "apps" || app.query.Peek() != "" || len(app.chips.Peek()) != 0 {
		t.Fatalf("expected >60s hide to Pop to Root ('apps', empty query & chips), got tab=%q query=%q chips=%d",
			app.tab.Peek(), app.query.Peek(), len(app.chips.Peek()))
	}
	assertNoUntracked(t, tt, "pop_to_root")
}

func findRoleSwitches(tt *ui.Tester) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleSwitch && a.Bounds.W > 0 && a.Bounds.H > 0 {
			out = append(out, a)
		}
	}
	return out
}

func TestNativeUIV3Rework_P0_SettingsSwitchesPersist(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	// Tall viewport so all 3 Settings switches render in-bounds without scrolling.
	tt := ui.NewTester(app.MainView, 780, 960)
	defer tt.Close()
	tt.Frame()

	before := app.svc.Settings.CurrentConfig()

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 tab: %v", err)
	}
	tt.Frame()

	switches := findRoleSwitches(tt)
	if len(switches) != 3 {
		t.Fatalf("expected 3 ui.RoleSwitch controls in Settings, got %d (%+v)", len(switches), switches)
	}
	wantSubstrings := []string{"失焦", "紧凑", "剪贴板"}
	for i, sub := range wantSubstrings {
		if !strings.Contains(switches[i].Name, sub) {
			t.Errorf("switch %d accessible Name=%q, want substring %q", i, switches[i].Name, sub)
		}
	}

	// Toggle all 3 switches via real pointer clicks (HideOnBlur, CompactMode, ClipboardAware).
	for i := 0; i < 3; i++ {
		cur := findRoleSwitches(tt)
		if len(cur) != 3 {
			t.Fatalf("switch list length changed to %d before clicking switch %d", len(cur), i)
		}
		sw := cur[i]
		if sw.Offscreen {
			t.Fatalf("switch %d (%q) is offscreen: bounds=%+v", i, sw.Name, sw.Bounds)
		}
		wasChecked := sw.Checked
		tt.ClickAt(sw.Bounds.Center())
		tt.Frame()

		afterClick := findRoleSwitches(tt)
		if len(afterClick) != 3 || afterClick[i].Checked == wasChecked {
			t.Fatalf("switch %d (%q) did not toggle via real click: before=%v after=%v",
				i, sw.Name, wasChecked, afterClick[i].Checked)
		}
	}

	after := app.svc.Settings.CurrentConfig()
	if after.HideOnBlur == before.HideOnBlur {
		t.Errorf("HideOnBlur did not change after switch click: before=%v after=%v", before.HideOnBlur, after.HideOnBlur)
	}
	if after.CompactMode == before.CompactMode {
		t.Errorf("CompactMode did not change after switch click: before=%v after=%v", before.CompactMode, after.CompactMode)
	}
	if after.ClipboardAware == before.ClipboardAware {
		t.Errorf("ClipboardAware did not change after switch click: before=%v after=%v", before.ClipboardAware, after.ClipboardAware)
	}

	// Reload directly from SQLite to confirm persistence beyond in-memory state.
	reloaded, err := settings.New(env.store, "")
	if err != nil {
		t.Fatalf("reload settings from SQLite: %v", err)
	}
	persisted := reloaded.CurrentConfig()
	if persisted.HideOnBlur != after.HideOnBlur ||
		persisted.CompactMode != after.CompactMode ||
		persisted.ClipboardAware != after.ClipboardAware {
		t.Fatalf("SQLite persisted settings mismatch: got %+v, want HideOnBlur=%v CompactMode=%v ClipboardAware=%v",
			persisted, after.HideOnBlur, after.CompactMode, after.ClipboardAware)
	}
	assertNoUntracked(t, tt, "p0_settings_switches_persist")
}

func TestNativeUIV3Rework_P0_ActionPanelKeyboardNav(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// Open Action Panel via real Cmd+K.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !app.actionOpen.Peek() {
		t.Fatalf("expected Cmd+K to open Action Panel")
	}
	if app.actionIdx.Peek() != 0 {
		t.Fatalf("expected initial actionIdx=0, got %d", app.actionIdx.Peek())
	}

	// Arrow Down -> index 1.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if app.actionIdx.Peek() != 1 {
		t.Fatalf("expected KeyDown in Action Panel to move actionIdx to 1, got %d", app.actionIdx.Peek())
	}

	// Arrow Up -> index 0.
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if app.actionIdx.Peek() != 0 {
		t.Fatalf("expected KeyUp in Action Panel to move actionIdx back to 0, got %d", app.actionIdx.Peek())
	}

	// Simulate an armed Tier-2 danger action and press real Esc -> closes & clears confirm arming.
	app.actionConfirmID.Set("test-danger-armed")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.actionOpen.Peek() {
		t.Fatalf("expected KeyEscape to close Action Panel")
	}
	if app.actionConfirmID.Peek() != "" {
		t.Fatalf("expected actionConfirmID cleared on Esc, got %q", app.actionConfirmID.Peek())
	}

	// Real Tab key opens Action Panel and toggles it closed cleanly.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !app.actionOpen.Peek() {
		t.Fatalf("expected KeyTab to open Action Panel")
	}
	app.actionConfirmID.Set("tab-danger-armed")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if app.actionOpen.Peek() {
		t.Fatalf("expected 2nd KeyTab to close Action Panel")
	}
	if app.actionConfirmID.Peek() != "" {
		t.Fatalf("expected actionConfirmID cleared when closed via Tab, got %q", app.actionConfirmID.Peek())
	}
	assertNoUntracked(t, tt, "p0_action_panel_keyboard_nav")
}

func TestNativeUIV3Rework_P0_CmdZUndoAndURLRevert(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	if !tt.Focused("全局搜索框") {
		t.Fatalf("expected SearchField ('全局搜索框') to be auto-focused on mount")
	}

	// Case 1: URL chip revert via real Cmd+Z while SearchField is focused.
	const targetURL = "https://linear.app/features"
	if !app.handlePasteText(targetURL) {
		t.Fatalf("expected handlePasteText(%q) to auto-chip URL", targetURL)
	}
	tt.Frame()
	if chips := app.chips.Peek(); len(chips) != 1 || chips[0].Kind != "url" || chips[0].Target != targetURL {
		t.Fatalf("expected 1 URL chip, got %+v", chips)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if len(app.chips.Peek()) != 0 {
		t.Fatalf("expected Cmd+Z to remove URL chip, got %+v", app.chips.Peek())
	}
	if app.query.Peek() != targetURL {
		t.Fatalf("expected Cmd+Z to revert query to %q, got %q", targetURL, app.query.Peek())
	}

	// Case 2: Todo Tier-1 True Undo via real Cmd+Z while SearchField is focused.
	app.query.Set("")
	app.handleQueryChanged()
	app.switchTab("todo")
	tt.Frame()
	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField: %v", err)
	}

	app.quickAddTodoItem("待撤销的真实待办", "", nil)
	tt.Frame()
	itemsBefore := app.todoSummary.Peek().Items
	var added todo.TodoItem
	foundAdded := false
	for _, it := range itemsBefore {
		if it.Title == "待撤销的真实待办" {
			added = it
			foundAdded = true
			break
		}
	}
	if !foundAdded {
		t.Fatalf("newly added todo not found in summary: %+v", itemsBefore)
	}
	countBefore := len(itemsBefore)

	app.deleteTodoWithUndo(added)
	tt.Frame()
	if got := len(app.todoSummary.Peek().Items); got != countBefore-1 {
		t.Fatalf("expected todo count %d after delete, got %d", countBefore-1, got)
	}

	if !tt.Focused("全局搜索框") {
		if err := tt.Focus("全局搜索框"); err != nil {
			t.Fatalf("refocus SearchField before Cmd+Z: %v", err)
		}
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()

	itemsAfter := app.todoSummary.Peek().Items
	if len(itemsAfter) != countBefore {
		t.Fatalf("expected Cmd+Z to restore todo count to %d, got %d", countBefore, len(itemsAfter))
	}
	restored := false
	for _, it := range itemsAfter {
		if it.ID == added.ID && it.Title == added.Title {
			restored = true
			break
		}
	}
	if !restored {
		t.Fatalf("expected deleted todo %q to be restored after Cmd+Z, got %+v", added.Title, itemsAfter)
	}

	// Case 3: Stale lastRawPaste cleared on chip removal -> Cmd+Z restores Todo, NOT stale URL.
	const staleURL = "https://stale.example.com/should-not-return"
	if !app.handlePasteText(staleURL) {
		t.Fatalf("expected handlePasteText(%q) to create URL chip", staleURL)
	}
	tt.Frame()
	chipID := app.chips.Peek()[0].ID
	app.removeContextChip(chipID)
	tt.Frame()
	if len(app.chips.Peek()) != 0 {
		t.Fatalf("expected URL chip removed, got %+v", app.chips.Peek())
	}

	app.deleteTodoWithUndo(added)
	tt.Frame()
	if got := len(app.todoSummary.Peek().Items); got != countBefore-1 {
		t.Fatalf("expected todo count %d after second delete, got %d", countBefore-1, got)
	}

	// Also ensure removing a URL chip pasted AFTER a todo delete does not leave stale URL overriding todo undo.
	if !app.handlePasteText(staleURL) {
		t.Fatalf("expected second handlePasteText(%q) to create URL chip", staleURL)
	}
	tt.Frame()
	app.removeContextChip(app.chips.Peek()[0].ID)
	tt.Frame()

	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField for Case 3 Cmd+Z: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()

	if app.query.Peek() == staleURL {
		t.Fatalf("stale lastRawPaste leaked into query on Cmd+Z: %q", app.query.Peek())
	}
	restoredCase3 := false
	for _, it := range app.todoSummary.Peek().Items {
		if it.ID == added.ID {
			restoredCase3 = true
			break
		}
	}
	if !restoredCase3 {
		t.Fatalf("expected Cmd+Z in Case 3 to restore deleted Todo %q, items=%+v", added.Title, app.todoSummary.Peek().Items)
	}
	assertNoUntracked(t, tt, "p0_cmd_z_undo_and_url_revert")
}

func TestNativeUIV3Rework_P0_ErrorToastDismissibleAndRichPaste(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// 1. Error toast sets islandError and is dismissible via IslandActionError.
	app.toast("测试错误", true)
	tt.Frame()
	if app.islandError.Peek() != "测试错误" {
		t.Fatalf("expected islandError='测试错误', got %q", app.islandError.Peek())
	}
	iv := ArbitrateIsland(app.buildIslandInput())
	if iv.Primary == nil || iv.Primary.Kind != IslandKindError || iv.Primary.ClickAction != IslandActionError {
		t.Fatalf("expected error pill with IslandActionError, got %+v", iv.Primary)
	}
	app.handleIslandClick(IslandActionError)
	tt.Frame()
	if app.islandError.Peek() != "" {
		t.Fatalf("expected islandError cleared after handleIslandClick(IslandActionError), got %q", app.islandError.Peek())
	}

	// 1b. Clicking the error toast's real "关闭" button also dismisses islandError.
	app.toast("测试错误弹窗", true)
	tt.Frame()
	if app.islandError.Peek() != "测试错误弹窗" {
		t.Fatalf("expected islandError='测试错误弹窗', got %q", app.islandError.Peek())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click error toast 关闭 button: %v", err)
	}
	tt.Frame()
	if app.islandError.Peek() != "" {
		t.Fatalf("expected islandError cleared after clicking toast 关闭 button, got %q", app.islandError.Peek())
	}

	// 2. Subsequent receipt clears lingering islandError.
	app.toast("测试错误2", true)
	tt.Frame()
	if app.islandError.Peek() != "测试错误2" {
		t.Fatalf("expected islandError='测试错误2', got %q", app.islandError.Peek())
	}
	app.showReceipt("已恢复")
	tt.Frame()
	if app.islandError.Peek() != "" {
		t.Fatalf("expected showReceipt to clear islandError, got %q", app.islandError.Peek())
	}
	if app.receiptText.Peek() != "已恢复" {
		t.Fatalf("expected receiptText='已恢复', got %q", app.receiptText.Peek())
	}

	// 3. Rich image paste via handlePasteText("") with stubbed image clipboard adds an image chip.
	app.clearContextChips()
	app.query.Set("")
	env.clipboard.SetPNG(makeTestPNG())
	tt.Frame()

	if !app.handlePasteText("") {
		t.Fatalf("expected handlePasteText(\"\") to consume rich image clipboard")
	}
	tt.Frame()
	chips := app.chips.Peek()
	if len(chips) != 1 || chips[0].Kind != "image" || len(chips[0].ImagePNG) == 0 {
		t.Fatalf("expected 1 image context chip from rich clipboard paste, got %+v", chips)
	}

	// Also verify real Cmd+V key dispatch adds image chip from stubbed image clipboard.
	app.clearContextChips()
	tt.Frame()
	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField for Cmd+V rich paste: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if chips := app.chips.Peek(); len(chips) != 1 || chips[0].Kind != "image" || len(chips[0].ImagePNG) == 0 {
		t.Fatalf("expected real Cmd+V to create 1 image context chip, got %+v", chips)
	}

	// Concealed clipboard image must never be pasted into a chip.
	app.clearContextChips()
	env.clipboard.SetPNG(makeTestPNG(), "org.nspasteboard.ConcealedType")
	if app.handlePasteText("") {
		t.Fatalf("concealed image clipboard must NOT be pasted")
	}
	if len(app.chips.Peek()) != 0 {
		t.Fatalf("expected 0 chips for concealed clipboard, got %+v", app.chips.Peek())
	}
	assertNoUntracked(t, tt, "p0_error_toast_and_rich_paste")
}

func TestNativeUIV3Rework_P0_AsyncRefreshRaceSafe(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	var wg sync.WaitGroup
	const workers = 4
	const iters = 12
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				app.RefreshAllAsync()
				time.Sleep(time.Millisecond)
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	for {
		tt.Frame()
		select {
		case <-done:
			goto drained
		default:
			time.Sleep(time.Millisecond)
		}
	}
drained:
	// Drain any final posted refresh callbacks cleanly on the UI thread.
	tt.Frame()
	tt.Frame()

	if len(app.appItems.Peek()) == 0 {
		t.Fatalf("expected seeded appItems intact after concurrent RefreshAllAsync")
	}
	assertNoUntracked(t, tt, "p0_async_refresh_race_safe")
}

func TestNativeUIV3Rework_P1_TodoZeroMatchQuickAddAndClamp(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	// Replace pre-seeded todos with exactly 1 todo "旧待办".
	for _, it := range app.todoSummary.Peek().Items {
		if err := app.svc.Todo.Delete(it.ID); err != nil {
			t.Fatalf("clear seeded todo %s: %v", it.ID, err)
		}
	}
	if _, err := app.svc.Todo.QuickAdd(todo.QuickAddRequest{Title: "旧待办"}); err != nil {
		t.Fatalf("seed 旧待办: %v", err)
	}
	app.refreshTodo()

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	app.switchTab("todo")
	tt.Frame()
	if items := app.todoSummary.Peek().Items; len(items) != 1 || items[0].Title != "旧待办" {
		t.Fatalf("expected exactly 1 seeded todo '旧待办', got %+v", items)
	}

	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField: %v", err)
	}
	tt.Type("买一杯美式")
	tt.Frame()
	if app.query.Peek() != "买一杯美式" {
		t.Fatalf("expected query='买一杯美式', got %q", app.query.Peek())
	}
	if got := len(app.todoSummary.Peek().Items); got != 0 {
		t.Fatalf("expected 0 matches for '买一杯美式', got %d", got)
	}

	// Real Enter quick-adds "买一杯美式" and clears query so both todos are listed.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.query.Peek() != "" {
		t.Fatalf("expected query cleared after zero-match quick-add, got %q", app.query.Peek())
	}
	items := app.todoSummary.Peek().Items
	if len(items) != 2 {
		t.Fatalf("expected 2 todos after quick-add, got %d: %+v", len(items), items)
	}
	hasOld, hasNew := false, false
	for _, it := range items {
		if it.Title == "旧待办" {
			hasOld = true
		}
		if it.Title == "买一杯美式" {
			hasNew = true
		}
	}
	if !hasOld || !hasNew {
		t.Fatalf("expected both '旧待办' and '买一杯美式', got %+v", items)
	}

	// Move selectedIdx to index 1 via real KeyDown, then delete item 1 -> selectedIdx clamps to 0.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if app.selectedIdx.Peek() != 1 {
		t.Fatalf("expected selectedIdx=1 after KeyDown, got %d", app.selectedIdx.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyBackspace)
	tt.Frame()
	if got := len(app.todoSummary.Peek().Items); got != 1 {
		t.Fatalf("expected 1 todo remaining after deleting index 1, got %d", got)
	}
	if app.selectedIdx.Peek() != 0 {
		t.Fatalf("expected selectedIdx clamped to 0 after deleting tail item, got %d", app.selectedIdx.Peek())
	}
	assertNoUntracked(t, tt, "p1_todo_zero_match_quick_add_clamp")
}

func TestNativeUIV3Rework_P1_PluginIsolationAndEscUnwind(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// Enter bili-music plugin and verify Cmd+K is isolated.
	view, err := app.svc.Plugins.EnterPlugin("bili-music", "bili-music", "")
	if err != nil {
		t.Fatalf("enter bili-music: %v", err)
	}
	app.runningPluginID.Set("bili-music")
	app.pluginView.Set(view)
	app.pluginBusy.Set(false)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if app.actionOpen.Peek() {
		t.Fatalf("expected Cmd+K to stay isolated (actionOpen=false) inside running plugin")
	}

	// Real Esc exits plugin cleanly.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.runningPluginID.Peek() != "" {
		t.Fatalf("expected Esc to exit running plugin, got %q", app.runningPluginID.Peek())
	}

	// Deterministic Esc unwind on Files tab: drawer -> query -> root "apps".
	app.switchTab("files")
	app.query.Set("report")
	app.handleQueryChanged()
	app.fileRootsOpen.Set(true)
	tt.Frame()
	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField before Esc unwind: %v", err)
	}

	// 1st Esc: closes fileRootsOpen drawer WITHOUT clearing query!
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.fileRootsOpen.Peek() {
		t.Fatalf("expected 1st Esc to close fileRootsOpen drawer")
	}
	if app.query.Peek() != "report" {
		t.Fatalf("expected 1st Esc to preserve query 'report' while closing drawer, got %q", app.query.Peek())
	}
	if app.tab.Peek() != "files" {
		t.Fatalf("expected 1st Esc to stay on 'files' tab, got %q", app.tab.Peek())
	}

	// 2nd Esc: clears query while staying on "files" tab.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.query.Peek() != "" {
		t.Fatalf("expected 2nd Esc to clear query, got %q", app.query.Peek())
	}
	if app.tab.Peek() != "files" {
		t.Fatalf("expected 2nd Esc to stay on 'files' tab, got %q", app.tab.Peek())
	}

	// 3rd Esc: unwinds back to root "apps" tab.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.tab.Peek() != "apps" {
		t.Fatalf("expected 3rd Esc to unwind back to 'apps' tab, got %q", app.tab.Peek())
	}
	assertNoUntracked(t, tt, "p1_plugin_isolation_and_esc_unwind")
}

func TestNativeUIV3Rework_P1_MultiFileBatchArchiveAndProjectChip(t *testing.T) {
	env := setupNativeUITestEnv(t)
	defer env.cleanup()
	app := env.app

	tmp := t.TempDir()
	projADir := filepath.Join(tmp, "vault", "研发部", "核心引擎")
	projBDir := filepath.Join(tmp, "vault", "设计部", "品牌焕新")
	if err := os.MkdirAll(projADir, 0o755); err != nil {
		t.Fatalf("mkdir projADir: %v", err)
	}
	if err := os.MkdirAll(projBDir, 0o755); err != nil {
		t.Fatalf("mkdir projBDir: %v", err)
	}

	projA, err := app.svc.Vault.AddProject("研发部", "核心引擎", projADir)
	if err != nil {
		t.Fatalf("add projA: %v", err)
	}
	projB, err := app.svc.Vault.AddProject("设计部", "品牌焕新", projBDir)
	if err != nil {
		t.Fatalf("add projB: %v", err)
	}
	app.refreshVault()

	file1 := filepath.Join(tmp, "品牌方案.pdf")
	file2 := filepath.Join(tmp, "视觉手册.md")
	if err := os.WriteFile(file1, []byte("brand-pdf-v1"), 0o644); err != nil {
		t.Fatalf("write file1: %v", err)
	}
	if err := os.WriteFile(file2, []byte("# visual guide"), 0o644); err != nil {
		t.Fatalf("write file2: %v", err)
	}

	tt := ui.NewTester(app.MainView, 780, 580)
	defer tt.Close()
	tt.Frame()

	// Singleton @project chip: adding projB replaces projA.
	app.addContextChip(MakeProjectChip(projA))
	app.addContextChip(MakeProjectChip(projB))
	tt.Frame()

	chips := app.chips.Peek()
	if len(chips) != 1 || chips[0].Kind != "project" || chips[0].ProjectID != projB.ID {
		t.Fatalf("expected exactly 1 project chip (%s), got %+v", projB.ID, chips)
	}

	// Execute standalone @project smart intent (vault_open) via real Enter.
	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField for vault_open: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.tab.Peek() != "vault" {
		t.Fatalf("expected standalone @project Enter to switch to 'vault', got %q", app.tab.Peek())
	}
	if app.vaultSelectedProj.Peek() != projB.ID {
		t.Fatalf("expected vaultSelectedProj=%q, got %q", projB.ID, app.vaultSelectedProj.Peek())
	}

	// Switch back to root, add @projB + 2 file chips, execute primary Enter -> both files archived in projB.
	app.switchTab("apps")
	app.addContextChip(MakeProjectChip(projB))
	app.addContextChip(MakeFileChip(file1))
	app.addContextChip(MakeFileChip(file2))
	tt.Frame()

	if !tt.HasText("批量归档 2 个文件") {
		t.Fatalf("expected batch archive smart intent in UI, texts=%v", tt.Texts())
	}
	if err := tt.Focus("全局搜索框"); err != nil {
		t.Fatalf("focus SearchField for batch archive: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	docs, err := app.svc.Vault.ListDocs(projB.ID, "")
	if err != nil {
		t.Fatalf("list projB docs: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 archived docs in projB, got %d: %+v", len(docs), docs)
	}
	for _, wantName := range []string{"品牌方案_v1.0.pdf", "视觉手册_v1.0.md"} {
		archived := filepath.Join(projBDir, wantName)
		if _, err := os.Stat(archived); err != nil {
			t.Fatalf("expected batch-archived file %s on disk: %v", archived, err)
		}
	}
	if len(app.chips.Peek()) != 0 {
		t.Fatalf("expected context chips cleared after batch archive, got %+v", app.chips.Peek())
	}
	assertNoUntracked(t, tt, "p1_multi_file_batch_archive")
}
