package nativeui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestThemeTokensAndMetrics(t *testing.T) {
	cases := []struct {
		name     string
		theme    *ui.Theme
		wantDark bool
	}{
		{name: "light", theme: MyBoxLightTheme(), wantDark: false},
		{name: "dark", theme: MyBoxDarkTheme(), wantDark: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			th := tc.theme
			if th == nil {
				t.Fatalf("%s theme is nil", tc.name)
			}
			if th.Dark != tc.wantDark {
				t.Fatalf("Dark = %v, want %v", th.Dark, tc.wantDark)
			}
			if th.FontSize != 13 {
				t.Fatalf("FontSize = %v, want 13", th.FontSize)
			}
			if th.Spacing != 4 {
				t.Fatalf("Spacing = %v, want 4", th.Spacing)
			}
			if th.Radius != 6 {
				t.Fatalf("Radius = %v, want 6", th.Radius)
			}
			if th.FocusRingWidth != 1.5 {
				t.Fatalf("FocusRingWidth = %v, want 1.5", th.FocusRingWidth)
			}
			if th.FocusRingOffset != 0 {
				t.Fatalf("FocusRingOffset = %v, want 0", th.FocusRingOffset)
			}

			colors := map[string]s.Color{
				"Background":     th.Background,
				"Surface":        th.Surface,
				"SurfaceHover":   th.SurfaceHover,
				"SurfacePressed": th.SurfacePressed,
				"Border":         th.Border,
				"BorderStrong":   th.BorderStrong,
				"Text":           th.Text,
				"TextMuted":      th.TextMuted,
				"Accent":         th.Accent,
				"AccentHover":    th.AccentHover,
				"AccentPressed":  th.AccentPressed,
				"AccentText":     th.AccentText,
				"InactiveAccent": th.InactiveAccent,
				"Danger":         th.Danger,
				"Warning":        th.Warning,
				"Success":        th.Success,
				"Selection":      th.Selection,
				"Focus":          th.Focus,
				"Scrollbar":      th.Scrollbar,
				"Inverse":        th.Inverse,
				"InverseText":    th.InverseText,
			}
			for field, c := range colors {
				if !c.IsSet() || c.A == 0 {
					t.Errorf("%s.%s is zero/unset: %+v", tc.name, field, c)
				}
			}

			// Anti-halation check: avoid pure #000000 or pure #FFFFFF hard halation on canvas/text.
			pureBlack := s.Hex("#000000")
			pureWhite := s.Hex("#FFFFFF")
			if th.Background == pureBlack || th.Background == pureWhite {
				t.Errorf("%s Background should avoid pure #000/#FFF halation, got %+v", tc.name, th.Background)
			}
			if th.Text == pureBlack || th.Text == pureWhite {
				t.Errorf("%s Text should avoid pure #000/#FFF halation, got %+v", tc.name, th.Text)
			}
		})
	}
}

func TestThemeSemanticColorsResolve(t *testing.T) {
	light := MyBoxLightTheme()
	dark := MyBoxDarkTheme()

	tokens := map[string]s.Color{
		"colorSurfaceElevated": colorSurfaceElevated,
		"colorTextSubtle":      colorTextSubtle,
		"colorHairline":        colorHairline,
		"colorReceiptPurple":   colorReceiptPurple,
		"colorReceiptPurpleBg": colorReceiptPurpleBg,
		"colorChipNeutralBg":   colorChipNeutralBg,
		"colorChipModeBg":      colorChipModeBg,
		"colorChipArmedBg":     colorChipArmedBg,
		"colorChipArmedBorder": colorChipArmedBorder,
		"colorDangerSoftBg":    colorDangerSoftBg,
	}

	for name, tok := range tokens {
		lc := light.Resolve(tok)
		dc := dark.Resolve(tok)
		if !lc.IsSet() || lc.A == 0 {
			t.Errorf("%s resolved empty in light theme: %+v", name, lc)
		}
		if !dc.IsSet() || dc.A == 0 {
			t.Errorf("%s resolved empty in dark theme: %+v", name, dc)
		}
		if lc == dc {
			t.Errorf("%s resolved identically in light and dark themes: %+v", name, lc)
		}
	}
}

func TestThemeConcentricRadiusMonotonicity(t *testing.T) {
	if !(radiusWindow > radiusPopover && radiusPopover > radiusRow && radiusRow >= radiusButton && radiusButton > radiusKeycap) {
		t.Fatalf(
			"concentric radii must be monotonically decreasing (window > popover > row >= button > keycap): got window=%v popover=%v row=%v button=%v keycap=%v",
			radiusWindow, radiusPopover, radiusRow, radiusButton, radiusKeycap,
		)
	}
	if radiusKeycap <= 0 {
		t.Fatalf("radiusKeycap must be positive, got %v", radiusKeycap)
	}
}

func TestThemeV3StylePrimitivesRender(t *testing.T) {
	tabClicks := 0
	chipRemoves := 0
	btnClicks := 0

	tt := ui.NewTester(func() {
		ui.Current().SetThemes(MyBoxLightTheme(), MyBoxDarkTheme())
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(s.Palette.Background),
			s.Padding(12),
			s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				segmentTab("全部", "12", true, false, func() { tabClicks++ })
				segmentTab("待办", "3", false, true, func() { tabClicks++ })
			})
			hairline()
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				contextChipEl("/file", "mode", false, func() { chipRemoves++ })
				contextChipEl("@B站音乐", "plugin", false, func() { chipRemoves++ })
				contextChipEl("方案.docx", "file", true, func() { chipRemoves++ })
			})
			sectionHeader("最近高频", "0.01ms")
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), flatRowAttr(true), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					statusDot(s.Palette.Success)
					ui.Text("微信").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					subtleMeta("应用")
					keycap("↵", true)
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), flatRowAttr(false), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("Safari").Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				keycap("⌘K", false)
			})
			ui.Row().Style(s.Width(s.Fill), surfacePanelStyle(8), s.Gap(6), s.Align(s.Center)).Children(func() {
				flatButton("主动作", true, false, func() { btnClicks++ })
				flatButton("次动作", false, false, func() { btnClicks++ })
				flatButton("删除项", false, true, func() { btnClicks++ })
			})
			emptyStateWithHint("无更多内容", "按 ⌘K 打开动作菜单")
		})
	}, 640, 480)
	defer tt.Close()

	// Light frame + assertions
	tt.Frame()
	for _, want := range []string{"全部", "待办", "/file", "@B站音乐", "方案.docx", "最近高频", "0.01ms", "微信", "↵", "⌘K", "主动作", "次动作", "删除项", "无更多内容"} {
		if !tt.HasText(want) {
			t.Fatalf("light frame missing text %q, texts=%v", want, tt.Texts())
		}
	}

	// Dark frame
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("最近高频") || !tt.HasText("删除项") {
		t.Fatalf("dark frame missing expected text, texts=%v", tt.Texts())
	}

	// Interactive callbacks
	if err := tt.Click("待办"); err != nil {
		t.Fatalf("click segmentTab: %v", err)
	}
	if err := tt.Click("移除 方案.docx"); err != nil {
		t.Fatalf("click contextChipEl remove: %v", err)
	}
	if err := tt.Click("主动作"); err != nil {
		t.Fatalf("click flatButton: %v", err)
	}
	if tabClicks != 1 || chipRemoves != 1 || btnClicks != 1 {
		t.Fatalf("unexpected click counts: tab=%d chipRemove=%d btn=%d", tabClicks, chipRemoves, btnClicks)
	}
}
