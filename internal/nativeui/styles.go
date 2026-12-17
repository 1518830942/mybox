package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	colorBiliPink   = s.Hex("#FB7299")
	colorAmberLight = s.RGBA(245, 158, 11, 0.14)
	colorAmberDark  = s.RGBA(245, 158, 11, 0.22)
	colorAmberText  = s.LightDark(s.Hex("#B45309"), s.Hex("#FBBF24"))
	colorAmberEdge  = s.LightDark(s.RGBA(217, 119, 6, 0.35), s.RGBA(251, 191, 36, 0.35))
	colorDropBg     = s.LightDark(s.RGBA(37, 99, 235, 0.09), s.RGBA(59, 130, 246, 0.16))
	colorDropBorder = s.LightDark(s.RGBA(37, 99, 235, 0.45), s.RGBA(96, 165, 250, 0.55))
	colorChipBg     = s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(255, 255, 255, 0.07))
	colorCardBg     = s.Palette.Surface
)

func cardStyle(pad float32) s.Attr {
	return s.Of(
		s.Background(colorCardBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(10),
		s.Padding(pad),
	)
}

func chipButton(label string, active bool, onClick func()) ui.Element {
	if active {
		return ui.PrimaryButton(label).Style(
			s.Padding(5, 10),
			s.Radius(8),
			s.FontSize(12),
			s.FontWeight(s.Semibold),
			s.NoShrink(true),
			s.Cursor(s.CursorPointer),
		).OnClick(onClick)
	}
	return ui.Button(label).Style(
		s.Padding(5, 10),
		s.Radius(8),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.Background(colorChipBg),
		s.TextColor(s.Palette.TextMuted),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
	).OnClick(onClick)
}

func smallButton(label string, primary bool, danger bool, onClick func()) ui.Element {
	if primary {
		return ui.PrimaryButton(label).Style(
			s.Padding(4, 9),
			s.Radius(7),
			s.FontSize(11.5),
			s.FontWeight(s.Medium),
			s.NoShrink(true),
			s.Cursor(s.CursorPointer),
		).OnClick(onClick)
	}
	bg := colorChipBg
	fg := s.Palette.Text
	border := s.Palette.Border
	if danger {
		bg = s.LightDark(s.RGBA(220, 38, 38, 0.10), s.RGBA(239, 68, 68, 0.18))
		fg = s.Palette.Danger
		border = s.LightDark(s.RGBA(220, 38, 38, 0.25), s.RGBA(239, 68, 68, 0.35))
	}
	return ui.Button(label).Style(
		s.Padding(4, 9),
		s.Radius(7),
		s.FontSize(11.5),
		s.FontWeight(s.Medium),
		s.Background(bg),
		s.TextColor(fg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
	).OnClick(onClick)
}

func pillTag(text string, accent bool) ui.Element {
	bg := colorChipBg
	fg := s.Palette.TextMuted
	if accent {
		bg = s.LightDark(s.RGBA(37, 99, 235, 0.12), s.RGBA(59, 130, 246, 0.20))
		fg = s.Palette.Accent
	}
	return ui.Box().Style(
		s.Padding(2, 7),
		s.Radius(6),
		s.Background(bg),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(text).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(fg), s.SingleLine(true))
	})
}

func emptyState(title, sub string) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(32, 16),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
	).Children(func() {
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		if sub != "" {
			ui.Text(sub).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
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
