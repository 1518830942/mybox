package nativeui

import (
	"math"
	"testing"
	"time"

	"github.com/local/mybox/internal/service/filesearch"
	"github.com/local/mybox/internal/service/plugins"
	"github.com/local/mybox/internal/service/updater"
)

func samplePlayingMusic(title string) plugins.MusicState {
	return plugins.MusicState{
		Queue: []plugins.MusicTrack{
			{BVID: "BV1test", Title: title, Author: "周杰伦", Duration: "04:29"},
		},
		Index:   0,
		Playing: true,
	}
}

func samplePausedMusic(title string) plugins.MusicState {
	st := samplePlayingMusic(title)
	st.Playing = false
	return st
}

func assertIslandInvariants(t *testing.T, view IslandView) {
	t.Helper()
	if view.Secondary != nil && view.Primary == nil {
		t.Fatalf("invariant violated: Secondary=%+v without Primary", view.Secondary)
	}
	if view.ExtraCount < 0 {
		t.Fatalf("invariant violated: negative ExtraCount=%d", view.ExtraCount)
	}
	if view.ExtraCount > 0 && (view.Primary == nil || view.Secondary == nil) {
		t.Fatalf("invariant violated: ExtraCount=%d requires both Primary and Secondary", view.ExtraCount)
	}
	if view.Secondary != nil {
		if view.Secondary.Label != "" {
			t.Fatalf("invariant violated: Secondary bubble must never carry scrolling Label, got %q", view.Secondary.Label)
		}
		if view.Secondary.Meta == "" {
			t.Fatalf("invariant violated: Secondary bubble should carry a compact Meta token")
		}
		if len([]rune(view.Secondary.Meta)) > 4 {
			t.Fatalf("invariant violated: Secondary Meta %q is too wide for a compact bubble", view.Secondary.Meta)
		}
	}
}

func TestArbitrateIsland_EmptyAndSilentStates(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		in   IslandInput
	}{
		{
			name: "zero input",
			in:   IslandInput{Now: base},
		},
		{
			name: "updater checking is silent",
			in: IslandInput{
				Update: updater.State{Status: updater.StatusChecking, CurrentVersion: "3.0.0"},
				Now:    base,
			},
		},
		{
			name: "updater idle/up-to-date/error are silent",
			in: IslandInput{
				Update: updater.State{Status: updater.StatusUpToDate, CurrentVersion: "3.0.0"},
				Now:    base,
			},
		},
		{
			name: "updater error alone is silent",
			in: IslandInput{
				Update: updater.State{Status: updater.StatusError, Message: "timeout"},
				Now:    base,
			},
		},
		{
			name: "music empty queue",
			in: IslandInput{
				Music: plugins.MusicState{Playing: true, Index: 0},
				Now:   base,
			},
		},
		{
			name: "music negative index",
			in: IslandInput{
				Music: plugins.MusicState{
					Queue:   []plugins.MusicTrack{{Title: "晴天"}},
					Index:   -1,
					Playing: true,
				},
				Now: base,
			},
		},
		{
			name: "music out-of-range index",
			in: IslandInput{
				Music: plugins.MusicState{
					Queue:   []plugins.MusicTrack{{Title: "晴天"}},
					Index:   3,
					Playing: true,
				},
				Now: base,
			},
		},
		{
			name: "whitespace receipt and error",
			in: IslandInput{
				ReceiptText: "   ",
				ReceiptAt:   base,
				ErrorText:   "\t\n ",
				Now:         base.Add(100 * time.Millisecond),
			},
		},
		{
			name: "receipt missing timestamp",
			in: IslandInput{
				ReceiptText: "✓ 已归档 v2.2",
				Now:         base,
			},
		},
		{
			name: "receipt expired at exact 1800ms boundary",
			in: IslandInput{
				ReceiptText: "✓ 已归档 v2.2",
				ReceiptAt:   base,
				Now:         base.Add(IslandReceiptDuration),
			},
		},
		{
			name: "index done expired at exact 3s boundary",
			in: IslandInput{
				IndexStats:  filesearch.IndexStats{TotalFiles: 12000},
				IndexDoneAt: base,
				Now:         base.Add(IslandIndexDoneWindow),
			},
		},
		{
			name: "future receipt and index done timestamps ignored",
			in: IslandInput{
				ReceiptText: "✓ 已归档 v2.2",
				ReceiptAt:   base.Add(time.Second),
				IndexStats:  filesearch.IndexStats{TotalFiles: 100},
				IndexDoneAt: base.Add(time.Second),
				Now:         base,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := ArbitrateIsland(tc.in)
			assertIslandInvariants(t, view)
			if !view.IsEmpty() {
				t.Fatalf("expected empty IslandView, got Primary=%+v Secondary=%+v ExtraCount=%d",
					view.Primary, view.Secondary, view.ExtraCount)
			}
		})
	}
}

func TestArbitrateIsland_SingleCandidates(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("recent receipt purple check within 1800ms", func(t *testing.T) {
		view := ArbitrateIsland(IslandInput{
			ReceiptText: "✓ 已归档 v2.2",
			ReceiptAt:   base,
			Now:         base.Add(1799 * time.Millisecond),
		})
		assertIslandInvariants(t, view)
		if view.Primary == nil || view.Secondary != nil || view.ExtraCount != 0 {
			t.Fatalf("unexpected layout: %+v", view)
		}
		if view.Primary.Kind != IslandKindReceipt || view.Primary.Tone != IslandTonePurple || view.Primary.Label != "✓ 已归档 v2.2" {
			t.Fatalf("unexpected receipt pill: %+v", view.Primary)
		}
	})

	t.Run("calm non-blocking error", func(t *testing.T) {
		view := ArbitrateIsland(IslandInput{
			ErrorText: "无法访问目录：权限不足",
			Now:       base,
		})
		assertIslandInvariants(t, view)
		if view.Primary == nil || view.Primary.Kind != IslandKindError || view.Primary.Tone != IslandToneDanger || view.Primary.ClickAction != IslandActionError {
			t.Fatalf("unexpected error pill: %+v", view.Primary)
		}
		if view.Primary.Label != "无法访问目录：权限不足" {
			t.Fatalf("unexpected error label: %q", view.Primary.Label)
		}
	})

	t.Run("playing music and fallback titles", func(t *testing.T) {
		view := ArbitrateIsland(IslandInput{
			Music: samplePlayingMusic("晴天"),
			Now:   base,
		})
		assertIslandInvariants(t, view)
		if view.Primary == nil || view.Primary.Kind != IslandKindMusic || view.Primary.Label != "晴天" || view.Primary.Meta != "播放中" || view.Primary.Tone != IslandToneAccent || view.Primary.ClickAction != IslandActionMusic {
			t.Fatalf("unexpected music pill: %+v", view.Primary)
		}

		emptyPlaying := ArbitrateIsland(IslandInput{
			Music: samplePlayingMusic(""),
			Now:   base,
		})
		if emptyPlaying.Primary == nil || emptyPlaying.Primary.Label != "正在播放" {
			t.Fatalf("expected fallback playing label, got %+v", emptyPlaying.Primary)
		}

		emptyPaused := ArbitrateIsland(IslandInput{
			Music: samplePausedMusic("  "),
			Now:   base,
		})
		if emptyPaused.Primary == nil || emptyPaused.Primary.Label != "已暂停" || emptyPaused.Primary.Tone != IslandToneNeutral {
			t.Fatalf("expected fallback paused label, got %+v", emptyPaused.Primary)
		}
	})

	t.Run("file indexer active and 3s completion receipt", func(t *testing.T) {
		scanning := ArbitrateIsland(IslandInput{
			IndexStats: filesearch.IndexStats{Indexing: true},
			Now:        base,
		})
		assertIslandInvariants(t, scanning)
		if scanning.Primary == nil || scanning.Primary.Kind != IslandKindIndexer || scanning.Primary.Tone != IslandToneNeutral || scanning.Primary.ClickAction != IslandActionFiles || scanning.Primary.Label != "正在索引文件…" {
			t.Fatalf("unexpected scanning pill: %+v", scanning.Primary)
		}

		scanningWithCount := ArbitrateIsland(IslandInput{
			IndexStats:  filesearch.IndexStats{Indexing: true, TotalEntries: 42000},
			IndexDoneAt: base, // Indexing=true must override recent IndexDoneAt
			Now:         base.Add(500 * time.Millisecond),
		})
		assertIslandInvariants(t, scanningWithCount)
		if scanningWithCount.Primary == nil || scanningWithCount.Secondary != nil {
			t.Fatalf("indexing should not duplicate with IndexDoneAt: %+v", scanningWithCount)
		}
		if scanningWithCount.Primary.Label != "正在索引 · 42000 项" || scanningWithCount.Primary.Meta != "42000" {
			t.Fatalf("unexpected counted scanning pill: %+v", scanningWithCount.Primary)
		}

		done := ArbitrateIsland(IslandInput{
			IndexStats:  filesearch.IndexStats{TotalFiles: 102400, TotalEntries: 110000},
			IndexDoneAt: base,
			Now:         base.Add(2999 * time.Millisecond),
		})
		assertIslandInvariants(t, done)
		if done.Primary == nil || done.Primary.Kind != IslandKindIndexer || done.Primary.Tone != IslandTonePurple || done.Primary.Label != "✓ 已索引 102400 文件" || done.Primary.ClickAction != IslandActionFiles {
			t.Fatalf("unexpected done receipt pill: %+v", done.Primary)
		}

		doneFallback := ArbitrateIsland(IslandInput{
			IndexStats:  filesearch.IndexStats{TotalEntries: 880},
			IndexDoneAt: base,
			Now:         base.Add(time.Second),
		})
		if doneFallback.Primary == nil || doneFallback.Primary.Label != "✓ 已索引 880 文件" {
			t.Fatalf("expected fallback to TotalEntries, got %+v", doneFallback.Primary)
		}
	})

	t.Run("delta updater downloading, installed, available", func(t *testing.T) {
		dl := ArbitrateIsland(IslandInput{
			Update: updater.State{
				Status:        updater.StatusDownloading,
				LatestVersion: "3.0.0",
				Progress:      0.424,
			},
			Now: base,
		})
		assertIslandInvariants(t, dl)
		if dl.Primary == nil || dl.Primary.Kind != IslandKindUpdater || dl.Primary.Label != "正在下载 v3.0.0" || dl.Primary.Meta != "42%" || dl.Primary.Tone != IslandToneAccent || dl.Primary.ClickAction != IslandActionSettings || dl.Primary.Progress != 0.424 {
			t.Fatalf("unexpected downloading pill: %+v", dl.Primary)
		}

		// Progress fallback from Downloaded/Total and clamping
		dlFallback := ArbitrateIsland(IslandInput{
			Update: updater.State{
				Status:     updater.StatusDownloading,
				Downloaded: 750,
				Total:      1000,
			},
			Now: base,
		})
		if dlFallback.Primary == nil || dlFallback.Primary.Meta != "75%" || dlFallback.Primary.Progress != 0.75 {
			t.Fatalf("unexpected downloaded/total fallback: %+v", dlFallback.Primary)
		}

		for _, badProg := range []struct {
			in   float64
			want float64
		}{
			{-0.5, 0},
			{1.8, 1},
			{math.NaN(), 0},
			{math.Inf(1), 0},
		} {
			clamped := ArbitrateIsland(IslandInput{
				Update: updater.State{Status: updater.StatusDownloading, Progress: badProg.in},
				Now:    base,
			})
			if clamped.Primary == nil || clamped.Primary.Progress != badProg.want {
				t.Fatalf("progress %v expected clamped %v, got %+v", badProg.in, badProg.want, clamped.Primary)
			}
		}

		installed := ArbitrateIsland(IslandInput{
			Update: updater.State{Status: updater.StatusInstalled, LatestVersion: "v3.0.0"},
			Now:    base,
		})
		assertIslandInvariants(t, installed)
		if installed.Primary == nil || installed.Primary.Kind != IslandKindUpdater || installed.Primary.Label != "v3.0.0 更新就绪 · 重启生效" || installed.Primary.Tone != IslandToneAccent || installed.Primary.ClickAction != IslandActionRelaunch {
			t.Fatalf("unexpected installed pill: %+v", installed.Primary)
		}

		available := ArbitrateIsland(IslandInput{
			Update: updater.State{Status: updater.StatusAvailable, LatestVersion: "3.1.0"},
			Now:    base,
		})
		assertIslandInvariants(t, available)
		if available.Primary == nil || available.Primary.Kind != IslandKindUpdater || available.Primary.Label != "新版 v3.1.0" || available.Primary.Tone != IslandToneAccent || available.Primary.ClickAction != IslandActionSettings {
			t.Fatalf("unexpected available pill: %+v", available.Primary)
		}
	})
}

func TestArbitrateIsland_PriorityMatrix(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name              string
		in                IslandInput
		wantPrimaryKind   string
		wantSecondaryKind string
		wantSecondaryMeta string
		wantSecondaryAct  string
	}{
		{
			name: "receipt overrides error and demotes error to compact bubble",
			in: IslandInput{
				ReceiptText: "✓ 已归档 v2.2",
				ReceiptAt:   base,
				ErrorText:   "同步失败",
				Now:         base.Add(300 * time.Millisecond),
			},
			wantPrimaryKind:   IslandKindReceipt,
			wantSecondaryKind: IslandKindError,
			wantSecondaryMeta: "!",
			wantSecondaryAct:  IslandActionError,
		},
		{
			name: "receipt overrides playing music without destroying music",
			in: IslandInput{
				ReceiptText: "✓ 已复制路径",
				ReceiptAt:   base,
				Music:       samplePlayingMusic("夜曲"),
				Now:         base.Add(800 * time.Millisecond),
			},
			wantPrimaryKind:   IslandKindReceipt,
			wantSecondaryKind: IslandKindMusic,
			wantSecondaryMeta: "♪",
			wantSecondaryAct:  IslandActionMusic,
		},
		{
			name: "error overrides playing music calmly",
			in: IslandInput{
				ErrorText: "网络不可用",
				Music:     samplePlayingMusic("七里香"),
				Now:       base,
			},
			wantPrimaryKind:   IslandKindError,
			wantSecondaryKind: IslandKindMusic,
			wantSecondaryMeta: "♪",
			wantSecondaryAct:  IslandActionMusic,
		},
		{
			name: "playing music stays primary over active indexer",
			in: IslandInput{
				Music:      samplePlayingMusic("稻香"),
				IndexStats: filesearch.IndexStats{Indexing: true, TotalEntries: 15000},
				Now:        base,
			},
			wantPrimaryKind:   IslandKindMusic,
			wantSecondaryKind: IslandKindIndexer,
			wantSecondaryMeta: "索引",
			wantSecondaryAct:  IslandActionFiles,
		},
		{
			name: "playing music stays primary over index done receipt",
			in: IslandInput{
				Music:       samplePlayingMusic("稻香"),
				IndexStats:  filesearch.IndexStats{TotalFiles: 50000},
				IndexDoneAt: base,
				Now:         base.Add(time.Second),
			},
			wantPrimaryKind:   IslandKindMusic,
			wantSecondaryKind: IslandKindIndexer,
			wantSecondaryMeta: "✓",
			wantSecondaryAct:  IslandActionFiles,
		},
		{
			name: "playing music stays primary over updater downloading",
			in: IslandInput{
				Music:  samplePlayingMusic("花海"),
				Update: updater.State{Status: updater.StatusDownloading, LatestVersion: "3.0.0", Progress: 0.42},
				Now:    base,
			},
			wantPrimaryKind:   IslandKindMusic,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "42%",
			wantSecondaryAct:  IslandActionSettings,
		},
		{
			name: "playing music stays primary over updater installed",
			in: IslandInput{
				Music:  samplePlayingMusic("花海"),
				Update: updater.State{Status: updater.StatusInstalled, LatestVersion: "3.0.0"},
				Now:    base,
			},
			wantPrimaryKind:   IslandKindMusic,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "重启",
			wantSecondaryAct:  IslandActionRelaunch,
		},
		{
			name: "playing music stays primary over updater available",
			in: IslandInput{
				Music:  samplePlayingMusic("花海"),
				Update: updater.State{Status: updater.StatusAvailable, LatestVersion: "3.0.0"},
				Now:    base,
			},
			wantPrimaryKind:   IslandKindMusic,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "新版",
			wantSecondaryAct:  IslandActionSettings,
		},
		{
			name: "active indexer takes primary over updater downloading",
			in: IslandInput{
				IndexStats: filesearch.IndexStats{Indexing: true},
				Update:     updater.State{Status: updater.StatusDownloading, LatestVersion: "3.0.0", Progress: 0.68},
				Now:        base,
			},
			wantPrimaryKind:   IslandKindIndexer,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "68%",
			wantSecondaryAct:  IslandActionSettings,
		},
		{
			name: "updater downloading takes primary over recent index done",
			in: IslandInput{
				IndexStats:  filesearch.IndexStats{TotalFiles: 9000},
				IndexDoneAt: base,
				Update:      updater.State{Status: updater.StatusDownloading, LatestVersion: "3.0.0", Progress: 0.50},
				Now:         base.Add(time.Second),
			},
			wantPrimaryKind:   IslandKindUpdater,
			wantSecondaryKind: IslandKindIndexer,
			wantSecondaryMeta: "✓",
			wantSecondaryAct:  IslandActionFiles,
		},
		{
			name: "recent index done receipt briefly takes primary over updater installed",
			in: IslandInput{
				IndexStats:  filesearch.IndexStats{TotalFiles: 9000},
				IndexDoneAt: base,
				Update:      updater.State{Status: updater.StatusInstalled, LatestVersion: "3.0.0"},
				Now:         base.Add(time.Second),
			},
			wantPrimaryKind:   IslandKindIndexer,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "重启",
			wantSecondaryAct:  IslandActionRelaunch,
		},
		{
			name: "recent index done receipt briefly takes primary over updater available",
			in: IslandInput{
				IndexStats:  filesearch.IndexStats{TotalFiles: 9000},
				IndexDoneAt: base,
				Update:      updater.State{Status: updater.StatusAvailable, LatestVersion: "3.0.0"},
				Now:         base.Add(time.Second),
			},
			wantPrimaryKind:   IslandKindIndexer,
			wantSecondaryKind: IslandKindUpdater,
			wantSecondaryMeta: "新版",
			wantSecondaryAct:  IslandActionSettings,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			view := ArbitrateIsland(tc.in)
			assertIslandInvariants(t, view)
			if view.Primary == nil || view.Secondary == nil || view.ExtraCount != 0 {
				t.Fatalf("expected 1 primary + 1 secondary + 0 extra, got %+v", view)
			}
			if view.Primary.Kind != tc.wantPrimaryKind {
				t.Fatalf("Primary.Kind = %q, want %q", view.Primary.Kind, tc.wantPrimaryKind)
			}
			if view.Secondary.Kind != tc.wantSecondaryKind {
				t.Fatalf("Secondary.Kind = %q, want %q", view.Secondary.Kind, tc.wantSecondaryKind)
			}
			if view.Secondary.Meta != tc.wantSecondaryMeta {
				t.Fatalf("Secondary.Meta = %q, want %q", view.Secondary.Meta, tc.wantSecondaryMeta)
			}
			if view.Secondary.ClickAction != tc.wantSecondaryAct {
				t.Fatalf("Secondary.ClickAction = %q, want %q", view.Secondary.ClickAction, tc.wantSecondaryAct)
			}
		})
	}
}

func TestArbitrateIsland_MusicPauseYield(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("paused <= 10s keeps primary over active indexer", func(t *testing.T) {
		for _, elapsed := range []time.Duration{0, 5 * time.Second, 10 * time.Second} {
			view := ArbitrateIsland(IslandInput{
				Music:         samplePausedMusic("告白气球"),
				MusicPausedAt: base,
				IndexStats:    filesearch.IndexStats{Indexing: true},
				Now:           base.Add(elapsed),
			})
			assertIslandInvariants(t, view)
			if view.Primary == nil || view.Primary.Kind != IslandKindMusic {
				t.Fatalf("elapsed=%v: expected music primary, got %+v", elapsed, view.Primary)
			}
			if view.Secondary == nil || view.Secondary.Kind != IslandKindIndexer {
				t.Fatalf("elapsed=%v: expected indexer secondary, got %+v", elapsed, view.Secondary)
			}
		}
	})

	t.Run("paused > 10s yields primary to any active background task", func(t *testing.T) {
		backgroundCases := []struct {
			name string
			in   IslandInput
			want string
		}{
			{
				name: "active indexer",
				in: IslandInput{
					Music:         samplePausedMusic("告白气球"),
					MusicPausedAt: base,
					IndexStats:    filesearch.IndexStats{Indexing: true},
					Now:           base.Add(10*time.Second + time.Millisecond),
				},
				want: IslandKindIndexer,
			},
			{
				name: "recent index done",
				in: IslandInput{
					Music:         samplePausedMusic("告白气球"),
					MusicPausedAt: base,
					IndexStats:    filesearch.IndexStats{TotalFiles: 3000},
					IndexDoneAt:   base.Add(11 * time.Second),
					Now:           base.Add(12 * time.Second),
				},
				want: IslandKindIndexer,
			},
			{
				name: "updater downloading",
				in: IslandInput{
					Music:         samplePausedMusic("告白气球"),
					MusicPausedAt: base,
					Update:        updater.State{Status: updater.StatusDownloading, LatestVersion: "3.0.0", Progress: 0.3},
					Now:           base.Add(15 * time.Second),
				},
				want: IslandKindUpdater,
			},
			{
				name: "updater installed",
				in: IslandInput{
					Music:         samplePausedMusic("告白气球"),
					MusicPausedAt: base,
					Update:        updater.State{Status: updater.StatusInstalled, LatestVersion: "3.0.0"},
					Now:           base.Add(15 * time.Second),
				},
				want: IslandKindUpdater,
			},
			{
				name: "updater available",
				in: IslandInput{
					Music:         samplePausedMusic("告白气球"),
					MusicPausedAt: base,
					Update:        updater.State{Status: updater.StatusAvailable, LatestVersion: "3.0.0"},
					Now:           base.Add(15 * time.Second),
				},
				want: IslandKindUpdater,
			},
		}

		for _, tc := range backgroundCases {
			t.Run(tc.name, func(t *testing.T) {
				view := ArbitrateIsland(tc.in)
				assertIslandInvariants(t, view)
				if view.Primary == nil || view.Primary.Kind != tc.want {
					t.Fatalf("expected Primary=%q, got %+v", tc.want, view.Primary)
				}
				if view.Secondary == nil || view.Secondary.Kind != IslandKindMusic || view.Secondary.Meta != "♪" || view.Secondary.Tone != IslandToneNeutral {
					t.Fatalf("expected paused music to yield to Secondary, got %+v", view.Secondary)
				}
			})
		}
	})

	t.Run("paused > 10s remains primary when no other active task exists", func(t *testing.T) {
		view := ArbitrateIsland(IslandInput{
			Music:         samplePausedMusic("七里香"),
			MusicPausedAt: base,
			Update:        updater.State{Status: updater.StatusChecking}, // invisible!
			Now:           base.Add(30 * time.Second),
		})
		assertIslandInvariants(t, view)
		if view.Primary == nil || view.Primary.Kind != IslandKindMusic || view.Secondary != nil || view.ExtraCount != 0 {
			t.Fatalf("expected sole paused music to stay in Primary, got %+v", view)
		}
	})
}

func TestArbitrateIsland_Overflow1Plus1PlusNAndLifecycle(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	// 5 concurrent sources: Receipt + Error + Playing Music + Active Indexer + Updater Downloading
	in := IslandInput{
		ReceiptText: "✓ 已归档 v2.2",
		ReceiptAt:   base,
		ErrorText:   "外接磁盘未挂载",
		Music:       samplePlayingMusic("兰亭序"),
		IndexStats:  filesearch.IndexStats{Indexing: true, TotalEntries: 88000},
		Update:      updater.State{Status: updater.StatusDownloading, LatestVersion: "3.0.0", Progress: 0.42},
		Now:         base.Add(500 * time.Millisecond),
	}

	// Step 1: all 5 active -> Receipt + Error + "+3"
	v1 := ArbitrateIsland(in)
	assertIslandInvariants(t, v1)
	if v1.Primary.Kind != IslandKindReceipt || v1.Secondary.Kind != IslandKindError || v1.ExtraCount != 3 {
		t.Fatalf("step 1 got Primary=%+v Secondary=%+v Extra=%d", v1.Primary, v1.Secondary, v1.ExtraCount)
	}

	// Step 2: receipt expires at +1800ms -> Error + Music + "+2"
	in.Now = base.Add(IslandReceiptDuration)
	v2 := ArbitrateIsland(in)
	assertIslandInvariants(t, v2)
	if v2.Primary.Kind != IslandKindError || v2.Secondary.Kind != IslandKindMusic || v2.ExtraCount != 2 {
		t.Fatalf("step 2 got Primary=%+v Secondary=%+v Extra=%d", v2.Primary, v2.Secondary, v2.ExtraCount)
	}

	// Step 3: error cleared -> Music + Indexer + "+1"
	in.ErrorText = ""
	v3 := ArbitrateIsland(in)
	assertIslandInvariants(t, v3)
	if v3.Primary.Kind != IslandKindMusic || v3.Secondary.Kind != IslandKindIndexer || v3.ExtraCount != 1 {
		t.Fatalf("step 3 got Primary=%+v Secondary=%+v Extra=%d", v3.Primary, v3.Secondary, v3.ExtraCount)
	}

	// Step 4: music paused > 10s -> Indexer + Updater(42%) + "+1" (paused music pushed to overflow)
	in.Music.Playing = false
	in.MusicPausedAt = in.Now
	in.Now = in.Now.Add(15 * time.Second)
	v4 := ArbitrateIsland(in)
	assertIslandInvariants(t, v4)
	if v4.Primary.Kind != IslandKindIndexer || v4.Secondary.Kind != IslandKindUpdater || v4.Secondary.Meta != "42%" || v4.ExtraCount != 1 {
		t.Fatalf("step 4 got Primary=%+v Secondary=%+v Extra=%d", v4.Primary, v4.Secondary, v4.ExtraCount)
	}

	// Step 5: indexing finishes -> Updater(42%) Primary + IndexDone(✓) Secondary + "+1"
	in.IndexStats.Indexing = false
	in.IndexStats.TotalFiles = 100000
	in.IndexDoneAt = in.Now
	in.Now = in.Now.Add(time.Second)
	v5 := ArbitrateIsland(in)
	assertIslandInvariants(t, v5)
	if v5.Primary.Kind != IslandKindUpdater || v5.Secondary.Kind != IslandKindIndexer || v5.Secondary.Meta != "✓" || v5.ExtraCount != 1 {
		t.Fatalf("step 5 got Primary=%+v Secondary=%+v Extra=%d", v5.Primary, v5.Secondary, v5.ExtraCount)
	}

	// Step 6: update installs and IndexDone 3s window expires -> Updater(Installed) Primary + Paused Music Secondary + "+0"
	in.Update.Status = updater.StatusInstalled
	in.Now = in.IndexDoneAt.Add(IslandIndexDoneWindow)
	v6 := ArbitrateIsland(in)
	assertIslandInvariants(t, v6)
	if v6.Primary.Kind != IslandKindUpdater || v6.Primary.ClickAction != IslandActionRelaunch || v6.Secondary.Kind != IslandKindMusic || v6.ExtraCount != 0 {
		t.Fatalf("step 6 got Primary=%+v Secondary=%+v Extra=%d", v6.Primary, v6.Secondary, v6.ExtraCount)
	}
}

func TestSpinDelayGuard_FlickerSuppressionAndMinDuration(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("0.01ms ultra-fast search never flickers", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		if !g.IsActive() {
			t.Fatal("expected guard active after Start")
		}
		if g.ShouldShow(base) {
			t.Fatal("must not show immediately on Start")
		}
		g.Finish(base.Add(10 * time.Microsecond))
		if g.IsActive() {
			t.Fatal("expected guard inactive after Finish")
		}
		for _, offset := range []time.Duration{10 * time.Microsecond, 100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond} {
			if g.ShouldShow(base.Add(offset)) {
				t.Fatalf("fast 0.01ms search flickered spinner at +%v", offset)
			}
		}
	})

	t.Run("199ms search just under threshold never shows", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		if g.ShouldShow(base.Add(199 * time.Millisecond)) {
			t.Fatal("must not show at 199ms")
		}
		g.Finish(base.Add(199 * time.Millisecond))
		if g.ShouldShow(base.Add(199*time.Millisecond)) || g.ShouldShow(base.Add(200*time.Millisecond)) {
			t.Fatal("must not show after finishing under 200ms threshold")
		}
	})

	t.Run("250ms search shows at 200ms and holds full 300ms minDuration until 500ms", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		if g.ShouldShow(base.Add(199 * time.Millisecond)) {
			t.Fatal("should not show before 200ms")
		}
		if !g.ShouldShow(base.Add(200 * time.Millisecond)) {
			t.Fatal("should show at exact 200ms threshold")
		}
		g.Finish(base.Add(250 * time.Millisecond))
		if !g.ShouldShow(base.Add(250 * time.Millisecond)) {
			t.Fatal("must stay visible immediately after finish at 250ms")
		}
		if !g.ShouldShow(base.Add(499 * time.Millisecond)) {
			t.Fatal("must stay visible until 200ms + 300ms = 500ms")
		}
		if g.ShouldShow(base.Add(500 * time.Millisecond)) {
			t.Fatal("must hide at exact 500ms")
		}
	})

	t.Run("exact 200ms finish still honors 300ms minDuration", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		g.Finish(base.Add(SpinDelayThreshold))
		if !g.ShouldShow(base.Add(SpinDelayThreshold)) {
			t.Fatal("expected spinner visible when finished at threshold")
		}
		if !g.ShouldShow(base.Add(SpinDelayThreshold + SpinMinDuration - time.Millisecond)) {
			t.Fatal("expected spinner held during minDuration")
		}
		if g.ShouldShow(base.Add(SpinDelayThreshold + SpinMinDuration)) {
			t.Fatal("expected spinner hidden once minDuration elapses")
		}
	})

	t.Run("long 800ms operation hides immediately on Finish", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		if !g.ShouldShow(base.Add(799 * time.Millisecond)) {
			t.Fatal("expected spinner visible while still running at 799ms")
		}
		g.Finish(base.Add(800 * time.Millisecond))
		if g.ShouldShow(base.Add(800 * time.Millisecond)) {
			t.Fatal("expected immediate hide when already visible >= 300ms")
		}
	})

	t.Run("overlapping restart inside hold window avoids off-on blink", func(t *testing.T) {
		var g SpinDelayGuard
		g.Start(base)
		g.Finish(base.Add(250 * time.Millisecond)) // visible 200ms..500ms

		// Start a second op while spinner is still visible at 350ms.
		g.Start(base.Add(350 * time.Millisecond))
		if !g.ShouldShow(base.Add(400 * time.Millisecond)) {
			t.Fatal("expected continuous visibility at 400ms")
		}
		if !g.ShouldShow(base.Add(520 * time.Millisecond)) {
			t.Fatal("expected no off/on blink at 520ms while second op is still active")
		}
		g.Finish(base.Add(600 * time.Millisecond))
		if g.ShouldShow(base.Add(600 * time.Millisecond)) {
			t.Fatal("expected hide immediately at 600ms after > 300ms total visible time")
		}

		// New op after hold window gets fresh 200ms threshold.
		g.Start(base.Add(700 * time.Millisecond))
		if g.ShouldShow(base.Add(850 * time.Millisecond)) {
			t.Fatal("expected fresh 200ms delay for new op")
		}
		if !g.ShouldShow(base.Add(900 * time.Millisecond)) {
			t.Fatal("expected spinner visible at 700ms + 200ms = 900ms")
		}
	})

	t.Run("idempotent Start/Finish and Reset", func(t *testing.T) {
		var g SpinDelayGuard
		g.Finish(base) // no-op when inactive
		if g.ShouldShow(base) {
			t.Fatal("Finish when inactive should keep spinner hidden")
		}
		g.Start(base)
		g.Start(base.Add(150 * time.Millisecond)) // must not starve/reset initial Start
		if !g.ShouldShow(base.Add(200 * time.Millisecond)) {
			t.Fatal("duplicate Start must preserve original startedAt")
		}
		g.Reset()
		if g.IsActive() || g.ShouldShow(base.Add(250*time.Millisecond)) {
			t.Fatal("Reset must clear active and hold state")
		}
	})
}

func TestNavFreezeGuard_ArrowProtectionAndFlush(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	var g NavFreezeGuard
	if g.IsFrozen(base) {
		t.Fatal("fresh guard must not be frozen")
	}
	if g.PendingCount() != 0 || g.PendingBanner() != "" || g.Flush() != 0 {
		t.Fatal("fresh guard must have zero pending state")
	}

	// Arrow key press freezes for exactly 1800ms.
	g.MarkKeyboardNav(base)
	if !g.IsFrozen(base) {
		t.Fatal("expected frozen at exact keystroke time")
	}
	if !g.IsFrozen(base.Add(1799 * time.Millisecond)) {
		t.Fatal("expected frozen at 1799ms")
	}
	if g.IsFrozen(base.Add(NavFreezeDuration)) {
		t.Fatal("expected thawed at exact 1800ms boundary")
	}
	if g.IsFrozen(base.Add(-time.Millisecond)) {
		t.Fatal("clock skew before lastNavAt must not freeze")
	}

	// Another arrow key extends the freeze window from the latest press.
	g.MarkKeyboardNav(base.Add(1200 * time.Millisecond))
	if !g.IsFrozen(base.Add(2999 * time.Millisecond)) {
		t.Fatal("expected extended freeze window until 3000ms")
	}
	if g.IsFrozen(base.Add(3000 * time.Millisecond)) {
		t.Fatal("expected thawed at 3000ms")
	}

	// Deferred updates accumulate and ignore non-positive deltas.
	g.RecordDeferredUpdate(0)
	g.RecordDeferredUpdate(-5)
	g.RecordDeferredUpdate(7)
	g.RecordDeferredUpdate(120)
	if g.PendingCount() != 127 {
		t.Fatalf("PendingCount = %d, want 127", g.PendingCount())
	}
	if got := g.PendingBanner(); got != "有 127 条新匹配 · 点击或按 ⌘R 刷新" {
		t.Fatalf("PendingBanner = %q, unexpected", got)
	}

	// Flush returns accumulated count and clears counter without clobbering freeze timestamp.
	flushed := g.Flush()
	if flushed != 127 {
		t.Fatalf("Flush() = %d, want 127", flushed)
	}
	if g.PendingCount() != 0 || g.PendingBanner() != "" || g.Flush() != 0 {
		t.Fatal("expected zero pending count after Flush")
	}
	if !g.IsFrozen(base.Add(2000 * time.Millisecond)) {
		t.Fatal("Flush must not unexpectedly clear active freeze window")
	}

	// Reset clears both freeze window and pending count.
	g.RecordDeferredUpdate(4)
	g.Reset()
	if g.IsFrozen(base.Add(2000*time.Millisecond)) || g.PendingCount() != 0 {
		t.Fatal("Reset must clear both freeze window and pending updates")
	}
}

func TestAutoResetTracker_PopToRoot(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("ShouldResetOnShow pure boundary checks", func(t *testing.T) {
		cases := []struct {
			name    string
			hidden  time.Time
			now     time.Time
			seconds int
			want    bool
		}{
			{"disabled when 0", base, base.Add(10 * time.Minute), 0, false},
			{"disabled when negative", base, base.Add(10 * time.Minute), -30, false},
			{"zero hiddenAt", time.Time{}, base, 60, false},
			{"before threshold 59s", base, base.Add(59 * time.Second), 60, false},
			{"1ms before threshold", base, base.Add(60*time.Second - time.Millisecond), 60, false},
			{"exact 60s threshold", base, base.Add(60 * time.Second), 60, true},
			{"well past threshold", base, base.Add(5 * time.Minute), 60, true},
			{"clock skew now before hiddenAt", base, base.Add(-10 * time.Second), 60, false},
		}

		var tracker AutoResetTracker
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := ShouldResetOnShow(tc.hidden, tc.now, tc.seconds); got != tc.want {
					t.Fatalf("ShouldResetOnShow() = %v, want %v", got, tc.want)
				}
				if got := tracker.ShouldResetOnShow(tc.hidden, tc.now, tc.seconds); got != tc.want {
					t.Fatalf("AutoResetTracker.ShouldResetOnShow() = %v, want %v", got, tc.want)
				}
			})
		}
	})

	t.Run("AutoResetTracker stateful hide/show lifecycle", func(t *testing.T) {
		var tracker AutoResetTracker
		if tracker.CheckOnShow(base, DefaultAutoResetSeconds) {
			t.Fatal("never-hidden tracker must not reset")
		}

		// Quick hide & re-show under 60s -> preserve state, clear hiddenAt.
		tracker.MarkHidden(base)
		if !tracker.HiddenAt().Equal(base) {
			t.Fatalf("HiddenAt() = %v, want %v", tracker.HiddenAt(), base)
		}
		if tracker.CheckOnShow(base.Add(30*time.Second), DefaultAutoResetSeconds) {
			t.Fatal("must not reset after 30s")
		}
		if !tracker.HiddenAt().IsZero() {
			t.Fatal("CheckOnShow must clear hiddenAt")
		}

		// Hide >= 60s -> pop to root, then clear hiddenAt so repeat CheckOnShow is false.
		t1 := base.Add(time.Minute)
		tracker.MarkHidden(t1)
		if !tracker.CheckOnShow(t1.Add(60*time.Second), DefaultAutoResetSeconds) {
			t.Fatal("expected Pop to Root at 60s blur")
		}
		if tracker.CheckOnShow(t1.Add(120*time.Second), DefaultAutoResetSeconds) {
			t.Fatal("repeat CheckOnShow without new MarkHidden must return false")
		}

		// Explicit Clear cancels pending reset.
		tracker.MarkHidden(t1)
		tracker.Clear()
		if tracker.CheckOnShow(t1.Add(10*time.Minute), DefaultAutoResetSeconds) {
			t.Fatal("Clear must cancel pending reset")
		}
	})
}
