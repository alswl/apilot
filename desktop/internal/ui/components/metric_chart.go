package components

import "github.com/egoist/mygo/ui"

type ChartBar struct {
	Label, Caption    string
	Value, Secondary  float64
	Ink, SecondaryInk ui.Color
}

// BarChart shows values on a shared zero-based scale, with exact values beside the bars.
func BarChart(c *ui.Context, title string, bars []ChartBar) {
	peak := float64(0)
	for _, bar := range bars {
		peak = max(peak, bar.Value+bar.Secondary)
	}
	if peak == 0 {
		peak = 1
	}
	Panel(c, func() {
		SectionHeading(c.Key("heading"), "chart.bar", title)
		for i, bar := range bars {
			ui.Row(c.Key(i)).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				DataText(c.Key("label"), bar.Label).Width(176).Wrap().Tooltip(bar.Label)
				ui.Row(c.Key("track")).Grow(1).MinWidth(0).Height(8).Radius(4).Background(c.Theme().SurfaceHover).Children(func() {
					ink := bar.Ink
					if ink == (ui.Color{}) {
						ink = c.Theme().Accent
					}
					ui.Box(c.Key("bar")).WidthPercent(float32(100 * bar.Value / peak)).FillHeight().Background(ink)
					if bar.Secondary > 0 {
						ui.Box(c.Key("secondary")).WidthPercent(float32(100 * bar.Secondary / peak)).FillHeight().Background(bar.SecondaryInk)
					}
				})
				DataText(c.Key("caption"), bar.Caption).Width(80).Wrap().Tooltip(bar.Caption)
			})
		}
	})
}

// HeatCell is unavailable when its label is empty.
type HeatCell struct {
	Label string
	Fill  ui.Color
}

// Heatmap keeps all borders inside equal-width slots, including empty cells.
// It returns the clicked row-major index, or -1 when there was no click.
func Heatmap(c *ui.Context, columns, rows []string, cells []HeatCell, selected int) int {
	if len(columns) == 0 || len(rows) == 0 || len(cells) != len(rows)*len(columns) {
		return -1
	}
	t := c.Theme()
	clicked := -1
	const labelWidth = 46
	const gap = 3
	slot := func(key *ui.Context) ui.Element {
		return ui.Box(key).Grow(1).Basis(0).MinWidth(0).Height(18).Center()
	}
	ui.Column(c).Gap(gap).FillWidth().Children(func() {
		header := c.Key("axis")
		ui.Row(header).Gap(gap).FillWidth().Children(func() {
			ui.Box(header.Key("spacer")).Width(labelWidth).Shrink(0)
			for i, label := range columns {
				key := header.Key(i)
				slot(key).Children(func() {
					if label != "" {
						ui.Text(key.Key("hour"), label).SingleLine().FontSize(11).TextColor(t.TextMuted)
					}
				})
			}
		})
		for row, title := range rows {
			line := c.Key(row)
			ui.Row(line).Gap(gap).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(line.Key("date"), title).Width(labelWidth).Shrink(0).SingleLine().FontSize(12).TextColor(t.TextMuted)
				for col := range columns {
					index := row*len(columns) + col
					cell := cells[index]
					key := line.Key(col)
					slot(key).Children(func() {
						if cell.Label == "" {
							ui.Box(key.Key("empty")).Fill().Radius(4).Border(1, t.SurfaceHover)
							return
						}
						b := ui.ButtonBase(key.Key("value")).Label(cell.Label).Tooltip(cell.Label).Fill().Radius(4).Selected(index == selected).Background(cell.Fill)
						if index == selected || b.Hovered() {
							b.Border(2, t.Text)
						}
						if b.Clicked() {
							clicked = index
						}
					})
				}
			})
		}
	})
	return clicked
}
