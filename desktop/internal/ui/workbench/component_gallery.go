package workbench

import (
	"fmt"
	"math"
	"strings"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type componentGallery struct {
	catalogState
	window                   *mygo.Window
	tab                      int
	table                    *mockup
	detail                   *mockup
	rowCount, writebackState int
	selected                 string
	draft                    string
	questions                []string
	scroll                   ui.ScrollState
	ran                      bool
	feedback                 string
}

func (g *componentGallery) show() {
	if g.window == nil || g.window.IsDestroyed() {
		g.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Debug · " + tr("组件目录"), Width: 1040, Height: 710, MinWidth: 660, MinHeight: 420, Content: ui.View(g.view),
		})
	}
	g.window.Show()
	g.window.Focus()
}

func (g *componentGallery) view(c *ui.Context) {
	components.ApplyTheme(c)
	components.WindowBody(c).Children(func() {
		components.SegmentedChoice(c.Key("sections"), tr("组件分类"), []string{tr("控件与状态"), tr("表格"), tr("任务详情"), tr("对话"), tr("组合示例")}, &g.tab)
		ui.Divider(c)
		switch g.tab {
		case 0:
			g.catalog(c.Key("catalog"))
		case 4:
			ui.Scroll(c.Key("controls")).FillWidth().Grow(1).MinHeight(0).Children(func() { ui.Column(c).FillWidth().Gap(10).Children(func() { g.controls(c) }) })
		case 1:
			g.dataTable(c)
		case 2:
			g.inspector(c)
		case 3:
			g.conversation(c)
		}
	})
}

func (g *componentGallery) controls(c *ui.Context) {
	components.Group(c.Key("decisions"), tr("按钮 · 操作层级"), func() {
		for i, name := range []string{"编辑字段", "解除连接", "不可用"} {
			ui.Row(c.Key(name)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Body(c.Key("label"), tr(name))
				ui.Row(c.Key("space")).Grow(1)
				if i == 1 {
					if components.Action(c.Key("keep"), tr("保留连接")).Clicked() {
						g.feedback = "保留连接"
					}
					if components.Destructive(c.Key("remove"), tr("确认解除连接")).Clicked() {
						g.feedback = "确认解除连接"
					}
				} else {
					if components.Action(c.Key("cancel"), tr("取消")).Disabled(i == 2).Clicked() {
						g.feedback = "取消"
					}
					if components.Confirm(c.Key("save"), tr("保存")).Disabled(i == 2).Clicked() {
						g.feedback = "保存"
					}
				}
			})
		}
		hint := tr("仅演示按钮反馈，操作不会写入数据")
		if g.feedback != "" {
			hint = fmt.Sprintf(tr("模拟操作 · %s"), tr(g.feedback))
		}
		components.Muted(c.Key("hint"), hint)
	})
	components.Metrics(c.Key("examples"), components.Metric{Label: tr("运行记录"), Value: "2", Ink: c.Theme().Text}, components.Metric{Label: tr("异常数"), Value: "1", Ink: c.Theme().Danger})
	cases := []components.ListItem{
		{Title: tr("整理每日笔记"), Subtitle: tr("每天 09:00"), Icon: "clock",
			Status: components.Status{Text: tr("最近运行成功"), Icon: "checkmark.circle", Color: c.Theme().Success}},
		{Title: tr("核对退款、入账和通知记录并归档本周的异常订单"), Subtitle: tr("每 30 分钟"), Icon: "pause.circle",
			Status: components.Status{Text: tr("最近运行失败"), Icon: "exclamationmark.circle", Color: c.Theme().Danger}},
	}
	for _, item := range cases {
		ui.Row(c.Key(item.Title)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			item.Selected = g.selected == item.Title
			if g.ran && item.Icon == "clock" {
				item.Status.Text = tr("模拟运行成功")
			}
			if components.ListRow(c.Key("item"), item) {
				g.selected = item.Title
			}
			label := tr("运行 ") + item.Title
			if item.Icon == "pause.circle" {
				label += tr("（预览中已禁用）")
			}
			if components.IconButton(c.Key("run"), "play.fill", label, item.Icon == "pause.circle").Clicked() {
				g.ran = true
			}
		})
		ui.Divider(c.Key(item.Title + "-line"))
	}
}

func (g *componentGallery) dataTable(c *ui.Context) {
	if components.SegmentedChoice(c.Key("count"), tr("行数"), []string{tr("30 行"), tr("1 行"), tr("空表")}, &g.rowCount) || g.table == nil {
		g.table = newMockup()
		g.table.page = tasksPage
		switch g.rowCount {
		case 0:
			for i := 3; i < 30; i++ {
				object := g.table.objects[i%3]
				object.ID = fmt.Sprintf("preview-%d", i+1)
				object.Title = fmt.Sprintf(tr("订单 %02d · 核对退款、入账和通知记录并归档异常"), i+1)
				g.table.objects = append(g.table.objects, object)
			}
		case 1:
			g.table.objects = g.table.objects[:1]
		case 2:
			g.table.objects = nil
		}
	}
	ui.Scroll(c.Key("table-preview")).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() { g.table.tasks(c.Key("task-table")) })
	})
}

func (g *componentGallery) inspector(c *ui.Context) {
	if components.SegmentedChoice(c.Key("writeback"), tr("回写场景"), []string{tr("待确认"), tr("冲突"), tr("待核对")}, &g.writebackState) || g.detail == nil {
		g.detail = newMockup()
		g.detail.page = tasksPage
		g.detail.openTask(0)
		g.detail.mutation.Status = []string{"queued", "conflict", "unknown"}[g.writebackState]
	}
	g.detail.win = g.window
	if g.detail.inspector {
		g.detail.inspectorPane(c.Key("inspector"), 300)
	} else if components.Action(c.Key("open"), tr("打开任务详情")).Clicked() {
		g.detail.openTask(0)
	}
}

func (g *componentGallery) conversation(c *ui.Context) {
	ui.Scroll(c.Key("messages")).Grow(1).FillWidth().TrackScroll(&g.scroll).Children(func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			components.AssistantMessage(c.Key("first"), "Apilot", "09:42", func() {
				ui.Text(c, tr("周五答复客户前，需要核对退款验收。"))
			})
			for i, question := range g.questions {
				components.ConversationTurn(c.Key(fmt.Sprintf("turn-%d", i)), question, tr("验收仍在进行。"), func() {
					for _, source := range []string{"客户会议.md › 跟进事项", "支付改造.md › 验收标准"} {
						components.Muted(c.Key(source), tr(source))
					}
				})
			}
		})
	})
	if question := components.Composer(c.Key("composer"), &g.draft, components.ComposerLabels{
		Input: tr("追问"), Placeholder: tr("追问验收进展…"), Send: tr("发送"),
	}); question != "" {
		g.questions = append(g.questions, question)
		g.draft = ""
		g.scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
	}
}

type catalogEntry struct{ group, name, source, uses string }
type catalogState struct {
	offsets         map[string]*ui.ScrollState
	query           string
	current, filter int
	marks           map[int]int
	reveal          bool
	sample          catalogSample
}
type catalogSample struct {
	value, choice, notice string
	on                    bool
	index, slot           int
	ratio                 float32
	list                  ui.ListState
	tables                map[string]*ui.ListState
}

func (g *componentGallery) pick(id int) {
	g.current = id
	g.reveal = true
	g.sample = catalogSample{slot: -1, ratio: 50, tables: map[string]*ui.ListState{}}
}
func (g *componentGallery) catalog(c *ui.Context) {
	if g.marks == nil {
		g.marks = map[int]int{}
		g.pick(0)
	}
	ui.Row(c.Key("tools")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		components.Search(c.Key("search"), &g.query, tr("搜索组件"), tr("名称、分类或文件")).Grow(1)
		components.SegmentedChoice(c.Key("filter"), tr("按标记筛选"), []string{tr("全部"), tr("仅未看"), tr("仅需改")}, &g.filter)
		count, fix := 0, 0
		for _, state := range g.marks {
			if state > 0 {
				count++
			}
			if state == 2 {
				fix++
			}
		}
		components.Muted(c.Key("progress"), fmt.Sprintf(tr("已看 %d / %d   需改 %d"), count, len(catalogItems), fix))
	})
	var ids []int
	pos := -1
	for i, item := range catalogItems {
		if g.filter == 1 && g.marks[i] != 0 || g.filter == 2 && g.marks[i] != 2 {
			continue
		}
		if !strings.Contains(strings.ToLower(strings.Join([]string{item.group, item.name, catalogLabels[item.name], item.source, item.uses}, " ")), strings.ToLower(strings.TrimSpace(g.query))) {
			continue
		}
		if i == g.current {
			pos = len(ids)
		}
		ids = append(ids, i)
	}
	if len(ids) == 0 {
		components.Muted(c.Key("empty"), tr("没有匹配的组件"))
		if components.Action(c.Key("all"), tr("查看全部")).AlignSelf(ui.Start).Clicked() {
			g.filter = 0
			g.query = ""
			c.Invalidate()
		}
		return
	}
	if pos < 0 {
		pos = 0
		for j, id := range ids {
			if id > g.current {
				pos = j
				break
			}
		}
		g.pick(ids[pos])
	}
	ui.Row(c.Key("panes")).FillWidth().Grow(1).MinHeight(0).Gap(16).Children(func() {
		ui.Scroll(c.Key("index")).Width(224).Shrink(0).FillHeight().Background(components.SidebarSurface(c.Theme())).Radius(10).Children(func() {
			ui.Column(c).FillWidth().Padding(8).Gap(3).Children(func() {
				last := ""
				for position, id := range ids {
					item := catalogItems[id]
					k := c.Key(id)
					if item.group != last {
						components.Muted(c.Key(item.group), item.group)
						last = item.group
					}
					icon := []string{"circle", "checkmark.circle.fill", "flag.fill"}[g.marks[id]]
					row := components.NavigationRow(k, tr, item.name, icon, false, g.current == id, nil)
					if g.current == id && g.reveal {
						row.ScrollIntoView()
						g.reveal = false
					}
					if row.Clicked() {
						g.pick(id)
						pos = position
						c.Invalidate()
					}
				}
			})
		})
		item := catalogItems[g.current]
		ui.Column(c.Key("detail")).Grow(1).MinWidth(0).FillHeight().Gap(12).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				components.Title(c.Key("name"), item.name).Grow(1)
				components.Muted(c.Key("position"), fmt.Sprintf("%d / %d", pos+1, len(ids)))
				if components.IconButton(c.Key("prev"), "chevron.left", tr("上一项"), pos == 0).Clicked() && pos > 0 {
					g.pick(ids[pos-1])
					c.Invalidate()
					return
				}
				if components.IconButton(c.Key("next"), "chevron.right", tr("下一项"), pos+1 == len(ids)).Clicked() && pos+1 < len(ids) {
					g.pick(ids[pos+1])
					c.Invalidate()
					return
				}
			})
			components.Muted(c.Key("source"), catalogLabels[item.name]+"  ·  "+item.source)
			ui.Divider(c)
			if g.offsets == nil {
				g.offsets = map[string]*ui.ScrollState{}
			}
			if g.offsets[item.name] == nil {
				g.offsets[item.name] = &ui.ScrollState{}
			}
			ui.Scroll(c.Key(item.name)).Grow(1).MinHeight(0).FillWidth().TrackScroll(g.offsets[item.name]).Children(func() {
				ui.Column(c.Key("body")).FillWidth().Gap(16).Padding(6).Children(func() {
					g.example(c.Key(item.name), item.name)
					if g.sample.notice != "" {
						components.Muted(c.Key("feedback"), g.sample.notice)
					}
					ui.Divider(c)
					components.Heading(c.Key("uses"), "引用文件")
					uses := item.uses
					if uses == "" {
						uses = "未检出直接引用"
					}
					components.DataText(c.Key("files"), uses).Wrap().Selectable()
				})
			})
			ui.Divider(c)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				mark := g.marks[g.current]
				if components.SegmentedChoice(c.Key("mark"), tr("盘点标记"), []string{tr("未看"), tr("已看"), tr("需改")}, &mark) {
					g.marks[g.current] = mark
					c.Invalidate()
				}
				ui.Spacer(c).Grow(1)
				if components.Action(c.Key("reset"), tr("重置示例")).Clicked() {
					g.pick(g.current)
					c.Invalidate()
				}
			})
		})
	})
}

func (g *componentGallery) example(c *ui.Context, name string) {
	s := &g.sample
	t := c.Theme()
	label := "核对退款记录"
	body := func() { components.Body(c.Key("content"), "支付项目的三条记录已同步。") }
	status := components.Status{Text: "已同步", Icon: "checkmark.circle.fill", Color: t.Success}
	clicked := false
	switch name {
	case "Heatmap":
		columns := make([]string, 24)
		for i := 0; i < 24; i += 3 {
			columns[i] = fmt.Sprintf("%02d", i)
		}
		dates := []string{"12/10", "12/11", "12/12", "12/13", "12/14", "12/15", "12/16"}
		cells := make([]components.HeatCell, 168)
		for i := 0; i < 162; i++ {
			value := (i*17 + i/24) % 9
			cells[i] = components.HeatCell{Label: fmt.Sprintf("%s %02d:00 · 同步 %d 次", dates[i/24], i%24, value), Fill: t.Surface.Mix(t.Success, float32(value+1)/10)}
		}
		if id := components.Heatmap(c, columns, dates, cells, s.slot); id >= 0 {
			if s.slot == id {
				s.slot = -1
				s.notice = ""
			} else {
				s.slot = id
				s.notice = cells[id].Label
			}
			c.Invalidate()
		}
	case "BarChart":
		components.BarChart(c, "同步次数", []components.ChartBar{{Label: "GitHub", Caption: "63", Value: 63}, {Label: "Obsidian", Caption: "28", Value: 28}})
	case "Metrics":
		components.Metrics(c, components.Metric{Label: "同步次数", Value: "72", Ink: t.Text}, components.Metric{Label: "成功率", Value: "98.6%", Ink: t.Success})
	case "StatusLabel":
		components.StatusLabel(c.Key(0), status)
		components.StatusLabel(c.Key(1), components.Status{Text: "等待授权", Icon: "clock", Color: t.Warning})
		components.StatusLabel(c.Key(2), components.Status{Text: "同步失败", Icon: "exclamationmark.circle.fill", Color: t.Danger})
	case "SegmentedChoice":
		components.SegmentedChoice(c, "状态", []string{"全部", "待处理", "已完成"}, &s.index)
	case "ViewStrip", "ScrollableViewStrip":
		items := []components.ViewItem{{ID: "all", Title: "全部任务"}, {ID: "mine", Title: "分配给我"}, {ID: "watch", Title: "关注中"}}
		if s.choice == "" {
			s.choice = "all"
		}
		chosen := ""
		if name == "ViewStrip" {
			chosen = components.ViewStrip(c, items, s.choice)
		} else {
			chosen = components.ScrollableViewStrip(c, items, s.choice, false)
		}
		if chosen != "" {
			s.choice = chosen
			c.Invalidate()
		}
	case "NavigationRow":
		clicked = components.NavigationRow(c, tr, "连接", "link", false, s.on, nil).Clicked()
	case "SelectionFeedback", "CollectionFeedback", "BoardCard":
		b := ui.ButtonBase(c).Label(label).FillWidth().Height(48).Center().Selected(s.on)
		switch name {
		case "SelectionFeedback":
			components.SelectionFeedback(c, b, s.on)
		case "CollectionFeedback":
			components.CollectionFeedback(c, b, s.on)
		default:
			components.BoardCard(c, b, s.on)
		}
		b.Children(body)
		clicked = b.Clicked()
	case "Action", "Confirm", "Destructive", "SoftButton", "FilterButton", "IconButton", "IconToggle":
		ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			for i := 0; i < 2; i++ {
				k := c.Key(i)
				var b ui.Element
				switch name {
				case "Action":
					b = components.Action(k, "取消")
				case "Destructive":
					b = components.Destructive(k, "确认删除")
				case "Confirm":
					b = components.Confirm(k, "保存")
				case "SoftButton":
					b = components.SoftButton(k, "slider.horizontal.3", "管理连接", s.on)
				case "FilterButton":
					b = components.FilterButton(k, "tag", "标签", s.on)
				case "IconButton":
					b = components.IconButton(k, "pencil", "编辑", i == 1)
				case "IconToggle":
					b = components.IconToggle(k, "star", "关注", s.on)
				}
				if b.Disabled(i == 1).Clicked() {
					clicked = true
				}
			}
		})
	case "TextAction":
		clicked = components.TextAction(c, "查看任务详情")
	case "Search":
		components.Search(c, &s.value, "搜索任务", "搜索任务").FillWidth()
	case "TextField":
		components.TextField(c, "标题", &s.value)
	case "LabeledField":
		components.LabeledField(c, "模型名称", &s.value, false, false)
	case "InputRow":
		components.InputRow(c, "任务名称", &s.value, label)
	case "FieldArea":
		components.FieldArea(c, "说明", &s.value, "输入执行说明")
	case "ToggleRow":
		components.ToggleRow(c, "完成后通知", &s.on)
	case "IconToggleRow":
		components.IconToggleRow(c, "GitHub", &s.on, "link", "v1.0")
	case "SelectRow":
		if s.choice == "" {
			s.choice = "每天"
		}
		components.SelectRow(c, "频率", "选择频率", &s.choice, []string{"每天", "每周", "每月"})
	case "ShortcutRow":
		components.ShortcutRow(c, "打开组件目录", "⌘ ⇧ G")
	case "LabelChoices":
		components.LabelChoices(c, []string{"ops", "refund", "docs"}, func(v string) bool { return s.choice == v }, func(v string) {
			if s.choice == v {
				s.choice = ""
			} else {
				s.choice = v
			}
			c.Invalidate()
		})
	case "ListRow":
		clicked = components.ListRow(c, components.ListItem{Title: label, Subtitle: "今天 09:30", Icon: "clock", Status: status, Selected: s.on})
	case "DataRow":
		b := components.DataRow(c, label, label, 32, s.on)
		b.Children(body)
		clicked = b.Clicked()
	case "SortHeader":
		clicked = components.SortHeader(c, "截止日期", "切换排序", 160, true, s.on).Clicked()
	case "TableHeights":
		h, r := components.TableHeights(t)
		components.DataText(c, fmt.Sprintf("表头 %.1f pt    数据行 %.1f pt", h, r))
	case "DataTable", "GroupedTables":
		rows := []components.TableRow{{ID: "one", Title: label, Cells: []string{label, "待处理"}}, {ID: "two", Title: "同步账单", Cells: []string{"同步账单", "已完成"}}}
		ui.Column(c).Height(210).FillWidth().Children(func() {
			var result components.TableInteraction
			if name == "DataTable" {
				result = components.DataTable(c, &s.list, taskColumns[:2], rows, s.choice, false)
			} else {
				result = components.GroupedTables(c, &s.list, s.tables, taskColumns[:2], []components.TableGroup{{ID: "today", Title: "今天", Rows: rows}}, s.choice, false, false).TableInteraction
			}
			if result.SelectedID != "" {
				s.choice = result.SelectedID
			}
		})
	case "BoardLane":
		components.BoardLane(c).FillWidth().Padding(12).Children(body)
	case "Tag":
		components.Tag(c, "支付")
	case "CategoryTag":
		ui.Row(c).Gap(6).Children(func() {
			for _, v := range []string{"ops", "refund", "payments/ops", "documentation"} {
				components.CategoryTag(c.Key(v), v, v)
			}
		})
	case "KeyValueTag":
		components.KeyValueTag(c, "project", "apilot")
	case "PropertyRow":
		components.PropertyRow(c, "经办人", "Alex")
	case "PropertyGrid":
		components.PropertyGrid(c, []components.Property{{ID: "owner", Title: "经办人", Value: "Alex"}, {ID: "due", Title: "截止日期", Value: "周五"}}, 2)
	case "ActivityRow":
		components.ActivityRow(c, "09:42", "已完成同步")
	case "MessageInput":
		clicked, _ = components.MessageInput(c, &s.value, false, "消息", "输入消息", "发送")
	case "Composer":
		if answer := components.Composer(c, &s.value, components.ComposerLabels{Input: "追问", Placeholder: "输入问题", Send: "发送"}); answer != "" {
			s.notice = answer
			s.value = ""
		}
	case "UserMessage":
		components.UserMessage(c, label)
	case "AssistantMessage":
		components.AssistantMessage(c, "Apilot", "09:42", body)
	case "ChatReply":
		components.ChatReply(c, "Apilot", "09:42", body)
	case "ConversationTurn":
		components.ConversationTurn(c, label, "退款待确认。", body)
	case "ChatTurn":
		components.ChatTurn(c, label, "退款待确认。", body)
	case "DocumentTitle":
		components.DocumentTitle(c, label)
	case "Title":
		components.Title(c, label)
	case "Heading":
		components.Heading(c, label)
	case "SectionHeading":
		components.SectionHeading(c, "tray", label)
	case "Body":
		body()
	case "DataText":
		components.DataText(c, label)
	case "Muted":
		components.Muted(c, label)
	case "Symbol":
		ui.Row(c).Gap(16).Children(func() {
			for _, icon := range []string{"clock", "gearshape", "sparkles", "tag", "star", "magnifyingglass"} {
				components.Symbol(c.Key(icon), icon, t.Accent)
			}
		})
	case "Panel":
		components.Panel(c, body)
	case "Group":
		components.Group(c, "任务", body)
	case "ContentSection":
		components.ContentSection(c, "来源", body)
	case "PopupBody":
		components.PopupBody(c).Children(body)
	case "DialogBody":
		components.DialogBody(c, 320).Children(body)
	case "ScrollPane":
		ui.Column(c).FillWidth().Height(176).Children(func() {
			components.Heading(c.Key("pinned"), "最近同步")
			components.ScrollPane(c.Key("scroll"), nil, 8, func() {
				for i := 0; i < 20; i++ {
					components.DataText(c.Key(i), fmt.Sprintf("GitHub · %02d:00", i))
				}
			})
		})
	case "WindowBody":
		ui.Column(c).Height(170).FillWidth().Children(func() { components.WindowBody(c).Children(body) })
	case "Editor":
		ui.Column(c).Height(240).FillWidth().Children(func() {
			components.Editor(c, tr, "编辑任务", &s.notice, body, func() { s.notice = "取消" }, func() { s.notice = "保存" })
		})
	case "Inspector":
		ui.Row(c).FillWidth().Height(250).Children(func() {
			components.Inspector(c, components.InspectorOptions{Title: label, DetailID: "example", CloseLabel: "关闭"}, func() { s.notice = "关闭" }, body)
		})
	case "SplitShare", "AdaptiveSplit":
		ui.Column(c).FillWidth().Height(140).Children(func() {
			w, _ := c.Size()
			components.AdaptiveSplit(c, false, &s.ratio, w-288, 80, 80, 50, func() { components.DataText(c.Key("left"), "任务列表") }, body)
			components.Muted(c.Key("ratio"), fmt.Sprintf("%.1f%%", components.SplitShare(s.ratio, w-288, 80, 80)))
		})
	case "SidebarSurface":
		ui.Column(c).FillWidth().Padding(24).Background(components.SidebarSurface(t)).Children(body)
	case "ApplyTheme":
		components.ApplyTheme(c)
		for _, v := range []struct {
			name string
			ink  ui.Color
		}{{"Accent", t.Accent}, {"Selection", t.Selection}, {"Text", t.Text}, {"TextMuted", t.TextMuted}, {"Success", t.Success}, {"Warning", t.Warning}, {"Danger", t.Danger}} {
			k := c.Key(v.name)
			ui.Row(k).Gap(10).AlignItems(ui.Center).Children(func() { ui.Box(k).Size(48, 24).Radius(6).Background(v.ink); components.DataText(k, v.name) })
		}
	default:
		panic("missing component example: " + name)
	}
	if clicked {
		s.on = !s.on
		s.notice = "已操作 · " + name
		c.Invalidate()
	}
}

var catalogLabels = map[string]string{
	"ScrollPane":          "独立滚动区",
	"Heatmap":             "热力图",
	"BarChart":            "柱状图",
	"Metrics":             "指标条",
	"StatusLabel":         "状态标签",
	"SegmentedChoice":     "分段选择",
	"ScrollableViewStrip": "滚动页签",
	"ViewStrip":           "页签",
	"NavigationRow":       "导航行",
	"SelectionFeedback":   "选中反馈",
	"CollectionFeedback":  "集合选中反馈",
	"Action":              "次操作按钮",
	"Confirm":             "确认按钮",
	"Destructive":         "危险操作确认",
	"SoftButton":          "柔彩按钮",
	"FilterButton":        "筛选按钮",
	"IconButton":          "图标按钮",
	"IconToggle":          "图标开关",
	"TextAction":          "文字链接",
	"Search":              "搜索框",
	"TextField":           "文本框",
	"LabeledField":        "带标签输入框",
	"InputRow":            "输入行",
	"FieldArea":           "多行输入",
	"ToggleRow":           "开关行",
	"IconToggleRow":       "图标开关行",
	"SelectRow":           "下拉选择行",
	"ShortcutRow":         "快捷键行",
	"LabelChoices":        "标签多选",
	"ListRow":             "列表行",
	"DataRow":             "数据行",
	"SortHeader":          "排序表头",
	"DataTable":           "数据表格",
	"GroupedTables":       "分组表格",
	"TableHeights":        "表格行高",
	"BoardLane":           "看板列",
	"BoardCard":           "看板卡片",
	"Tag":                 "标签",
	"CategoryTag":         "分类标签",
	"KeyValueTag":         "键值标签",
	"PropertyRow":         "属性行",
	"PropertyGrid":        "属性网格",
	"ActivityRow":         "活动记录",
	"MessageInput":        "消息输入",
	"Composer":            "消息编辑器",
	"UserMessage":         "用户消息",
	"AssistantMessage":    "助理消息",
	"ChatReply":           "对话回复",
	"ConversationTurn":    "问答轮次",
	"ChatTurn":            "聊天轮次",
	"DocumentTitle":       "文档标题",
	"Title":               "页面标题",
	"Heading":             "分组标题",
	"SectionHeading":      "图标标题",
	"Body":                "正文",
	"DataText":            "数据文字",
	"Muted":               "辅助文字",
	"Symbol":              "系统图标",
	"Panel":               "面板",
	"Group":               "分组",
	"ContentSection":      "内容区",
	"WindowBody":          "窗口容器",
	"PopupBody":           "浮层",
	"DialogBody":          "对话框",
	"Editor":              "编辑器",
	"Inspector":           "详情面板",
	"AdaptiveSplit":       "自适应分栏",
	"SplitShare":          "分栏比例",
	"ApplyTheme":          "主题色",
	"SidebarSurface":      "侧栏底色",
}

// Generated catalog index
var catalogItems = []catalogEntry{
	{"图表与指标", "Heatmap", "metric_chart.go:41", "workbench/sync_overview"},
	{"图表与指标", "BarChart", "metric_chart.go:11", "workbench/usage"},
	{"图表与指标", "Metrics", "workbench.go:47", "workbench/sync_overview  ·  workbench/usage"},
	{"图表与指标", "StatusLabel", "controls.go:58", "workbench/connector_connections  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_details  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/new_task  ·  workbench/preferences  ·  workbench/sync_overview  ·  workbench/task_list_discovery_ui  ·  workbench/task_operations  ·  workbench/task_query_controls  ·  workbench/task_query_syntax  ·  workbench/usage  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/collection"},
	{"导航与选择", "SegmentedChoice", "workspace.go:10", "workbench/debug  ·  workbench/mock_issue_list  ·  workbench/preferences  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/task_detail_tabs  ·  workbench/task_list_discovery_ui  ·  workbench/task_panels  ·  workbench/usage  ·  bootstrap  ·  forms  ·  observers"},
	{"导航与选择", "ScrollableViewStrip", "workspace.go:55", "workbench/sync_overview  ·  workbench/task_views"},
	{"导航与选择", "ViewStrip", "workspace.go:51", ""},
	{"导航与选择", "NavigationRow", "workbench.go:117", "workbench/workbench"},
	{"导航与选择", "SelectionFeedback", "soft.go:16", "workbench/conversation_view  ·  workbench/now_chat  ·  workbench/task_query_results_ui  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/controls  ·  components/soft  ·  components/workbench"},
	{"导航与选择", "CollectionFeedback", "soft.go:36", "workbench/mock_issue_list  ·  workbench/task_query_results_ui  ·  components/collection  ·  components/soft  ·  components/workbench"},
	{"按钮与操作", "Action", "workbench.go:25", "workbench/connector_config_form  ·  workbench/connector_config_json  ·  workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_details  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/debug  ·  workbench/delegation_provider  ·  workbench/delegation_ui  ·  workbench/layout  ·  workbench/live_assistant  ·  workbench/new_task  ·  workbench/preferences  ·  workbench/task_detail_fields  ·  workbench/task_detail_tabs  ·  workbench/task_labels  ·  workbench/task_list_discovery_ui  ·  workbench/task_operations  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_query_results_ui  ·  workbench/task_query_syntax  ·  workbench/task_search  ·  workbench/usage  ·  workbench/workbench  ·  components/workbench  ·  bootstrap  ·  cli_install_darwin  ·  forms  ·  observers"},
	{"按钮与操作", "Confirm", "workbench.go:28", "workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/delegation_provider  ·  workbench/delegation_ui  ·  workbench/new_task  ·  workbench/preferences  ·  workbench/task_detail_fields  ·  workbench/task_labels  ·  workbench/task_list_discovery_ui  ·  workbench/task_operations  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_views  ·  workbench/workbench  ·  components/workbench  ·  bootstrap  ·  cli_install_darwin  ·  forms  ·  observers  ·  preferences"},
	{"按钮与操作", "Destructive", "workbench.go:37", "workbench/connectors  ·  workbench/conversation_view  ·  workbench/delegation_provider  ·  workbench/task_query_fields_ui"},
	{"按钮与操作", "SoftButton", "soft.go:73", "workbench/conversation_view  ·  workbench/mock_project_view  ·  workbench/sync_overview  ·  workbench/task_query_controls  ·  components/soft"},
	{"按钮与操作", "FilterButton", "soft.go:65", "workbench/mock_issue_list  ·  workbench/sync_overview  ·  workbench/task_list_discovery_ui  ·  workbench/task_query_controls  ·  components/workspace"},
	{"按钮与操作", "IconButton", "controls.go:13", "workbench/connector_connections  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/delegation_ui  ·  workbench/layout  ·  workbench/now_chat  ·  workbench/now_reviews  ·  workbench/scheduled_tasks  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/task_detail_fields  ·  workbench/task_detail_tabs  ·  workbench/task_labels  ·  workbench/task_list_discovery_ui  ·  workbench/task_metadata  ·  workbench/task_operations  ·  workbench/task_page  ·  workbench/task_pagination  ·  workbench/task_query_controls  ·  workbench/task_query_results_ui  ·  workbench/task_state  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/inspector  ·  bootstrap  ·  observers"},
	{"按钮与操作", "IconToggle", "controls.go:18", "workbench/debug  ·  workbench/delegation_ui  ·  workbench/layout  ·  workbench/task_board  ·  workbench/task_page  ·  workbench/task_query_controls  ·  workbench/task_views  ·  workbench/workbench"},
	{"按钮与操作", "TextAction", "conversation.go:25", "workbench/now_chat  ·  workbench/task_page"},
	{"输入与表单", "Search", "workbench.go:185", "workbench/commands  ·  workbench/conversation_view  ·  workbench/preferences  ·  workbench/task_labels  ·  workbench/task_list_discovery_ui  ·  workbench/task_query_controls"},
	{"输入与表单", "TextField", "workspace.go:114", "workbench/connector_config_form  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/task_operations  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui"},
	{"输入与表单", "LabeledField", "workbench.go:169", "workbench/delegation_provider"},
	{"输入与表单", "InputRow", "workbench.go:84", ""},
	{"输入与表单", "FieldArea", "workbench.go:163", ""},
	{"输入与表单", "ToggleRow", "workbench.go:15", ""},
	{"输入与表单", "IconToggleRow", "workbench.go:223", "components/workbench"},
	{"输入与表单", "SelectRow", "workbench.go:242", ""},
	{"输入与表单", "ShortcutRow", "workbench.go:235", "workbench/commands"},
	{"输入与表单", "LabelChoices", "workspace.go:152", "workbench/task_labels"},
	{"列表与看板", "ListRow", "collection.go:17", "workbench/commands  ·  workbench/scheduled_tasks  ·  bootstrap"},
	{"列表与看板", "DataRow", "workbench.go:188", "workbench/sync_overview  ·  workbench/task_list_discovery_ui"},
	{"列表与看板", "SortHeader", "workbench.go:193", "workbench/task_list_discovery_ui"},
	{"列表与看板", "DataTable", "collection.go:76", "components/collection"},
	{"列表与看板", "GroupedTables", "collection.go:149", "workbench/task_views"},
	{"列表与看板", "TableHeights", "collection.go:69", "workbench/task_pagination  ·  components/collection"},
	{"列表与看板", "BoardLane", "soft.go:112", "workbench/task_board  ·  workbench/task_query_results_ui"},
	{"列表与看板", "BoardCard", "soft.go:116", "workbench/task_board  ·  workbench/task_query_results_ui"},
	{"标签与属性", "Tag", "workspace.go:148", "workbench/task_labels  ·  workbench/task_metadata"},
	{"标签与属性", "CategoryTag", "soft.go:106", "workbench/mock_issue_list  ·  workbench/task_list_discovery_ui  ·  workbench/task_views  ·  components/workspace"},
	{"标签与属性", "KeyValueTag", "workspace.go:162", "workbench/task_labels"},
	{"标签与属性", "PropertyRow", "workspace.go:95", "workbench/connector_task_details  ·  workbench/delegation_ui  ·  workbench/layout  ·  workbench/task_detail_fields  ·  workbench/task_page  ·  workbench/workbench"},
	{"标签与属性", "PropertyGrid", "workspace.go:128", "workbench/connector_scope_edit  ·  workbench/connector_task_details  ·  workbench/task_detail_query_properties  ·  workbench/task_query_fields_ui  ·  workbench/workbench"},
	{"标签与属性", "ActivityRow", "workspace.go:106", "workbench/connectors  ·  workbench/task_page"},
	{"对话", "MessageInput", "workbench.go:90", "components/conversation"},
	{"对话", "Composer", "conversation.go:57", "workbench/conversation_view  ·  workbench/live_assistant  ·  workbench/now_chat  ·  workbench/task_detail_tabs  ·  workbench/workbench"},
	{"对话", "UserMessage", "conversation.go:31", "workbench/conversation_view  ·  workbench/live_assistant  ·  components/conversation"},
	{"对话", "AssistantMessage", "conversation.go:9", "workbench/task_detail_tabs  ·  components/conversation"},
	{"对话", "ChatReply", "conversation.go:66", "workbench/conversation_view  ·  workbench/now_chat  ·  components/conversation"},
	{"对话", "ConversationTurn", "conversation.go:38", "workbench/task_detail_tabs  ·  workbench/workbench"},
	{"对话", "ChatTurn", "conversation.go:77", "workbench/conversation_view  ·  workbench/live_assistant  ·  workbench/now_chat"},
	{"文字与图标", "DocumentTitle", "workspace.go:102", "workbench/conversation_view  ·  workbench/task_page"},
	{"文字与图标", "Title", "type.go:5", "workbench/commands  ·  workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/new_task  ·  workbench/preferences  ·  workbench/sync_overview  ·  workbench/task_labels  ·  workbench/task_operations  ·  workbench/task_page  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_views  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  forms  ·  observers"},
	{"文字与图标", "Heading", "type.go:9", "workbench/connector_connections  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connectors  ·  workbench/delegation_ui  ·  workbench/now_chat  ·  workbench/now_reviews  ·  workbench/scheduled_tasks  ·  workbench/sync_overview  ·  workbench/task_detail_fields  ·  workbench/task_labels  ·  workbench/task_page  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_query_results_ui  ·  workbench/task_search  ·  workbench/workbench  ·  components/collection  ·  components/controls  ·  components/workbench  ·  components/workspace"},
	{"文字与图标", "SectionHeading", "controls.go:45", "workbench/workbench  ·  workbench/workspace_chrome  ·  components/metric_chart  ·  components/workbench"},
	{"文字与图标", "Body", "type.go:13", "workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_details  ·  workbench/connector_task_edit  ·  workbench/conversation_view  ·  workbench/now_chat  ·  workbench/task_detail_tabs  ·  workbench/task_page  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/workbench  ·  components/conversation"},
	{"文字与图标", "DataText", "type.go:17", "workbench/connector_mapping  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/layout  ·  workbench/mock_issue_list  ·  workbench/mock_project_view  ·  workbench/now_chat  ·  workbench/now_reviews  ·  workbench/preferences  ·  workbench/scheduled_tasks  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/task_list_discovery_ui  ·  workbench/task_navigation  ·  workbench/task_page  ·  workbench/task_query_results_ui  ·  workbench/task_views  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/collection  ·  components/conversation  ·  components/metric_chart  ·  components/soft  ·  components/workbench  ·  components/workspace"},
	{"文字与图标", "Muted", "controls.go:36", "workbench/commands  ·  workbench/connector_config_form  ·  workbench/connector_config_json  ·  workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_details  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/delegation_provider  ·  workbench/delegation_ui  ·  workbench/live_assistant  ·  workbench/mock_project_view  ·  workbench/new_task  ·  workbench/now_chat  ·  workbench/now_reviews  ·  workbench/preferences  ·  workbench/scheduled_tasks  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/task_detail_fields  ·  workbench/task_detail_tabs  ·  workbench/task_labels  ·  workbench/task_list_discovery_ui  ·  workbench/task_metadata  ·  workbench/task_operations  ·  workbench/task_page  ·  workbench/task_pagination  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_query_results_ui  ·  workbench/task_query_syntax  ·  workbench/task_search  ·  workbench/task_views  ·  workbench/usage  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/conversation  ·  components/inspector  ·  components/workbench  ·  components/workspace"},
	{"文字与图标", "Symbol", "controls.go:8", "workbench/connector_logo  ·  workbench/now_chat  ·  workbench/now_reviews  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/task_list_discovery_ui  ·  workbench/task_navigation  ·  workbench/task_query_controls  ·  workbench/task_query_results_ui  ·  workbench/task_state  ·  workbench/task_views  ·  workbench/workbench  ·  workbench/workspace_chrome  ·  components/collection  ·  components/controls  ·  components/conversation  ·  components/soft  ·  components/workbench"},
	{"容器与布局", "ScrollPane", "workbench.go:252", "workbench/connectors  ·  workbench/sync_overview  ·  workbench/task_board  ·  workbench/usage"},
	{"容器与布局", "Panel", "controls.go:40", "workbench/delegation_ui  ·  workbench/scheduled_tasks  ·  workbench/workbench  ·  components/metric_chart  ·  components/workbench"},
	{"容器与布局", "Group", "workbench.go:9", "workbench/preferences"},
	{"容器与布局", "ContentSection", "workspace.go:87", "workbench/task_detail_tabs  ·  workbench/task_page"},
	{"容器与布局", "WindowBody", "workbench.go:160", "components/workbench  ·  forms  ·  observers"},
	{"容器与布局", "PopupBody", "workbench.go:157", "workbench/debug  ·  workbench/layout  ·  workbench/task_list_discovery_ui"},
	{"容器与布局", "DialogBody", "workbench.go:18", "workbench/commands  ·  workbench/connector_connections  ·  workbench/connector_mapping  ·  workbench/connector_scope_edit  ·  workbench/connector_sync_ui  ·  workbench/connector_task_edit  ·  workbench/connectors  ·  workbench/conversation_view  ·  workbench/new_task  ·  workbench/task_labels  ·  workbench/task_operations  ·  workbench/task_page  ·  workbench/task_query_controls  ·  workbench/task_query_fields_ui  ·  workbench/task_views  ·  workbench/workspace_chrome"},
	{"容器与布局", "Editor", "workbench.go:63", ""},
	{"容器与布局", "Inspector", "inspector.go:13", "workbench/task_page  ·  workbench/workbench"},
	{"容器与布局", "AdaptiveSplit", "adaptive_split.go:15", "workbench/layout"},
	{"容器与布局", "SplitShare", "adaptive_split.go:6", "workbench/layout  ·  components/adaptive_split"},
	{"主题", "ApplyTheme", "theme.go:6", "workbench/debug  ·  workbench/preferences  ·  workbench/workbench  ·  components/workbench  ·  forms  ·  observers"},
	{"主题", "SidebarSurface", "soft.go:10", "workbench/preferences  ·  workbench/sync_overview  ·  workbench/workbench  ·  components/soft  ·  components/workbench"},
}
