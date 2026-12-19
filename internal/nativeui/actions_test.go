package nativeui

import (
	"testing"
	"time"
)

func TestConfirmGuardLifecycle(t *testing.T) {
	if ConfirmArmLock != 300*time.Millisecond {
		t.Fatalf("ConfirmArmLock = %v, want 300ms", ConfirmArmLock)
	}
	if ConfirmAutoDisarm != 3500*time.Millisecond {
		t.Fatalf("ConfirmAutoDisarm = %v, want 3500ms", ConfirmAutoDisarm)
	}

	var g ConfirmGuard
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	// Zero value must be disarmed.
	if g.IsArmed("delete_project", t0) || g.CanExecute("delete_project", t0) {
		t.Fatalf("zero ConfirmGuard should not be armed or executable")
	}

	// Arm action at t0.
	g.Arm("delete_project", t0)
	if !g.IsArmed("delete_project", t0) {
		t.Fatalf("IsArmed should be true immediately at t0")
	}
	if g.ArmedID(t0) != "delete_project" {
		t.Fatalf("ArmedID = %q, want delete_project", g.ArmedID(t0))
	}

	// During 300ms arming lock: IsArmed is true, CanExecute MUST be false.
	for _, dt := range []time.Duration{0, 100 * time.Millisecond, 299 * time.Millisecond} {
		now := t0.Add(dt)
		if !g.IsArmed("delete_project", now) {
			t.Errorf("at +%v: IsArmed = false, want true", dt)
		}
		if g.CanExecute("delete_project", now) {
			t.Errorf("at +%v: CanExecute = true inside 300ms arming lock, want false", dt)
		}
	}

	// Within [300ms, 3500ms]: both IsArmed and CanExecute MUST be true.
	for _, dt := range []time.Duration{300 * time.Millisecond, 1000 * time.Millisecond, 3500 * time.Millisecond} {
		now := t0.Add(dt)
		if !g.IsArmed("delete_project", now) {
			t.Errorf("at +%v: IsArmed = false, want true", dt)
		}
		if !g.CanExecute("delete_project", now) {
			t.Errorf("at +%v: CanExecute = false, want true", dt)
		}
	}

	// Other action IDs must never match.
	if g.IsArmed("uninstall_plugin", t0.Add(500*time.Millisecond)) ||
		g.CanExecute("uninstall_plugin", t0.Add(500*time.Millisecond)) {
		t.Fatalf("different actionID must not be armed or executable")
	}

	// Past 3.5s auto-disarm window: both IsArmed and CanExecute MUST be false.
	expired := t0.Add(3501 * time.Millisecond)
	if g.IsArmed("delete_project", expired) || g.CanExecute("delete_project", expired) || g.ArmedID(expired) != "" {
		t.Fatalf("guard should auto-disarm after 3.5s")
	}

	// Clock skew backwards must be treated as not armed / not executable.
	if g.IsArmed("delete_project", t0.Add(-1*time.Millisecond)) || g.CanExecute("delete_project", t0.Add(-1*time.Millisecond)) {
		t.Fatalf("negative elapsed duration must not arm or execute")
	}

	// Re-arming switches target and restarts 300ms lock.
	t1 := t0.Add(1 * time.Second)
	g.Arm("uninstall_plugin", t1)
	if g.IsArmed("delete_project", t1.Add(400*time.Millisecond)) {
		t.Fatalf("previous action should be disarmed after arming another action")
	}
	if g.CanExecute("uninstall_plugin", t1.Add(150*time.Millisecond)) {
		t.Fatalf("newly armed action must observe fresh 300ms lock")
	}
	if !g.CanExecute("uninstall_plugin", t1.Add(300*time.Millisecond)) {
		t.Fatalf("newly armed action should be executable after 300ms")
	}

	// Reset immediately disarms.
	g.Reset()
	if g.IsArmed("uninstall_plugin", t1.Add(500*time.Millisecond)) || g.CanExecute("uninstall_plugin", t1.Add(500*time.Millisecond)) {
		t.Fatalf("Reset should clear armed state")
	}

	// Arm with empty ID resets safely.
	g.Arm("delete_project", t1)
	g.Arm("", t1)
	if g.IsArmed("delete_project", t1) {
		t.Fatalf("Arm(\"\") should reset guard")
	}
}

func TestFilterActionItems(t *testing.T) {
	items := []ActionItem{
		{
			ID:       "open",
			Label:    "打开文件",
			Subtitle: "使用系统默认应用立即打开",
			Shortcut: "↵",
			Group:    "常用",
			Primary:  true,
		},
		{
			ID:       "reveal",
			Label:    "在 Finder 中显示",
			Subtitle: "定位真实文件所在目录",
			Shortcut: "⌘⇧R",
			Group:    "常用",
		},
		{
			ID:       "copy_path",
			Label:    "复制完整路径",
			Subtitle: "将绝对路径复制到系统剪贴板",
			Shortcut: "⌘⇧C",
			Group:    "编辑",
		},
		{
			ID:           "delete_item",
			Label:        "删除待办项",
			Subtitle:     "移除选中记录（支持 ⌘Z 撤销）",
			Shortcut:     "⌘D",
			Group:        "危险操作",
			Danger:       true,
			NeedsConfirm: true,
		},
	}

	// Empty query returns all items in original order without aliasing caller slice.
	all := FilterActionItems(items, "   ")
	if len(all) != len(items) {
		t.Fatalf("empty FilterActionItems len = %d, want %d", len(all), len(items))
	}
	all[0].ID = "mutated"
	if items[0].ID != "open" {
		t.Fatalf("FilterActionItems returned aliased slice")
	}

	cases := []struct {
		name   string
		query  string
		wantID string
	}{
		{"chinese_label", "删除", "delete_item"},
		{"english_label", "Finder", "reveal"},
		{"pinyin_initials_dk", "dk", "open"},
		{"pinyin_initials_sc", "sc", "delete_item"},
		{"pinyin_initials_fzlj", "fzlj", "copy_path"},
		{"pinyin_full", "fuzhi", "copy_path"},
		{"shortcut_exact", "⌘D", "delete_item"},
		{"shortcut_shift_c", "⌘⇧C", "copy_path"},
		{"group_chinese", "危险", "delete_item"},
		{"subtitle_keyword", "剪贴板", "copy_path"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FilterActionItems(items, tc.query)
			if len(got) == 0 {
				t.Fatalf("FilterActionItems(%q) returned 0 items, want %q", tc.query, tc.wantID)
			}
			if got[0].ID != tc.wantID {
				t.Errorf("FilterActionItems(%q)[0].ID = %q, want %q (all=%v)", tc.query, got[0].ID, tc.wantID, got)
			}
		})
	}

	if none := FilterActionItems(items, "不存在的操作xyz"); len(none) != 0 {
		t.Fatalf("expected 0 matches for unrelated query, got %+v", none)
	}

	// Verify UndoRecord contract alongside ActionItem.
	restored := false
	rec := UndoRecord{
		Label:     "已删除待办「提交周报」",
		CreatedAt: time.Now(),
		Restore: func() error {
			restored = true
			return nil
		},
	}
	if !rec.CanRestore() {
		t.Fatalf("UndoRecord with Restore func should report CanRestore=true")
	}
	if err := rec.Restore(); err != nil || !restored {
		t.Fatalf("UndoRecord.Restore failed: err=%v restored=%v", err, restored)
	}
	if (UndoRecord{}).CanRestore() {
		t.Fatalf("zero UndoRecord should report CanRestore=false")
	}
}
