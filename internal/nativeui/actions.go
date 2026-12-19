package nativeui

import (
	"slices"
	"strings"
	"time"

	"github.com/local/mybox/internal/pinyin"
)

const (
	// ConfirmArmLock prevents accidental double-click / key-bounce execution immediately after arming.
	ConfirmArmLock = 300 * time.Millisecond
	// ConfirmAutoDisarm automatically cancels an armed dangerous confirmation after 3.5 seconds.
	ConfirmAutoDisarm = 3500 * time.Millisecond
)

// ActionItem describes one executable row inside the Tab / ⌘K Action Panel.
type ActionItem struct {
	ID           string
	Label        string
	Subtitle     string
	Shortcut     string
	Group        string
	Primary      bool
	Danger       bool
	NeedsConfirm bool
	Run          func()
}

// ConfirmGuard implements Tier-2 inline two-step confirmation with a 300ms arming lock
// and 3.5s auto-disarm window. Zero value is ready to use.
type ConfirmGuard struct {
	armedID string
	armedAt time.Time
}

// Arm enters the armed state for actionID at timestamp now.
// Passing an empty actionID resets the guard.
func (g *ConfirmGuard) Arm(actionID string, now time.Time) {
	if strings.TrimSpace(actionID) == "" {
		g.Reset()
		return
	}
	g.armedID = actionID
	g.armedAt = now
}

// IsArmed reports whether actionID is currently armed and has not expired past ConfirmAutoDisarm.
func (g *ConfirmGuard) IsArmed(actionID string, now time.Time) bool {
	if actionID == "" || g.armedID == "" || g.armedID != actionID {
		return false
	}
	elapsed := now.Sub(g.armedAt)
	return elapsed >= 0 && elapsed <= ConfirmAutoDisarm
}

// CanExecute reports true ONLY when actionID is armed AND elapsed time is within
// [ConfirmArmLock, ConfirmAutoDisarm].
func (g *ConfirmGuard) CanExecute(actionID string, now time.Time) bool {
	if actionID == "" || g.armedID == "" || g.armedID != actionID {
		return false
	}
	elapsed := now.Sub(g.armedAt)
	return elapsed >= ConfirmArmLock && elapsed <= ConfirmAutoDisarm
}

// Reset immediately disarms any pending confirmation.
func (g *ConfirmGuard) Reset() {
	g.armedID = ""
	g.armedAt = time.Time{}
}

// ArmedID returns the currently active armed action ID at timestamp now, or "" if none/expired.
func (g *ConfirmGuard) ArmedID(now time.Time) string {
	if g.armedID == "" {
		return ""
	}
	elapsed := now.Sub(g.armedAt)
	if elapsed < 0 || elapsed > ConfirmAutoDisarm {
		return ""
	}
	return g.armedID
}

// FilterActionItems filters Action Panel entries by Chinese label, English text,
// keyboard shortcut, full pinyin, and pinyin initials.
func FilterActionItems(items []ActionItem, query string) []ActionItem {
	qLower, qCompact := pinyin.NormalizeQuery(query)
	if qLower == "" || qCompact == "" {
		out := make([]ActionItem, len(items))
		copy(out, items)
		return out
	}

	type scored struct {
		item  ActionItem
		score int
		order int
	}
	matched := make([]scored, 0, len(items))

	for i, it := range items {
		best := 0

		if it.Label != "" {
			idx := pinyin.Build(it.Label)
			if sc := pinyin.MatchScoreNormalized(&idx, qLower, qCompact); sc > best {
				best = sc
			}
		}

		if it.ID != "" {
			idx := pinyin.Build(it.ID)
			if raw := matchStrictPinyin(&idx, qLower, qCompact); raw > 0 {
				if sc := raw * 9 / 10; sc > best {
					best = sc
				}
			}
		}

		if it.Shortcut != "" {
			if sc := scoreActionShortcut(it.Shortcut, qLower, qCompact); sc > best {
				best = sc
			}
		}

		if it.Subtitle != "" {
			idx := pinyin.Build(it.Subtitle)
			if raw := matchStrictPinyin(&idx, qLower, qCompact); raw > 0 {
				if sc := raw * 8 / 10; sc > best {
					best = sc
				}
			}
		}

		if it.Group != "" {
			idx := pinyin.Build(it.Group)
			if raw := matchStrictPinyin(&idx, qLower, qCompact); raw > 0 {
				if sc := raw * 7 / 10; sc > best {
					best = sc
				}
			}
		}

		if best > 0 {
			matched = append(matched, scored{
				item:  it,
				score: best,
				order: i,
			})
		}
	}

	slices.SortStableFunc(matched, func(a, b scored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return a.order - b.order
	})

	out := make([]ActionItem, len(matched))
	for i, m := range matched {
		out[i] = m.item
	}
	return out
}

func scoreActionShortcut(shortcut, qLower, qCompact string) int {
	scLower := strings.ToLower(strings.TrimSpace(shortcut))
	if scLower == "" {
		return 0
	}
	if scLower == qLower || scLower == qCompact {
		return 900
	}
	idx := pinyin.Build(shortcut)
	if raw := matchStrictPinyin(&idx, qLower, qCompact); raw > 0 {
		return raw * 85 / 100
	}
	return 0
}

// UndoRecord captures a Tier-1 undoable mutation (e.g. deleted todo or favorite)
// that can be restored via ⌘Z or a Toast "撤销" button.
type UndoRecord struct {
	Label     string
	CreatedAt time.Time
	Restore   func() error
}

// CanRestore reports whether the undo record has a runnable restore callback.
func (u UndoRecord) CanRestore() bool {
	return u.Restore != nil
}
