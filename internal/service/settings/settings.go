package settings

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/local/mybox/internal/store"
)

const (
	DefaultShortcut         = "Alt+Space"
	DefaultAutoResetSeconds = 60
	AppVersion              = "3.0.0"
)

// Config holds persisted user settings.
type Config struct {
	Shortcut         string `json:"shortcut"`
	Theme            string `json:"theme"` // "system" | "light" | "dark"
	HideOnBlur       bool   `json:"hideOnBlur"`
	OpenAtLogin      bool   `json:"openAtLogin"`
	CompactMode      bool   `json:"compactMode"`
	AutoResetSeconds int    `json:"autoResetSeconds"`
	ClipboardAware   bool   `json:"clipboardAware"`
}

func defaultConfig() Config {
	return Config{
		Shortcut:         DefaultShortcut,
		Theme:            "system",
		HideOnBlur:       true,
		CompactMode:      false,
		AutoResetSeconds: DefaultAutoResetSeconds,
		ClipboardAware:   true,
	}
}

// ShortcutStatus describes the live global hotkey registration state.
type ShortcutStatus struct {
	Shortcut   string `json:"shortcut"`
	Registered bool   `json:"registered"`
	Error      string `json:"error,omitempty"`
}

// View is returned to the frontend with both persisted settings and runtime metadata.
type View struct {
	Config         Config         `json:"config"`
	ShortcutStatus ShortcutStatus `json:"shortcutStatus"`
	Platform       string         `json:"platform"`
	Version        string         `json:"version"`
	DataDir        string         `json:"dataDir"`
	MediaBaseURL   string         `json:"mediaBaseUrl"`
}

// Service manages persisted settings and live desktop bindings (e.g., shortcut re-registration).
type Service struct {
	mu               sync.RWMutex
	store            *store.Store
	mediaBaseURL     string
	cfg              Config
	shortcutStatus   ShortcutStatus
	onShortcutChange func(oldShortcut, newShortcut string) error
	onHideOnBlur     func(enabled bool)
}

// New initializes the settings service and loads persisted config from SQLite.
func New(st *store.Store, mediaBaseURL string) (*Service, error) {
	s := &Service{
		store:        st,
		mediaBaseURL: mediaBaseURL,
		cfg:          defaultConfig(),
		shortcutStatus: ShortcutStatus{
			Shortcut:   DefaultShortcut,
			Registered: false,
		},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetShortcutHandler wires the desktop shell's global shortcut re-binder.
func (s *Service) SetShortcutHandler(fn func(oldShortcut, newShortcut string) error) {
	s.mu.Lock()
	s.onShortcutChange = fn
	s.mu.Unlock()
}

// SetHideOnBlurHandler wires the desktop shell's panel blur policy.
func (s *Service) SetHideOnBlurHandler(fn func(enabled bool)) {
	s.mu.Lock()
	s.onHideOnBlur = fn
	s.mu.Unlock()
}

// SetShortcutStatus updates runtime registration feedback (called by desktop shell at startup).
func (s *Service) SetShortcutStatus(shortcut string, registered bool, errMsg string) {
	s.mu.Lock()
	s.shortcutStatus = ShortcutStatus{
		Shortcut:   shortcut,
		Registered: registered,
		Error:      errMsg,
	}
	s.mu.Unlock()
}

// CurrentConfig returns a snapshot of current settings.
func (s *Service) CurrentConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Get returns full settings and runtime environment metadata.
func (s *Service) Get() View {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return View{
		Config:         s.cfg,
		ShortcutStatus: s.shortcutStatus,
		Platform:       runtime.GOOS,
		Version:        AppVersion,
		DataDir:        s.store.DataDir(),
		MediaBaseURL:   s.mediaBaseURL,
	}
}

// UpdateShortcut validates, applies, and persists a new global shortcut accelerator.
func (s *Service) UpdateShortcut(shortcut string) (View, error) {
	cleaned := strings.TrimSpace(shortcut)
	if cleaned == "" {
		return View{}, errors.New("快捷键不能为空")
	}
	if !strings.Contains(cleaned, "+") {
		return View{}, errors.New("请使用组合快捷键（例如 Alt+Space 或 Ctrl+Alt+Space）")
	}

	s.mu.Lock()
	old := s.cfg.Shortcut
	handler := s.onShortcutChange
	s.mu.Unlock()

	if handler != nil && cleaned != old {
		if err := handler(old, cleaned); err != nil {
			s.SetShortcutStatus(old, s.shortcutStatus.Registered, fmt.Sprintf("注册 %s 失败：%v", cleaned, err))
			return s.Get(), fmt.Errorf("快捷键 %s 注册失败（可能已被其他程序占用）：%w", cleaned, err)
		}
	}

	s.mu.Lock()
	s.cfg.Shortcut = cleaned
	s.shortcutStatus = ShortcutStatus{
		Shortcut:   cleaned,
		Registered: true,
	}
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.Get(), nil
}

// UpdateTheme updates and persists the theme preference ("system" | "light" | "dark").
func (s *Service) UpdateTheme(theme string) (View, error) {
	switch theme {
	case "system", "light", "dark":
	default:
		return View{}, fmt.Errorf("不支持的主题模式：%s", theme)
	}
	s.mu.Lock()
	s.cfg.Theme = theme
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.Get(), nil
}

// UpdateHideOnBlur toggles auto-hiding the panel when focus leaves.
func (s *Service) UpdateHideOnBlur(enabled bool) (View, error) {
	s.mu.Lock()
	s.cfg.HideOnBlur = enabled
	cb := s.onHideOnBlur
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	if cb != nil {
		cb(enabled)
	}
	return s.Get(), nil
}

// UpdateCompactMode toggles compact density layout for the launcher.
func (s *Service) UpdateCompactMode(enabled bool) (View, error) {
	s.mu.Lock()
	s.cfg.CompactMode = enabled
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.Get(), nil
}

// UpdateAutoResetSeconds updates idle query auto-reset timeout in seconds (0 disables auto-reset).
func (s *Service) UpdateAutoResetSeconds(seconds int) (View, error) {
	if seconds < 0 {
		return View{}, errors.New("自动重置时间不能为负数")
	}
	s.mu.Lock()
	s.cfg.AutoResetSeconds = seconds
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.Get(), nil
}

// UpdateClipboardAware toggles non-intrusive clipboard context awareness.
func (s *Service) UpdateClipboardAware(enabled bool) (View, error) {
	s.mu.Lock()
	s.cfg.ClipboardAware = enabled
	err := s.saveLocked("app_config", s.cfg)
	s.mu.Unlock()
	if err != nil {
		return View{}, err
	}
	return s.Get(), nil
}

func (s *Service) load() error {
	var raw string
	err := s.store.DB().QueryRow(`SELECT value FROM settings WHERE key = 'app_config'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s.saveLocked("app_config", s.cfg)
	}
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	// Pre-populate defaults so legacy JSON payloads missing new v3 keys inherit
	// their intended defaults while explicit values (e.g. 0 or false) are preserved.
	loaded := defaultConfig()
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return fmt.Errorf("decode settings: %w", err)
	}
	if strings.TrimSpace(loaded.Shortcut) == "" {
		loaded.Shortcut = DefaultShortcut
	}
	if loaded.Theme != "system" && loaded.Theme != "light" && loaded.Theme != "dark" {
		loaded.Theme = "system"
	}
	if loaded.AutoResetSeconds < 0 {
		loaded.AutoResetSeconds = DefaultAutoResetSeconds
	}
	s.cfg = loaded
	s.shortcutStatus.Shortcut = loaded.Shortcut
	return nil
}

func (s *Service) saveLocked(key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.store.DB().Exec(`
INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(b), time.Now().Unix())
	return err
}
