package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Concentric corner radius scale (12 -> 8 -> 6 -> 4) matching MyBox v3 native geometry.
const (
	radiusWindow  float32 = 12
	radiusPopover float32 = 8
	radiusRow     float32 = 6
	radiusButton  float32 = 6
	radiusKeycap  float32 = 4
)

// Extended semantic light/dark tokens complementing MyBoxLightTheme and MyBoxDarkTheme.
var (
	colorSurfaceElevated = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1F2126"))
	colorTextSubtle      = s.LightDark(s.Hex("#8B929E"), s.Hex("#5F6572"))
	colorHairline        = s.LightDark(s.RGBA(17, 24, 39, 0.08), s.RGBA(255, 255, 255, 0.08))
	colorReceiptPurple   = s.LightDark(s.Hex("#6D28D9"), s.Hex("#A78BFA"))
	colorReceiptPurpleBg = s.LightDark(s.RGBA(109, 40, 217, 0.09), s.RGBA(167, 139, 250, 0.14))
	colorChipNeutralBg   = s.LightDark(s.RGBA(17, 24, 39, 0.055), s.RGBA(255, 255, 255, 0.075))
	colorChipModeBg      = s.LightDark(s.RGBA(47, 111, 235, 0.10), s.RGBA(92, 138, 245, 0.16))
	colorChipArmedBg     = s.LightDark(s.RGBA(220, 38, 38, 0.12), s.RGBA(248, 113, 113, 0.18))
	colorChipArmedBorder = s.LightDark(s.RGBA(220, 38, 38, 0.45), s.RGBA(248, 113, 113, 0.50))
	colorDangerSoftBg    = s.LightDark(s.RGBA(220, 38, 38, 0.09), s.RGBA(248, 113, 113, 0.14))
)

// MyBoxLightTheme returns the MyBox v3 warm-neutral monochrome light theme
// following Linear 2024 contrast steps and Apple macOS HIG 13pt typography.
func MyBoxLightTheme() *ui.Theme {
	return &ui.Theme{
		Dark:            false,
		Background:      s.Hex("#F7F7F8"),
		Surface:         s.Hex("#FFFFFF"),
		SurfaceHover:    s.RGBA(17, 24, 39, 0.045),
		SurfacePressed:  s.RGBA(17, 24, 39, 0.08),
		Border:          s.RGBA(17, 24, 39, 0.08),
		BorderStrong:    s.RGBA(17, 24, 39, 0.16),
		Text:            s.Hex("#16181D"),
		TextMuted:       s.Hex("#5E6470"),
		Accent:          s.Hex("#2F6FEB"),
		AccentHover:     s.Hex("#245BD1"),
		AccentPressed:   s.Hex("#1E4CB0"),
		AccentText:      s.Hex("#FFFFFF"),
		InactiveAccent:  s.Hex("#8B929E"),
		Danger:          s.Hex("#DC2626"),
		Warning:         s.Hex("#B45309"),
		Success:         s.Hex("#16A34A"),
		Selection:       s.RGBA(17, 24, 39, 0.075),
		Focus:           s.Hex("#2F6FEB"),
		FocusRingWidth:  1.5,
		FocusRingOffset: 0,
		Scrollbar:       s.RGBA(17, 24, 39, 0.22),
		Inverse:         s.Hex("#16181D"),
		InverseText:     s.Hex("#F7F7F8"),
		Radius:          6,
		FontSize:        13,
		Spacing:         4,
	}
}

// MyBoxDarkTheme returns the MyBox v3 warm-neutral monochrome dark theme
// avoiding pure #000/#FFF halation while preserving crisp hierarchy.
func MyBoxDarkTheme() *ui.Theme {
	return &ui.Theme{
		Dark:            true,
		Background:      s.Hex("#111214"),
		Surface:         s.Hex("#17181B"),
		SurfaceHover:    s.RGBA(255, 255, 255, 0.05),
		SurfacePressed:  s.RGBA(255, 255, 255, 0.09),
		Border:          s.RGBA(255, 255, 255, 0.08),
		BorderStrong:    s.RGBA(255, 255, 255, 0.16),
		Text:            s.Hex("#EDEDEF"),
		TextMuted:       s.Hex("#9096A2"),
		Accent:          s.Hex("#3B7AF5"),
		AccentHover:     s.Hex("#4F8BFF"),
		AccentPressed:   s.Hex("#2F67D8"),
		AccentText:      s.Hex("#FFFFFF"),
		InactiveAccent:  s.Hex("#5F6572"),
		Danger:          s.Hex("#F87171"),
		Warning:         s.Hex("#FBBF24"),
		Success:         s.Hex("#4ADE80"),
		Selection:       s.RGBA(255, 255, 255, 0.09),
		Focus:           s.Hex("#5C8AF5"),
		FocusRingWidth:  1.5,
		FocusRingOffset: 0,
		Scrollbar:       s.RGBA(255, 255, 255, 0.22),
		Inverse:         s.Hex("#EDEDEF"),
		InverseText:     s.Hex("#111214"),
		Radius:          6,
		FontSize:        13,
		Spacing:         4,
	}
}
