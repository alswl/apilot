package workbench

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

type conversationTestTransport func(*http.Request) (*http.Response, error)

func (f conversationTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func conversationTestResponse(out any) *http.Response {
	w := httptest.NewRecorder()
	_ = json.NewEncoder(w).Encode(out)
	return w.Result()
}

func newConversationTestModel(api *conversationRemote) *mockup {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.conversations.api, m.conversations.clientID = api, common.ID()
	m.delegation.provider = common.WorkbenchBYOKStatus{
		State: "configured", ConfigVersion: "v1", Provider: "fixture", Model: "fixture-model",
	}
	m.page = nowPage
	return m
}

func TestStoredConversationLibraryAndKeyboard(t *testing.T) {
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })
	for _, english := range []bool{true, false} {
		t.Run(fmt.Sprint(english), func(t *testing.T) {
			englishUI.Store(english)
			title := strings.Repeat("Synthetic repeated title ", 5)
			one := common.WorkbenchConversation{ID: "one", Context: "workbench", Title: title, UpdatedAt: 2}
			two := common.WorkbenchConversation{ID: "two", Context: "workbench", Title: title, UpdatedAt: 1}
			deleted := map[string]bool{}
			api := &conversationRemote{client: &http.Client{Transport: conversationTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("context") != "workbench" {
					t.Fatal("workbench sent a foreign context")
				}
				id := strings.TrimPrefix(r.URL.Path, conversationPath)
				if r.Method == http.MethodDelete {
					deleted[strings.TrimPrefix(id, "/")] = true
					return conversationTestResponse(struct{}{}), nil
				}
				if id == "" {
					var items []common.WorkbenchConversation
					for _, row := range []common.WorkbenchConversation{one, two} {
						if !deleted[row.ID] && (r.URL.Query().Get("q") == "" || r.URL.Query().Get("q") == row.ID) {
							items = append(items, row)
						}
					}
					return conversationTestResponse(map[string]any{"items": items}), nil
				}
				row := one
				if id == "/two" {
					row = two
				}
				return conversationTestResponse(common.WorkbenchConversationDetail{
					Conversation: row, Turns: []common.WorkbenchConversationTurn{{Sequence: 1, Question: "Question " + row.ID, Reply: "Reply " + row.ID}},
				}), nil
			})}}
			m := newConversationTestModel(api)
			view := ui.NewTester(m.view, 680, 580)
			view.Frame()
			if !view.HasText("Reply one") {
				t.Fatal("recent selection did not load its saved transcript")
			}
			click(t, view, tr("所有会话"))
			view.Frame()
			if !view.Focused(tr("搜索会话")) {
				t.Fatal("the library should focus its search field")
			}
			view.Type("two")
			view.Frame()
			if len(m.conversationGroup(workbenchConversationScope).search.items) != 1 {
				t.Fatal("the library did not request its search from Core")
			}
			first := m.conversationGroup(workbenchConversationScope).active
			first.thread.draft = "Unsent first draft"
			label := fmt.Sprintf(tr("从会话库删除：%s"), title)
			click(t, view, label)
			view.Frame()
			if !view.Focused(tr("取消")) {
				t.Fatal("delete must give initial focus to Cancel")
			}
			view.Key(0, ui.KeyEscape)
			view.Frame()
			if deleted["two"] || !view.Focused(label) || m.nowQuery != "" {
				t.Fatal("Escape did not keep the row and restore its invoking control")
			}
			click(t, view, fmt.Sprintf(tr("打开会话：%s"), title))
			view.Frame()
			group := m.conversationGroup(workbenchConversationScope)
			if group.active.meta.ID != "two" || !view.HasText("Reply two") {
				t.Fatalf("duplicate title selected ID %q, library=%v, texts=%v", group.active.meta.ID, m.nowLibraryOpen, view.Texts())
			}
			click(t, view, tr("所有会话"))
			view.Frame()
			click(t, view, label, tr("确认删除"))
			view.Frame()
			if group.active != first || first.thread.draft != "Unsent first draft" {
				t.Fatal("switching and removing the other conversation lost the draft")
			}
			if !deleted["two"] || !m.nowLibraryOpen || group.query != "two" || !view.Focused(tr("搜索会话")) {
				t.Fatalf("confirmed delete: deleted=%v library=%v query=%q focused=%v", deleted, m.nowLibraryOpen, group.query, view.Focused(tr("搜索会话")))
			}
			reopened := newConversationTestModel(api)
			again := ui.NewTester(reopened.view, 860, 580)
			again.Frame()
			if reopened.conversationGroup(workbenchConversationScope).active.meta.ID != "one" || !again.HasText("Reply one") {
				t.Fatal("new workbench restored the deleted selection or lost the retained reply")
			}
		})
	}
}

func TestStoredTaskConversationAndIndependentDialog(t *testing.T) {
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })
	englishUI.Store(true)
	var lastSend common.WorkbenchConversationSend
	api := &conversationRemote{client: &http.Client{Transport: conversationTestTransport(func(r *http.Request) (*http.Response, error) {
		task := r.URL.Query().Get("task_id")
		if r.URL.Query().Get("context") != "task" || task == "" {
			t.Fatal("task assistant did not use its own context")
		}
		row := common.WorkbenchConversation{ID: "conversation-" + task, Context: "task", TaskID: task}
		if strings.HasSuffix(r.URL.Path, "/requests") {
			if err := json.NewDecoder(r.Body).Decode(&lastSend); err != nil {
				t.Fatal(err)
			}
			return conversationTestResponse(common.WorkbenchConversationRequest{ID: lastSend.RequestID, Revision: 1, Status: "succeeded"}), nil
		}
		if r.URL.Path == conversationPath {
			return conversationTestResponse(map[string]any{"items": []common.WorkbenchConversation{row}}), nil
		}
		if lastSend.Message != "" {
			row.Title, row.Revision = "Authoritative Core title", 1
			return conversationTestResponse(common.WorkbenchConversationDetail{Conversation: row, Turns: []common.WorkbenchConversationTurn{
				{Sequence: 1, Question: lastSend.Message, Reply: "Reply for " + task},
			}}), nil
		}
		return conversationTestResponse(common.WorkbenchConversationDetail{Conversation: row}), nil
	})}}
	m := newConversationTestModel(api)
	m.objects = []sourceObject{
		{ID: "task-a", Kind: common.WorkbenchLocal, Title: "Same task name", State: "open"},
		{ID: "task-b", Kind: common.WorkbenchLocal, Title: "Same task name", State: "open"},
	}
	m.openTask(0)
	view := ui.NewTester(m.layoutTaskDetail, 640, 560)
	click(t, view, tr("助理"))
	view.Frame()
	if !view.HasText(tr("发送也允许同一模型使用首条消息的片段为会话命名一次。")) {
		t.Fatal("first send is missing its naming disclosure")
	}
	click(t, view, tr("助理消息"))
	view.Type("Synthetic task question")
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if lastSend.ExpectedRevision != 0 || lastSend.ClientID == "" || !lastSend.AllowTitleEgress || !lastSend.AllowEgress ||
		!view.HasText("Authoritative Core title") || !view.HasText("Reply for task-a") {
		t.Fatalf("task composer did not use the scoped Core send and authoritative response: %v", view.Texts())
	}
	m.objects[0].Title = "Renamed task"
	view.Frame()
	if !view.HasText("Reply for task-a") {
		t.Fatal("task rename changed conversation identity")
	}
	m.openTask(1)
	click(t, view, tr("助理"))
	view.Frame()
	if view.HasText("Reply for task-a") {
		t.Fatal("task conversation leaked across task IDs")
	}
	m.assistantThreadFor(1).dialogLive.turns = []assistantTurn{{question: "Toolbar", reply: "Process-only toolbar reply"}}
	m.assistantTaskID = "task-b"
	dialog := ui.NewTester(m.liveAssistantDialogContent, 580, 480)
	if !dialog.HasText("Process-only toolbar reply") || dialog.HasText("Reply for task-b") {
		t.Fatal("the toolbar dialog reused task detail history")
	}
}

func TestStoredConversationRenewsAndCancelsExactRequest(t *testing.T) {
	stop := make(chan struct{})
	var calls []string
	api := &conversationRemote{client: &http.Client{Transport: conversationTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method != http.MethodPost && (r.URL.Query().Get("client_id") != "owner" || r.URL.Query().Get("revision") != "5") {
			t.Fatal("lease and cancellation must use the exact owner and admitted revision")
		}
		run := common.WorkbenchConversationRequest{ID: "job", Revision: 5, Status: "running", LeaseUntil: time.Now().Add(time.Second).UnixMilli()}
		if r.Method == http.MethodPut {
			close(stop)
		}
		if r.Method == http.MethodDelete {
			run.Status = "cancelled"
		}
		return conversationTestResponse(run), nil
	})}}
	run, err := runStoredConversation(api, workbenchConversationScope, "exact", common.WorkbenchConversationSend{RequestID: "job", ClientID: "owner", ExpectedRevision: 4}, stop)
	if err != nil || run.Status != "cancelled" || len(calls) != 3 ||
		calls[1] != "PUT "+conversationPath+"/exact/requests/job/lease" ||
		calls[2] != "DELETE "+conversationPath+"/exact/requests/job" {
		t.Fatalf("unexpected stored request sequence: %v, %v, %v", calls, run, err)
	}
}

func TestStoredConversationUnixProfile(t *testing.T) {
	socket := os.Getenv("APILOT_UI309_SOCKET")
	if socket == "" {
		t.Skip("requires a disposable Core Unix socket and synthetic model")
	}
	profile, version, phase := os.Getenv("APILOT_UI309_PROFILE"), os.Getenv("APILOT_UI309_VERSION"), os.Getenv("APILOT_UI309_PHASE")
	if !filepath.IsAbs(profile) || !strings.HasPrefix(filepath.Base(profile), "profile.") || version == "" {
		t.Fatal("missing isolated Core fixture inputs")
	}
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })
	englishUI.Store(true)
	api := newConversationRemote(socket)
	m := newConversationTestModel(api)
	m.delegation.provider.ConfigVersion = version
	m.objects = []sourceObject{
		{ID: "one", Kind: common.WorkbenchLocal, Title: "Synthetic task one", State: "open"},
		{ID: "two", Kind: common.WorkbenchLocal, Title: "Synthetic task two", State: "open"},
	}
	work := ui.NewTester(m.view, 680, 580)
	work.Frame()
	workGroup := m.conversationGroup(workbenchConversationScope)
	send := func(view *ui.Tester, message string) {
		t.Helper()
		click(t, view, tr("助理消息"))
		view.Type(message)
		view.Key(0, ui.KeyEnter)
		view.Frame()
		if !view.HasText("Synthetic fixture reply") {
			t.Fatalf("missing saved controlled reply: %v", view.Texts())
		}
	}
	if phase == "seed" {
		send(work, "Synthetic workbench question")
		click(t, work, tr("新建会话"))
		send(work, "Synthetic disposable question")
		id := workGroup.active.meta.ID
		if err := os.WriteFile(filepath.Join(profile, "deleted-id"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		deleteLabel := fmt.Sprintf(tr("删除会话：%s"), workGroup.active.title())
		click(t, work, deleteLabel, tr("取消"))
		if d, err := api.detail(workbenchConversationScope, id, 0); err != nil || len(d.Turns) != 1 {
			t.Fatalf("cancel did not preserve the conversation: %v", err)
		}
		click(t, work, deleteLabel, tr("确认删除"))
		work.Frame()
		if !work.HasText("Synthetic workbench question") {
			t.Fatal("deleting the current conversation did not select a retained recent item")
		}
	} else if phase == "reopen" {
		if !work.HasText("Synthetic workbench question") || !work.HasText("Synthetic fixture reply") {
			t.Fatal("workbench transcript missing after process restart")
		}
		id, err := os.ReadFile(filepath.Join(profile, "deleted-id"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.detail(workbenchConversationScope, string(id), 0); err == nil || common.ProtocolError(err).Code != "NOT_FOUND" {
			t.Fatal("deleted ID reopened after restart")
		}
	} else {
		t.Fatalf("unknown fixture phase %q", phase)
	}
	m.openTask(0)
	task := ui.NewTester(func(c *ui.Context) {
		m.layoutTaskDetail(c.Key("detail"))
		m.storedConversationDeleteDialog(c.Key("modal"))
	}, 640, 560)
	click(t, task, tr("助理"))
	task.Frame()
	if phase == "seed" {
		send(task, "Synthetic task question")
	} else {
		if !task.HasText("Synthetic task question") || task.HasText("Synthetic workbench question") || !task.HasText("Synthetic conversation title") {
			t.Fatal("authoritative task transcript or title missing after process restart or shared across contexts")
		}
		scope := taskConversationScope(&m.objects[0])
		group := m.conversationGroup(scope)
		victim := group.active
		id := victim.meta.ID
		input := common.WorkbenchConversationSend{
			RequestID: common.ID(), ClientID: m.conversations.clientID, ExpectedRevision: victim.meta.Revision,
			Message: "Synthetic delayed reply", ConfigVersion: version, AllowEgress: true,
		}
		var admitted common.WorkbenchConversationRequest
		if err := api.call(http.MethodPost, "/"+id+"/requests", scope, nil, input, &admitted); err != nil || admitted.Status != "running" {
			t.Fatalf("unable to admit delayed reply: %v %v", admitted.Status, err)
		}
		deleteLabel := fmt.Sprintf(tr("删除会话：%s"), victim.title())
		click(t, task, deleteLabel, tr("取消"))
		task.Frame()
		if !task.Focused(deleteLabel) || group.active != victim {
			t.Fatal("task cancellation did not restore the invoking control and selection")
		}
		click(t, task, deleteLabel, tr("确认删除"))
		task.Frame()
		if !task.Focused(tr("助理消息")) || group.active == victim || len(victim.turns) != 0 {
			t.Fatal("task deletion did not clear the old content and focus its empty composer")
		}
		if err := os.WriteFile(filepath.Join(profile, "release-reply"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		query := url.Values{"client_id": {input.ClientID}, "revision": {fmt.Sprint(admitted.Revision)}}
		if err := api.call(http.MethodGet, "/"+id+"/requests/"+input.RequestID, scope, query, nil, &admitted); err == nil || common.ProtocolError(err).Code != "NOT_FOUND" {
			t.Fatal("late request remains addressable after deletion")
		}
		if rows, err := api.list(scope, "Synthetic", 0); err != nil || len(rows) != 0 {
			t.Fatal("deleted task history remains searchable")
		}
	}
	m.openTask(1)
	click(t, task, tr("助理"))
	task.Frame()
	if task.HasText("Synthetic task question") {
		t.Fatal("another task reopened the retained transcript")
	}
}
