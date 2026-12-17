package components

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

const symbolSize = 16

func Symbol(c *ui.Context, name string, color ui.Color) ui.Element {
	return sfsymbols.Symbol(c, name).Size(symbolSize).Natural().Color(color).Element
}

// SymbolWithFallback uses another system symbol if the preferred one cannot
// be drawn, while retaining the preferred symbol's accessibility label.
func SymbolWithFallback(c *ui.Context, name, fallback string, color ui.Color) ui.Element {
	if fallback != "" {
		if _, ok := sfsymbols.Image(name, symbolSize, color, sfsymbols.Options{Natural: true}); !ok {
			return Symbol(c, fallback, color).Label(name)
		}
	}
	return Symbol(c, name, color)
}

// IconButton uses the same name for accessibility and the tooltip.
func IconButton(c *ui.Context, icon, label string, disabled bool) ui.Element {
	return iconControl(c, icon, label, false, disabled)
}

// IconToggle provides an accessible selected state along with its tooltip.
func IconToggle(c *ui.Context, icon, label string, selected bool) ui.Element {
	return iconControl(c, icon, label, selected, false)
}

func iconControl(c *ui.Context, icon, label string, selected, disabled bool) ui.Element {
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Size(32, 30).Radius(6).Center().Disabled(disabled)

	ink := c.Theme().Text
	if !disabled {
		SelectionFeedback(c, button, selected)
	}
	if selected {
		ink = c.Theme().Accent
	}
	button.Children(func() { Symbol(c, icon, ink) })
	return button
}

func Muted(c *ui.Context, text string) {
	ui.Text(c, text).TextColor(c.Theme().TextMuted).FontSize(12)
}

func Panel(c *ui.Context, children func()) {
	ui.Column(c).FillWidth().Gap(10).Padding(12).Radius(10).
		Background(c.Theme().Background).Children(children)
}

func SectionHeading(c *ui.Context, icon, title string) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		Symbol(c, icon, c.Theme().TextMuted)
		Heading(c, title)
	})
}

type Status struct {
	Text, Icon string
	Color      ui.Color
	Loading    bool
}

func StatusLabel(c *ui.Context, status Status) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if status.Loading {
			ui.Spinner(c.Key("spinner")).Size(16, 16)
		} else if status.Icon != "" {
			Symbol(c.Key("icon"), status.Icon, status.Color)
		}
		ui.Text(c.Key("label"), status.Text).FontSize(12).TextColor(status.Color)
	})
}
