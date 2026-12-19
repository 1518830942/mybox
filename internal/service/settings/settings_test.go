package settings

import (
	"errors"
	"testing"

	"github.com/local/mybox/internal/store"
)

func TestSettingsPersistenceAndShortcutConflict(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(st, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("new settings: %v", err)
	}
	if got := svc.Get().Config.Shortcut; got != DefaultShortcut {
		t.Fatalf("expected default shortcut %q, got %q", DefaultShortcut, got)
	}

	// Simulate conflict on Ctrl+Space and success on Ctrl+Alt+Space.
	svc.SetShortcutHandler(func(oldShortcut, newShortcut string) error {
		if newShortcut == "Ctrl+Space" {
			return errors.New("already taken")
		}
		return nil
	})

	if _, err := svc.UpdateShortcut("Ctrl+Space"); err == nil {
		t.Fatalf("expected conflict error for Ctrl+Space")
	}
	if got := svc.Get().Config.Shortcut; got != DefaultShortcut {
		t.Fatalf("shortcut should stay %q after conflict, got %q", DefaultShortcut, got)
	}

	view, err := svc.UpdateShortcut("Ctrl+Alt+Space")
	if err != nil {
		t.Fatalf("update shortcut failed: %v", err)
	}
	if view.Config.Shortcut != "Ctrl+Alt+Space" || !view.ShortcutStatus.Registered {
		t.Fatalf("unexpected view after update: %+v", view)
	}

	if _, err := svc.UpdateTheme("dark"); err != nil {
		t.Fatalf("update theme failed: %v", err)
	}
	if _, err := svc.UpdateHideOnBlur(false); err != nil {
		t.Fatalf("update hideOnBlur failed: %v", err)
	}

	// Re-open service against same DB to confirm persistence.
	svc2, err := New(st, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("reload settings: %v", err)
	}
	cfg := svc2.Get().Config
	if cfg.Shortcut != "Ctrl+Alt+Space" || cfg.Theme != "dark" || cfg.HideOnBlur {
		t.Fatalf("persisted settings mismatch: %+v", cfg)
	}
}

func TestSettingsV3DefaultsLegacyHydrationAndUpdates(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 1. Fresh DB gets v3 defaults.
	svc, err := New(st, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("new settings: %v", err)
	}
	view := svc.Get()
	if view.Version != "3.0.0" {
		t.Fatalf("expected version 3.0.0, got %q", view.Version)
	}
	if view.Config.CompactMode {
		t.Fatalf("expected CompactMode default false, got true")
	}
	if view.Config.AutoResetSeconds != 60 {
		t.Fatalf("expected AutoResetSeconds default 60, got %d", view.Config.AutoResetSeconds)
	}
	if !view.Config.ClipboardAware {
		t.Fatalf("expected ClipboardAware default true, got false")
	}

	// 2. Legacy v2 JSON missing new keys hydrates with CompactMode=false, AutoResetSeconds=60, ClipboardAware=true.
	legacyJSON := `{"shortcut":"Alt+Space","theme":"light","hideOnBlur":false,"openAtLogin":true}`
	if _, err := st.DB().Exec(`UPDATE settings SET value = ? WHERE key = 'app_config'`, legacyJSON); err != nil {
		t.Fatalf("seed legacy config: %v", err)
	}
	svcLegacy, err := New(st, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("reload legacy settings: %v", err)
	}
	lcfg := svcLegacy.CurrentConfig()
	if lcfg.Theme != "light" || lcfg.HideOnBlur || !lcfg.OpenAtLogin {
		t.Fatalf("legacy fields not preserved: %+v", lcfg)
	}
	if lcfg.CompactMode || lcfg.AutoResetSeconds != 60 || !lcfg.ClipboardAware {
		t.Fatalf("legacy hydration defaults mismatch: %+v", lcfg)
	}

	// 3. Explicit updates (including zero/false) validate, persist, and reload cleanly.
	if _, err := svcLegacy.UpdateAutoResetSeconds(-1); err == nil {
		t.Fatalf("expected error for negative autoResetSeconds")
	}
	if v, err := svcLegacy.UpdateCompactMode(true); err != nil || !v.Config.CompactMode {
		t.Fatalf("UpdateCompactMode failed: %+v err=%v", v, err)
	}
	if v, err := svcLegacy.UpdateAutoResetSeconds(0); err != nil || v.Config.AutoResetSeconds != 0 {
		t.Fatalf("UpdateAutoResetSeconds(0) failed: %+v err=%v", v, err)
	}
	if v, err := svcLegacy.UpdateClipboardAware(false); err != nil || v.Config.ClipboardAware {
		t.Fatalf("UpdateClipboardAware(false) failed: %+v err=%v", v, err)
	}

	svcReloaded, err := New(st, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("reload updated settings: %v", err)
	}
	rcfg := svcReloaded.CurrentConfig()
	if !rcfg.CompactMode || rcfg.AutoResetSeconds != 0 || rcfg.ClipboardAware {
		t.Fatalf("explicit v3 values did not persist across reload: %+v", rcfg)
	}
}
