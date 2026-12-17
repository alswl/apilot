package components

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func Group(c *ui.Context, title string, fn func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		Heading(c.Key("title"), title)
		Panel(c.Key("box"), fn)
	})
}
func ToggleRow(c *ui.Context, name string, on *bool) {
	IconToggleRow(c, name, on, "", "")
}
func DialogBody(c *ui.Context, width float32) ui.Element {
	w, _ := c.Size()
	if w > 100 {
		width = min(width, w-56)
	}
	return ui.Column(c).Width(width).Gap(12).Padding(8).Background(c.Theme().Surface).Radius(12)
}
func Action(c *ui.Context, label string) ui.Element {
	return decisionButton(ui.Button(c, label), label)
}
func Confirm(c *ui.Context, label string) ui.Element {
	return decisionButton(ui.PrimaryButton(c, label), label)
}

func decisionButton(b ui.Element, label string) ui.Element {
	return b.Label(label).AlignSelf(ui.Start).Padding(4, 12).Radius(9).MinWidth(64).Height(30)
}

// Destructive marks the last step of a destructive confirmation.
func Destructive(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return Action(c, label).TextColor(t.Danger.Mix(t.Text, .22)).Border(1, t.Danger.Mix(t.Surface, .36))
}

type Metric struct {
	Label, Value string
	Ink          ui.Color
}

func Metrics(c *ui.Context, items ...Metric) {
	_, height := c.Size()
	inset := float32(12)
	if height <= 620 {
		inset = 6
	}
	ui.Row(c).FillWidth().Padding(inset, 14).Radius(10).Gap(6).Background(SidebarSurface(c.Theme())).Children(func() {
		for _, item := range items {
			k := c.Key(item.Label)
			ui.Column(k).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
				ui.Text(k.Key("name"), item.Label).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Tooltip(item.Label).Ellipsis("…")
				ui.Text(k.Key("value"), item.Value).FontWeight(600).FontSize(18).TextColor(item.Ink).SingleLine().Tooltip(item.Value)
			})
		}
	})
}
func Editor(c *ui.Context, tr func(string) string, title string, message *string, body, cancel, save func()) {
	ApplyTheme(c)
	WindowBody(c).Children(func() {
		SectionHeading(c.Key("heading"), "slider.horizontal.3", title)
		ui.Scroll(c.Key("scroll")).FillWidth().Grow(1).MinHeight(0).Children(func() { ui.Column(c).FillWidth().Gap(14).Children(body) })
		if *message != "" {
			ui.Text(c, *message).TextColor(c.Theme().Danger)
		}
		ui.Divider(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {

			ui.Spacer(c).Grow(1)
			if Action(c.Key("cancel"), tr("取消")).Clicked() || c.Shortcut(0, ui.KeyEscape) {
				cancel()
			}
			if Confirm(c.Key("save"), tr("保存")).Clicked() {
				save()
			}
		})
	})
}
func InputRow(c *ui.Context, label string, value *string, example string) {
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		DataText(c.Key("name"), label).Width(110)
		ui.TextInput(c.Key("input"), value).Label(label).Placeholder(example).Grow(1).MinWidth(0)
	})
}
func MessageInput(c *ui.Context, draft *string, focus bool, label, placeholder, sendLabel string) (bool, bool) {
	t := c.Theme()
	submitted := false
	field := ui.Row(c.Key("field")).FillWidth().Gap(10).AlignItems(ui.Center).Padding(12, 14).Radius(16).Background(t.Surface)
	border := t.Border
	if field.FocusWithin() || focus {
		border = t.Surface.Mix(t.Accent, .65)
	}
	field.Border(1, border).Children(func() {
		Symbol(c.Key("spark"), "sparkles", t.Accent)
		input := ui.TextInputBase(c.Key("draft"), draft).Label(label).Placeholder(placeholder).Grow(1).MinWidth(0).Height(32).FontSize(15).TextColor(t.Text)
		if focus {
			input.Focus()
		}
		empty := strings.TrimSpace(*draft) == ""
		bg, ink := t.Accent, t.AccentText
		if empty {
			bg = t.SurfaceHover
			ink = t.TextMuted
		}
		send := ui.ButtonBase(c.Key("send")).Label(sendLabel).Tooltip(sendLabel).Size(32, 32).Radius(16).Center().Disabled(empty).Background(bg)
		send.Children(func() { Symbol(c.Key("arrow"), "arrow.up", ink) })
		submitted = !empty && (send.Clicked() || input.Submitted())
	})
	return submitted, field.FocusWithin()
}

func NavigationRow(c *ui.Context, tr func(string) string, title, icon string, child, active bool, collapsed *bool) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).Label(title).FillWidth().Height(32).Radius(6).Padding(0, 8).Justify(ui.Start).Selected(active)
	color := t.TextMuted
	SelectionFeedback(c, row, active)
	if active {
		color = t.Accent
	}
	if collapsed != nil {
		action := tr("收起")
		if *collapsed {
			action = tr("展开")
		}
		row.Label(action + title).Tooltip(action + title)
	} else {
		row.Tooltip(title)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if child {
				ui.Box(c.Key("indent")).Width(10).Shrink(0)
			}
			ui.Box(c.Key("symbol")).Size(18, 18).Shrink(0).Center().Children(func() { Symbol(c.Key("glyph"), icon, color) })
			navInk := t.Text
			label := DataText(c.Key("title"), title).TextColor(navInk).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if active {
				label.FontWeight(600)
			}
			if collapsed != nil {
				indicator := "chevron.down"
				if *collapsed {
					indicator = "chevron.right"
				}
				Symbol(c.Key("disclosure"), indicator, t.TextMuted)
			}
		})
	})
	return row
}

func PopupBody(c *ui.Context) ui.Element {
	return ui.Column(c).Padding(10).Gap(8).Background(c.Theme().Surface).Radius(10)
}
func WindowBody(c *ui.Context) ui.Element {
	return ui.Column(c).Fill().Padding(16).Gap(12).Background(c.Theme().Surface)
}
func FieldArea(c *ui.Context, label string, value *string, placeholder string) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).Children(func() {
		DataText(c.Key("title"), label).Width(110)
		ui.TextArea(c.Key("input"), value).Label(label).Placeholder(placeholder).MinHeight(46).Height(56).Grow(1).MinWidth(0)
	})
}
func LabeledField(c *ui.Context, label string, value *string, password, paired bool) {
	field := ui.Column(c).Gap(3)
	if paired {
		field.Grow(1).Basis(0).MinWidth(0)
	} else {
		field.FillWidth()
	}
	field.Children(func() {
		Muted(c.Key("label"), label)
		input := ui.TextInput(c.Key("field"), value).Label(label).FillWidth()
		if password {
			input.Password()
		}
	})
}

func Search(c *ui.Context, v *string, label, hint string) ui.Element {
	return ui.SearchField(c, v).Label(label).Placeholder(hint).MinWidth(0).MinHeight(30).Radius(9).Tooltip(label)
}
func DataRow(c *ui.Context, label, tip string, h float32, selected bool) ui.Element {
	b := ui.ButtonBase(c).FillWidth().Height(h).Radius(5).Padding(0, 6).Label(label).Tooltip(tip).Selected(selected)
	CollectionFeedback(c, b, selected)
	return b
}
func SortHeader(key *ui.Context, title, tooltip string, width float32, active, descending bool) ui.Element {
	t := key.Theme()
	headerInk, activeInk, hoverInk := t.TextMuted, t.Accent, t.SurfaceHover
	button := ui.ButtonBase(key).Label(title).Height(28).Justify(ui.Start).Radius(4).Tooltip(tooltip)
	if width == 0 {
		button.Grow(1).MinWidth(0)
	} else {
		button.Width(width).Shrink(0)
	}
	if button.Hovered() {
		button.Background(hoverInk)
	}
	button.Children(func() {
		ui.Row(key).AlignItems(ui.Center).Gap(4).Children(func() {
			color := headerInk
			if active {
				color = activeInk
			}
			DataText(key.Key("name"), title).FontWeight(600).TextColor(color)
			if active {
				arrow := "chevron.up"
				if descending {
					arrow = "chevron.down"
				}
				Symbol(key.Key("direction"), arrow, color).Label(tooltip)
			}
		})
	})
	return button
}
func IconToggleRow(c *ui.Context, name string, on *bool, icon, note string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		if icon != "" {
			Symbol(c, icon, c.Theme().Accent)
		}
		DataText(c, name).Grow(1)
		if note != "" {
			Muted(c, note)
		}
		ui.Switch(c.Key("toggle"), on).Label(name)
	})
}
func ShortcutRow(c *ui.Context, name, keys string) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		DataText(c, name).Grow(1)
		ui.Text(c, keys).FontSize(12).Padding(3, 7).Background(t.Surface).Border(1, t.Border).Radius(5)
	})
}
func SelectRow(c *ui.Context, name, label string, value *string, choices []string) bool {
	changed := false
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		DataText(c, name).Grow(1)
		changed = ui.Select(c, value, choices).Width(126).Label(label).Changed()
	})
	return changed
}

// ScrollPane keeps actions outside the scrolling body and scopes the offset to its owner.
func ScrollPane(c *ui.Context, offset *ui.ScrollState, gap float32, content func()) {
	pane := ui.Scroll(c).FillWidth().Grow(1).MinHeight(0)
	if offset != nil {
		pane.TrackScroll(offset)
	}
	pane.Children(func() { ui.Column(c).FillWidth().Gap(gap).Children(content) })
}
