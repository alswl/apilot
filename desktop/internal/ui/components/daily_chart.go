package components

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// DailySeries uses nil for a missing observation. It breaks the line at gaps.
type DailySeries struct {
	Label  string
	Ink    ui.Color
	Values []*int64
}

func DailyLineChart(c *ui.Context, title string, days []string, series []DailySeries) {
	if len(days) == 0 {
		return
	}
	peak := int64(1)
	for _, line := range series {
		for _, value := range line.Values {
			if value != nil {
				peak = max(peak, *value)
			}
		}
	}
	t := c.Theme()
	Panel(c, func() {
		ui.Row(c.Key("header")).FillWidth().AlignItems(ui.Center).Wrap().Gap(12).Children(func() {
			Heading(c.Key("title"), title)
			for _, line := range series {
				DataText(c.Key(line.Label), "● "+line.Label).TextColor(line.Ink)
			}
		})
		ui.Box(c.Key("plot")).FillWidth().Height(90).Draw(func(p *ui.Painter, r ui.Rect) {
			x0, y0 := r.X+48, r.Y+8
			width, height := max(r.W-68, 1), r.H-32
			dx := width / float32(max(1, len(days)-1))
			for i := 0; i < 3; i++ {
				y := y0 + height*float32(i)/2
				p.Line(x0, y, x0+width, y, 1, t.Border)
			}
			p.Text(r.X, y0-4, fmt.Sprint(peak), 11, t.TextMuted)
			p.Text(r.X, y0+height-5, "0", 11, t.TextMuted)
			for i, day := range days {
				x := x0 + float32(i)*dx
				if i == 0 || i == len(days)-1 || (i%max(1, (len(days)+5)/6) == 0 && len(days)-1-i >= max(1, (len(days)+5)/6)) {
					p.Text(x-14, y0+height+8, day[len(day)-5:], 11, t.TextMuted)
				}
			}
			for _, line := range series {
				var previous bool
				var px, py float32
				for i, v := range line.Values[:min(len(line.Values), len(days))] {
					x := x0 + float32(i)*dx
					if v == nil {
						previous = false
						continue
					}
					y := y0 + height*(1-float32(*v)/float32(peak))
					if previous {
						p.StrokePolyline([][2]float32{{px, py}, {x, y}}, 2, line.Ink)
					}
					p.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, line.Ink, 3)
					px, py, previous = x, y, true
				}
			}
		})
	})
}
