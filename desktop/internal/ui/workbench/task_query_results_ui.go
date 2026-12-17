package workbench

import (
	"fmt"
	"strings"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

func (m *mockup) customQueryRows() []int {
	view := m.activeTaskQuery()
	if view == nil {
		return nil
	}
	result := m.taskQueryDisplayResult(*view)
	if result == nil {
		return nil
	}
	rows := make([]int, 0, len(result.Items))
	for _, item := range result.Items {
		if i, exists := m.customQuery.objectIndex[item.Task.ID]; exists {
			rows = append(rows, i)
		}
	}
	return rows
}

func (m *mockup) customQueryResults(c *ui.Context, view taskQueryView) {
	q := &m.customQuery
	result := m.taskQueryDisplayResult(view)
	if result == nil {
		if q.diagnostic != "" && components.Action(c.Key("retry"), tr("重试")).Clicked() {
			m.invalidateTaskQuery()
		}
		return
	}
	display := m.effectiveTaskQueryDisplay(view, result)
	ui.Row(c).Fill().MinHeight(0).MinWidth(0).Gap(10).Children(func() {
		if display.SliceBy != "" {
			m.customQuerySlices(c.Key("slices"), result)
		}
		ui.Column(c.Key("content")).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Gap(6).Children(func() {
			if result.QueryTotal == 0 && len(m.objects) == 0 {
				m.liveTaskEmptyState(c.Key("empty-workspace"))
			} else if result.SliceTotal == 0 {
				components.Muted(c.Key("empty"), tr("没有符合条件的任务"))
			}
			if m.taskBoard {
				m.customQueryBoard(c.Key("board"), result, display, view)
				if len(result.Items) < result.SliceTotal && components.Action(c.Key("more"), tr("加载更多")).Disabled(q.loading).Clicked() {
					q.page++
					q.immediate = true
				}
			} else {
				m.customQueryList(c.Key("list"), result, display, view)
			}
		})
	})
}

func queryGroupTitle(group common.WorkbenchQueryGroup) string {
	if group.Missing {
		return tr("未设置")
	}
	switch group.Key {
	case "open", "in_progress", "done", "cancelled", "unknown":
		if group.Name == group.Key {
			return tr(workbenchStateLabel(group.Key))
		}
	}
	return group.Name
}

func (m *mockup) customQuerySlices(c *ui.Context, result *common.WorkbenchTaskQueryResult) {
	q := &m.customQuery
	ui.Scroll(c).Width(116).MinWidth(116).Shrink(0).FillHeight().Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			options := []components.ViewItem{{ID: "all", Title: fmt.Sprintf("%s · %d", tr("全部任务"), result.QueryTotal)}}
			current := "all"
			for _, group := range result.Slices {
				options = append(options, components.ViewItem{ID: "slice:" + group.Key, Title: fmt.Sprintf("%s · %d", queryGroupTitle(group), group.Count)})
			}
			if q.slice != nil {
				current = "slice:" + *q.slice
			}
			for _, option := range options {
				button := ui.ButtonBase(c.Key(option.ID)).Label(option.Title).Tooltip(option.Title).
					Selected(option.ID == current).FillWidth().MinWidth(0).Padding(5, 6)
				components.SelectionFeedback(c, button, option.ID == current)
				button.Children(func() { components.DataText(c, option.Title).SingleLine().Ellipsis("…") })
				if button.Clicked() {
					q.slice = nil
					if value, ok := strings.CutPrefix(option.ID, "slice:"); ok {
						q.slice = &value
					}
					q.page = 0
					q.immediate = true
					m.taskBoardScroll, m.pageScroll[tasksPage] = ui.ScrollState{}, ui.ScrollState{}
				}
			}
		})
	})
}

func (m *mockup) customQueryList(c *ui.Context, result *common.WorkbenchTaskQueryResult, display common.WorkbenchQueryDisplay, view taskQueryView) {
	q := &m.customQuery
	scroll := ui.ScrollBoth(c.Key("scroll")).Grow(1).MinHeight(0).MinWidth(0).FillWidth().TrackScroll(&m.pageScroll[tasksPage])
	scroll.Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			if len(result.Items) == 0 {
				return
			}
			ui.Row(c.Key("header")).Gap(8).AlignItems(ui.Center).Background(c.Theme().Background).Radius(5).Children(func() {
				components.DataText(c.Key("title"), tr("任务")).FontWeight(600).TextColor(c.Theme().TextMuted).Width(m.queryListFieldWidth(view, "task.title", 210))
				for _, id := range display.Fields {
					field := queryInfo(result.Fields, id)
					title := queryFieldTitle(field)
					key := c.Key(id)
					button := ui.ButtonBase(key).Label(title).Tooltip(title).Height(28).Width(m.queryListFieldWidth(view, id, 104)).Justify(ui.Start).Radius(4).Disabled(!field.Sort)
					active := field.Sort && display.SortBy == id
					ink := c.Theme().TextMuted
					if active {
						ink = c.Theme().Accent
					}
					if field.Sort {
						components.SelectionFeedback(c, button, false)
					}
					button.Children(func() {
						ui.Row(key).AlignItems(ui.Center).Gap(4).Children(func() {
							components.DataText(key.Key("name"), title).FontWeight(600).TextColor(ink).SingleLine().Ellipsis("…").MinWidth(0)
							if active {
								symbol := "chevron.up"
								if display.Descending {
									symbol = "chevron.down"
								}
								components.Symbol(key.Key("direction"), symbol, ink)
							}
						})
					})
					if button.Clicked() {
						view.List.Descending = view.List.SortBy == id && !view.List.Descending
						view.List.SortBy = id
						m.changeTaskQuery(view)
					}
				}
			})
			var previous *string
			for _, item := range result.Items {
				if display.GroupBy != "" && (previous == nil || *previous != item.Column) {
					for _, group := range result.Columns {
						if group.Key == item.Column {
							components.Heading(c.Key("group:"+group.Key), queryColumnHeading(group, display.SumBy != ""))
							break
						}
					}
					key := item.Column
					previous = &key
				}
				m.customQueryItem(c.Key(item.Task.ID), item, display.Fields, view, false)
			}
		})
	})
	if m.fitCustomQueryPage(scroll.LayoutBounds().H, display.GroupBy != "") {
		c.Invalidate()
	}
	limit := m.queryInput(view).Limit
	pages := max(1, (result.SliceTotal+limit-1)/limit)
	ui.Row(c.Key("pagination")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		if components.IconButton(c.Key("previous"), "chevron.left", tr("上一页"), q.page == 0 || q.loading).Clicked() && q.page > 0 {
			m.browseCustomQueryPage(-1)
		}
		components.Muted(c.Key("page"), fmt.Sprintf("%d / %d", q.page+1, pages))
		if components.IconButton(c.Key("next"), "chevron.right", tr("下一页"), q.page+1 >= pages || q.loading).Clicked() && q.page+1 < pages {
			m.browseCustomQueryPage(1)
		}
	})
}

func queryColumnHeading(group common.WorkbenchQueryGroup, sum bool) string {
	label := fmt.Sprintf("%s · %d", queryGroupTitle(group), group.Count)
	if sum {
		value := "—"
		if group.Sum != nil {
			value = *group.Sum
		}
		label += " · " + value
	}
	return label
}

const queryBoardColumnWidth = 225

func (m *mockup) customQueryBoard(c *ui.Context, result *common.WorkbenchTaskQueryResult, display common.WorkbenchQueryDisplay, view taskQueryView) {
	cells := make(map[[2]string][]common.WorkbenchQueryItem)
	for _, item := range result.Items {
		key := [2]string{item.Lane, item.Column}
		cells[key] = append(cells[key], item)
	}
	ui.ScrollBoth(c).Grow(1).MinHeight(0).MinWidth(0).FillWidth().TrackScroll(&m.taskBoardScroll).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c.Key("headers")).Gap(8).Children(func() {
				for _, column := range result.Columns {
					components.Heading(c.Key(column.Key), queryColumnHeading(column, display.SumBy != "")).Width(queryBoardColumnWidth)
				}
			})
			lanes := result.Lanes
			if display.SwimlaneBy == "" {
				lanes = []common.WorkbenchQueryGroup{{}}
			}
			for _, lane := range lanes {
				ui.Column(c.Key(lane.Key)).Gap(5).Children(func() {
					if display.SwimlaneBy != "" {
						components.Muted(c.Key("lane"), fmt.Sprintf("%s · %d", queryGroupTitle(lane), lane.Count))
					}
					ui.Row(c.Key("cells")).Gap(8).AlignItems(ui.Start).Children(func() {
						for _, column := range result.Columns {
							components.BoardLane(c.Key(column.Key)).Width(queryBoardColumnWidth).Gap(5).Padding(7).Children(func() {
								for _, item := range cells[[2]string{lane.Key, column.Key}] {
									m.customQueryItem(c.Key(item.Task.ID), item, display.Fields, view, true)
								}
							})
						}
					})
				})
			}
		})
	})
}

func queryInfo(fields []common.WorkbenchQueryFieldInfo, id string) common.WorkbenchQueryFieldInfo {
	for _, field := range fields {
		if field.ID == id {
			return field
		}
	}
	return common.WorkbenchQueryFieldInfo{ID: id, Name: id}
}

func (m *mockup) customQueryItem(c *ui.Context, item common.WorkbenchQueryItem, fields []string, view taskQueryView, board bool) {
	index, available := m.customQuery.objectIndex[item.Task.ID]
	selected := m.taskSelection == item.Task.ID
	titleText := m.taskListTitle(item.Task)
	theme := c.Theme()
	row := ui.Row(c).Gap(8).AlignItems(ui.Center)
	secondary := theme.TextMuted
	if board {
		row.Wrap().FillWidth().Padding(8).Gap(5)
		secondary = components.BoardCard(c, row, selected)
	}
	row.Children(func() {
		title := ui.ButtonBase(c.Key("title")).Label(titleText).Tooltip(titleText).
			Justify(ui.Start).MinWidth(0).MinHeight(24).Selected(selected).Disabled(!available)
		if board {
			title.FillWidth()
		} else {
			title.Width(m.queryListFieldWidth(view, "task.title", 210))
		}
		if available {
			if board {
				components.SelectionFeedback(c, title, selected)
			} else {
				components.CollectionFeedback(c, title, selected)
			}
		}
		title.Children(func() {
			if board && m.usesProjectView() {
				source := taskListScopeLabelForIssue(item.Task, "", m.sourceText(m.connectionName(item.Task.ConnectionID)))
				ui.Column(c.Key("card-summary")).FillWidth().MinWidth(0).Gap(3).Children(func() {
					m.viewCardSource(c.Key("source"), item.Task, source, secondary)
					components.DataText(c.Key("title"), titleText).FontWeight(600).FillWidth()
				})
			} else {
				components.DataText(c, titleText).MinWidth(0).SingleLine().Ellipsis("…").FontWeight(600)
			}
		})
		if m.restoreTaskFocus && m.taskSelection == item.Task.ID {
			title.Focus(ui.FocusOptions{PreventScroll: !m.layout.revealSelection})
			if m.layout.revealSelection {
				title.ScrollIntoView()
			}
			m.layout.revealSelection = false
			m.restoreTaskFocus = false
		}
		if title.Clicked() && available {
			m.taskSelection = item.Task.ID
			m.openFullTask(index)
		}
		for _, id := range fields {
			value := item.Fields[id]
			text := queryValueText(value)
			if id == "task.status" && value.Key != "" {
				text = tr(workbenchStateLabel(value.Key))
			}
			if value.Reason != "" {
				if !board {
					components.DataText(c.Key(id), text).TextColor(theme.TextMuted).Width(m.queryListFieldWidth(view, id, 104))
				}
				continue
			}
			field := queryInfo(m.customQuery.result.Fields, id)
			label := queryFieldTitle(field) + " · " + text
			button := ui.ButtonBase(c.Key(id)).Label(label).Tooltip(label).MinHeight(23).MinWidth(0).Justify(ui.Start)
			if !board {
				button.Width(m.queryListFieldWidth(view, id, 104))
			}
			fieldInk := components.SelectionFeedback(c, button, false)
			if board && selected {
				fieldInk = secondary
			}
			button.Children(func() {
				components.DataText(c, text).TextColor(fieldInk).MinWidth(0).SingleLine().Ellipsis("…")
			})
			if button.Clicked() {
				op, raw := "等于", text
				if value.Key != "" {
					raw = value.Key
				}
				if field.Type == "multi_select" && len(value.Values) > 0 {
					op, raw = "包含", value.Values[0]
					if len(value.Keys) > 0 {
						raw = value.Keys[0]
					}
				}
				if condition, err := taskQueryCondition(field, op, raw); err == nil {
					view.addCondition(queryFieldTitle(field)+" = "+text, condition)
					m.changeTaskQuery(view)
				}
			}
		}
	})
}

func (m *mockup) queryListFieldWidth(view taskQueryView, id string, fallback float32) float32 {
	if width := view.Widths[id]; width > 0 {
		return width
	}
	return fallback
}
