package components

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSymbolWithFallbackKeepsSizeAndLabel(t *testing.T) {
	const missing = "apilot.test.missing.bubble"
	ink := ui.RGB(0, 0, 0)
	render := func(draw func(*ui.Context)) *ui.Tester {
		view := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(ui.RGB(255, 255, 255)).Children(func() { draw(c) })
		}, 32, 32)
		view.Frame()
		return view
	}
	blank := render(func(*ui.Context) {}).Image()
	reference := func(name string) *image.RGBA {
		return render(func(c *ui.Context) { Symbol(c, name, ink) }).Image()
	}
	for _, tc := range []struct {
		name, primary, fallback, want string
	}{
		{"preferred available", "bubble.left", "square.stack", "bubble.left"},
		{"preferred missing", missing, "bubble.left", "bubble.left"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := render(func(c *ui.Context) { SymbolWithFallback(c, tc.primary, tc.fallback, ink) })
			icon, ok := view.AccessByRole(ui.RoleImage, tc.primary)
			if !ok || icon.Bounds.W != symbolSize || icon.Bounds.H != symbolSize {
				t.Fatalf("symbol size or accessibility label changed: %+v", icon)
			}
			got, want := view.Image(), reference(tc.want)
			if bytes.Equal(got.Pix, blank.Pix) || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("rendered image does not match %q", tc.want)
			}
		})
	}
}
