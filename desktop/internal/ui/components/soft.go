package components

import (
	"hash/fnv"

	"github.com/egoist/mygo/ui"
)

// SidebarSurface gives navigation a subtle tint distinct from the reading surface.
func SidebarSurface(t *ui.Theme) ui.Color {
	return t.Surface.Mix(t.Accent, .055)
}

// SelectionFeedback styles a selectable control without replacing its native
// focus, keyboard or menu handling. The returned ink is for secondary text.
func SelectionFeedback(c *ui.Context, item ui.Element, selected bool) ui.Color {
	t := c.Theme()
	if selected {
		item.Selected(true)
	}
	switch {
	case item.Pressed():
		item.Background(t.SurfacePressed)
	case selected:
		item.Background(t.Selection)
	case item.Hovered():
		item.Background(t.SurfaceHover)
	}
	if selected || item.Pressed() {
		return t.Text
	}
	return t.TextMuted
}

// CollectionFeedback adds a persistent outline to selected records.
func CollectionFeedback(c *ui.Context, item ui.Element, selected bool) ui.Color {
	ink := SelectionFeedback(c, item, selected)
	if selected {
		item.Border(1, c.Theme().Accent)
	}
	return ink
}

type filterStyle struct{ background, border, text, icon ui.Color }

func filterColors(t *ui.Theme, active, hovered, pressed bool) filterStyle {
	s := filterStyle{t.Surface.Mix(t.Accent, .09), t.Surface.Mix(t.Accent, .30), t.AccentPressed, t.Accent}
	if active {
		s = filterStyle{t.Selection, t.Accent, t.AccentPressed, t.AccentPressed}
	}
	switch {
	case pressed || active && hovered:
		s.background = t.SurfacePressed
	case hovered:
		s.background = t.SurfaceHover
	}
	if t.Dark {
		s.text = t.Text
		s.icon = t.Accent
	}
	return s
}

// FilterButton supports both native menus and custom anchored pickers.
func FilterButton(c *ui.Context, icon, label string, active bool) ui.Element {
	if active && icon != "" && icon != "xmark.circle" {
		icon = "checkmark.circle.fill"
	}
	return SoftButton(c, icon, label, active)
}

// SoftButton keeps the action icon visible when its popover is open.
func SoftButton(c *ui.Context, icon, label string, active bool) ui.Element {
	b := ui.ButtonBase(c).Label(label).Tooltip(label).MinHeight(30).Padding(4, 8).Radius(15).Selected(active)
	s := filterColors(c.Theme(), active, b.Hovered(), b.Pressed())
	b.Background(s.background).Border(1, s.border).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			if icon != "" {
				Symbol(c.Key("icon"), icon, s.icon)
			}
			DataText(c.Key("label"), label).TextColor(s.text).SingleLine()
		})
	})
	return b
}

// Category colors carry no task status or priority. Use the full source label
// so a truncated summary and its detail always have the same color.
var categorySeeds = [...]ui.Color{ui.Hex("#97600B"), ui.Hex("#3664AB"), ui.Hex("#28746D"), ui.Hex("#914982")}

func categorySeed(value string) ui.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(value))
	// Skip the low parity bit of FNV-1a.
	return categorySeeds[(h.Sum32()>>1)%uint32(len(categorySeeds))]
}

func tagColors(t *ui.Theme, seed ui.Color) (ui.Color, ui.Color) {

	if t.Dark {
		return t.Surface.Mix(seed, .24), t.Text.Mix(seed, .20)
	}
	return t.Surface.Mix(seed, .14), t.Text.Mix(seed, .65)
}

func CategoryTag(c *ui.Context, text, value string) ui.Element {
	bg, fg := tagColors(c.Theme(), categorySeed(value))
	return ui.Text(c, text).FontSize(12).Padding(2, 5).Radius(10).Background(bg).TextColor(fg).Tooltip(value)
}

// BoardLane and BoardCard keep saved queries and local boards on the same surfaces.
func BoardLane(c *ui.Context) ui.Element {
	return ui.Column(c).Radius(10).Background(SidebarSurface(c.Theme()))
}

func BoardCard(c *ui.Context, item ui.Element, selected bool) ui.Color {
	t := c.Theme()
	item.Radius(8).Background(t.Surface).Border(1, t.Surface.Mix(t.Text, .14))
	return CollectionFeedback(c, item, selected)
}
