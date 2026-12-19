package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	colorBiliPink  = s.Hex("#FB7299")
	colorAmberText = s.LightDark(s.Hex("#B45309"), s.Hex("#FBBF24"))
)

// hairline draws a crisp 1px horizontal separator using the subtle hairline token.
func hairline() ui.Element {
	return ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Px(1)),
		s.Background(colorHairline),
		s.NoShrink(true),
	)
}

// sectionHeader renders a restrained 11pt section title with optional tabular-num meta on the right.
func sectionHeader(title, meta string) ui.Element {
	return ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 10, 3, 10),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(title).Style(
			s.FontSize(11),
			s.FontWeight(s.Medium),
			s.LetterSpacing(0.35),
			s.TextColor(colorTextSubtle),
			s.SingleLine(true),
			s.Ellipsis("…"),
		)
		if meta != "" {
			ui.Text(meta).Style(
				s.FontSize(11),
				s.FontWeight(s.Regular),
				s.FontFeatures("tnum"),
				s.TextColor(colorTextSubtle),
				s.SingleLine(true),
				s.NoShrink(true),
			)
		}
	})
}

// keycap renders a compact 4px-radius keyboard hint badge with tabular numerals.
func keycap(label string, highlighted bool) ui.Element {
	bg := colorChipNeutralBg
	fg := s.Palette.TextMuted
	if highlighted {
		bg = colorChipModeBg
		fg = s.Palette.Accent
	}
	return ui.Box().Style(
		s.Padding(2, 5),
		s.Radius(radiusKeycap),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(colorHairline),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(label).Style(
			s.FontSize(10.5),
			s.FontWeight(s.Medium),
			s.FontFeatures("tnum"),
			s.TextColor(fg),
			s.SingleLine(true),
		)
	})
}

// subtleMeta renders low-contrast 11pt metadata with tabular numerals.
func subtleMeta(text string) ui.Element {
	return ui.Text(text).Style(
		s.FontSize(11),
		s.TextColor(colorTextSubtle),
		s.FontFeatures("tnum"),
		s.SingleLine(true),
		s.NoShrink(true),
	)
}

// statusDot renders a 6x6 semantic indicator circle.
func statusDot(c s.Color) ui.Element {
	return ui.Box().Style(
		s.Width(s.Px(6)),
		s.Height(s.Px(6)),
		s.Radius(3),
		s.Background(c),
		s.NoShrink(true),
	)
}

// segmentTab renders a borderless frameless segment tab with optional tabular count and alert dot.
func segmentTab(label string, count string, active bool, alert bool, onClick func()) ui.Element {
	bg := s.Transparent
	fg := s.Palette.TextMuted
	weight := s.Regular
	hoverBg := s.Palette.SurfaceHover
	if active {
		bg = s.Palette.Selection
		fg = s.Palette.Text
		weight = s.Medium
		hoverBg = s.Palette.Selection
	}
	return ui.ButtonBase().Label(label).Style(
		s.Padding(4, 9),
		s.Radius(radiusButton),
		s.Background(bg),
		s.BorderWidth(0),
		s.Gap(5),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(hoverBg)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	).OnClick(onClick).Children(func() {
		if alert {
			statusDot(s.Palette.Warning)
		}
		ui.Text(label).Style(
			s.FontSize(12),
			s.FontWeight(weight),
			s.TextColor(fg),
			s.SingleLine(true),
		)
		if count != "" {
			ui.Text(count).Style(
				s.FontSize(11),
				s.FontWeight(s.Regular),
				s.FontFeatures("tnum"),
				s.TextColor(colorTextSubtle),
				s.SingleLine(true),
			)
		}
	})
}

// flatRowAttr styles a borderless list row that remains transparent when idle and highlights neutrally when active.
func flatRowAttr(active bool) s.Attr {
	if active {
		return s.Of(
			s.Background(s.Palette.Selection),
			s.BorderWidth(0),
			s.Radius(radiusRow),
		)
	}
	return s.Of(
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.Radius(radiusRow),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
}

// surfacePanelStyle styles elevated popovers, drawers, and dialogs with a crisp hairline border.
func surfacePanelStyle(pad float32) s.Attr {
	return s.Of(
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(colorHairline),
		s.Radius(radiusPopover),
		s.Padding(pad),
	)
}

// contextChipEl renders an inline atomic chip for Super Input (mode badge, @context, or Backspace-armed state).
func contextChipEl(label string, kind string, armed bool, onRemove func()) ui.Element {
	bg := colorChipNeutralBg
	fg := s.Palette.Text
	border := s.Transparent
	switch {
	case armed:
		bg = colorChipArmedBg
		fg = s.Palette.Danger
		border = colorChipArmedBorder
	case kind == "mode":
		bg = colorChipModeBg
		fg = s.Palette.Accent
	}
	return ui.Row().Style(
		s.Padding(2, 6),
		s.Radius(radiusButton),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Align(s.Center),
		s.Gap(4),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(label).Style(
			s.FontSize(11.5),
			s.FontWeight(s.Medium),
			s.TextColor(fg),
			s.SingleLine(true),
			s.MaxWidth(s.Px(180)),
			s.Ellipsis("…"),
		)
		if onRemove != nil {
			ui.ButtonBase().Label("移除 "+label).Style(
				s.Padding(0, 2),
				s.Radius(radiusKeycap),
				s.Background(s.Transparent),
				s.BorderWidth(0),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			).OnClick(onRemove).Children(func() {
				ui.Text("×").Style(
					s.FontSize(11.5),
					s.FontWeight(s.Medium),
					s.TextColor(fg),
					s.SingleLine(true),
				)
			})
		}
	})
}

// flatButton renders a clean 6px button with zero heavy border chrome.
func flatButton(label string, primary bool, danger bool, onClick func()) ui.Element {
	if primary {
		return ui.PrimaryButton(label).Style(
			s.Padding(4, 10),
			s.Radius(radiusButton),
			s.FontSize(12),
			s.FontWeight(s.Medium),
			s.NoShrink(true),
			s.Cursor(s.CursorPointer),
		).OnClick(onClick)
	}
	bg := s.Transparent
	fg := s.Palette.Text
	hoverBg := s.Palette.SurfaceHover
	if danger {
		bg = colorDangerSoftBg
		fg = s.Palette.Danger
		hoverBg = colorChipArmedBg
	}
	return ui.Button(label).Style(
		s.Padding(4, 10),
		s.Radius(radiusButton),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Background(bg),
		s.TextColor(fg),
		s.BorderWidth(0),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(hoverBg)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	).OnClick(onClick)
}

// emptyStateWithHint renders a calm, centered empty state with primary label and subtle hint.
func emptyStateWithHint(title, sub string) ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(32, 16),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
	).Children(func() {
		ui.Text(title).Style(
			s.FontSize(13.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.Text),
			s.TextAlign(s.Center),
		)
		if sub != "" {
			ui.Text(sub).Style(
				s.FontSize(11.5),
				s.TextColor(s.Palette.TextMuted),
				s.TextAlign(s.Center),
			)
		}
	})
}

func humanBytes(n int64) string {
	if n < 0 {
		return ""
	}
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}

func platformLabel(p string) string {
	switch strings.ToLower(p) {
	case "douyin":
		return "抖音"
	case "zhihu":
		return "知乎"
	case "xiaohongshu":
		return "小红书"
	default:
		return "其他"
	}
}

func firstRuneUpper(str string) string {
	str = strings.TrimSpace(str)
	if str == "" {
		return "M"
	}
	r := []rune(str)
	return strings.ToUpper(string(r[0]))
}
