package nativeui

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/netutil"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/favorites"
	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/settings"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/updater"
	"github.com/local/mybox/internal/service/vault"
)

// Services groups all pure-Go MyBox backend domain services wired into Native UI.
type Services struct {
	Settings  *settings.Service
	Apps      *apps.Service
	Files     *filesearch.Service
	Vault     *vault.Service
	Todo      *todo.Service
	Favorites *favorites.Service
	Plugins   *plugins.Service
	Updater   *updater.Service
}

// App owns reactive signals and renders the entire MyBox Native UI (zero WebView).
type App struct {
	svc Services

	onHide      func()
	onSetPinned func(bool)

	ctxMu sync.RWMutex
	uiCtx *ui.Context

	// Global shell signals
	tab             *ui.Signal[string]
	query           *ui.Signal[string]
	selectedIdx     *ui.Signal[int]
	pinned          *ui.Signal[bool]
	themeMode       *ui.Signal[string] // "system" | "light" | "dark"
	dragOver        *ui.Signal[bool]
	droppedPaths    *ui.Signal[[]string]
	runningPluginID *ui.Signal[string]
	bannerNotice    *ui.Signal[string]

	// Apps & command palette
	appItems        *ui.Signal[[]apps.AppItem]
	matchedCommands *ui.Signal[[]plugins.CommandMatch]

	// File search
	fileKind      *ui.Signal[string]
	fileResult    *ui.Signal[filesearch.SearchResult]
	fileRootsOpen *ui.Signal[bool]
	fileRootInput *ui.Signal[string]

	// Vault
	vaultProjects     *ui.Signal[[]vault.VaultProject]
	vaultSelectedProj *ui.Signal[string]
	vaultDocs         *ui.Signal[[]vault.VaultDoc]
	vaultAddOpen      *ui.Signal[bool]
	vaultScanInput    *ui.Signal[string]
	vaultDeptInput    *ui.Signal[string]
	vaultProjInput    *ui.Signal[string]
	vaultDirInput     *ui.Signal[string]
	vaultFileInOpen   *ui.Signal[bool]
	vaultSourceInput  *ui.Signal[string]
	vaultDocNameInput *ui.Signal[string]
	vaultVerInput     *ui.Signal[string]
	vaultNoteInput    *ui.Signal[string]
	vaultMoveMode     *ui.Signal[bool]

	// Todo
	todoFilter       *ui.Signal[string]
	todoSummary      *ui.Signal[todo.Summary]
	todoTitleInput   *ui.Signal[string]
	todoNoteInput    *ui.Signal[string]
	todoAttachOpen   *ui.Signal[bool]
	todoAttachTarget *ui.Signal[string]
	todoAttachTodoID *ui.Signal[string]
	todoAttachInput  *ui.Signal[string]
	lightboxOpen     *ui.Signal[bool]
	lightboxURL      *ui.Signal[string]
	lightboxLabel    *ui.Signal[string]

	// Favorites
	favStatus        *ui.Signal[string]
	favPlatform      *ui.Signal[string]
	favResult        *ui.Signal[favorites.ListResult]
	favImportOpen    *ui.Signal[bool]
	favImportText    *ui.Signal[string]
	favBookmarkInput *ui.Signal[string]

	// Plugins & floating
	pluginList         *ui.Signal[[]plugins.PluginInfo]
	pluginInstallOpen  *ui.Signal[bool]
	pluginInstallInput *ui.Signal[string]
	pluginView         *ui.Signal[plugins.PluginView]
	pluginSearchInput  *ui.Signal[string]
	pluginEditorInput  *ui.Signal[string]
	pluginBusy         *ui.Signal[bool]
	floatingList       *ui.Signal[[]plugins.FloatingWindowState]
	musicState         *ui.Signal[plugins.MusicState]

	// Settings & In-App Updater
	settingsView     *ui.Signal[settings.View]
	shortcutInput    *ui.Signal[string]
	hideOnBlurSig    *ui.Signal[bool]
	themeIdxSig      *ui.Signal[int]
	updateState      *ui.Signal[updater.State]
	updateBannerHide *ui.Signal[bool]

	// Image decoding cache with per-URL reactive signals & direct memory/disk bypass (zero local HTTP).
	imgMu    sync.RWMutex
	imgCache map[string]*imgCacheEntry
	imgHTTP  *http.Client
}

type imgCacheEntry struct {
	src     ui.ImageSource
	ready   *ui.Signal[bool]
	loading bool
}

// New creates the Native UI application controller and hydrates initial state from Go services.
func New(svc Services) *App {
	cfgView := settings.View{}
	if svc.Settings != nil {
		cfgView = svc.Settings.Get()
	}
	theme := cfgView.Config.Theme
	if theme == "" {
		theme = "system"
	}
	themeIdx := 0
	if theme == "light" {
		themeIdx = 1
	} else if theme == "dark" {
		themeIdx = 2
	}

	a := &App{
		svc:                svc,
		tab:                ui.NewSignal("apps"),
		query:              ui.NewSignal(""),
		selectedIdx:        ui.NewSignal(0),
		pinned:             ui.NewSignal(false),
		themeMode:          ui.NewSignal(theme),
		dragOver:           ui.NewSignal(false),
		droppedPaths:       ui.NewSignalFunc([]string(nil), nil),
		runningPluginID:    ui.NewSignal(""),
		bannerNotice:       ui.NewSignal(""),
		appItems:           ui.NewSignalFunc([]apps.AppItem(nil), nil),
		matchedCommands:    ui.NewSignalFunc([]plugins.CommandMatch(nil), nil),
		fileKind:           ui.NewSignal("all"),
		fileResult:         ui.NewSignalFunc(filesearch.SearchResult{}, nil),
		fileRootsOpen:      ui.NewSignal(false),
		fileRootInput:      ui.NewSignal(""),
		vaultProjects:      ui.NewSignalFunc([]vault.VaultProject(nil), nil),
		vaultSelectedProj:  ui.NewSignal(""),
		vaultDocs:          ui.NewSignalFunc([]vault.VaultDoc(nil), nil),
		vaultAddOpen:       ui.NewSignal(false),
		vaultScanInput:     ui.NewSignal(""),
		vaultDeptInput:     ui.NewSignal(""),
		vaultProjInput:     ui.NewSignal(""),
		vaultDirInput:      ui.NewSignal(""),
		vaultFileInOpen:    ui.NewSignal(false),
		vaultSourceInput:   ui.NewSignal(""),
		vaultDocNameInput:  ui.NewSignal(""),
		vaultVerInput:      ui.NewSignal("v1.0"),
		vaultNoteInput:     ui.NewSignal(""),
		vaultMoveMode:      ui.NewSignal(false),
		todoFilter:         ui.NewSignal("all"),
		todoSummary:        ui.NewSignalFunc(todo.Summary{}, nil),
		todoTitleInput:     ui.NewSignal(""),
		todoNoteInput:      ui.NewSignal(""),
		todoAttachOpen:     ui.NewSignal(false),
		todoAttachTarget:   ui.NewSignal(""),
		todoAttachTodoID:   ui.NewSignal(""),
		todoAttachInput:    ui.NewSignal(""),
		lightboxOpen:       ui.NewSignal(false),
		lightboxURL:        ui.NewSignal(""),
		lightboxLabel:      ui.NewSignal(""),
		favStatus:          ui.NewSignal("unread"),
		favPlatform:        ui.NewSignal("all"),
		favResult:          ui.NewSignalFunc(favorites.ListResult{}, nil),
		favImportOpen:      ui.NewSignal(false),
		favImportText:      ui.NewSignal(""),
		favBookmarkInput:   ui.NewSignal(""),
		pluginList:         ui.NewSignalFunc([]plugins.PluginInfo(nil), nil),
		pluginInstallOpen:  ui.NewSignal(false),
		pluginInstallInput: ui.NewSignal(""),
		pluginView:         ui.NewSignalFunc(plugins.PluginView{}, nil),
		pluginSearchInput:  ui.NewSignal(""),
		pluginEditorInput:  ui.NewSignal(""),
		pluginBusy:         ui.NewSignal(false),
		floatingList:       ui.NewSignalFunc([]plugins.FloatingWindowState(nil), nil),
		musicState:         ui.NewSignalFunc(plugins.MusicState{Index: -1}, nil),
		settingsView:       ui.NewSignalFunc(cfgView, nil),
		shortcutInput:      ui.NewSignal(cfgView.Config.Shortcut),
		hideOnBlurSig:      ui.NewSignal(cfgView.Config.HideOnBlur),
		themeIdxSig:        ui.NewSignal(themeIdx),
		updateState:        ui.NewSignalFunc(initialUpdateState(svc.Updater), nil),
		updateBannerHide:   ui.NewSignal(false),
		imgCache:           make(map[string]*imgCacheEntry),
		imgHTTP:            netutil.DirectClient(8 * time.Second),
	}

	if svc.Plugins != nil {
		svc.Plugins.SetHooks(
			func(pluginID string, view plugins.PluginView) {
				a.postUI(func() {
					if a.runningPluginID.Peek() == pluginID {
						a.pluginView.Set(view)
						if view.Editor != nil && a.pluginEditorInput.Peek() != view.Editor.Value {
							a.pluginEditorInput.Set(view.Editor.Value)
						}
					}
				})
			},
			func(st plugins.MusicState, _ bool) {
				a.postUI(func() {
					a.musicState.Set(st)
				})
			},
			func(wins []plugins.FloatingWindowState) {
				a.postUI(func() {
					a.floatingList.Set(wins)
				})
			},
			func() {
				a.postUI(func() {
					a.refreshTodo()
				})
			},
		)
	}

	if svc.Updater != nil {
		svc.Updater.SetOnChange(func(st updater.State) {
			a.postUI(func() {
				a.updateState.Set(st)
				if st.Status == updater.StatusAvailable || st.Status == updater.StatusInstalled {
					a.updateBannerHide.Set(false)
				}
				if st.RolledBackFrom != "" && st.Message != "" {
					a.toast(st.Message, true)
				}
			})
		})
	}

	a.RefreshAll()
	return a
}

func initialUpdateState(u *updater.Service) updater.State {
	if u != nil {
		return u.State()
	}
	return updater.State{
		Status:         updater.StatusIdle,
		CurrentVersion: updater.DefaultVersion,
		ReleaseURL:     updater.ReleasesPageURL,
	}
}

// OpenUpdateCheck switches to Settings and triggers an in-app update check (used by tray menu).
func (a *App) OpenUpdateCheck() {
	a.postUI(func() {
		a.updateBannerHide.Set(false)
		a.switchTab("settings")
		if a.svc.Updater != nil {
			a.svc.Updater.CheckAsync()
		}
	})
}

// SetWindowHooks wires native shell window actions (hide/pin) into the UI controller.
func (a *App) SetWindowHooks(onHide func(), onSetPinned func(bool)) {
	a.onHide = onHide
	a.onSetPinned = onSetPinned
}

// ReceiveDroppedFiles accepts real OS file paths dropped onto the desktop window.
func (a *App) ReceiveDroppedFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	cp := append([]string(nil), paths...)
	a.postUI(func() {
		a.droppedPaths.Set(cp)
		a.toast(fmt.Sprintf("已拖入 %d 个本地文件，可直接归档或加入待办", len(cp)), false)
	})
}

// RefreshAll reloads state for every module synchronously (safe before window opens or inside UI thread).
func (a *App) RefreshAll() {
	a.refreshApps()
	a.refreshFiles()
	a.refreshVault()
	a.refreshTodo()
	a.refreshFavorites()
	a.refreshPlugins()
	a.refreshSettings()
}

func (a *App) postUI(fn func()) {
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

func (a *App) toast(msg string, isErr bool) {
	a.bannerNotice.Set(msg)
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx != nil {
		kind := ""
		if isErr {
			kind = "error"
		}
		ctx.AddToast(ui.Toast{
			ID:      "mybox-status",
			Title:   msg,
			Type:    kind,
			Timeout: 2600 * time.Millisecond,
		})
	}
}

func (a *App) applyThemeToCtx(mode string) {
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx == nil {
		return
	}
	switch mode {
	case "light":
		ctx.SetTheme(ui.LightTheme())
	case "dark":
		ctx.SetTheme(ui.DarkTheme())
	default:
		ctx.SetThemes(ui.LightTheme(), ui.DarkTheme())
	}
}

func (a *App) cycleTheme() {
	cur := a.themeMode.Peek()
	next := "light"
	nextIdx := 1
	switch cur {
	case "system":
		next = "light"
		nextIdx = 1
	case "light":
		next = "dark"
		nextIdx = 2
	default:
		next = "system"
		nextIdx = 0
	}
	a.setTheme(next, nextIdx)
}

func (a *App) setTheme(mode string, idx int) {
	a.themeMode.Set(mode)
	a.themeIdxSig.Set(idx)
	a.applyThemeToCtx(mode)
	if a.svc.Settings != nil {
		if view, err := a.svc.Settings.UpdateTheme(mode); err == nil {
			a.settingsView.Set(view)
		}
	}
}

func (a *App) togglePinned() {
	next := !a.pinned.Peek()
	a.pinned.Set(next)
	if a.onSetPinned != nil {
		a.onSetPinned(next)
	}
	if next {
		a.toast("已固定窗口，失焦时不会自动隐藏", false)
	} else {
		a.toast("已取消固定", false)
	}
}

func (a *App) switchTab(t string) {
	a.runningPluginID.Set("")
	a.tab.Set(t)
	a.selectedIdx.Set(0)
	switch t {
	case "apps":
		a.refreshApps()
	case "files":
		a.refreshFiles()
	case "vault":
		a.refreshVault()
	case "todo":
		a.refreshTodo()
	case "favorites":
		a.refreshFavorites()
	case "plugins":
		a.refreshPlugins()
	case "settings":
		a.refreshSettings()
	}
}

func (a *App) handleQueryChanged() {
	raw := a.query.Peek()
	lower := strings.ToLower(raw)

	// uTools-style quick prefixes from Apps mode
	if a.tab.Peek() == "apps" && a.runningPluginID.Peek() == "" {
		switch {
		case strings.HasPrefix(lower, "f "):
			a.query.Set(strings.TrimSpace(raw[2:]))
			a.switchTab("files")
			return
		case strings.HasPrefix(lower, "v "):
			a.query.Set(strings.TrimSpace(raw[2:]))
			a.switchTab("vault")
			return
		case strings.HasPrefix(lower, "t "):
			a.query.Set(strings.TrimSpace(raw[2:]))
			a.switchTab("todo")
			return
		case strings.HasPrefix(lower, "c "):
			a.query.Set(strings.TrimSpace(raw[2:]))
			a.switchTab("favorites")
			return
		}
	}

	a.selectedIdx.Set(0)
	switch a.tab.Peek() {
	case "apps":
		a.refreshApps()
	case "files":
		a.refreshFiles()
	case "vault":
		a.refreshVault()
	case "todo":
		a.refreshTodo()
	case "favorites":
		a.refreshFavorites()
	}
}

func (a *App) handleQuerySubmit() {
	if a.runningPluginID.Peek() != "" {
		return
	}
	idx := a.selectedIdx.Peek()
	switch a.tab.Peek() {
	case "apps":
		cmds := a.matchedCommands.Peek()
		if idx < len(cmds) {
			a.openPlugin(cmds[idx].PluginID, cmds[idx].FeatureCode, a.query.Peek())
			return
		}
		appIdx := idx - len(cmds)
		items := a.appItems.Peek()
		if appIdx >= 0 && appIdx < len(items) && a.svc.Apps != nil {
			if err := a.svc.Apps.Launch(items[appIdx].Path); err != nil {
				a.toast("启动应用失败："+err.Error(), true)
			}
		}
	case "files":
		res := a.fileResult.Peek()
		if idx >= 0 && idx < len(res.Items) && a.svc.Files != nil {
			if err := a.svc.Files.OpenFile(res.Items[idx].Path); err != nil {
				a.toast("打开文件失败："+err.Error(), true)
			}
		}
	case "todo":
		q := strings.TrimSpace(a.query.Peek())
		if q != "" && a.svc.Todo != nil {
			if _, err := a.svc.Todo.QuickAdd(todo.QuickAddRequest{Title: q, SourceType: "launcher"}); err != nil {
				a.toast("添加待办失败："+err.Error(), true)
			} else {
				a.query.Set("")
				a.refreshTodo()
				a.toast("已加入待办："+q, false)
			}
		}
	}
}

func (a *App) refreshApps() {
	q := a.query.Peek()
	if a.svc.Apps != nil {
		if items, err := a.svc.Apps.Search(q, 40); err == nil {
			a.appItems.Set(items)
		}
	}
	if a.svc.Plugins != nil {
		if strings.TrimSpace(q) != "" {
			a.matchedCommands.Set(a.svc.Plugins.SearchCommands(q))
		} else {
			a.matchedCommands.Set(nil)
		}
	}
}

func (a *App) refreshFiles() {
	if a.svc.Files == nil {
		return
	}
	res := a.svc.Files.Search(filesearch.SearchQuery{
		Query: a.query.Peek(),
		Kind:  a.fileKind.Peek(),
		Limit: 80,
	})
	a.fileResult.Set(res)
}

func (a *App) refreshVault() {
	if a.svc.Vault == nil {
		return
	}
	projs, err := a.svc.Vault.ListProjects()
	if err == nil {
		a.vaultProjects.Set(projs)
	}
	docs, err := a.svc.Vault.ListDocs(a.vaultSelectedProj.Peek(), a.query.Peek())
	if err == nil {
		a.vaultDocs.Set(docs)
	}
}

func (a *App) refreshTodo() {
	if a.svc.Todo == nil {
		return
	}
	sum, err := a.svc.Todo.List(a.todoFilter.Peek(), a.query.Peek())
	if err == nil {
		a.todoSummary.Set(sum)
	}
}

func (a *App) refreshFavorites() {
	if a.svc.Favorites == nil {
		return
	}
	res, err := a.svc.Favorites.List(favorites.ListFilter{
		Status:   a.favStatus.Peek(),
		Platform: a.favPlatform.Peek(),
		Query:    a.query.Peek(),
	})
	if err == nil {
		a.favResult.Set(res)
	}
}

func (a *App) refreshPlugins() {
	if a.svc.Plugins == nil {
		return
	}
	a.pluginList.Set(a.svc.Plugins.List())
	a.floatingList.Set(a.svc.Plugins.ListFloatingWindows())
	a.musicState.Set(a.svc.Plugins.GetMusicState())
}

func (a *App) refreshSettings() {
	if a.svc.Settings == nil {
		return
	}
	v := a.svc.Settings.Get()
	a.settingsView.Set(v)
	a.shortcutInput.Set(v.Config.Shortcut)
	a.hideOnBlurSig.Set(v.Config.HideOnBlur)
}

// loadRemoteImage resolves local app icons & todo attachments directly from memory/disk
// (zero loopback TCP HTTP), and fetches remote cover images asynchronously with per-URL signal updates.
func (a *App) loadRemoteImage(imgURL string) ui.ImageSource {
	if strings.TrimSpace(imgURL) == "" {
		return nil
	}

	a.imgMu.RLock()
	entry, exists := a.imgCache[imgURL]
	a.imgMu.RUnlock()

	if !exists {
		a.imgMu.Lock()
		entry, exists = a.imgCache[imgURL]
		if !exists {
			if len(a.imgCache) >= 512 {
				clear(a.imgCache)
			}
			entry = &imgCacheEntry{ready: ui.NewSignal(false)}
			// Fast synchronous zero-HTTP path for local in-memory app icons and local todo attachments.
			if raw, ok := a.tryLoadLocalImageBytes(imgURL); ok {
				if decoded, err := ui.DecodeImage(raw); err == nil && decoded != nil {
					entry.src = decoded
					entry.ready.Set(true)
				}
			}
			a.imgCache[imgURL] = entry
		}
		a.imgMu.Unlock()
	}

	// Track ONLY this URL's signal so loading one icon never redraws unrelated rows.
	if entry.ready.Get() {
		a.imgMu.RLock()
		src := entry.src
		a.imgMu.RUnlock()
		return src
	}

	a.imgMu.Lock()
	if entry.loading {
		a.imgMu.Unlock()
		return nil
	}
	entry.loading = true
	a.imgMu.Unlock()

	go func(u string, ent *imgCacheEntry) {
		var data []byte
		if raw, ok := a.tryLoadLocalImageBytes(u); ok {
			data = raw
		} else {
			resp, err := a.imgHTTP.Get(u)
			if err == nil {
				if resp.StatusCode < 400 {
					data, _ = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
				}
				resp.Body.Close()
			}
		}
		var decoded ui.ImageSource
		if len(data) > 0 {
			decoded, _ = ui.DecodeImage(data)
		}
		a.imgMu.Lock()
		ent.loading = false
		if decoded != nil {
			ent.src = decoded
		}
		a.imgMu.Unlock()
		if decoded != nil {
			a.postUI(func() {
				ent.ready.Set(true)
			})
		}
	}(imgURL, entry)
	return nil
}

func (a *App) tryLoadLocalImageBytes(imgURL string) ([]byte, bool) {
	if a.svc.Apps != nil && strings.Contains(imgURL, "/icons/") {
		if b, ok := a.svc.Apps.IconBytesByURL(imgURL); ok && len(b) > 0 {
			return b, true
		}
	}
	if a.svc.Todo != nil && strings.Contains(imgURL, "/attachments/") {
		if b, ok := a.svc.Todo.AttachmentBytesByURL(imgURL); ok && len(b) > 0 {
			return b, true
		}
	}
	return nil, false
}

func (a *App) avatarOrImage(imgURL string, size float32, radius float32, fallback string, accent bool) {
	bg := colorChipBg
	fg := s.Palette.TextMuted
	if accent {
		bg = s.LightDark(s.RGBA(37, 99, 235, 0.14), s.RGBA(59, 130, 246, 0.22))
		fg = s.Palette.Accent
	}
	ui.Box().Style(
		s.Width(s.Px(size)),
		s.Height(s.Px(size)),
		s.Radius(radius),
		s.Background(bg),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Children(func() {
		ui.Dynamic(func() {
			if src := a.loadRemoteImage(imgURL); src != nil {
				ui.Image(func() ui.ImageSource { return src }).Fit(ui.Cover).Style(s.Width(s.Px(size)), s.Height(s.Px(size)))
				return
			}
			ui.Text(firstRuneUpper(fallback)).Style(
				s.FontSize(size*0.42),
				s.FontWeight(s.Bold),
				s.TextColor(fg),
			)
		})
	})
}

func (a *App) searchPlaceholder() string {
	if a.runningPluginID.Get() != "" {
		return "当前在插件中，按 Esc 返回主面板…"
	}
	switch a.tab.Get() {
	case "files":
		return "搜索本地文件… 支持 ext:pdf  dir:  file:  拼音首字母"
	case "vault":
		return "筛选部门项目文档名、版本号或备注…"
	case "todo":
		return "筛选待办，或输入内容直接回车快速新增一条待办…"
	case "favorites":
		return "搜索抖音 / 知乎 / 小红书收藏标题或作者…"
	case "plugins":
		return "筛选已安装的 JS 插件…"
	case "settings":
		return "在下方调整全局快捷键、外观主题与失焦隐藏设置"
	default:
		return "搜索应用、拼音或插件命令… (f 文件 / v 归档 / t 待办 / c 收藏 / bz 音乐)"
	}
}

// MainView constructs the complete MyGo Native UI launcher view tree.
func (a *App) MainView() {
	ctx := ui.Current()
	a.ctxMu.Lock()
	a.uiCtx = ctx
	a.ctxMu.Unlock()
	a.applyThemeToCtx(a.themeMode.Peek())

	// Window-level keyboard navigation
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.lightboxOpen.Peek() {
			a.lightboxOpen.Set(false)
			return
		}
		if a.runningPluginID.Peek() != "" {
			a.runningPluginID.Set("")
			return
		}
		if a.query.Peek() != "" {
			a.query.Set("")
			a.handleQueryChanged()
			return
		}
		if a.onHide != nil {
			a.onHide()
		}
	})
	ui.Shortcut(0, ui.KeyDown, func() {
		a.moveSelection(1)
	})
	ui.Shortcut(0, ui.KeyUp, func() {
		a.moveSelection(-1)
	})

	// Root window container with native OS file drag-and-drop support
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.Overflow(s.Clip),
	).OnFileDragOver(func(over bool) {
		a.dragOver.Set(over)
	}).OnFileDrop(func(files []string) {
		a.dragOver.Set(false)
		if len(files) > 0 {
			a.droppedPaths.Set(append([]string(nil), files...))
			a.toast(fmt.Sprintf("已拖入 %d 个本地文件，可直接归档或加入待办", len(files)), false)
		}
	}).Children(func() {
		// 1. Top Draggable Search Header
		a.renderHeader()

		// 2. Mode Tab Bar (hidden while inside a running plugin to keep focus clean)
		ui.Show(func() bool { return a.runningPluginID.Get() == "" }, func() {
			a.renderTabStrip()
		})

		// 3. Native File Drop Bar
		ui.Show(func() bool { return a.dragOver.Get() || len(a.droppedPaths.Get()) > 0 }, func() {
			a.renderDropBar()
		})

		// 3b. In-App Update Ready / Available Banner
		ui.Show(func() bool {
			if a.updateBannerHide.Get() {
				return false
			}
			st := a.updateState.Get().Status
			return st == updater.StatusAvailable || st == updater.StatusDownloading || st == updater.StatusInstalled
		}, func() {
			a.renderUpdateBanner()
		})

		ui.Divider()

		// 4. Main Scrollable Workspace
		ui.ScrollView().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Scroll),
		).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(12, 14),
				s.Gap(10),
			).Children(func() {
				ui.DynamicOn(func() string {
					if pid := a.runningPluginID.Get(); pid != "" {
						return "plugin:" + pid
					}
					return "tab:" + a.tab.Get()
				}, func(route string) {
					if strings.HasPrefix(route, "plugin:") {
						pid := strings.TrimPrefix(route, "plugin:")
						ui.Dynamic(func() { a.renderRunningPluginView(pid) })
						return
					}
					switch strings.TrimPrefix(route, "tab:") {
					case "files":
						a.renderFilesView()
					case "vault":
						ui.Dynamic(a.renderVaultView)
					case "todo":
						ui.Dynamic(a.renderTodoView)
					case "favorites":
						ui.Dynamic(a.renderFavoritesView)
					case "plugins":
						ui.Dynamic(a.renderPluginsManagerView)
					case "settings":
						ui.Dynamic(a.renderSettingsView)
					default:
						a.renderAppsView()
					}
				})
			})
		})

		ui.Divider()

		// 5. Compact Bottom Status & Mini Music Bar
		a.renderFooter()
	})

	// Lightbox image preview dialog for Todo image attachments
	ui.Dialog(a.lightboxOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(s.Px(540)),
			s.MaxWidth(s.Percent(92)),
			s.Background(s.Palette.Surface),
			s.Radius(14),
			s.Padding(14),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
		)
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(func() string {
					lbl := a.lightboxLabel.Get()
					if lbl == "" {
						return "图片预览"
					}
					return lbl
				}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
				smallButton("关闭", false, false, func() { a.lightboxOpen.Set(false) })
			})
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(s.Px(340)),
				s.Radius(10),
				s.Background(s.Palette.Background),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Dynamic(func() {
					if src := a.loadRemoteImage(a.lightboxURL.Get()); src != nil {
						ui.Image(func() ui.ImageSource { return src }).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Px(340)))
					} else {
						ui.Text("正在加载高清图片…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		})
	})
}

func (a *App) moveSelection(delta int) {
	if a.runningPluginID.Peek() != "" {
		return
	}
	maxCount := 0
	switch a.tab.Peek() {
	case "apps":
		maxCount = len(a.matchedCommands.Peek()) + len(a.appItems.Peek())
	case "files":
		maxCount = len(a.fileResult.Peek().Items)
	}
	if maxCount <= 0 {
		a.selectedIdx.Set(0)
		return
	}
	next := (a.selectedIdx.Peek() + delta + maxCount) % maxCount
	a.selectedIdx.Set(next)
}

func (a *App) renderHeader() {
	ui.Row().DragWindow().Style(
		s.Width(s.Fill),
		s.Padding(12, 14, 8, 14),
		s.Gap(8),
		s.Align(s.Center),
	).Children(func() {
		// Brand badge
		ui.Row().Style(
			s.Padding(5, 9),
			s.Radius(9),
			s.Background(s.Palette.Accent),
			s.Align(s.Center),
			s.Gap(5),
			s.NoShrink(true),
		).Children(func() {
			ui.Text("MyBox").Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.AccentText))
		})

		// Unified Command Search Field
		sf := ui.SearchField(a.query).
			Placeholder(a.searchPlaceholder).
			OnChange(func() { a.handleQueryChanged() }).
			OnSubmit(func() { a.handleQuerySubmit() })
		sf.Label("全局搜索框").Style(s.Grow(1), s.MinWidth(s.Px(120)))

		// Pin button
		ui.Dynamic(func() {
			p := a.pinned.Get()
			lbl := "固定"
			if p {
				lbl = "已固定"
			}
			chipButton(lbl, p, a.togglePinned)
		})

		// Theme toggle button
		ui.Dynamic(func() {
			m := a.themeMode.Get()
			lbl := "自动"
			if m == "light" {
				lbl = "浅色"
			} else if m == "dark" {
				lbl = "深色"
			}
			chipButton(lbl, false, a.cycleTheme)
		})
	})
}

func (a *App) renderTabStrip() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(0, 14, 10, 14),
		s.Gap(6),
		s.Wrap(true),
		s.Align(s.Center),
	).Children(func() {
		ui.Dynamic(func() {
			cur := a.tab.Get()
			todoCnt := a.todoSummary.Get().TodoCount
			favRes := a.favResult.Get()

			todoLbl := "待办"
			if todoCnt > 0 {
				todoLbl = fmt.Sprintf("待办 %d", todoCnt)
			}
			favLbl := "收藏"
			if favRes.StaleCount > 0 {
				favLbl = fmt.Sprintf("收藏 %d!", favRes.StaleCount)
			} else if favRes.UnreadCount > 0 {
				favLbl = fmt.Sprintf("收藏 %d", favRes.UnreadCount)
			}

			upSt := a.updateState.Get().Status
			settingsLbl := "设置"
			if upSt == updater.StatusAvailable || upSt == updater.StatusInstalled {
				settingsLbl = "设置 ↑"
			}

			tabs := []struct {
				id    string
				label string
			}{
				{"apps", "应用启动"},
				{"files", "文件搜索"},
				{"vault", "部门归档"},
				{"todo", todoLbl},
				{"favorites", favLbl},
				{"plugins", "JS 插件"},
				{"settings", settingsLbl},
			}
			for _, t := range tabs {
				tid := t.id
				chipButton(t.label, cur == tid, func() { a.switchTab(tid) })
			}
		})
	})
}

func (a *App) renderDropBar() {
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14, 10, 14)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(9, 12),
			s.Radius(10),
			s.Background(colorDropBg),
			s.BorderWidth(1),
			s.BorderColor(colorDropBorder),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Wrap(true),
			s.Gap(8),
		).Children(func() {
			ui.Dynamic(func() {
				if a.dragOver.Get() {
					ui.Text("松开鼠标即可接收本地文件（支持一键归档到部门项目或加入待办）").Style(
						s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent),
					)
					return
				}
				paths := a.droppedPaths.Get()
				if len(paths) == 0 {
					return
				}
				first := filepath.Base(paths[0])
				summary := fmt.Sprintf("已拖入：%s", first)
				if len(paths) > 1 {
					summary = fmt.Sprintf("已拖入 %d 个文件（%s 等）", len(paths), first)
				}
				ui.Text(summary).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					smallButton("归档到部门项目", true, false, func() {
						a.vaultSourceInput.Set(paths[0])
						a.vaultFileInOpen.Set(true)
						a.suggestVaultForCurrent()
						a.droppedPaths.Set(nil)
						a.switchTab("vault")
					})
					smallButton("全部加入待办", false, false, func() {
						a.addPathsToTodo(paths)
						a.droppedPaths.Set(nil)
					})
					smallButton("清除", false, false, func() {
						a.droppedPaths.Set(nil)
					})
				})
			})
		})
	})
}

func (a *App) renderUpdateBanner() {
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14, 10, 14)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 12),
			s.Radius(10),
			s.Background(colorDropBg),
			s.BorderWidth(1),
			s.BorderColor(colorDropBorder),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Wrap(true),
			s.Gap(8),
		).Children(func() {
			ui.Dynamic(func() {
				up := a.updateState.Get()
				msg := up.Message
				if msg == "" {
					msg = fmt.Sprintf("发现新版本 v%s", up.LatestVersion)
				}
				ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(s.Px(140)))
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					switch up.Status {
					case updater.StatusAvailable:
						if up.AutoUpdateReady {
							smallButton("立即更新", true, false, func() {
								if a.svc.Updater != nil {
									a.svc.Updater.InstallAsync()
								}
							})
						} else {
							smallButton("前往下载", true, false, func() {
								if a.svc.Updater != nil {
									_ = a.svc.Updater.OpenReleasesPage()
								}
							})
						}
						smallButton("查看详情", false, false, func() {
							a.switchTab("settings")
						})
						smallButton("稍后", false, false, func() {
							a.updateBannerHide.Set(true)
						})
					case updater.StatusDownloading:
						pillTag(fmt.Sprintf("%.0f%%", up.Progress*100), true)
					case updater.StatusInstalled:
						smallButton("立即重启升级", true, false, func() {
							if a.svc.Updater != nil {
								a.svc.Updater.Relaunch()
							}
						})
					}
				})
			})
		})
	})
}

func (a *App) addPathsToTodo(paths []string) {
	if a.svc.Todo == nil || len(paths) == 0 {
		return
	}
	atts := make([]todo.AttachmentInput, 0, len(paths))
	for _, p := range paths {
		atts = append(atts, todo.AttachmentInput{
			Kind:   "file",
			Target: p,
			Label:  filepath.Base(p),
		})
	}
	title := "处理文件：" + filepath.Base(paths[0])
	if len(paths) > 1 {
		title = fmt.Sprintf("处理 %d 个文件（%s 等）", len(paths), filepath.Base(paths[0]))
	}
	if _, err := a.svc.Todo.QuickAdd(todo.QuickAddRequest{
		Title:       title,
		SourceType:  "drop",
		Attachments: atts,
	}); err != nil {
		a.toast("加入待办失败："+err.Error(), true)
		return
	}
	a.refreshTodo()
	a.switchTab("todo")
	a.toast("已将拖入文件加入待办", false)
}

func (a *App) renderFooter() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(7, 14),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Wrap(true),
		s.Gap(8),
	).Children(func() {
		ui.Dynamic(func() {
			sc := a.settingsView.Get().Config.Shortcut
			if sc == "" {
				sc = "Alt+Space"
			}
			hint := fmt.Sprintf("%s 唤起 · ↑↓ 选择 · Enter 打开 · Esc 返回", sc)
			ui.Text(hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
		})

		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				ms := a.musicState.Get()
				if len(ms.Queue) > 0 && ms.Index >= 0 && ms.Index < len(ms.Queue) {
					tr := ms.Queue[ms.Index]
					prefix := "♪ "
					if ms.Playing {
						prefix = "▶ "
					}
					smallButton(prefix+truncateRunes(tr.Title, 14), false, false, func() {
						if a.svc.Plugins != nil {
							_, _ = a.svc.Plugins.CreateFloatingWindow("bili-music", plugins.FloatingWindowOptions{
								ID:          "bili-music-mini",
								Kind:        "music",
								Title:       "B 站音乐 · 迷你悬浮窗",
								Width:       360,
								Height:      146,
								AlwaysOnTop: true,
							})
						}
					})
				}
			})
			pillTag("原生 UI · 零 WebView", true)
		})
	})
}

func truncateRunes(str string, max int) string {
	r := []rune(str)
	if len(r) <= max {
		return str
	}
	return string(r[:max]) + "…"
}
