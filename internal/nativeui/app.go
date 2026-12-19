package nativeui

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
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

// App owns reactive signals and renders the entire MyBox v3 Native UI (zero WebView).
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
	runningPluginID *ui.Signal[string]
	searchInputEl   *ui.TextInputElement

	// Super Input v3 context chips, non-intrusive clipboard suggestion & raw-paste undo
	chips             *ui.Signal[[]ContextChip]
	armedChipID       *ui.Signal[string]
	clipSuggestion    *ui.Signal[*todo.ClipboardSnapshot]
	dismissedClipFP   string
	lastRawPaste      string
	lastRawPasteChip  string
	rawPasteRequested bool

	// Unified Action Panel (Tab / Cmd+K) & Tier-2 300ms confirm guard
	actionOpen      *ui.Signal[bool]
	actionQuery     *ui.Signal[string]
	actionIdx       *ui.Signal[int]
	actionConfirmID *ui.Signal[string]
	confirmGuard    ConfirmGuard

	// Tier-1 True Undo (Cmd+Z)
	undoMu   sync.Mutex
	lastUndo *UndoRecord

	// Bottom Status Island & Concurrency Guards
	islandMu         sync.Mutex
	receiptText      *ui.Signal[string]
	receiptAt        time.Time
	islandError      *ui.Signal[string]
	musicPausedAt    time.Time
	indexDoneAt      time.Time
	islandTick       *ui.Signal[int]
	navFreeze        NavFreezeGuard
	navFreezePending *ui.Signal[int]
	spinDelay        SpinDelayGuard
	pluginBusySeq    uint64
	autoReset        AutoResetTracker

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
	pluginShowBusy     *ui.Signal[bool]
	floatingList       *ui.Signal[[]plugins.FloatingWindowState]
	musicState         *ui.Signal[plugins.MusicState]

	// Settings & In-App Updater
	settingsView      *ui.Signal[settings.View]
	shortcutInput     *ui.Signal[string]
	hideOnBlurSig     *ui.Signal[bool]
	compactModeSig    *ui.Signal[bool]
	clipboardAwareSig *ui.Signal[bool]
	autoResetSecSig   *ui.Signal[int]
	updateState       *ui.Signal[updater.State]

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

	a := &App{
		svc:                svc,
		tab:                ui.NewSignal("apps"),
		query:              ui.NewSignal(""),
		selectedIdx:        ui.NewSignal(0),
		pinned:             ui.NewSignal(false),
		themeMode:          ui.NewSignal(theme),
		dragOver:           ui.NewSignal(false),
		runningPluginID:    ui.NewSignal(""),
		chips:              ui.NewSignalFunc([]ContextChip(nil), nil),
		armedChipID:        ui.NewSignal(""),
		clipSuggestion:     ui.NewSignalFunc[*todo.ClipboardSnapshot](nil, nil),
		actionOpen:         ui.NewSignal(false),
		actionQuery:        ui.NewSignal(""),
		actionIdx:          ui.NewSignal(0),
		actionConfirmID:    ui.NewSignal(""),
		receiptText:        ui.NewSignal(""),
		islandError:        ui.NewSignal(""),
		islandTick:         ui.NewSignal(0),
		navFreezePending:   ui.NewSignal(0),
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
		pluginShowBusy:     ui.NewSignal(false),
		floatingList:       ui.NewSignalFunc([]plugins.FloatingWindowState(nil), nil),
		musicState:         ui.NewSignalFunc(plugins.MusicState{Index: -1}, nil),
		settingsView:       ui.NewSignalFunc(cfgView, nil),
		shortcutInput:      ui.NewSignal(cfgView.Config.Shortcut),
		hideOnBlurSig:      ui.NewSignal(cfgView.Config.HideOnBlur),
		compactModeSig:     ui.NewSignal(cfgView.Config.CompactMode),
		clipboardAwareSig:  ui.NewSignal(cfgView.Config.ClipboardAware),
		autoResetSecSig:    ui.NewSignal(cfgView.Config.AutoResetSeconds),
		updateState:        ui.NewSignalFunc(initialUpdateState(svc.Updater), nil),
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
					prev := a.musicState.Peek()
					if prev.Playing && !st.Playing {
						now := time.Now()
						a.islandMu.Lock()
						a.musicPausedAt = now
						a.islandMu.Unlock()
						a.scheduleIslandBump(IslandMusicPauseYield + 100*time.Millisecond)
					} else if st.Playing {
						a.islandMu.Lock()
						a.musicPausedAt = time.Time{}
						a.islandMu.Unlock()
					}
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

// OnWindowShow runs when the desktop launcher panel becomes visible:
// applies Raycast-style 60s Pop-to-Root and non-intrusive privacy-guarded clipboard peek.
func (a *App) OnWindowShow() {
	a.postUI(func() {
		resetSec := a.autoResetSecSig.Peek()
		if a.autoReset.CheckOnShow(time.Now(), resetSec) {
			a.popToRoot()
		}
		a.checkClipboardOnShow()
	})
}

// OnWindowHide records blur/hide timestamp for Auto-Reset Pop-to-Root.
func (a *App) OnWindowHide() {
	a.postUI(func() {
		a.autoReset.MarkHidden(time.Now())
		a.closeActionPanel()
	})
}

// checkClipboardOnShow inspects the OS clipboard non-intrusively without overwriting user typing.
func (a *App) checkClipboardOnShow() {
	if a.svc.Todo == nil || !a.clipboardAwareSig.Peek() {
		return
	}
	snap := a.svc.Todo.PeekClipboard()
	if snap.Concealed || snap.Kind == "empty" || snap.Fingerprint == "" {
		return
	}
	if snap.Fingerprint == a.dismissedClipFP {
		return
	}
	// Only show gentle suggestion for actionable clipboard content (files, image, share copy, URL).
	if snap.Kind == "text" {
		return
	}
	cp := snap
	a.clipSuggestion.Set(&cp)
}

// acceptClipboardSuggestion promotes the gentle clipboard suggestion into an explicit ContextChip.
func (a *App) acceptClipboardSuggestion() {
	snap := a.clipSuggestion.Peek()
	if snap == nil {
		return
	}
	a.dismissedClipFP = snap.Fingerprint
	a.clipSuggestion.Set(nil)
	switch snap.Kind {
	case "files":
		for _, p := range snap.Files {
			a.addContextChip(MakeFileChip(p))
		}
	case "image":
		a.addContextChip(MakeImageChip(snap.Label, snap.ImagePNG))
	case "share":
		a.addContextChip(MakeShareChip(snap.Text))
	case "url":
		a.addContextChip(MakeURLChip(snap.Text))
	}
	a.selectedIdx.Set(0)
}

func (a *App) dismissClipboardSuggestion() {
	if snap := a.clipSuggestion.Peek(); snap != nil {
		a.dismissedClipFP = snap.Fingerprint
	}
	a.clipSuggestion.Set(nil)
}

// ReceiveDroppedFiles accepts real OS file paths dropped onto the desktop window,
// turning them directly into Super Input Context Chips with zero-modal smart intents.
func (a *App) ReceiveDroppedFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	cp := append([]string(nil), paths...)
	a.postUI(func() {
		for _, p := range cp {
			a.addContextChip(MakeFileChip(p))
		}
		a.selectedIdx.Set(0)
		a.showReceipt(fmt.Sprintf("已载入 %d 个文件 · 按 ↵ 直接执行", len(cp)))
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

// RefreshAllAsync marshals a full refresh onto the MyGo UI thread (safe from background goroutines).
func (a *App) RefreshAllAsync() {
	a.postUI(func() {
		a.RefreshAll()
	})
}

func (a *App) hasUIContext() bool {
	a.ctxMu.RLock()
	has := a.uiCtx != nil
	a.ctxMu.RUnlock()
	return has
}

func (a *App) scheduleIslandBump(after time.Duration) {
	if !a.hasUIContext() {
		return
	}
	go func() {
		time.Sleep(after)
		a.postUI(func() {
			a.islandTick.Set(a.islandTick.Peek() + 1)
		})
	}()
}

// beginPluginBusy starts a SpinDelayGuard-backed loading indicator so fast (<200ms) plugin calls never flicker.
func (a *App) beginPluginBusy() uint64 {
	a.pluginBusy.Set(true)
	a.pluginBusySeq++
	seq := a.pluginBusySeq
	now := time.Now()
	a.spinDelay.Start(now)
	if a.spinDelay.ShouldShow(now) {
		a.pluginShowBusy.Set(true)
	} else if a.hasUIContext() {
		go func(mySeq uint64) {
			time.Sleep(SpinDelayThreshold + 10*time.Millisecond)
			a.postUI(func() {
				if a.pluginBusySeq == mySeq && a.spinDelay.ShouldShow(time.Now()) {
					a.pluginShowBusy.Set(true)
				}
			})
		}(seq)
	}
	return seq
}

// endPluginBusy completes a plugin async call, holding the visible indicator for at least 300ms once shown.
func (a *App) endPluginBusy(seq uint64) {
	if seq != a.pluginBusySeq {
		return
	}
	a.pluginBusy.Set(false)
	now := time.Now()
	a.spinDelay.Finish(now)
	if !a.spinDelay.ShouldShow(now) {
		a.pluginShowBusy.Set(false)
		return
	}
	if a.hasUIContext() {
		go func(mySeq uint64) {
			time.Sleep(SpinMinDuration + 20*time.Millisecond)
			a.postUI(func() {
				if a.pluginBusySeq == mySeq && !a.spinDelay.ShouldShow(time.Now()) {
					a.pluginShowBusy.Set(false)
				}
			})
		}(seq)
	} else {
		a.pluginShowBusy.Set(false)
	}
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
	if isErr {
		a.islandError.Set(msg)
	}
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx != nil {
		t := ui.Toast{
			ID:      "mybox-status",
			Title:   msg,
			Timeout: 3800 * time.Millisecond,
		}
		if isErr {
			t.Type = "error"
			t.Timeout = -1 // Errors do not auto-dismiss prematurely (WCAG / NN/g)
			t.Action = "关闭"
			t.OnAction = func() {
				a.islandError.Set("")
			}
		}
		ctx.AddToast(t)
	}
}

// showReceipt displays a calm 1.8s purple check receipt pill in the bottom Status Island.
func (a *App) showReceipt(msg string) {
	a.islandError.Set("")
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx != nil {
		ctx.CloseToast("mybox-status")
	}

	now := time.Now()
	a.islandMu.Lock()
	a.receiptAt = now
	a.islandMu.Unlock()
	a.receiptText.Set(msg)
	a.islandTick.Set(a.islandTick.Peek() + 1)

	if ctx != nil {
		capturedAt := now
		go func() {
			time.Sleep(IslandReceiptDuration + 80*time.Millisecond)
			a.postUI(func() {
				a.islandMu.Lock()
				same := a.receiptAt.Equal(capturedAt)
				a.islandMu.Unlock()
				if same {
					a.receiptText.Set("")
					a.islandTick.Set(a.islandTick.Peek() + 1)
				}
			})
		}()
	}
}

// pushUndo registers a Tier-1 True Undo record and shows a 7s actionable Undo Toast.
func (a *App) pushUndo(rec UndoRecord) {
	// Clear any older URL raw-paste revert so Cmd+Z undoes this latest destructive action.
	a.lastRawPaste = ""
	a.lastRawPasteChip = ""

	a.undoMu.Lock()
	cp := rec
	a.lastUndo = &cp
	a.undoMu.Unlock()

	a.showReceipt("✓ " + rec.Label)
	a.ctxMu.RLock()
	ctx := a.uiCtx
	a.ctxMu.RUnlock()
	if ctx != nil {
		ctx.AddToast(ui.Toast{
			ID:      "mybox-undo",
			Title:   rec.Label,
			Timeout: 7 * time.Second,
			Action:  "撤销 ⌘Z",
			OnAction: func() {
				a.performUndo()
			},
		})
	}
}

func (a *App) hasAppUndo() bool {
	if a.lastRawPaste != "" && a.lastRawPasteChip != "" {
		return true
	}
	a.undoMu.Lock()
	rec := a.lastUndo
	a.undoMu.Unlock()
	return rec != nil && rec.CanRestore()
}

// performUndo restores the last Tier-1 UndoRecord (or reverts an auto-chipped URL paste back to raw text).
func (a *App) performUndo() {
	if a.lastRawPaste != "" && a.lastRawPasteChip != "" {
		raw := a.lastRawPaste
		chipID := a.lastRawPasteChip
		a.lastRawPaste = ""
		a.lastRawPasteChip = ""
		a.removeContextChip(chipID)
		a.query.Set(raw)
		a.showReceipt("已还原为纯文本")
		return
	}

	a.undoMu.Lock()
	rec := a.lastUndo
	a.lastUndo = nil
	a.undoMu.Unlock()
	if rec == nil || !rec.CanRestore() {
		return
	}
	if err := rec.Restore(); err != nil {
		a.toast("撤销失败："+err.Error(), true)
		return
	}
	a.refreshTodo()
	a.refreshFavorites()
	a.showReceipt("已撤销：" + rec.Label)
}

func (a *App) copyTextWithReceipt(text, label string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	mygo.Clipboard.WriteText(text)
	if label == "" {
		label = "已复制到剪贴板"
	}
	a.showReceipt(label)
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
		ctx.SetTheme(MyBoxLightTheme())
	case "dark":
		ctx.SetTheme(MyBoxDarkTheme())
	default:
		ctx.SetThemes(MyBoxLightTheme(), MyBoxDarkTheme())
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

func (a *App) setTheme(mode string, _ int) {
	a.themeMode.Set(mode)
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
		a.showReceipt("窗口已固定")
	} else {
		a.showReceipt("已取消固定")
	}
}

// popToRoot immediately resets all overlays, plugin sessions, chips, and query back to root Apps.
func (a *App) popToRoot() {
	a.closeActionPanel()
	a.lightboxOpen.Set(false)
	a.fileRootsOpen.Set(false)
	a.vaultAddOpen.Set(false)
	a.vaultFileInOpen.Set(false)
	a.favImportOpen.Set(false)
	a.pluginInstallOpen.Set(false)
	a.todoAttachTodoID.Set("")
	a.runningPluginID.Set("")
	a.clearContextChips()
	a.query.Set("")
	a.tab.Set("apps")
	a.selectedIdx.Set(0)
	a.refreshApps()
}

func (a *App) switchTab(t string) {
	a.closeActionPanel()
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

// ==================== Super Input Context Chips ====================

func (a *App) addContextChip(ch ContextChip) {
	cur := append([]ContextChip(nil), a.chips.Peek()...)
	cl := ChipList{Items: cur, ArmedID: a.armedChipID.Peek()}
	// Also deduplicate same kind + non-empty target (e.g. duplicate file drops).
	for _, existing := range cl.Items {
		if existing.Kind == ch.Kind && ch.Target != "" && existing.Target == ch.Target &&
			ch.Kind != "mode" && ch.Kind != "plugin" && ch.Kind != "project" {
			return
		}
	}
	cl.Add(ch)
	a.chips.Set(cl.Items)
	a.armedChipID.Set(cl.ArmedID)
}

func (a *App) removeContextChip(id string) {
	cur := a.chips.Peek()
	next := make([]ContextChip, 0, len(cur))
	for _, ch := range cur {
		if ch.ID != id {
			next = append(next, ch)
		}
	}
	a.chips.Set(next)
	if a.armedChipID.Peek() == id {
		a.armedChipID.Set("")
	}
	if a.lastRawPasteChip == id {
		a.lastRawPaste = ""
		a.lastRawPasteChip = ""
	}
	a.selectedIdx.Set(0)
}

func (a *App) clearContextChips() {
	a.chips.Set(nil)
	a.armedChipID.Set("")
	a.lastRawPaste = ""
	a.lastRawPasteChip = ""
}

// handleChipBackspace implements Two-Step Backspace on context chips.
func (a *App) handleChipBackspace() bool {
	cur := a.chips.Peek()
	if len(cur) == 0 {
		return false
	}
	nextChips, nextArmed, removed := StepBackspaceOnChips(cur, a.armedChipID.Peek())
	a.chips.Set(nextChips)
	a.armedChipID.Set(nextArmed)
	if removed != nil {
		if a.lastRawPasteChip == removed.ID {
			a.lastRawPaste = ""
			a.lastRawPasteChip = ""
		}
		a.selectedIdx.Set(0)
	}
	return true
}

func (a *App) unarmChip() {
	if a.armedChipID.Peek() != "" {
		a.armedChipID.Set(UnarmOnTyping(a.armedChipID.Peek()))
	}
}

func (a *App) currentTrigger() InputTrigger {
	if a.runningPluginID.Peek() != "" {
		return InputTrigger{Kind: TriggerNone}
	}
	return ParseInputTrigger(a.query.Peek())
}

func (a *App) currentSmartIntents() []SmartIntent {
	chips := a.chips.Peek()
	if len(chips) == 0 {
		return nil
	}
	var suggestFn func(projectID, sourcePath string) (vault.VersionSuggestion, error)
	if a.svc.Vault != nil {
		suggestFn = a.svc.Vault.SuggestVersion
	}
	return BuildSmartIntents(chips, a.query.Peek(), a.vaultProjects.Peek(), suggestFn)
}

func (a *App) executeSlashCommand(cmd SlashCommand) {
	trig := ParseInputTrigger(a.query.Peek())
	rest := strings.TrimSpace(trig.PrefixBefore)
	a.query.Set(rest)
	a.selectedIdx.Set(0)
	if cmd.TargetTab == "settings:update" {
		a.OpenUpdateCheck()
		return
	}
	a.switchTab(cmd.TargetTab)
}

func (a *App) applyAtTarget(target AtTarget) {
	trig := ParseInputTrigger(a.query.Peek())
	a.query.Set(strings.TrimSpace(trig.PrefixBefore))
	switch target.Kind {
	case "plugin":
		for _, p := range a.pluginList.Peek() {
			if p.Manifest.ID == target.PluginID {
				a.addContextChip(MakePluginChip(p, target.FeatureCode))
				break
			}
		}
	case "project":
		for _, pr := range a.vaultProjects.Peek() {
			if pr.ID == target.ProjectID {
				a.addContextChip(MakeProjectChip(pr))
				a.vaultSelectedProj.Set(pr.ID)
				break
			}
		}
	}
	a.selectedIdx.Set(0)
}

func (a *App) executeSmartIntent(intent SmartIntent) {
	switch intent.Kind {
	case "plugin_run":
		a.clearContextChips()
		a.query.Set("")
		a.openPlugin(intent.PluginID, intent.FeatureCode, intent.Payload)
	case "vault_open":
		if intent.ProjectID != "" {
			a.vaultSelectedProj.Set(intent.ProjectID)
		}
		a.clearContextChips()
		a.query.Set(strings.TrimSpace(intent.Payload))
		a.switchTab("vault")
		a.showReceipt("已进入项目归档")
	case "vault_archive":
		if a.svc.Vault == nil {
			a.toast("归档服务未就绪", true)
			return
		}
		if intent.ProjectID == "" {
			a.vaultSourceInput.Set(intent.SourcePath)
			a.vaultFileInOpen.Set(true)
			a.clearContextChips()
			a.switchTab("vault")
			a.toast("请先添加一个目标部门项目", true)
			return
		}
		if len(intent.Files) > 1 {
			archived := 0
			var lastErr error
			for _, fp := range intent.Files {
				docName, _, verLabel := resolveArchiveSuggestion(intent.ProjectID, fp, a.svc.Vault.SuggestVersion)
				if _, err := a.svc.Vault.FileIn(vault.FileInRequest{
					SourcePath:   fp,
					ProjectID:    intent.ProjectID,
					DocName:      docName,
					VersionLabel: verLabel,
					Mode:         "copy",
					Note:         intent.Note,
				}); err != nil {
					lastErr = err
				} else {
					archived++
				}
			}
			a.clearContextChips()
			a.query.Set("")
			a.refreshVault()
			if archived == 0 && lastErr != nil {
				a.toast("批量归档失败："+lastErr.Error(), true)
				return
			}
			if lastErr != nil {
				a.toast(fmt.Sprintf("已归档 %d/%d 个文件（部分失败：%v）", archived, len(intent.Files), lastErr), true)
				return
			}
			a.showReceipt(fmt.Sprintf("已批量归档 %d 个文件", archived))
			return
		}
		doc, err := a.svc.Vault.FileIn(vault.FileInRequest{
			SourcePath:   intent.SourcePath,
			ProjectID:    intent.ProjectID,
			DocName:      intent.DocName,
			VersionLabel: intent.VersionLabel,
			Mode:         "copy",
			Note:         intent.Note,
		})
		if err != nil {
			a.toast("归档失败："+err.Error(), true)
			return
		}
		a.clearContextChips()
		a.query.Set("")
		a.refreshVault()
		a.showReceipt(fmt.Sprintf("已归档 %s_%s", doc.DocName, intent.VersionLabel))
	case "todo_add":
		if a.svc.Todo == nil {
			return
		}
		var atts []todo.AttachmentInput
		for _, f := range intent.Files {
			atts = append(atts, todo.AttachmentInput{Kind: "file", Target: f, Label: filepath.Base(f)})
		}
		if len(intent.ImagePNG) > 0 {
			atts = append(atts, todo.AttachmentInput{
				Kind:        "image",
				ImageBase64: base64.StdEncoding.EncodeToString(intent.ImagePNG),
				Label:       "剪贴板截图.png",
			})
		}
		if intent.URL != "" {
			atts = append(atts, todo.AttachmentInput{Kind: "url", Target: intent.URL, Label: intent.URL})
		}
		title := strings.TrimSpace(intent.Note)
		if title == "" {
			title = intent.Title
		}
		if _, err := a.svc.Todo.QuickAdd(todo.QuickAddRequest{
			Title:       title,
			SourceType:  "superinput",
			Attachments: atts,
		}); err != nil {
			a.toast("加入待办失败："+err.Error(), true)
			return
		}
		a.clearContextChips()
		a.query.Set("")
		a.refreshTodo()
		a.showReceipt("已收录待办：" + truncateRunes(title, 18))
	case "fav_import":
		if a.svc.Favorites == nil {
			return
		}
		raw := intent.Payload
		if raw == "" {
			raw = intent.URL
		}
		ir, err := a.svc.Favorites.ImportTextOrLinks(raw)
		if err != nil {
			a.toast("导入收藏失败："+err.Error(), true)
			return
		}
		a.clearContextChips()
		a.query.Set("")
		a.refreshFavorites()
		a.showReceipt(fmt.Sprintf("已收录 %d 条收藏（去重 %d 条）", ir.Added, ir.Skipped))
	case "open_url":
		if a.svc.Favorites != nil && intent.URL != "" {
			_ = a.svc.Favorites.OpenURL(intent.URL)
			a.clearContextChips()
			a.query.Set("")
		}
	case "fallback_todo":
		q := strings.TrimSpace(intent.Payload)
		if q != "" {
			a.quickAddTodoItem(q, "", nil)
			a.query.Set("")
		}
	case "fallback_files":
		q := strings.TrimSpace(intent.Payload)
		a.query.Set(q)
		a.switchTab("files")
	}
}

// ==================== Query Handling & Paste ====================

func (a *App) handleQueryChanged() {
	a.unarmChip()
	raw := a.query.Peek()
	if strings.TrimSpace(raw) != "" && a.clipSuggestion.Peek() != nil {
		// Typing immediately dismisses the gentle clipboard suggestion (never hijacks!).
		a.clipSuggestion.Set(nil)
	}

	lower := strings.ToLower(raw)
	// Keep backward-compatible legacy short prefixes from Apps root when no slash/at trigger is active
	if a.tab.Peek() == "apps" && a.runningPluginID.Peek() == "" && len(a.chips.Peek()) == 0 {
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
	if ParseInputTrigger(raw).Kind != TriggerNone {
		return
	}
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

func (a *App) handlePasteText(text string) bool {
	if a.rawPasteRequested {
		a.rawPasteRequested = false
		return false
	}
	if a.runningPluginID.Peek() != "" {
		return false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		// macOS SurfaceCommand("paste") passes "" for image/file-only clipboards.
		if a.svc.Todo != nil {
			snap := a.svc.Todo.PeekClipboard()
			if !snap.Concealed && (snap.Kind == "image" || snap.Kind == "files") {
				a.handlePasteRichClipboard()
				return true
			}
		}
		return false
	}
	if strings.TrimSpace(a.query.Peek()) != "" {
		return false
	}
	if IsLikelyCNShareCopy(trimmed) {
		ch := MakeShareChip(trimmed)
		a.addContextChip(ch)
		a.lastRawPaste = trimmed
		a.lastRawPasteChip = ch.ID
		a.showReceipt("已识别分享口令 · 按 ⌘Z 还原纯文本")
		return true
	}
	if IsLikelyURL(trimmed) {
		ch := MakeURLChip(trimmed)
		a.addContextChip(ch)
		a.lastRawPaste = trimmed
		a.lastRawPasteChip = ch.ID
		a.showReceipt("已转为链接胶囊 · 按 ⌘Z 还原纯文本")
		return true
	}
	return false
}

func (a *App) handlePasteRichClipboard() {
	if a.svc.Todo == nil || a.runningPluginID.Peek() != "" {
		return
	}
	snap := a.svc.Todo.PeekClipboard()
	if snap.Concealed || snap.Kind == "empty" {
		return
	}
	switch snap.Kind {
	case "files":
		for _, f := range snap.Files {
			a.addContextChip(MakeFileChip(f))
		}
		a.showReceipt(fmt.Sprintf("已粘贴 %d 个文件", len(snap.Files)))
	case "image":
		a.addContextChip(MakeImageChip(snap.Label, snap.ImagePNG))
		a.showReceipt("已粘贴剪贴板截图")
	}
}

func (a *App) handleRawPlainPaste() {
	txt := mygo.Clipboard.ReadText()
	if txt == "" {
		return
	}
	a.rawPasteRequested = true
	a.query.Set(a.query.Peek() + txt)
	a.handleQueryChanged()
	a.rawPasteRequested = false
}

// ==================== All-Module Keyboard Navigation & Execution ====================

func (a *App) handleQuerySubmit() {
	if a.actionOpen.Peek() {
		a.executeSelectedAction()
		return
	}
	if a.runningPluginID.Peek() != "" {
		return
	}

	// 1. Slash command menu active
	trig := a.currentTrigger()
	if trig.Kind == TriggerSlash {
		cmds := MatchSlashCommands(trig.Filter)
		idx := a.selectedIdx.Peek()
		if idx >= 0 && idx < len(cmds) {
			a.executeSlashCommand(cmds[idx])
		}
		return
	}
	// 2. @ context / plugin menu active
	if trig.Kind == TriggerAt {
		targets := MatchAtTargets(trig.Filter, a.pluginList.Peek(), a.vaultProjects.Peek())
		idx := a.selectedIdx.Peek()
		if idx >= 0 && idx < len(targets) {
			a.applyAtTarget(targets[idx])
		}
		return
	}
	// 3. Smart Intents active (chips present)
	if intents := a.currentSmartIntents(); len(intents) > 0 {
		idx := a.selectedIdx.Peek()
		if idx >= 0 && idx < len(intents) {
			a.executeSmartIntent(intents[idx])
		}
		return
	}
	// 4. Current module primary action
	a.executePrimaryAt(a.selectedIdx.Peek())
}

func (a *App) handleTabKey() {
	if a.runningPluginID.Peek() != "" {
		return
	}
	if a.actionOpen.Peek() {
		a.closeActionPanel()
		return
	}
	trig := a.currentTrigger()
	if trig.Kind == TriggerSlash {
		cmds := MatchSlashCommands(trig.Filter)
		idx := a.selectedIdx.Peek()
		if idx >= 0 && idx < len(cmds) {
			a.executeSlashCommand(cmds[idx])
		}
		return
	}
	if trig.Kind == TriggerAt {
		targets := MatchAtTargets(trig.Filter, a.pluginList.Peek(), a.vaultProjects.Peek())
		idx := a.selectedIdx.Peek()
		if idx >= 0 && idx < len(targets) {
			a.applyAtTarget(targets[idx])
		}
		return
	}
	if intents := a.currentSmartIntents(); len(intents) > 1 {
		next := (a.selectedIdx.Peek() + 1) % len(intents)
		a.selectedIdx.Set(next)
		return
	}
	a.openActionPanel()
}

func (a *App) visibleItemCount() int {
	trig := a.currentTrigger()
	if trig.Kind == TriggerSlash {
		return len(MatchSlashCommands(trig.Filter))
	}
	if trig.Kind == TriggerAt {
		return len(MatchAtTargets(trig.Filter, a.pluginList.Peek(), a.vaultProjects.Peek()))
	}
	if intents := a.currentSmartIntents(); len(intents) > 0 {
		return len(intents)
	}
	switch a.tab.Peek() {
	case "apps":
		n := len(a.pinnedQuickEntries()) + len(a.matchedCommands.Peek()) + len(a.appItems.Peek())
		if n == 0 && strings.TrimSpace(a.query.Peek()) != "" {
			return len(BuildFallbackIntents(a.query.Peek()))
		}
		return n
	case "files":
		return len(a.fileResult.Peek().Items)
	case "vault":
		return len(a.vaultDocs.Peek())
	case "todo":
		return len(a.todoSummary.Peek().Items)
	case "favorites":
		return len(a.favResult.Peek().Items)
	case "plugins":
		return len(a.filteredPlugins())
	}
	return 0
}

type pinnedEntry struct {
	ID          string
	Name        string
	Subtitle    string
	PluginID    string
	FeatureCode string
	TargetTab   string
}

// pinnedQuickEntries returns the spatially stable pinned shortcuts shown only on empty Apps root.
func (a *App) pinnedQuickEntries() []pinnedEntry {
	if a.tab.Peek() != "apps" || strings.TrimSpace(a.query.Peek()) != "" {
		return nil
	}
	return []pinnedEntry{
		{ID: "pin-bili", Name: "B 站音乐", Subtitle: "内置插件 · 搜歌并呼出迷你悬浮窗", PluginID: "bili-music", FeatureCode: "bili-music"},
		{ID: "pin-notes", Name: "速记便签", Subtitle: "内置插件 · 随时随地记灵感想法", PluginID: "quick-notes", FeatureCode: "quick-notes"},
	}
}

func (a *App) filteredPlugins() []plugins.PluginInfo {
	list := a.pluginList.Peek()
	q := strings.ToLower(strings.TrimSpace(a.query.Peek()))
	if q == "" {
		return list
	}
	out := make([]plugins.PluginInfo, 0, len(list))
	for _, p := range list {
		if strings.Contains(strings.ToLower(p.Manifest.Name), q) ||
			strings.Contains(strings.ToLower(p.Manifest.ID), q) ||
			strings.Contains(strings.ToLower(p.Manifest.Description), q) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) moveSelection(delta int) {
	if a.actionOpen.Peek() {
		acts := FilterActionItems(a.currentActions(), a.actionQuery.Peek())
		if len(acts) == 0 {
			a.actionIdx.Set(0)
			return
		}
		next := (a.actionIdx.Peek() + delta + len(acts)) % len(acts)
		a.actionIdx.Set(next)
		return
	}
	if a.runningPluginID.Peek() != "" {
		return
	}
	a.navFreeze.MarkKeyboardNav(time.Now())
	maxCount := a.visibleItemCount()
	if maxCount <= 0 {
		a.selectedIdx.Set(0)
		return
	}
	next := (a.selectedIdx.Peek() + delta + maxCount) % maxCount
	a.selectedIdx.Set(next)
}

func (a *App) executePrimaryAt(idx int) {
	if idx < 0 {
		return
	}
	switch a.tab.Peek() {
	case "apps":
		pins := a.pinnedQuickEntries()
		if idx < len(pins) {
			p := pins[idx]
			if p.PluginID != "" {
				a.openPlugin(p.PluginID, p.FeatureCode, "")
			} else if p.TargetTab != "" {
				a.switchTab(p.TargetTab)
			}
			return
		}
		rem := idx - len(pins)
		cmds := a.matchedCommands.Peek()
		if rem < len(cmds) {
			a.openPlugin(cmds[rem].PluginID, cmds[rem].FeatureCode, a.query.Peek())
			return
		}
		appIdx := rem - len(cmds)
		items := a.appItems.Peek()
		if appIdx >= 0 && appIdx < len(items) && a.svc.Apps != nil {
			if err := a.svc.Apps.LaunchWithQuery(items[appIdx].Path, a.query.Peek()); err != nil {
				a.toast("启动应用失败："+err.Error(), true)
			} else {
				a.refreshApps()
			}
			return
		}
		if len(pins) == 0 && len(cmds) == 0 && len(items) == 0 && strings.TrimSpace(a.query.Peek()) != "" {
			fbs := BuildFallbackIntents(a.query.Peek())
			if idx < len(fbs) {
				a.executeSmartIntent(fbs[idx])
			}
		}
	case "files":
		res := a.fileResult.Peek()
		if idx < len(res.Items) && a.svc.Files != nil {
			if err := a.svc.Files.OpenFile(res.Items[idx].Path); err != nil {
				a.toast("打开文件失败："+err.Error(), true)
			}
		}
	case "vault":
		docs := a.vaultDocs.Peek()
		if idx < len(docs) && a.svc.Vault != nil && docs[idx].ActiveVersionID != "" {
			if err := a.svc.Vault.OpenVersion(docs[idx].ActiveVersionID); err != nil {
				a.toast("打开归档失败："+err.Error(), true)
			}
		}
	case "todo":
		q := strings.TrimSpace(a.query.Peek())
		sum := a.todoSummary.Peek()
		if len(sum.Items) == 0 && q != "" {
			a.query.Set("")
			a.quickAddTodoItem(q, "", nil)
			return
		}
		if idx < len(sum.Items) && a.svc.Todo != nil {
			item := sum.Items[idx]
			if _, err := a.svc.Todo.ToggleStatus(item.ID); err != nil {
				a.toast("更新待办失败："+err.Error(), true)
			} else {
				a.refreshTodo()
				if item.Status == "todo" {
					a.showReceipt("✓ 已完成：" + truncateRunes(item.Title, 16))
				} else {
					a.showReceipt("已重新打开待办")
				}
			}
		}
	case "favorites":
		res := a.favResult.Peek()
		if idx < len(res.Items) && a.svc.Favorites != nil {
			if err := a.svc.Favorites.OpenURL(res.Items[idx].URL); err != nil {
				a.toast("打开收藏失败："+err.Error(), true)
			}
		}
	case "plugins":
		list := a.filteredPlugins()
		if idx < len(list) {
			pl := list[idx]
			if pl.Enabled {
				featCode := pl.Manifest.ID
				if len(pl.Manifest.Features) > 0 {
					featCode = pl.Manifest.Features[0].Code
				}
				a.openPlugin(pl.Manifest.ID, featCode, "")
			} else if a.svc.Plugins != nil {
				_, _ = a.svc.Plugins.SetEnabled(pl.Manifest.ID, true)
				a.refreshPlugins()
				a.showReceipt("已启用插件：" + pl.Manifest.Name)
			}
		}
	}
}

func (a *App) executeSecondaryAt(idx int) {
	acts := a.currentActionsForIndex(idx)
	if len(acts) >= 2 && acts[1].Run != nil {
		a.triggerActionItem(acts[1])
	}
}

// ==================== Unified Action Panel (Tab / Cmd+K) ====================

func (a *App) openActionPanel() {
	if a.runningPluginID.Peek() != "" {
		return
	}
	acts := a.currentActions()
	if len(acts) == 0 {
		return
	}
	a.confirmGuard.Reset()
	a.actionConfirmID.Set("")
	a.actionQuery.Set("")
	a.actionIdx.Set(0)
	a.actionOpen.Set(true)
}

func (a *App) closeActionPanel() {
	a.confirmGuard.Reset()
	a.actionConfirmID.Set("")
	a.actionOpen.Set(false)
}

func (a *App) currentActions() []ActionItem {
	return a.currentActionsForIndex(a.selectedIdx.Peek())
}

func (a *App) currentActionsForIndex(idx int) []ActionItem {
	if idx < 0 {
		idx = 0
	}
	switch a.tab.Peek() {
	case "apps":
		pins := a.pinnedQuickEntries()
		if idx < len(pins) {
			p := pins[idx]
			return []ActionItem{
				{ID: "pin-open", Label: "进入插件：" + p.Name, Shortcut: "↵", Primary: true, Run: func() { a.openPlugin(p.PluginID, p.FeatureCode, "") }},
				{ID: "pin-refresh", Label: "刷新本机应用列表", Shortcut: "⌘R", Run: a.refreshAppsWithToast},
			}
		}
		rem := idx - len(pins)
		cmds := a.matchedCommands.Peek()
		if rem < len(cmds) {
			c := cmds[rem]
			return []ActionItem{
				{ID: "cmd-open", Label: "进入插件：" + c.PluginName, Shortcut: "↵", Primary: true, Run: func() { a.openPlugin(c.PluginID, c.FeatureCode, a.query.Peek()) }},
			}
		}
		appIdx := rem - len(cmds)
		items := a.appItems.Peek()
		if appIdx >= 0 && appIdx < len(items) {
			it := items[appIdx]
			return []ActionItem{
				{ID: "app-launch", Label: "启动 " + it.Name, Shortcut: "↵", Primary: true, Run: func() {
					if a.svc.Apps != nil {
						_ = a.svc.Apps.LaunchWithQuery(it.Path, a.query.Peek())
						a.refreshApps()
					}
				}},
				{ID: "app-reveal", Label: "在访达中定位应用", Shortcut: "⌘↵", Run: func() {
					if a.svc.Files != nil {
						_ = a.svc.Files.RevealFile(it.Path)
					}
				}},
				{ID: "app-copy", Label: "复制应用路径", Shortcut: "⌘C", Run: func() { a.copyTextWithReceipt(it.Path, "已复制应用路径") }},
				{ID: "app-refresh", Label: "重新扫描全部本机应用", Shortcut: "⌘R", Run: a.refreshAppsWithToast},
			}
		}
	case "files":
		res := a.fileResult.Peek()
		if idx < len(res.Items) {
			fi := res.Items[idx]
			acts := []ActionItem{
				{ID: "file-open", Label: "默认程序打开", Shortcut: "↵", Primary: true, Run: func() {
					if a.svc.Files != nil {
						if err := a.svc.Files.OpenFile(fi.Path); err != nil {
							a.toast("打开失败："+err.Error(), true)
						}
					}
				}},
				{ID: "file-reveal", Label: "在访达中定位", Shortcut: "⌘↵", Run: func() {
					if a.svc.Files != nil {
						_ = a.svc.Files.RevealFile(fi.Path)
					}
				}},
			}
			if !fi.IsDir {
				acts = append(acts, ActionItem{
					ID: "file-vault", Label: "归档到部门项目…", Run: func() {
						a.addContextChip(MakeFileChip(fi.Path))
						a.showReceipt("已载入归档胶囊 · 按 ↵ 一键归档")
					},
				})
			}
			acts = append(acts,
				ActionItem{ID: "file-todo", Label: "一键加入待办（挂路径引用）", Run: func() { a.addPathsToTodo([]string{fi.Path}) }},
				ActionItem{ID: "file-copy", Label: "复制完整路径", Shortcut: "⌘C", Run: func() { a.copyTextWithReceipt(fi.Path, "已复制文件路径") }},
			)
			return acts
		}
	case "vault":
		docs := a.vaultDocs.Peek()
		if idx < len(docs) {
			doc := docs[idx]
			acts := []ActionItem{
				{ID: "vault-open", Label: "打开当前版本", Shortcut: "↵", Primary: true, Run: func() {
					if a.svc.Vault != nil && doc.ActiveVersionID != "" {
						_ = a.svc.Vault.OpenVersion(doc.ActiveVersionID)
					}
				}},
				{ID: "vault-reveal", Label: "在访达中定位当前版", Shortcut: "⌘↵", Run: func() {
					if a.svc.Vault != nil && doc.ActiveVersionID != "" {
						_ = a.svc.Vault.RevealVersion(doc.ActiveVersionID)
					}
				}},
				{ID: "vault-todo", Label: "将当前版本加入待办", Run: func() {
					for _, v := range doc.Versions {
						if v.ID == doc.ActiveVersionID {
							a.addPathsToTodo([]string{v.FilePath})
							return
						}
					}
				}},
			}
			for _, v := range doc.Versions {
				ver := v
				if ver.ID == doc.ActiveVersionID {
					continue
				}
				acts = append(acts, ActionItem{
					ID:    "vault-switch-" + ver.ID,
					Label: "切换当前版为 " + ver.VersionLabel,
					Group: "历史版本",
					Run: func() {
						if a.svc.Vault != nil {
							if _, err := a.svc.Vault.SetActiveVersion(doc.ID, ver.ID); err != nil {
								a.toast("切换版本失败："+err.Error(), true)
							} else {
								a.refreshVault()
								a.showReceipt("已切换当前版为 " + ver.VersionLabel)
							}
						}
					},
				})
			}
			return acts
		}
	case "todo":
		sum := a.todoSummary.Peek()
		if idx < len(sum.Items) {
			it := sum.Items[idx]
			toggleLbl := "标为已完成"
			if it.Status == "done" {
				toggleLbl = "重新标为待办"
			}
			acts := []ActionItem{
				{ID: "todo-toggle", Label: toggleLbl, Shortcut: "↵", Primary: true, Run: func() {
					if a.svc.Todo != nil {
						_, _ = a.svc.Todo.ToggleStatus(it.ID)
						a.refreshTodo()
						a.showReceipt("✓ 已更新待办状态")
					}
				}},
			}
			if len(it.Attachments) > 0 {
				firstAtt := it.Attachments[0]
				acts = append(acts, ActionItem{
					ID: "todo-open-att", Label: "打开首个附件：" + truncateRunes(firstAtt.Label, 14), Shortcut: "⌘↵", Run: func() {
						if firstAtt.Kind == "image" && firstAtt.PreviewURL != "" {
							a.lightboxURL.Set(firstAtt.PreviewURL)
							a.lightboxLabel.Set(firstAtt.Label)
							a.lightboxOpen.Set(true)
						} else if a.svc.Todo != nil {
							_ = a.svc.Todo.OpenAttachment(firstAtt.ID)
						}
					},
				})
			}
			acts = append(acts,
				ActionItem{ID: "todo-attach", Label: "追加本地文件或网址附件…", Run: func() {
					a.todoAttachTodoID.Set(it.ID)
					a.todoAttachInput.Set("")
				}},
				ActionItem{ID: "todo-copy", Label: "复制待办标题", Shortcut: "⌘C", Run: func() { a.copyTextWithReceipt(it.Title, "已复制待办标题") }},
				ActionItem{ID: "todo-del", Label: "删除待办（支持 ⌘Z 撤销）", Shortcut: "⌘⌫", Danger: true, Run: func() { a.deleteTodoWithUndo(it) }},
			)
			return acts
		}
	case "favorites":
		res := a.favResult.Peek()
		if idx < len(res.Items) {
			fav := res.Items[idx]
			nextSt := "read"
			toggleLbl := "标为已看"
			if fav.Status == "read" {
				nextSt = "unread"
				toggleLbl = "标为未看"
			}
			return []ActionItem{
				{ID: "fav-open", Label: "在浏览器中打开原页", Shortcut: "↵", Primary: true, Run: func() {
					if a.svc.Favorites != nil {
						_ = a.svc.Favorites.OpenURL(fav.URL)
					}
				}},
				{ID: "fav-todo", Label: "一键转入待办清单", Shortcut: "⌘↵", Run: func() {
					if a.svc.Favorites != nil {
						if _, err := a.svc.Favorites.SendToTodo(fav.ID); err != nil {
							a.toast("转待办失败："+err.Error(), true)
						} else {
							a.refreshTodo()
							a.showReceipt("已转入待办：" + truncateRunes(fav.Title, 14))
						}
					}
				}},
				{ID: "fav-toggle", Label: toggleLbl, Run: func() {
					if a.svc.Favorites != nil {
						_, _ = a.svc.Favorites.MarkStatus(fav.ID, nextSt)
						a.refreshFavorites()
						a.showReceipt("已" + toggleLbl)
					}
				}},
				{ID: "fav-copy", Label: "复制干净链接", Shortcut: "⌘C", Run: func() { a.copyTextWithReceipt(fav.URL, "已复制收藏链接") }},
				{ID: "fav-del", Label: "删除收藏（支持 ⌘Z 撤销）", Shortcut: "⌘⌫", Danger: true, Run: func() { a.deleteFavoriteWithUndo(fav) }},
			}
		}
	case "plugins":
		list := a.filteredPlugins()
		if idx < len(list) {
			pl := list[idx]
			featCode := pl.Manifest.ID
			if len(pl.Manifest.Features) > 0 {
				featCode = pl.Manifest.Features[0].Code
			}
			acts := []ActionItem{}
			if pl.Enabled {
				acts = append(acts, ActionItem{ID: "pl-open", Label: "打开运行 " + pl.Manifest.Name, Shortcut: "↵", Primary: true, Run: func() { a.openPlugin(pl.Manifest.ID, featCode, "") }})
			}
			toggleLbl := "停用插件"
			if !pl.Enabled {
				toggleLbl = "启用插件"
			}
			acts = append(acts, ActionItem{ID: "pl-toggle", Label: toggleLbl, Shortcut: "⌘↵", Run: func() {
				if a.svc.Plugins != nil {
					_, _ = a.svc.Plugins.SetEnabled(pl.Manifest.ID, !pl.Enabled)
					a.refreshPlugins()
					a.showReceipt("已" + toggleLbl)
				}
			}})
			if !pl.IsBuiltin {
				acts = append(acts, ActionItem{
					ID: "pl-uninstall", Label: "卸载本地插件", Danger: true, NeedsConfirm: true, Run: func() {
						if a.svc.Plugins != nil {
							if err := a.svc.Plugins.Uninstall(pl.Manifest.ID); err != nil {
								a.toast("卸载失败："+err.Error(), true)
							} else {
								a.refreshPlugins()
								a.showReceipt("已卸载插件：" + pl.Manifest.Name)
							}
						}
					},
				})
			}
			return acts
		}
	}
	return nil
}

func (a *App) triggerActionItem(act ActionItem) {
	now := time.Now()
	if act.NeedsConfirm {
		if a.confirmGuard.CanExecute(act.ID, now) {
			a.confirmGuard.Reset()
			a.actionConfirmID.Set("")
			a.closeActionPanel()
			if act.Run != nil {
				act.Run()
			}
			return
		}
		if !a.confirmGuard.IsArmed(act.ID, now) {
			a.confirmGuard.Arm(act.ID, now)
			a.actionConfirmID.Set(act.ID)
			if a.hasUIContext() {
				go func(id string) {
					time.Sleep(ConfirmAutoDisarm + 60*time.Millisecond)
					a.postUI(func() {
						if a.actionConfirmID.Peek() == id && !a.confirmGuard.IsArmed(id, time.Now()) {
							a.actionConfirmID.Set("")
						}
					})
				}(act.ID)
			}
		}
		return
	}
	a.closeActionPanel()
	if act.Run != nil {
		act.Run()
	}
}

func (a *App) executeSelectedAction() {
	acts := FilterActionItems(a.currentActions(), a.actionQuery.Peek())
	idx := a.actionIdx.Peek()
	if idx >= 0 && idx < len(acts) {
		a.triggerActionItem(acts[idx])
	}
}

func (a *App) deleteTodoWithUndo(item todo.TodoItem) {
	if a.svc.Todo == nil {
		return
	}
	if err := a.svc.Todo.Delete(item.ID); err != nil {
		a.toast("删除失败："+err.Error(), true)
		return
	}
	a.refreshTodo()
	captured := item
	a.pushUndo(UndoRecord{
		Label:     "已删除待办（未删原文件）",
		CreatedAt: time.Now(),
		Restore: func() error {
			_, err := a.svc.Todo.Restore(captured)
			return err
		},
	})
}

func (a *App) deleteFavoriteWithUndo(fav favorites.FavoriteItem) {
	if a.svc.Favorites == nil {
		return
	}
	if err := a.svc.Favorites.Delete(fav.ID); err != nil {
		a.toast("删除失败："+err.Error(), true)
		return
	}
	a.refreshFavorites()
	captured := fav
	a.pushUndo(UndoRecord{
		Label:     "已删除收藏：" + truncateRunes(fav.Title, 14),
		CreatedAt: time.Now(),
		Restore: func() error {
			_, err := a.svc.Favorites.Restore(captured)
			return err
		},
	})
}

func (a *App) refreshAppsWithToast() {
	if a.svc.Apps == nil {
		return
	}
	if n, err := a.svc.Apps.Refresh(); err != nil {
		a.toast("扫描应用失败："+err.Error(), true)
	} else {
		a.refreshApps()
		a.showReceipt(fmt.Sprintf("已扫描 %d 个本机应用", n))
	}
}

// ==================== Service Refreshers ====================

func (a *App) clampSelection() {
	n := a.visibleItemCount()
	if n <= 0 {
		a.selectedIdx.Set(0)
		return
	}
	if a.selectedIdx.Peek() >= n {
		a.selectedIdx.Set(n - 1)
	}
}

func (a *App) copySelectedPrimary() bool {
	if a.runningPluginID.Peek() != "" || a.actionOpen.Peek() {
		return false
	}
	idx := a.selectedIdx.Peek()
	switch a.tab.Peek() {
	case "apps":
		pins := a.pinnedQuickEntries()
		cmds := a.matchedCommands.Peek()
		appIdx := idx - len(pins) - len(cmds)
		items := a.appItems.Peek()
		if appIdx >= 0 && appIdx < len(items) {
			a.copyTextWithReceipt(items[appIdx].Path, "已复制应用路径")
			return true
		}
	case "files":
		items := a.fileResult.Peek().Items
		if idx >= 0 && idx < len(items) {
			a.copyTextWithReceipt(items[idx].Path, "已复制文件路径")
			return true
		}
	case "vault":
		docs := a.vaultDocs.Peek()
		if idx >= 0 && idx < len(docs) {
			for _, v := range docs[idx].Versions {
				if v.ID == docs[idx].ActiveVersionID {
					a.copyTextWithReceipt(v.FilePath, "已复制归档文件路径")
					return true
				}
			}
		}
	case "todo":
		items := a.todoSummary.Peek().Items
		if idx >= 0 && idx < len(items) {
			a.copyTextWithReceipt(items[idx].Title, "已复制待办标题")
			return true
		}
	case "favorites":
		items := a.favResult.Peek().Items
		if idx >= 0 && idx < len(items) {
			a.copyTextWithReceipt(items[idx].URL, "已复制收藏链接")
			return true
		}
	}
	return false
}

func (a *App) deleteSelectedPrimary() bool {
	if a.runningPluginID.Peek() != "" || a.actionOpen.Peek() {
		return false
	}
	idx := a.selectedIdx.Peek()
	switch a.tab.Peek() {
	case "todo":
		items := a.todoSummary.Peek().Items
		if idx >= 0 && idx < len(items) {
			a.deleteTodoWithUndo(items[idx])
			return true
		}
	case "favorites":
		items := a.favResult.Peek().Items
		if idx >= 0 && idx < len(items) {
			a.deleteFavoriteWithUndo(items[idx])
			return true
		}
	}
	return false
}

func (a *App) refreshActiveTabWithReceipt() {
	if a.runningPluginID.Peek() != "" {
		return
	}
	switch a.tab.Peek() {
	case "files":
		a.refreshFiles()
		a.showReceipt("已刷新文件列表")
	case "vault":
		a.refreshVault()
		a.showReceipt("已刷新归档文档")
	case "todo":
		a.refreshTodo()
		a.showReceipt("已刷新待办清单")
	case "favorites":
		a.refreshFavorites()
		a.showReceipt("已刷新收藏列表")
	case "plugins":
		a.refreshPlugins()
		a.showReceipt("已刷新插件列表")
	case "settings":
		a.refreshSettings()
		a.showReceipt("已刷新设置")
	default:
		a.refreshAppsWithToast()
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
	a.clampSelection()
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
	prev := a.fileResult.Peek()
	if prev.Stats.Indexing && !res.Stats.Indexing {
		now := time.Now()
		a.islandMu.Lock()
		a.indexDoneAt = now
		a.islandMu.Unlock()
		a.islandTick.Set(a.islandTick.Peek() + 1)
		a.scheduleIslandBump(IslandIndexDoneWindow + 100*time.Millisecond)
	}
	a.fileResult.Set(res)
	a.navFreeze.Flush()
	a.navFreezePending.Set(0)
	a.clampSelection()
}

func (a *App) refreshFilesFromBackground() {
	if a.svc.Files == nil {
		return
	}
	if a.tab.Peek() == "files" && a.navFreeze.IsFrozen(time.Now()) {
		a.navFreeze.RecordDeferredUpdate(1)
		a.navFreezePending.Set(a.navFreeze.PendingCount())
		return
	}
	a.refreshFiles()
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
	a.clampSelection()
}

func (a *App) refreshTodo() {
	if a.svc.Todo == nil {
		return
	}
	sum, err := a.svc.Todo.List(a.todoFilter.Peek(), a.query.Peek())
	if err == nil {
		a.todoSummary.Set(sum)
	}
	a.clampSelection()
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
	a.clampSelection()
}

func (a *App) refreshPlugins() {
	if a.svc.Plugins == nil {
		return
	}
	a.pluginList.Set(a.svc.Plugins.List())
	a.floatingList.Set(a.svc.Plugins.ListFloatingWindows())
	a.musicState.Set(a.svc.Plugins.GetMusicState())
	a.clampSelection()
}

func (a *App) refreshSettings() {
	if a.svc.Settings == nil {
		return
	}
	v := a.svc.Settings.Get()
	a.settingsView.Set(v)
	a.shortcutInput.Set(v.Config.Shortcut)
	a.hideOnBlurSig.Set(v.Config.HideOnBlur)
	a.compactModeSig.Set(v.Config.CompactMode)
	a.clipboardAwareSig.Set(v.Config.ClipboardAware)
	a.autoResetSecSig.Set(v.Config.AutoResetSeconds)
}

func (a *App) quickAddTodoItem(title, note string, atts []todo.AttachmentInput) {
	if a.svc.Todo == nil {
		return
	}
	if _, err := a.svc.Todo.QuickAdd(todo.QuickAddRequest{
		Title:       title,
		Note:        note,
		SourceType:  "manual",
		Attachments: atts,
	}); err != nil {
		a.toast("添加待办失败："+err.Error(), true)
		return
	}
	a.refreshTodo()
	a.showReceipt("✓ 已加入待办：" + truncateRunes(title, 16))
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
	a.showReceipt("✓ 已将文件加入待办")
}

// ==================== Zero-HTTP Local Image Loader ====================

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
	bg := colorChipNeutralBg
	fg := s.Palette.TextMuted
	if accent {
		bg = colorChipModeBg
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
				s.FontSize(size*0.44),
				s.FontWeight(s.Semibold),
				s.TextColor(fg),
			)
		})
	})
}

func (a *App) searchPlaceholder() string {
	if a.runningPluginID.Get() != "" {
		return "当前在插件中，按 Esc 返回…"
	}
	if len(a.chips.Get()) > 0 {
		return "输入备注或关键词，回车直接执行推荐动作…"
	}
	switch a.tab.Get() {
	case "files":
		return "搜索本地文件… 支持 ext:pdf  dir:  拼音首字母"
	case "vault":
		return "筛选部门项目文档、版本号或备注…"
	case "todo":
		return "筛选待办，或输入事项回车快速新增…"
	case "favorites":
		return "搜索抖音 / 知乎 / 小红书收藏标题或作者…"
	case "plugins":
		return "筛选已安装的 JS 插件…"
	case "settings":
		return "调整全局快捷键、外观主题与窗口行为"
	default:
		return "搜应用、文件或命令… 敲 / 切模块、@ 唤插件、Tab 展开动作"
	}
}

func (a *App) handleEscapeKey() {
	if a.lightboxOpen.Peek() {
		a.lightboxOpen.Set(false)
		return
	}
	if a.actionOpen.Peek() {
		a.closeActionPanel()
		return
	}
	if a.dismissOpenDrawers() {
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
	if len(a.chips.Peek()) > 0 {
		a.clearContextChips()
		return
	}
	if a.tab.Peek() != "apps" {
		a.switchTab("apps")
		return
	}
	if a.onHide != nil {
		a.onHide()
	}
}

func (a *App) triggerActionSlot(slot int) {
	acts := FilterActionItems(a.currentActions(), a.actionQuery.Peek())
	if slot >= 0 && slot < len(acts) {
		a.triggerActionItem(acts[slot])
	}
}

// ==================== MainView & Global Keyboard Shortcuts ====================

func (a *App) MainView() {
	ctx := ui.Current()
	a.ctxMu.Lock()
	a.uiCtx = ctx
	a.ctxMu.Unlock()
	a.applyThemeToCtx(a.themeMode.Peek())

	// Persist Settings ui.Switch changes reactively (never override Switch's internal OnClick).
	ui.Watch(a.hideOnBlurSig.Get, func(v, _ bool) {
		if a.svc.Settings == nil || v == a.svc.Settings.CurrentConfig().HideOnBlur {
			return
		}
		if view, err := a.svc.Settings.UpdateHideOnBlur(v); err == nil {
			a.settingsView.Set(view)
			if v {
				a.showReceipt("已开启失焦自动隐藏")
			} else {
				a.showReceipt("已关闭失焦自动隐藏")
			}
		}
	})
	ui.Watch(a.compactModeSig.Get, func(v, _ bool) {
		if a.svc.Settings == nil || v == a.svc.Settings.CurrentConfig().CompactMode {
			return
		}
		if view, err := a.svc.Settings.UpdateCompactMode(v); err == nil {
			a.settingsView.Set(view)
			if v {
				a.showReceipt("已开启紧凑模式")
			} else {
				a.showReceipt("已切换标准模式")
			}
		}
	})
	ui.Watch(a.clipboardAwareSig.Get, func(v, _ bool) {
		if a.svc.Settings == nil || v == a.svc.Settings.CurrentConfig().ClipboardAware {
			return
		}
		if view, err := a.svc.Settings.UpdateClipboardAware(v); err == nil {
			a.settingsView.Set(view)
			if !v {
				a.clipSuggestion.Set(nil)
				a.showReceipt("已关闭唤起时剪贴板感知")
			} else {
				a.showReceipt("已开启唤起时剪贴板感知")
			}
		}
	})
	// Always reset Tier-2 confirm arming whenever Action Panel closes (Esc, backdrop click, etc.).
	ui.Watch(a.actionOpen.Get, func(open, _ bool) {
		if !open {
			a.confirmGuard.Reset()
			a.actionConfirmID.Set("")
		}
	})

	// Progressive deterministic Esc unwind
	ui.Shortcut(0, ui.KeyEscape, func() { a.handleEscapeKey() })
	// Pop-to-Root (Cmd+Esc)
	ui.Shortcut(ui.Cmd, ui.KeyEscape, func() { a.popToRoot() })
	// Unified arrows
	ui.Shortcut(0, ui.KeyDown, func() { a.moveSelection(1) })
	ui.Shortcut(0, ui.KeyUp, func() { a.moveSelection(-1) })
	// Unified Action Panel (Cmd+K)
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if a.runningPluginID.Peek() != "" {
			return
		}
		if a.actionOpen.Peek() {
			a.closeActionPanel()
		} else {
			a.openActionPanel()
		}
	})
	// Raycast Secondary Action (Cmd+Enter)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if a.runningPluginID.Peek() != "" {
			return
		}
		if a.actionOpen.Peek() {
			a.executeSelectedAction()
			return
		}
		a.executeSecondaryAt(a.selectedIdx.Peek())
	})
	// Tier-1 True Undo (Cmd+Z)
	ui.Shortcut(ui.Cmd, ui.KeyZ, func() { a.performUndo() })
	// Copy selected row primary value (Cmd+C)
	ui.Shortcut(ui.Cmd, ui.KeyC, func() { a.copySelectedPrimary() })
	// Delete selected Todo/Favorite with Tier-1 Undo (Cmd+Backspace)
	ui.Shortcut(ui.Cmd, ui.KeyBackspace, func() {
		if a.runningPluginID.Peek() != "" || a.actionOpen.Peek() {
			return
		}
		a.deleteSelectedPrimary()
	})
	// Raw plain-text paste escape hatch (Cmd+Shift+V)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyV, func() {
		if a.runningPluginID.Peek() != "" {
			return
		}
		a.handleRawPlainPaste()
	})
	// Cmd+R quick refresh for active tab
	ui.Shortcut(ui.Cmd, ui.KeyR, func() { a.refreshActiveTabWithReceipt() })
	// Cmd+1..9 direct jump / execution
	numKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range numKeys {
		slot := i
		ui.Shortcut(ui.Cmd, k, func() {
			if a.runningPluginID.Peek() != "" {
				return
			}
			if a.actionOpen.Peek() {
				a.triggerActionSlot(slot)
				return
			}
			trig := a.currentTrigger()
			if trig.Kind == TriggerSlash {
				cmds := MatchSlashCommands(trig.Filter)
				if slot < len(cmds) {
					a.executeSlashCommand(cmds[slot])
				}
				return
			}
			if trig.Kind == TriggerAt {
				targets := MatchAtTargets(trig.Filter, a.pluginList.Peek(), a.vaultProjects.Peek())
				if slot < len(targets) {
					a.applyAtTarget(targets[slot])
				}
				return
			}
			if intents := a.currentSmartIntents(); len(intents) > 0 {
				if slot < len(intents) {
					a.executeSmartIntent(intents[slot])
				}
				return
			}
			a.executePrimaryAt(slot)
		})
	}

	// Root window container with native OS file drag-and-drop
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
			a.ReceiveDroppedFiles(files)
		}
	}).Children(func() {
		// 1. Frameless Integrated Super Input Header
		a.renderHeader()

		// 2. Compact Attachment Tray (heavy files/images — max 2 rows, keeps input uncluttered)
		ui.Show(func() bool {
			return a.dragOver.Get() || a.hasHeavyChips()
		}, func() {
			a.renderAttachmentTray()
		})

		// 3. Non-Intrusive 5s Clipboard Suggestion (disappears immediately when user types)
		ui.Show(func() bool {
			return a.clipSuggestion.Get() != nil && strings.TrimSpace(a.query.Get()) == "" && len(a.chips.Get()) == 0
		}, func() {
			a.renderClipboardSuggestionBar()
		})

		// 4. Whisper-Quiet Borderless Segment Strip (hidden in plugin view or Compact empty root)
		ui.Show(func() bool {
			if a.runningPluginID.Get() != "" {
				return false
			}
			if a.compactModeSig.Get() && a.tab.Get() == "apps" && strings.TrimSpace(a.query.Get()) == "" && len(a.chips.Get()) == 0 {
				return false
			}
			return true
		}, func() {
			a.renderTabStrip()
		})

		hairline()

		// 5. Main Scrollable Workspace (overlays for / slash, @ context, Smart Intents, or active module)
		ui.ScrollView().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Scroll),
		).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 12),
				s.Gap(6),
			).Children(func() {
				ui.DynamicOn(func() string {
					if pid := a.runningPluginID.Get(); pid != "" {
						return "plugin:" + pid
					}
					trig := ParseInputTrigger(a.query.Get())
					if trig.Kind == TriggerSlash {
						return "overlay:slash"
					}
					if trig.Kind == TriggerAt {
						return "overlay:at"
					}
					if len(a.chips.Get()) > 0 {
						return "overlay:intents"
					}
					return "tab:" + a.tab.Get()
				}, func(route string) {
					switch {
					case strings.HasPrefix(route, "plugin:"):
						pid := strings.TrimPrefix(route, "plugin:")
						ui.Dynamic(func() { a.renderRunningPluginView(pid) })
					case route == "overlay:slash":
						ui.Dynamic(a.renderSlashOverlay)
					case route == "overlay:at":
						ui.Dynamic(a.renderAtOverlay)
					case route == "overlay:intents":
						ui.Dynamic(a.renderSmartIntentsOverlay)
					case route == "tab:files":
						a.renderFilesView()
					case route == "tab:vault":
						ui.Dynamic(a.renderVaultView)
					case route == "tab:todo":
						ui.Dynamic(a.renderTodoView)
					case route == "tab:favorites":
						ui.Dynamic(a.renderFavoritesView)
					case route == "tab:plugins":
						ui.Dynamic(a.renderPluginsManagerView)
					case route == "tab:settings":
						ui.Dynamic(a.renderSettingsView)
					default:
						a.renderAppsView()
					}
				})
			})
		})

		hairline()

		// 6. Compact 30px Footer: Dynamic Island (1+1) + 3-Slot Keyboard Hint Bar
		a.renderFooter()
	})

	// Unified Action Panel Dialog (Tab / Cmd+K)
	a.renderActionPanelDialog()

	// Lightbox image preview dialog for Todo image attachments
	ui.Dialog(a.lightboxOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(s.Px(540)),
			s.MaxWidth(s.Percent(92)),
			s.Background(colorSurfaceElevated),
			s.Radius(radiusWindow),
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
				}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
				flatButton("关闭 Esc", false, false, func() { a.lightboxOpen.Set(false) })
			})
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(s.Px(340)),
				s.Radius(radiusPopover),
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

func (a *App) dismissOpenDrawers() bool {
	if a.fileRootsOpen.Peek() {
		a.fileRootsOpen.Set(false)
		return true
	}
	if a.vaultAddOpen.Peek() {
		a.vaultAddOpen.Set(false)
		return true
	}
	if a.vaultFileInOpen.Peek() {
		a.vaultFileInOpen.Set(false)
		return true
	}
	if a.favImportOpen.Peek() {
		a.favImportOpen.Set(false)
		return true
	}
	if a.pluginInstallOpen.Peek() {
		a.pluginInstallOpen.Set(false)
		return true
	}
	if a.todoAttachTodoID.Peek() != "" {
		a.todoAttachTodoID.Set("")
		return true
	}
	return false
}

func (a *App) hasHeavyChips() bool {
	for _, ch := range a.chips.Get() {
		if ch.Kind == "file" || ch.Kind == "image" {
			return true
		}
	}
	return false
}

// ==================== Super Input Header & Overlays ====================

func (a *App) toggleHeaderTrigger(sigil string) {
	if a.runningPluginID.Peek() != "" {
		return
	}
	cur := a.query.Peek()
	trig := ParseInputTrigger(cur)
	wantKind := TriggerSlash
	if sigil == "@" {
		wantKind = TriggerAt
	}
	if trig.Kind == wantKind {
		a.query.Set(strings.TrimRight(trig.PrefixBefore, " "))
		a.handleQueryChanged()
	} else {
		trimmed := strings.TrimSpace(cur)
		if trimmed == "" {
			a.query.Set(sigil)
		} else {
			a.query.Set(strings.TrimRight(cur, " ") + " " + sigil)
		}
		a.selectedIdx.Set(0)
	}
	if a.searchInputEl != nil {
		a.searchInputEl.Focus()
	}
}

func (a *App) renderHeader() {
	ui.Row().DragWindow().Style(
		s.Width(s.Fill),
		s.Padding(10, 10, 8, 10),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
	).Children(func() {
		// Left minimal mode anchor (no thick solid blue MyBox block!)
		ui.Dynamic(func() {
			if pid := a.runningPluginID.Get(); pid != "" {
				flatButton("← 返回", false, false, func() { a.runningPluginID.Set("") })
				return
			}
			curTab := a.tab.Get()
			if curTab != "apps" {
				modeLbl := modeBadgeLabel(curTab)
				contextChipEl(modeLbl, "mode", false, func() { a.switchTab("apps") })
				return
			}
			// Quiet 22x22 monochrome monogram
			ui.Box().Style(
				s.Width(s.Px(22)),
				s.Height(s.Px(22)),
				s.Radius(radiusButton),
				s.Background(colorChipNeutralBg),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
			).Children(func() {
				ui.Text("M").Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
		})

		// Inline semantic chips (@plugin, @project, url, share)
		ui.Dynamic(func() {
			chips := a.chips.Get()
			armed := a.armedChipID.Get()
			for _, ch := range chips {
				if ch.Kind == "file" || ch.Kind == "image" {
					continue // Heavy attachments live cleanly in the Attachment Tray below
				}
				c := ch
				contextChipEl(c.Label, c.Kind, armed == c.ID, func() {
					a.removeContextChip(c.ID)
				})
			}
		})

		// Hero Super Input (frameless TextInput.Search so OnTextKey owns deterministic Esc priority)
		var sf *ui.TextInputElement
		sf = ui.TextInput(a.query).
			Search().
			Placeholder(a.searchPlaceholder).
			ReadOnly(func() bool { return a.runningPluginID.Get() != "" }).
			OnChange(func() { a.handleQueryChanged() }).
			OnSubmit(func() { a.handleQuerySubmit() }).
			OnPaste(func(text string) bool { return a.handlePasteText(text) }).
			OnTextKey(func(k ui.TextKey) bool {
				if sf != nil && sf.Composing() {
					return false
				}
				switch k.Key {
				case ui.KeyEscape:
					if k.Mods == ui.Cmd {
						a.popToRoot()
						return true
					}
					if k.Mods == 0 {
						a.handleEscapeKey()
						return true
					}
					return false
				case ui.KeyTab:
					a.handleTabKey()
					return true
				case ui.KeyDown:
					a.moveSelection(1)
					return true
				case ui.KeyUp:
					a.moveSelection(-1)
					return true
				case ui.KeyBackspace:
					if k.Mods == ui.Cmd && a.query.Peek() == "" && a.runningPluginID.Peek() == "" {
						if a.deleteSelectedPrimary() {
							return true
						}
					}
					if k.Mods == 0 && a.query.Peek() == "" {
						if a.handleChipBackspace() {
							return true
						}
						if a.tab.Peek() != "apps" {
							a.switchTab("apps")
							return true
						}
					}
					return false
				case ui.KeyZ:
					if k.Mods == ui.Cmd && a.query.Peek() == "" && a.hasAppUndo() {
						a.performUndo()
						return true
					}
					return false
				case ui.KeyC:
					if k.Mods == ui.Cmd && a.runningPluginID.Peek() == "" && sf != nil {
						st, en := sf.TextSelection()
						if st == en && a.copySelectedPrimary() {
							return true
						}
					}
					return false
				case ui.KeyV:
					if k.Mods == ui.Cmd && a.svc.Todo != nil && a.runningPluginID.Peek() == "" {
						snap := a.svc.Todo.PeekClipboard()
						if !snap.Concealed && (snap.Kind == "image" || snap.Kind == "files") {
							a.handlePasteRichClipboard()
							return true
						}
					}
					return false
				default:
					a.unarmChip()
					return false
				}
			})
		sf.AutoFocus().Label("全局搜索框").Style(
			s.Grow(1),
			s.MinWidth(s.Px(90)),
			s.FontSize(14.5),
			s.Padding(6, 10),
		)
		a.searchInputEl = sf

		// Inline clear button when query is non-empty
		ui.Show(func() bool { return a.query.Get() != "" && a.runningPluginID.Get() == "" }, func() {
			flatButton("×", false, false, func() {
				a.query.Set("")
				a.handleQueryChanged()
				if a.searchInputEl != nil {
					a.searchInputEl.Focus()
				}
			})
		})

		// Quiet right controls: / & @ clickable discoverability hints + Pin & Theme
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				if a.runningPluginID.Get() != "" {
					return
				}
				trigKind := ParseInputTrigger(a.query.Get()).Kind
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					flatButton("/", trigKind == TriggerSlash, false, func() {
						a.toggleHeaderTrigger("/")
					})
					flatButton("@", trigKind == TriggerAt, false, func() {
						a.toggleHeaderTrigger("@")
					})
				})
			})
			ui.Dynamic(func() {
				p := a.pinned.Get()
				lbl := "固定"
				if p {
					lbl = "已固定"
				}
				flatButton(lbl, p, false, a.togglePinned)
			})
			ui.Dynamic(func() {
				m := a.themeMode.Get()
				lbl := "自动"
				if m == "light" {
					lbl = "浅色"
				} else if m == "dark" {
					lbl = "深色"
				}
				flatButton(lbl, false, false, a.cycleTheme)
			})
		})
	})
}

func modeBadgeLabel(tab string) string {
	switch tab {
	case "files":
		return "/file"
	case "vault":
		return "/vault"
	case "todo":
		return "/todo"
	case "favorites":
		return "/fav"
	case "plugins":
		return "/plugins"
	case "settings":
		return "/settings"
	default:
		return ""
	}
}

func (a *App) renderAttachmentTray() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(colorHairline),
		s.Gap(6),
		s.Wrap(true),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
	).Children(func() {
		ui.Dynamic(func() {
			if a.dragOver.Get() {
				ui.Text("松手加入上下文胶囊 · 自动推荐归档为新版本或加入待办").Style(
					s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent),
				)
				return
			}
			chips := a.chips.Get()
			armed := a.armedChipID.Get()
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Grow(1)).Children(func() {
				for _, ch := range chips {
					if ch.Kind != "file" && ch.Kind != "image" {
						continue
					}
					c := ch
					contextChipEl(c.Label, c.Kind, armed == c.ID, func() {
						a.removeContextChip(c.ID)
					})
				}
			})
			flatButton("清空", false, false, a.clearContextChips)
		})
	})
}

func (a *App) renderClipboardSuggestionBar() {
	ui.Dynamic(func() {
		snap := a.clipSuggestion.Get()
		if snap == nil {
			return
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(colorHairline),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(8),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
				statusDot(s.Palette.Accent)
				ui.Text("剪贴板检测到："+snap.Label+"（直接打字自动忽略）").Style(
					s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"),
				)
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				flatButton("设为上下文", true, false, a.acceptClipboardSuggestion)
				flatButton("忽略", false, false, a.dismissClipboardSuggestion)
			})
		})
	})
}

func (a *App) renderTabStrip() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(4, 12, 6, 12),
		s.Gap(3),
		s.Wrap(true),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
	).Children(func() {
		ui.Dynamic(func() {
			cur := a.tab.Get()
			todoCnt := a.todoSummary.Get().TodoCount
			favRes := a.favResult.Get()
			upSt := a.updateState.Get().Status

			todoCountStr := ""
			if todoCnt > 0 {
				todoCountStr = fmt.Sprintf("%d", todoCnt)
			}
			favCountStr := ""
			favAlert := false
			if favRes.StaleCount > 0 {
				favCountStr = fmt.Sprintf("%d", favRes.StaleCount)
				favAlert = true
			} else if favRes.UnreadCount > 0 {
				favCountStr = fmt.Sprintf("%d", favRes.UnreadCount)
			}
			settingsAlert := upSt == updater.StatusAvailable || upSt == updater.StatusInstalled

			tabs := []struct {
				id    string
				label string
				count string
				alert bool
			}{
				{"apps", "应用启动", "", false},
				{"files", "文件搜索", "", false},
				{"vault", "部门归档", "", false},
				{"todo", "待办", todoCountStr, false},
				{"favorites", "收藏", favCountStr, favAlert},
				{"plugins", "JS 插件", "", false},
				{"settings", "设置", "", settingsAlert},
			}
			for _, t := range tabs {
				tid := t.id
				segmentTab(t.label, t.count, cur == tid, t.alert, func() { a.switchTab(tid) })
			}
		})
	})
}

func (a *App) renderSlashOverlay() {
	trig := ParseInputTrigger(a.query.Get())
	cmds := MatchSlashCommands(trig.Filter)
	sectionHeader("斜杠指令 · 支持中英文与拼音首字母（如 /wj /gd /db）", fmt.Sprintf("%d 条", len(cmds)))
	if len(cmds) == 0 {
		emptyStateWithHint("未匹配到斜杠指令", "试试 /file、/vault、/todo、/fav、/plugins、/update 或按 Esc 返回")
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for i, c := range cmds {
			cmd := c
			rowIdx := i
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					flatRowAttr(active),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() { a.executeSlashCommand(cmd) }).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						ui.Text(cmd.Command).Style(
							s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent),
							s.Width(s.Px(74)), s.NoShrink(true),
						)
						ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Text(cmd.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.SingleLine(true))
							ui.Text(cmd.Subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
						})
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						if len(cmd.Aliases) > 0 {
							subtleMeta("/" + cmd.Aliases[0])
						}
						if active {
							keycap("↵", true)
						} else if rowIdx < 9 {
							keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
						}
					})
				})
			})
		}
	})
}

func (a *App) renderAtOverlay() {
	trig := ParseInputTrigger(a.query.Get())
	targets := MatchAtTargets(trig.Filter, a.pluginList.Get(), a.vaultProjects.Get())
	sectionHeader("@ 唤起插件或绑定部门项目（支持拼音如 @bz / @bq / @gw）", fmt.Sprintf("%d 项", len(targets)))
	if len(targets) == 0 {
		emptyStateWithHint("未匹配到插件或部门项目", "试试输入 @bz（B 站音乐）、@bq（速记便签）或部门项目名称")
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for i, t := range targets {
			tgt := t
			rowIdx := i
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					flatRowAttr(active),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() { a.applyAtTarget(tgt) }).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						kindLbl := "插件"
						accent := true
						if tgt.Kind == "project" {
							kindLbl = "项目"
							accent = false
						}
						a.avatarOrImage("", 26, radiusButton, tgt.Label, accent)
						ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Text("@"+tgt.Label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.SingleLine(true))
							ui.Text(tgt.Subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
						})
						subtleMeta(kindLbl)
					})
					if active {
						keycap("↵", true)
					} else if rowIdx < 9 {
						keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
					}
				})
			})
		}
	})
}

func (a *App) renderSmartIntentsOverlay() {
	var suggestFn func(projectID, sourcePath string) (vault.VersionSuggestion, error)
	if a.svc.Vault != nil {
		suggestFn = a.svc.Vault.SuggestVersion
	}
	intents := BuildSmartIntents(a.chips.Get(), a.query.Get(), a.vaultProjects.Get(), suggestFn)
	sectionHeader("上下文智能推荐 · 按回车直接执行（Backspace 删胶囊）", fmt.Sprintf("%d 项", len(intents)))
	if len(intents) == 0 {
		emptyStateWithHint("已挂载上下文", "输入关键词或按 Esc 清空胶囊")
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for i, in := range intents {
			intent := in
			rowIdx := i
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(9, 10),
					flatRowAttr(active),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() { a.executeSmartIntent(intent) }).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						ui.Text(intent.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
						ui.Text(intent.Subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						if intent.Badge != "" {
							subtleMeta(intent.Badge)
						}
						if active {
							keycap("↵", true)
						} else if rowIdx < 9 {
							keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
						}
					})
				})
			})
		}
	})
}

// ==================== Unified Action Panel Dialog ====================

func (a *App) renderActionPanelDialog() {
	ui.Dialog(a.actionOpen, func(panel ui.Element) {
		// Dialog-scoped shortcuts (MyGo modal layer isolates root shortcuts).
		ui.Shortcut(0, ui.KeyDown, func() { a.moveSelection(1) })
		ui.Shortcut(0, ui.KeyUp, func() { a.moveSelection(-1) })
		ui.Shortcut(0, ui.KeyTab, func() { a.closeActionPanel() })
		ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.closeActionPanel() })
		ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { a.executeSelectedAction() })
		numKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
		for i, k := range numKeys {
			slot := i
			ui.Shortcut(ui.Cmd, k, func() { a.triggerActionSlot(slot) })
		}

		panel.Style(
			s.Width(s.Px(380)),
			s.MaxWidth(s.Percent(92)),
			s.Background(colorSurfaceElevated),
			s.Radius(radiusPopover),
			s.Padding(10),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
		)
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Text("动作面板").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				subtleMeta("↑↓ 选择 · ↵ 执行 · Esc 关闭")
			})

			var aq *ui.TextInputElement
			aq = ui.SearchField(a.actionQuery).
				Placeholder("筛选动作（支持拼音）…").
				OnChange(func() { a.actionIdx.Set(0) }).
				OnSubmit(func() { a.executeSelectedAction() }).
				OnTextKey(func(k ui.TextKey) bool {
					if aq != nil && aq.Composing() {
						return false
					}
					switch k.Key {
					case ui.KeyDown:
						a.moveSelection(1)
						return true
					case ui.KeyUp:
						a.moveSelection(-1)
						return true
					case ui.KeyTab:
						a.closeActionPanel()
						return true
					case ui.KeyK:
						if k.Mods == ui.Cmd {
							a.closeActionPanel()
							return true
						}
					case ui.KeyEnter:
						if k.Mods == ui.Cmd {
							a.executeSelectedAction()
							return true
						}
					case ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9:
						if k.Mods == ui.Cmd {
							a.triggerActionSlot(int(k.Key - ui.Key1))
							return true
						}
					}
					return false
				})
			aq.AutoFocus().Label("筛选动作").Style(s.Width(s.Fill))

			hairline()

			ui.Dynamic(func() {
				acts := FilterActionItems(a.currentActions(), a.actionQuery.Get())
				armedID := a.actionConfirmID.Get()
				if len(acts) == 0 {
					emptyStateWithHint("无匹配动作", "按 Esc 返回")
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for i, ac := range acts {
						act := ac
						rowIdx := i
						isArmed := armedID == act.ID
						ui.DynamicOn(func() bool { return a.actionIdx.Get() == rowIdx }, func(active bool) {
							rowAttr := flatRowAttr(active)
							txtColor := s.Palette.Text
							lbl := act.Label
							if act.Danger {
								txtColor = s.Palette.Danger
							}
							if isArmed {
								rowAttr = s.Of(s.Background(colorChipArmedBg), s.BorderWidth(1), s.BorderColor(colorChipArmedBorder), s.Radius(radiusRow))
								lbl = "确认" + act.Label + "？再按 ↵ 执行"
							}
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(7, 10),
								rowAttr,
								s.Align(s.Center),
								s.Justify(s.SpaceBetween),
								s.Gap(8),
								s.Cursor(s.CursorPointer),
							).OnClick(func() { a.triggerActionItem(act) }).Children(func() {
								ui.Text(lbl).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(txtColor), s.SingleLine(true), s.Ellipsis("…"))
								if act.Shortcut != "" {
									keycap(act.Shortcut, active)
								}
							})
						})
					}
				})
			})
		})
	})
}

// ==================== Dynamic Island Footer (1+1 Arbitration + 3-Slot Hints) ====================

func (a *App) buildIslandInput() IslandInput {
	_ = a.islandTick.Get()
	a.islandMu.Lock()
	receiptAt := a.receiptAt
	musicPausedAt := a.musicPausedAt
	indexDoneAt := a.indexDoneAt
	a.islandMu.Unlock()
	return IslandInput{
		Music:         a.musicState.Get(),
		MusicPausedAt: musicPausedAt,
		IndexStats:    a.fileResult.Get().Stats,
		IndexDoneAt:   indexDoneAt,
		Update:        a.updateState.Get(),
		ReceiptText:   a.receiptText.Get(),
		ReceiptAt:     receiptAt,
		ErrorText:     a.islandError.Get(),
		Now:           time.Now(),
	}
}

func (a *App) handleIslandClick(action string) {
	switch action {
	case IslandActionMusic:
		if a.svc.Plugins != nil {
			_, _ = a.svc.Plugins.CreateFloatingWindow("bili-music", plugins.FloatingWindowOptions{
				ID:          "bili-music-mini",
				Kind:        "music",
				Title:       "B 站音乐 · 迷你悬浮窗",
				Width:       360,
				Height:      148,
				AlwaysOnTop: true,
			})
		}
	case IslandActionFiles:
		a.switchTab("files")
	case IslandActionSettings:
		a.switchTab("settings")
	case IslandActionRelaunch:
		if a.svc.Updater != nil {
			a.svc.Updater.Relaunch()
		}
	case IslandActionError:
		a.islandError.Set("")
		a.ctxMu.RLock()
		ctx := a.uiCtx
		a.ctxMu.RUnlock()
		if ctx != nil {
			ctx.CloseToast("mybox-status")
		}
	}
}

func (a *App) primaryHintLabel() string {
	if a.actionOpen.Get() {
		return "执行动作"
	}
	if trig := ParseInputTrigger(a.query.Get()); trig.Kind == TriggerSlash {
		return "进入模块"
	} else if trig.Kind == TriggerAt {
		return "绑定上下文"
	}
	if len(a.chips.Get()) > 0 {
		return "一键执行"
	}
	switch a.tab.Get() {
	case "files":
		return "打开文件"
	case "vault":
		return "打开当前版"
	case "todo":
		if len(a.todoSummary.Get().Items) == 0 && strings.TrimSpace(a.query.Get()) != "" {
			return "新建待办"
		}
		return "勾选完成"
	case "favorites":
		return "打开原页"
	case "plugins":
		return "打开插件"
	case "settings":
		return "应用设置"
	default:
		return "启动"
	}
}

func (a *App) renderFooter() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 10),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
		s.Background(s.Palette.Surface),
	).Children(func() {
		// Left: Apple Dynamic Island-style Concurrency Status Island (strictly 1 Primary + 1 Secondary + N).
		// Flex-shrinks and ellipsizes gracefully on 390px narrow windows so it never collides with right hints.
		ui.Row().Style(
			s.Grow(1),
			s.MinWidth(s.Px(0)),
			s.Overflow(s.Clip),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			ui.Dynamic(func() {
				iv := ArbitrateIsland(a.buildIslandInput())
				if iv.IsEmpty() {
					sc := a.settingsView.Get().Config.Shortcut
					if sc == "" {
						sc = "Alt+Space"
					}
					ui.Text(sc+" 唤起 · 敲 / 切模块 · 敲 @ 唤插件").Style(
						s.FontSize(11),
						s.TextColor(colorTextSubtle),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.Ellipsis("…"),
						s.MinWidth(s.Px(0)),
					)
					return
				}
				if iv.Primary != nil {
					a.renderIslandPill(*iv.Primary, false)
				}
				if iv.Secondary != nil {
					a.renderIslandPill(*iv.Secondary, true)
				}
				if iv.ExtraCount > 0 {
					subtleMeta(fmt.Sprintf("+%d", iv.ExtraCount))
				}
			})
		})

		// Right: Fixed Keyboard Hint Bar (Linear / Raycast style; swaps cleanly inside plugins).
		ui.Dynamic(func() {
			if a.runningPluginID.Get() != "" {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer)).
					OnClick(func() { a.runningPluginID.Set("") }).
					Children(func() {
						subtleMeta("返回主面板")
						keycap("Esc", false)
					})
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					lbl := a.primaryHintLabel()
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						subtleMeta(lbl)
						keycap("↵", false)
					})
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer)).
					OnClick(func() { a.openActionPanel() }).
					Children(func() {
						subtleMeta("更多动作")
						keycap("Tab", false)
						keycap("⌘K", false)
					})
			})
		})
	})
}

func (a *App) renderIslandPill(p IslandPill, compact bool) {
	bg := colorChipNeutralBg
	fg := s.Palette.Text
	dotColor := s.Palette.TextMuted
	switch p.Tone {
	case IslandTonePurple:
		bg = colorReceiptPurpleBg
		fg = colorReceiptPurple
		dotColor = colorReceiptPurple
	case IslandToneAccent:
		bg = colorChipModeBg
		fg = s.Palette.Accent
		dotColor = s.Palette.Accent
	case IslandToneDanger:
		bg = colorDangerSoftBg
		fg = s.Palette.Danger
		dotColor = s.Palette.Danger
	case IslandToneAmber:
		bg = colorChipNeutralBg
		fg = colorAmberText
		dotColor = colorAmberText
	}
	text := p.Label
	if compact {
		text = p.Meta
	} else if p.Meta != "" {
		if text != "" {
			text = text + " · " + p.Meta
		} else {
			text = p.Meta
		}
	}
	shrinkAttr := s.Of(s.NoShrink(true))
	if !compact {
		shrinkAttr = s.Of(s.Shrink(1), s.MinWidth(s.Px(0)), s.Overflow(s.Clip))
	}
	row := ui.Row().Style(
		s.Padding(2, 8),
		s.Radius(radiusButton),
		s.Background(bg),
		s.Align(s.Center),
		s.Gap(5),
		shrinkAttr,
		s.Cursor(s.CursorPointer),
	).OnClick(func() { a.handleIslandClick(p.ClickAction) })
	row.Children(func() {
		statusDot(dotColor)
		ui.Text(truncateRunes(text, 28)).Style(
			s.FontSize(11),
			s.FontWeight(s.Medium),
			s.TextColor(fg),
			s.FontFeatures("tnum"),
			s.SingleLine(true),
			s.Ellipsis("…"),
			s.MinWidth(s.Px(0)),
		)
	})
}

func truncateRunes(str string, max int) string {
	r := []rune(str)
	if len(r) <= max {
		return str
	}
	return string(r[:max]) + "…"
}
