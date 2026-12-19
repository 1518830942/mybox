package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/apps"
	"github.com/local/mybox/internal/service/settings"
)

const (
	PanelWidth  = 780
	PanelHeight = 580
)

// Shell owns the pure-Go MyGo Native UI desktop lifecycle: single instance, system tray,
// global Alt+Space shortcut, native frameless launcher panel, and OS file drop forwarding.
type Shell struct {
	mu           sync.RWMutex
	panel        *mygo.Window
	tray         *mygo.Tray
	settings     *settings.Service
	apps         *apps.Service
	viewFn         func()
	quitting       bool
	pinned         bool
	hiding         bool
	onReadyHook    func()
	onFileDropFn   func(paths []string)
	onCheckUpdates func()
	onShow         func()
	onHide         func()
}

// NewShell constructs the pure Native UI desktop shell coordinator.
func NewShell(settingsSvc *settings.Service, appsSvc *apps.Service, viewFn func()) *Shell {
	return &Shell{
		settings: settingsSvc,
		apps:     appsSvc,
		viewFn:   viewFn,
	}
}

// SetOnReadyHook registers an optional callback executed once MyGo App is ready.
func (s *Shell) SetOnReadyHook(fn func()) {
	s.mu.Lock()
	s.onReadyHook = fn
	s.mu.Unlock()
}

// SetOnFileDrop registers a callback that receives OS file paths dropped onto the launcher panel.
func (s *Shell) SetOnFileDrop(fn func(paths []string)) {
	s.mu.Lock()
	s.onFileDropFn = fn
	s.mu.Unlock()
}

// SetOnCheckUpdates registers a callback triggered from the system tray "检查更新…" item.
func (s *Shell) SetOnCheckUpdates(fn func()) {
	s.mu.Lock()
	s.onCheckUpdates = fn
	s.mu.Unlock()
}

// SetOnShow registers an optional callback invoked whenever Show brings the panel forward.
func (s *Shell) SetOnShow(fn func()) {
	s.mu.Lock()
	s.onShow = fn
	s.mu.Unlock()
}

// SetOnHide registers an optional callback invoked whenever Hide or blur-hide hides the panel.
func (s *Shell) SetOnHide(fn func()) {
	s.mu.Lock()
	s.onHide = fn
	s.mu.Unlock()
}

// Run starts the MyGo native desktop application event loop.
func (s *Shell) Run() error {
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.SetName("MyBox")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnSecondInstance(func([]string, string) { s.Show() })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		s.mu.Lock()
		s.quitting = true
		s.mu.Unlock()
	})
	mygo.App.OnQuitCanceled(func() {
		s.mu.Lock()
		s.quitting = false
		s.mu.Unlock()
	})

	s.apps.SetOnLaunch(s.Hide)
	s.settings.SetShortcutHandler(s.rebindShortcut)

	mygo.App.WhenReady(s.ready)
	return mygo.App.Run()
}

// Show positions the native launcher panel on the active cursor screen and brings it forward.
func (s *Shell) Show() {
	if s.panel == nil {
		return
	}
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	w, h := s.panel.Size()
	if w <= 0 {
		w = PanelWidth
	}
	if h <= 0 {
		h = PanelHeight
	}
	x := d.WorkArea.X + (d.WorkArea.Width-w)/2
	y := d.WorkArea.Y + (d.WorkArea.Height-h)/3
	s.panel.SetPosition(x, y)
	s.panel.Show()
	s.panel.Focus()
	s.mu.RLock()
	onShow := s.onShow
	s.mu.RUnlock()
	if onShow != nil {
		onShow()
	}
	go func() {
		_, _ = s.apps.Refresh()
	}()
}

// Hide hides the panel if visible.
func (s *Shell) Hide() {
	s.hidePanel()
}

func (s *Shell) hidePanel() {
	if s.panel == nil {
		return
	}
	s.mu.Lock()
	if s.hiding {
		s.mu.Unlock()
		return
	}
	s.hiding = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.hiding = false
		s.mu.Unlock()
	}()

	s.panel.Hide()
	s.mu.RLock()
	onHide := s.onHide
	s.mu.RUnlock()
	if onHide != nil {
		onHide()
	}
}

// Toggle flips panel visibility.
func (s *Shell) Toggle() {
	if s.panel == nil {
		return
	}
	if s.panel.IsVisible() {
		s.Hide()
	} else {
		s.Show()
	}
}

// SetPinned toggles temporary pin mode so blur events won't hide the panel during edits/drops.
func (s *Shell) SetPinned(v bool) {
	s.mu.Lock()
	s.pinned = v
	s.mu.Unlock()
}

func (s *Shell) ready() {
	s.panel = mygo.NewWindow(mygo.WindowOptions{
		Title:        "MyBox",
		Panel:        true,
		Hidden:       true,
		Frameless:    true,
		Transparent:  true,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: 12,
		Width:        PanelWidth,
		Height:       PanelHeight,
		MinWidth:     390,
		MinHeight:    420,
		Content:      ui.View(s.viewFn),
	})

	s.panel.OnClose(func(e *mygo.CloseEvent) {
		s.mu.RLock()
		quitting := s.quitting
		s.mu.RUnlock()
		if quitting {
			return
		}
		e.PreventDefault()
		s.hidePanel()
	})

	s.panel.OnBlur(func() {
		s.mu.RLock()
		pinned := s.pinned
		s.mu.RUnlock()
		if pinned || !s.settings.CurrentConfig().HideOnBlur {
			return
		}
		if !s.panel.IsVisible() {
			return
		}
		s.hidePanel()
	})

	s.panel.OnFileDrop(func(e *mygo.FileDropEvent) {
		if e != nil && len(e.Paths) > 0 {
			s.panel.Focus()
			s.mu.RLock()
			fn := s.onFileDropFn
			s.mu.RUnlock()
			if fn != nil {
				fn(e.Paths)
			}
		}
	})

	cfg := s.settings.CurrentConfig()
	if err := mygo.GlobalShortcut.Register(cfg.Shortcut, s.Toggle); err != nil {
		log.Printf("global shortcut %q registration failed: %v", cfg.Shortcut, err)
		s.settings.SetShortcutStatus(cfg.Shortcut, false, err.Error())
	} else {
		s.settings.SetShortcutStatus(cfg.Shortcut, true, "")
	}

	s.setupTray(cfg.Shortcut)

	if !mygo.App.WasOpenedAtLogin() {
		s.Show()
	}

	s.mu.RLock()
	hook := s.onReadyHook
	s.mu.RUnlock()
	if hook != nil {
		hook()
	}
}

func (s *Shell) rebindShortcut(oldShortcut, newShortcut string) error {
	if oldShortcut != "" {
		mygo.GlobalShortcut.Unregister(oldShortcut)
	}
	if err := mygo.GlobalShortcut.Register(newShortcut, s.Toggle); err != nil {
		if oldShortcut != "" {
			_ = mygo.GlobalShortcut.Register(oldShortcut, s.Toggle)
		}
		return err
	}
	s.setupTrayMenu(newShortcut)
	return nil
}

func (s *Shell) setupTray(shortcut string) {
	var err error
	s.tray, err = mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIcon(),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "MyBox (" + shortcut + ")",
	})
	if err != nil {
		log.Printf("tray setup skipped: %v", err)
		return
	}
	s.setupTrayMenu(shortcut)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if s.tray != nil {
			s.tray.Destroy()
		}
	})
}

func (s *Shell) setupTrayMenu(shortcut string) {
	if s.tray == nil {
		return
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label:       "打开 MyBox",
			Accelerator: shortcut,
			Click:       func(*mygo.MenuItem, *mygo.Window) { s.Show() },
		},
		{
			Label: "检查更新…",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				s.Show()
				s.mu.RLock()
				fn := s.onCheckUpdates
				s.mu.RUnlock()
				if fn != nil {
					fn()
				}
			},
		},
		mygo.Separator(),
		{
			Label:   "开机自动启动",
			Type:    mygo.MenuItemCheckbox,
			ID:      "open-at-login",
			Checked: mygo.App.OpenAtLogin(),
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				if err := mygo.App.SetOpenAtLogin(it.Checked); err != nil {
					log.Printf("set open at login: %v", err)
				}
			},
		},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
	s.tray.SetMenu(menu)
}

func trayIcon() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	ink := color.NRGBA{R: 59, G: 130, B: 246, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	}
	draw.Draw(img, image.Rect(5, 5, 27, 8), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(5, 24, 27, 27), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(5, 5, 8, 27), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(24, 5, 27, 27), image.NewUniform(ink), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(12, 12, 20, 20), image.NewUniform(ink), image.Point{}, draw.Src)

	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
