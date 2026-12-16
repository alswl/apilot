package components

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func contrast(a, b ui.Color) float64 {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	lum := func(c ui.Color) float64 { return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B) + .05 }
	x, y := lum(a), lum(b)
	return max(x, y) / min(x, y)
}

func TestSoftColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := apilotTheme(ui.Theme{Dark: dark})
		check := func(name string, ink, bg ui.Color, minimum float64) {
			if ratio := contrast(ink, bg); ratio < minimum {
				t.Errorf("dark=%t %s contrast %.2f < %.1f", dark, name, ratio, minimum)
			}
		}
		check("scope", theme.AccentText, theme.Accent, 4.5)
		check("sidebar", theme.TextMuted, SidebarSurface(&theme), 4.5)
		for _, a := range []bool{false, true} {
			for _, h := range []bool{false, true} {
				for _, p := range []bool{false, true} {
					s := filterColors(&theme, a, h, p)
					check("filter", s.text, s.background, 4.5)
					check("icon", s.icon, s.background, 3)
				}
			}
		}
		for _, seed := range categorySeeds {
			bg, fg := tagColors(&theme, seed)
			check("tag", fg, bg, 4.5)
		}
	}
}

func TestSoftCategoryPalette(t *testing.T) {
	for label, hex := range map[string]string{"ops": "#3664AB", "refund": "#914982", "payments/ops": "#28746D", "documentation": "#97600B"} {
		if categorySeed(label) != ui.Hex(hex) {
			t.Errorf("category palette drift for %q", label)
		}
	}
}
