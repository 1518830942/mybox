package nativeui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/updater"
)

// Island pill kinds.
const (
	IslandKindNone    = "none"
	IslandKindReceipt = "receipt"
	IslandKindMusic   = "music"
	IslandKindIndexer = "indexer"
	IslandKindUpdater = "updater"
	IslandKindError   = "error"
)

// Island pill semantic tones.
const (
	IslandToneNeutral = "neutral"
	IslandToneAccent  = "accent"
	IslandTonePurple  = "purple"
	IslandToneAmber   = "amber"
	IslandToneDanger  = "danger"
)

// Island pill click actions.
const (
	IslandActionNone     = ""
	IslandActionMusic    = "music"
	IslandActionFiles    = "files"
	IslandActionSettings = "settings"
	IslandActionRelaunch = "relaunch"
	IslandActionError    = "error"
)

// Timing constants for status island arbitration, flicker suppression, and navigation guards.
const (
	IslandReceiptDuration = 1800 * time.Millisecond
	IslandIndexDoneWindow = 3 * time.Second
	IslandMusicPauseYield = 10 * time.Second

	SpinDelayThreshold = 200 * time.Millisecond
	SpinMinDuration    = 300 * time.Millisecond

	NavFreezeDuration       = 1800 * time.Millisecond
	DefaultAutoResetSeconds = 60
)

// IslandInput captures all concurrent background signals fed into the bottom-bar Status Island.
type IslandInput struct {
	Music         plugins.MusicState
	MusicPausedAt time.Time
	IndexStats    filesearch.IndexStats
	IndexDoneAt   time.Time
	Update        updater.State
	ReceiptText   string
	ReceiptAt     time.Time
	ErrorText     string
	Now           time.Time
}

// IslandPill describes either the Primary status pill or the detached compact Secondary bubble.
type IslandPill struct {
	Kind        string  // "none" | "receipt" | "music" | "indexer" | "updater" | "error"
	Label       string  // Full text for Primary; empty for compact Secondary bubble (never scrolling text)
	Meta        string  // Short secondary token (e.g., "42%" / "新版" / "♪") or compact Primary badge
	Tone        string  // "neutral" | "accent" | "purple" | "amber" | "danger"
	Progress    float64 // 0..1 when determinate progress is active
	ClickAction string  // Semantic action dispatched on click
}

// IslandView is the arbitrated snapshot rendered by the Status Island (strictly <= 1 Primary + 1 Secondary + "+N").
type IslandView struct {
	Primary    *IslandPill
	Secondary  *IslandPill
	ExtraCount int
}

// IsEmpty reports whether no status island items are currently visible.
func (v IslandView) IsEmpty() bool {
	return v.Primary == nil && v.Secondary == nil && v.ExtraCount == 0
}

type islandCandidate struct {
	priority  int
	primary   IslandPill
	secondary IslandPill
}

const (
	prioReceipt          = 100
	prioError            = 90
	prioMusicPlaying     = 80
	prioMusicPausedFresh = 70
	prioIndexerActive    = 60
	prioUpdaterDownload  = 55
	prioIndexerDone      = 50
	prioUpdaterInstalled = 45
	prioUpdaterAvailable = 35
	prioMusicPausedStale = 20
)

// ArbitrateIsland applies Apple Dynamic Island-style strict priority arbitration across concurrent
// background tasks, guaranteeing at most 1 Primary pill, 1 compact detached Secondary bubble, and
// a static ExtraCount ("+N") overflow count.
func ArbitrateIsland(in IslandInput) IslandView {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	candidates := make([]islandCandidate, 0, 5)

	// 1. Short transient inline receipt (1.8s, highest transient priority).
	if text := strings.TrimSpace(in.ReceiptText); text != "" && !in.ReceiptAt.IsZero() {
		if elapsed := now.Sub(in.ReceiptAt); elapsed >= 0 && elapsed < IslandReceiptDuration {
			candidates = append(candidates, islandCandidate{
				priority: prioReceipt,
				primary: IslandPill{
					Kind:        IslandKindReceipt,
					Label:       text,
					Tone:        IslandTonePurple,
					ClickAction: IslandActionNone,
				},
				secondary: IslandPill{
					Kind:        IslandKindReceipt,
					Meta:        "✓",
					Tone:        IslandTonePurple,
					ClickAction: IslandActionNone,
				},
			})
		}
	}

	// 2. Calm non-blocking error indicator.
	if errText := strings.TrimSpace(in.ErrorText); errText != "" {
		candidates = append(candidates, islandCandidate{
			priority: prioError,
			primary: IslandPill{
				Kind:        IslandKindError,
				Label:       errText,
				Tone:        IslandToneDanger,
				ClickAction: IslandActionError,
			},
			secondary: IslandPill{
				Kind:        IslandKindError,
				Meta:        "!",
				Tone:        IslandToneDanger,
				ClickAction: IslandActionError,
			},
		})
	}

	// 3. Music player (Playing -> P1; Paused <= 10s -> stays active; Paused > 10s -> yields below active tasks).
	if hasActiveMusic(in.Music) {
		track := in.Music.Queue[in.Music.Index]
		title := strings.TrimSpace(track.Title)
		if title == "" {
			if in.Music.Playing {
				title = "正在播放"
			} else {
				title = "已暂停"
			}
		}

		prio := prioMusicPlaying
		meta := "播放中"
		tone := IslandToneAccent
		if !in.Music.Playing {
			meta = "已暂停"
			tone = IslandToneNeutral
			if !in.MusicPausedAt.IsZero() && now.Sub(in.MusicPausedAt) > IslandMusicPauseYield {
				prio = prioMusicPausedStale
			} else {
				prio = prioMusicPausedFresh
			}
		}

		candidates = append(candidates, islandCandidate{
			priority: prio,
			primary: IslandPill{
				Kind:        IslandKindMusic,
				Label:       title,
				Meta:        meta,
				Tone:        tone,
				ClickAction: IslandActionMusic,
			},
			secondary: IslandPill{
				Kind:        IslandKindMusic,
				Meta:        "♪",
				Tone:        tone,
				ClickAction: IslandActionMusic,
			},
		})
	}

	// 4. File indexer (active scan or 3s completion receipt).
	if in.IndexStats.Indexing {
		label := "正在索引文件…"
		meta := "索引中"
		if in.IndexStats.TotalEntries > 0 {
			label = fmt.Sprintf("正在索引 · %d 项", in.IndexStats.TotalEntries)
			meta = fmt.Sprintf("%d", in.IndexStats.TotalEntries)
		}
		candidates = append(candidates, islandCandidate{
			priority: prioIndexerActive,
			primary: IslandPill{
				Kind:        IslandKindIndexer,
				Label:       label,
				Meta:        meta,
				Tone:        IslandToneNeutral,
				ClickAction: IslandActionFiles,
			},
			secondary: IslandPill{
				Kind:        IslandKindIndexer,
				Meta:        "索引",
				Tone:        IslandToneNeutral,
				ClickAction: IslandActionFiles,
			},
		})
	} else if !in.IndexDoneAt.IsZero() {
		if elapsed := now.Sub(in.IndexDoneAt); elapsed >= 0 && elapsed < IslandIndexDoneWindow {
			count := in.IndexStats.TotalFiles
			if count <= 0 && in.IndexStats.TotalEntries > 0 {
				count = in.IndexStats.TotalEntries
			}
			candidates = append(candidates, islandCandidate{
				priority: prioIndexerDone,
				primary: IslandPill{
					Kind:        IslandKindIndexer,
					Label:       fmt.Sprintf("✓ 已索引 %d 文件", count),
					Tone:        IslandTonePurple,
					ClickAction: IslandActionFiles,
				},
				secondary: IslandPill{
					Kind:        IslandKindIndexer,
					Meta:        "✓",
					Tone:        IslandTonePurple,
					ClickAction: IslandActionFiles,
				},
			})
		}
	}

	// 5. Delta auto-updater (StatusChecking / Idle / UpToDate / Error remain invisible).
	switch in.Update.Status {
	case updater.StatusDownloading:
		p := resolveUpdateProgress(in.Update)
		pct := fmt.Sprintf("%.0f%%", p*100)
		ver := formatUpdateVersion(in.Update.LatestVersion)
		label := "正在下载更新"
		if ver != "" {
			label = fmt.Sprintf("正在下载 %s", ver)
		}
		candidates = append(candidates, islandCandidate{
			priority: prioUpdaterDownload,
			primary: IslandPill{
				Kind:        IslandKindUpdater,
				Label:       label,
				Meta:        pct,
				Tone:        IslandToneAccent,
				Progress:    p,
				ClickAction: IslandActionSettings,
			},
			secondary: IslandPill{
				Kind:        IslandKindUpdater,
				Meta:        pct,
				Tone:        IslandToneAccent,
				Progress:    p,
				ClickAction: IslandActionSettings,
			},
		})
	case updater.StatusInstalled:
		ver := formatUpdateVersion(in.Update.LatestVersion)
		label := "更新就绪 · 重启生效"
		if ver != "" {
			label = fmt.Sprintf("%s 更新就绪 · 重启生效", ver)
		}
		candidates = append(candidates, islandCandidate{
			priority: prioUpdaterInstalled,
			primary: IslandPill{
				Kind:        IslandKindUpdater,
				Label:       label,
				Tone:        IslandToneAccent,
				ClickAction: IslandActionRelaunch,
			},
			secondary: IslandPill{
				Kind:        IslandKindUpdater,
				Meta:        "重启",
				Tone:        IslandToneAccent,
				ClickAction: IslandActionRelaunch,
			},
		})
	case updater.StatusAvailable:
		ver := formatUpdateVersion(in.Update.LatestVersion)
		label := "发现新版本"
		if ver != "" {
			label = fmt.Sprintf("新版 %s", ver)
		}
		candidates = append(candidates, islandCandidate{
			priority: prioUpdaterAvailable,
			primary: IslandPill{
				Kind:        IslandKindUpdater,
				Label:       label,
				Tone:        IslandToneAccent,
				ClickAction: IslandActionSettings,
			},
			secondary: IslandPill{
				Kind:        IslandKindUpdater,
				Meta:        "新版",
				Tone:        IslandToneAccent,
				ClickAction: IslandActionSettings,
			},
		})
	case updater.StatusChecking, updater.StatusIdle, updater.StatusUpToDate, updater.StatusError, "":
		// Silent probe or inactive update states never distract the bottom bar.
	}

	if len(candidates) == 0 {
		return IslandView{}
	}

	slices.SortStableFunc(candidates, func(a, b islandCandidate) int {
		if a.priority > b.priority {
			return -1
		}
		if a.priority < b.priority {
			return 1
		}
		return 0
	})

	primary := candidates[0].primary
	view := IslandView{
		Primary: &primary,
	}
	if len(candidates) >= 2 {
		secondary := candidates[1].secondary
		view.Secondary = &secondary
	}
	if len(candidates) > 2 {
		view.ExtraCount = len(candidates) - 2
	}
	return view
}

func hasActiveMusic(m plugins.MusicState) bool {
	return len(m.Queue) > 0 && m.Index >= 0 && m.Index < len(m.Queue)
}

func formatUpdateVersion(v string) string {
	cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if cleaned == "" {
		return ""
	}
	return "v" + cleaned
}

func resolveUpdateProgress(st updater.State) float64 {
	p := st.Progress
	if p <= 0 && st.Total > 0 && st.Downloaded > 0 {
		p = float64(st.Downloaded) / float64(st.Total)
	}
	if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// SpinDelayGuard suppresses spinner flicker for fast (< 200ms) operations while guaranteeing
// that once a spinner appears, it remains visible for at least 300ms to prevent jarring flashes.
type SpinDelayGuard struct {
	Threshold   time.Duration // defaults to SpinDelayThreshold (200ms) when <= 0
	MinDuration time.Duration // defaults to SpinMinDuration (300ms) when <= 0

	active         bool
	startedAt      time.Time
	alreadyVisible bool
	visibleSince   time.Time
	hideAt         time.Time
}

func (g *SpinDelayGuard) threshold() time.Duration {
	if g.Threshold > 0 {
		return g.Threshold
	}
	return SpinDelayThreshold
}

func (g *SpinDelayGuard) minDuration() time.Duration {
	if g.MinDuration > 0 {
		return g.MinDuration
	}
	return SpinMinDuration
}

// Start marks an async operation as in-flight at timestamp now.
// Repeated Start calls while already active preserve the initial wait start so spinners are never starved.
func (g *SpinDelayGuard) Start(now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	if g.active {
		return
	}
	g.active = true
	g.startedAt = now
	if !g.hideAt.IsZero() && now.Before(g.hideAt) {
		// Previous spinner is still inside its minimum visible hold window: keep it continuously visible.
		g.alreadyVisible = true
	} else {
		g.alreadyVisible = false
		g.visibleSince = time.Time{}
		g.hideAt = time.Time{}
	}
}

// Finish marks the active operation complete at timestamp now.
// If the operation completed before SpinDelayThreshold, the spinner never appears.
// If the spinner was already visible, it is held until at least SpinMinDuration after appearing.
func (g *SpinDelayGuard) Finish(now time.Time) {
	if !g.active {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	g.active = false

	if g.alreadyVisible {
		g.alreadyVisible = false
		if !g.visibleSince.IsZero() {
			minEnd := g.visibleSince.Add(g.minDuration())
			if minEnd.After(g.hideAt) {
				g.hideAt = minEnd
			}
		}
		return
	}

	shownAt := g.startedAt.Add(g.threshold())
	if !now.Before(shownAt) {
		g.visibleSince = shownAt
		g.hideAt = shownAt.Add(g.minDuration())
	}
}

// ShouldShow reports whether the loading indicator should be visible at timestamp now.
func (g *SpinDelayGuard) ShouldShow(now time.Time) bool {
	if now.IsZero() {
		now = time.Now()
	}
	if g.active {
		if g.alreadyVisible {
			return true
		}
		if !g.hideAt.IsZero() && now.Before(g.hideAt) {
			return true
		}
		return now.Sub(g.startedAt) >= g.threshold()
	}
	return !g.hideAt.IsZero() && now.Before(g.hideAt)
}

// IsActive reports whether an operation is currently in flight.
func (g *SpinDelayGuard) IsActive() bool {
	return g.active
}

// Reset clears all active and hold state immediately.
func (g *SpinDelayGuard) Reset() {
	g.active = false
	g.startedAt = time.Time{}
	g.alreadyVisible = false
	g.visibleSince = time.Time{}
	g.hideAt = time.Time{}
}

// NavFreezeGuard freezes background list reordering for 1800ms after keyboard arrow navigation
// so 100k-file index updates never shift the highlighted row right before the user presses Enter.
type NavFreezeGuard struct {
	FreezeDuration time.Duration // defaults to NavFreezeDuration (1800ms) when <= 0

	lastNavAt    time.Time
	pendingCount int
}

func (g *NavFreezeGuard) freezeWindow() time.Duration {
	if g.FreezeDuration > 0 {
		return g.FreezeDuration
	}
	return NavFreezeDuration
}

// MarkKeyboardNav records an arrow-key navigation event at timestamp now, starting or extending the freeze window.
func (g *NavFreezeGuard) MarkKeyboardNav(now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	g.lastNavAt = now
}

// IsFrozen reports whether list re-sorting should remain paused at timestamp now.
func (g *NavFreezeGuard) IsFrozen(now time.Time) bool {
	if g.lastNavAt.IsZero() {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	elapsed := now.Sub(g.lastNavAt)
	return elapsed >= 0 && elapsed < g.freezeWindow()
}

// RecordDeferredUpdate accumulates the number of new/updated rows deferred while the list is frozen.
func (g *NavFreezeGuard) RecordDeferredUpdate(delta int) {
	if delta <= 0 {
		return
	}
	g.pendingCount += delta
}

// PendingCount returns the current number of deferred updates waiting to be flushed.
func (g *NavFreezeGuard) PendingCount() int {
	return g.pendingCount
}

// PendingBanner returns the calm refresh hint banner when deferred updates exist, or "" otherwise.
func (g *NavFreezeGuard) PendingBanner() string {
	if g.pendingCount <= 0 {
		return ""
	}
	return fmt.Sprintf("有 %d 条新匹配 · 点击或按 ⌘R 刷新", g.pendingCount)
}

// Flush returns the accumulated deferred update count and resets it to zero.
func (g *NavFreezeGuard) Flush() int {
	n := g.pendingCount
	g.pendingCount = 0
	return n
}

// Reset clears both the freeze window and any deferred update count.
func (g *NavFreezeGuard) Reset() {
	g.lastNavAt = time.Time{}
	g.pendingCount = 0
}

// ShouldResetOnShow evaluates Raycast-style "Pop to Root" reset behavior when the window is re-shown.
// Returns false when resetAfterSeconds <= 0 or hiddenAt is zero; otherwise returns true when
// now.Sub(hiddenAt) >= resetAfterSeconds seconds.
func ShouldResetOnShow(hiddenAt, now time.Time, resetAfterSeconds int) bool {
	if resetAfterSeconds <= 0 || hiddenAt.IsZero() {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	return now.Sub(hiddenAt) >= time.Duration(resetAfterSeconds)*time.Second
}

// AutoResetTracker tracks the last hide/blur timestamp for Raycast-style "Pop to Root" resets.
type AutoResetTracker struct {
	hiddenAt time.Time
}

// MarkHidden records when the launcher window was hidden or lost focus.
func (t *AutoResetTracker) MarkHidden(now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	t.hiddenAt = now
}

// HiddenAt returns the stored hide timestamp (zero if currently visible or cleared).
func (t *AutoResetTracker) HiddenAt() time.Time {
	return t.hiddenAt
}

// Clear resets the stored hide timestamp.
func (t *AutoResetTracker) Clear() {
	t.hiddenAt = time.Time{}
}

// ShouldResetOnShow evaluates whether elapsed blur time meets or exceeds resetAfterSeconds.
func (AutoResetTracker) ShouldResetOnShow(hiddenAt, now time.Time, resetAfterSeconds int) bool {
	return ShouldResetOnShow(hiddenAt, now, resetAfterSeconds)
}

// CheckOnShow evaluates whether the tracker's recorded hide timestamp warrants popping to root,
// and clears the stored hide timestamp as the window is now being shown.
func (t *AutoResetTracker) CheckOnShow(now time.Time, resetAfterSeconds int) bool {
	shouldReset := ShouldResetOnShow(t.hiddenAt, now, resetAfterSeconds)
	t.hiddenAt = time.Time{}
	return shouldReset
}
