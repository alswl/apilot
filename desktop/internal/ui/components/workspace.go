package components

import "github.com/egoist/mygo/ui"

type ViewItem struct {
	ID, Title, Label string
	Leading          func(*ui.Context, ui.Color)
}

func SegmentedChoice(c *ui.Context, label string, options []string, selected *int) bool {
	segments := ui.SegmentedBase(c, selected, len(options))
	scopeTrack(c, segments.Track.Label(label).Shrink(0)).Children(func() {
		for i, option := range options {
			scopeItem(c, segments.Segment(i).Label(option), option, i == *selected, nil)
		}
	})
	return segments.Track.Changed()
}

// Scope controls share the same visual hierarchy while retaining their
// native selection and scrolling behavior.
func scopeTrack(c *ui.Context, track ui.Element) ui.Element {
	return track.Padding(2).Gap(2).Radius(15).Background(c.Theme().Background)
}

func scopeItem(c *ui.Context, item ui.Element, title string, active bool, leading func(*ui.Context, ui.Color)) {
	t := c.Theme()
	item.Padding(0, 9).MinHeight(26).Radius(13).Center()
	fg := t.Text
	switch {
	case item.Pressed():
		item.Background(t.SurfacePressed)
	case active:
		item.Background(t.Accent)
		fg = t.AccentText
	case item.Hovered():
		item.Background(t.SurfaceHover)
	}
	item.Children(func() {
		if leading == nil {
			DataText(c, title).TextColor(fg).SingleLine()
			return
		}
		ui.Row(c.Key("label")).Gap(6).AlignItems(ui.Center).Children(func() {
			leading(c.Key("icon"), fg)
			DataText(c.Key("title"), title).TextColor(fg).SingleLine()
		})
	})
}

func ViewStrip(c *ui.Context, items []ViewItem, active string) string {
	return viewStrip(c, items, active, true, false)
}

func ScrollableViewStrip(c *ui.Context, items []ViewItem, active string, reveal bool) string {
	var chosen string
	ui.ScrollHorizontal(c).FillWidth().Children(func() { chosen = viewStrip(c, items, active, false, reveal) })
	return chosen
}

func viewStrip(c *ui.Context, items []ViewItem, active string, wrap, reveal bool) string {
	var chosen string
	row := scopeTrack(c, ui.Row(c))
	if wrap {
		row.FillWidth().Wrap()
	}
	row.Children(func() {
		for _, item := range items {
			label := item.Label
			if label == "" {
				label = item.Title
			}
			entry := ui.ButtonBase(c.Key(item.ID)).Label(label).Selected(active == item.ID)
			if active == item.ID && reveal {
				entry.ScrollIntoView()
			}
			scopeItem(c.Key(item.ID), entry, item.Title, active == item.ID, item.Leading)
			if entry.Clicked() {
				chosen = item.ID
			}
		}
	})
	return chosen
}

// ContentSection gives independently readable parts of a detail view a common hierarchy.
func ContentSection(c *ui.Context, title string, content func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Divider(c)
		Heading(c, title)
		content()
	})
}

func PropertyRow(c *ui.Context, name, value string) {
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(c.Theme().TextMuted).Width(90)
		DataText(c, value).Grow(1).MinWidth(0)
	})
}

func DocumentTitle(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(22).FontWeight(600)
}

func ActivityRow(c *ui.Context, timestamp, description string) {
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		Muted(c, timestamp)
		DataText(c, description)
	})
}

// TextField combines a visible label with the input's accessible name.
func TextField(c *ui.Context, label string, value *string) ui.Element {
	var input ui.Element
	ui.Field(c, label, func() {
		input = ui.TextInput(c.Key("input"), value).Label(label).FillWidth()
	})
	return input
}

type Property struct {
	ID, Title, Value string
	Wide             bool
}

// PropertyGrid keeps short values together and gives long references their own row.
func PropertyGrid(c *ui.Context, properties []Property, columns int) {
	for first := 0; first < len(properties); {
		last := first + 1
		if !properties[first].Wide {
			for last < len(properties) && last-first < columns && !properties[last].Wide {
				last++
			}
		}
		ui.Row(c.Key(properties[first].ID + "-row")).FillWidth().Gap(16).Children(func() {
			for _, property := range properties[first:last] {
				ui.Column(c.Key(property.ID)).Grow(1).MinWidth(0).Gap(4).Children(func() {
					Muted(c, property.Title)
					DataText(c, property.Value).Tooltip(property.Value)
				})
			}
		})
		first = last
	}
}

func Tag(c *ui.Context, value string) {
	CategoryTag(c, value, value)
}

func LabelChoices(c *ui.Context, labels []string, selected func(string) bool, toggle func(string)) {
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for _, label := range labels {
			if FilterButton(c.Key(label), "tag", label, selected(label)).Clicked() {
				toggle(label)
			}
		}
	})
}

func KeyValueTag(c *ui.Context, key, value string) {
	bg, fg := tagColors(c.Theme(), categorySeed(key))
	ui.Row(c).Padding(2, 5).Radius(10).Gap(4).AlignItems(ui.Center).
		Background(bg).Tooltip(key + ": " + value).Children(func() {
		DataText(c.Key("key"), key).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…")
		DataText(c.Key("value"), value).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…").FontWeight(600)
	})
}
