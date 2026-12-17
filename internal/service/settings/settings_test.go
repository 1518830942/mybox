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
