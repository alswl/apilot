package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/integrations"
	"github.com/alswl/apilot/core/pkg/services"
)

type conversationFixture struct {
	t         *testing.T
	dir       string
	transport http.RoundTripper
	timeout   time.Duration
	service   *services.Service
	db        *dal.Store
	client    *http.Client
	closeAPI  func()
}

func (f *conversationFixture) open() {
	f.t.Helper()
	s, err := services.NewWithWorkbenchBYOKDependencies(f.dir, func(path string) (services.Store, error) {
		var err error
		f.db, err = dal.Open(path)
		return f.db, err
	}, services.BuiltinWorkbenchPluginRegistry(), services.ObsidianSyncOptions{}, services.WorkbenchGitHubDependencies{},
		services.WorkbenchBYOKDependencies{
			Credentials: integrations.NewWorkbenchCredentialFiles(f.dir),
			Transport:   f.transport, Timeout: f.timeout,
		})
	if err != nil {
		f.t.Fatal(err)
	}
	f.service = s
	socket := config.HTTPSocketPath(f.dir)
	api, err := listenWorkbenchHTTP(s, socket, f.dir)
	if err != nil {
		s.Close()
		f.t.Fatal(err)
	}
	f.closeAPI = api.close
	f.client = agentControlSocketClient(f.t, socket)
}

func (f *conversationFixture) close() {
	f.t.Helper()
	if f.service != nil {
		f.closeAPI()
		if err := f.service.Close(); err != nil {
			f.t.Error(err)
		}
		f.service = nil
	}
}

func (f *conversationFixture) call(method, path string, input any, status int, out any) []byte {
	f.t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			f.t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(f.t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://apilot"+workbenchConversationsPath+path, body)
	if err != nil {
		f.t.Fatal(err)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	if res.StatusCode != status {
		f.t.Fatalf("%s %s: got %d want %d: %s", method, path, res.StatusCode, status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			f.t.Fatal(err)
		}
	}
	return raw
}

func (f *conversationFixture) create(kind, task string) common.WorkbenchConversation {
	f.t.Helper()
	var c common.WorkbenchConversation
	f.call(http.MethodPost, "", workbenchConversationCreate{Context: kind, TaskID: task}, 200, &c)
	return c
}

func (f *conversationFixture) waitRequest(path, status string) {
	f.t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		var run common.WorkbenchConversationRequest
		f.call(http.MethodGet, path, nil, 200, &run)
		if run.Status == status {
			return
		}
		if run.Status != "running" {
			f.t.Fatalf("request status=%s code=%s; wanted %s", run.Status, run.Code, status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("request did not finish")
}

func syntheticConversationReply(text string) *http.Response {
	body := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\n", text)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestWorkbenchConversationUnixLifecycle(t *testing.T) {
	dir := t.TempDir()
	var chatCalls, titleCalls atomic.Int32
	long := strings.Repeat("题", 172) + "SYNTHETIC_NOT_TITLE"
	provider := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://fixture.example/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer synthetic-309" {
			t.Error("unexpected provider binding")
			return nil, errors.New("wrong fixture binding")
		}
		var payload struct {
			Model     string
			Messages  []common.AssistantMessage
			Tools     json.RawMessage
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		if len(payload.Messages) < 2 || payload.Model != "fixture-model" {
			t.Error("unexpected request frame")
			return nil, errors.New("bad fixture frame")
		}
		if strings.HasPrefix(payload.Messages[0].Content, "Write one short plain-text topic title") {
			titleCalls.Add(1)
			if len(payload.Messages) != 2 || len(payload.Tools) != 0 || payload.MaxTokens != 64 ||
				payload.Messages[1].Role != "user" || payload.Messages[1].Content != strings.Repeat("题", 170) {
				t.Error("title received more than the bounded first-message excerpt")
			}
			return syntheticConversationReply("合成主题"), nil
		}
		chatCalls.Add(1)
		return syntheticConversationReply("synthetic-309-reply"), nil
	})
	f := &conversationFixture{t: t, dir: dir, transport: provider}
	f.open()
	defer f.close()
	version, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{
		Provider: "fixture", Endpoint: "https://fixture.example/v1", Model: "fixture-model", Credential: "synthetic-309",
	})
	if err != nil {
		t.Fatal(err)
	}
	conn := common.WorkbenchConnection{ID: "local", Kind: common.WorkbenchLocal, Version: 1}
	if err := f.db.SaveWorkbench(conn, false); err != nil {
		t.Fatal(err)
	}
	tasks := []common.WorkbenchTask{
		{ID: "one", ConnectionID: "local", Kind: common.WorkbenchLocal, SourceKey: "stable-one", Title: "Same title", State: "open"},
		{ID: "two", ConnectionID: "local", Kind: common.WorkbenchLocal, SourceKey: "stable-two", Title: "Same title", State: "open"},
	}
	now := time.Now()
	if err := f.db.RecordWorkbench(conn, nil, nil, tasks, &now); err != nil {
		t.Fatal(err)
	}
	hub, task := f.create("workbench", ""), f.create("task", "one")
	work := "?context=workbench"
	detail := "?context=task&task_id=one"
	send := common.WorkbenchConversationSend{RequestID: "first", ClientID: "client", Message: long,
		ConfigVersion: version.ConfigVersion, AllowEgress: true, AllowTitleEgress: true}
	for _, x := range []struct{ id, query string }{{hub.ID, work}, {task.ID, detail}} {
		f.call(http.MethodPost, "/"+x.id+"/requests"+x.query, send, 200, nil)
		f.call(http.MethodPost, "/"+x.id+"/requests"+x.query, send, 200, nil)
		f.waitRequest("/"+x.id+"/requests/first"+x.query+"&client_id=client&revision=1", "succeeded")
		var terminal common.WorkbenchConversationRequest
		f.call(http.MethodDelete, "/"+x.id+"/requests/first"+x.query+"&client_id=client&revision=1", nil, 200, &terminal)
		if terminal.Status != "succeeded" {
			t.Fatal("late cancellation changed a committed reply")
		}
		until := time.Now().Add(3 * time.Second)
		for {
			var got common.WorkbenchConversationDetail
			f.call(http.MethodGet, "/"+x.id+x.query, nil, 200, &got)
			if !got.Conversation.TitlePending {
				if len(got.Turns) != 1 || got.Conversation.Title != "合成主题" || got.Turns[0].Question != long {
					t.Fatal("conversation did not save the canonical title and turn")
				}
				break
			}
			if time.Now().After(until) {
				t.Fatal("title did not complete")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	f.call(http.MethodGet, "/"+task.ID+"?context=task&task_id=two", nil, 404, nil)
	f.call(http.MethodGet, "/"+task.ID+work, nil, 404, nil)
	f.call(http.MethodGet, "/"+hub.ID+"/requests/first"+work+"&client_id=foreign&revision=1", nil, 404, nil)
	f.close()
	f.open()
	var retained common.WorkbenchConversationDetail
	f.call(http.MethodGet, "/"+task.ID+detail, nil, 200, &retained)
	if len(retained.Turns) != 1 || retained.Conversation.Title != "合成主题" {
		t.Fatal("restart lost the task conversation")
	}
	before := append([]common.WorkbenchTask(nil), tasks...)
	tasks[0].Title, tasks[0].SourceKey = "Renamed", "updated-source-key"
	if err := f.db.RecordWorkbench(conn, nil, before, tasks, &now); err != nil {
		t.Fatal(err)
	}
	f.call(http.MethodGet, "/"+task.ID+detail, nil, 200, nil)
	send.RequestID, send.ExpectedRevision, send.Message = "second", 1, "synthetic follow-up"
	f.call(http.MethodPost, "/"+hub.ID+"/requests"+work, send, 200, nil)
	f.waitRequest("/"+hub.ID+"/requests/second"+work+"&client_id=client&revision=2", "succeeded")
	if chatCalls.Load() != 3 || titleCalls.Load() != 2 {
		t.Fatalf("unexpected egress counts: chat %d title %d", chatCalls.Load(), titleCalls.Load())
	}
	f.call(http.MethodDelete, "/"+task.ID+detail, nil, 200, nil)
	f.call(http.MethodDelete, "/"+task.ID+detail, nil, 200, nil)
	f.close()
	f.open()
	f.call(http.MethodGet, "/"+task.ID+detail, nil, 404, nil)
	var found workbenchItems[common.WorkbenchConversation]
	f.call(http.MethodGet, detail+"&q=synthetic", nil, 200, &found)
	if len(found.Items) != 0 {
		t.Fatal("deleted task conversation remained searchable")
	}
	f.call(http.MethodGet, "/"+hub.ID+work, nil, 200, nil)
	other := &conversationFixture{t: t, dir: filepath.Join(dir, "different-profile"), transport: provider}
	other.open()
	defer other.close()
	other.call(http.MethodGet, "/"+hub.ID+work, nil, 404, nil)
}

func TestWorkbenchConversationCancelDeleteAndLateResults(t *testing.T) {
	type blocked struct {
		started chan struct{}
		release chan struct{}
	}
	reply := blocked{make(chan struct{}, 1), make(chan struct{})}
	title := blocked{make(chan struct{}, 1), make(chan struct{})}
	var calls atomic.Int32
	provider := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		var payload struct{ Messages []common.AssistantMessage }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		calls.Add(1)
		if strings.HasPrefix(payload.Messages[0].Content, "Write one short") {
			title.started <- struct{}{}
			<-title.release
			return syntheticConversationReply("late synthetic title"), nil
		}
		if payload.Messages[len(payload.Messages)-1].Content == "hold reply" {
			reply.started <- struct{}{}
			<-reply.release
		}
		return syntheticConversationReply("late synthetic reply"), nil
	})
	f := &conversationFixture{t: t, dir: t.TempDir(), transport: provider}
	f.open()
	defer f.close()
	defer func() {
		select {
		case <-reply.release:
		default:
			close(reply.release)
		}
		select {
		case <-title.release:
		default:
			close(title.release)
		}
	}()
	config, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{Endpoint: "https://fixture.example/v1", Model: "fixture-model", Credential: "synthetic-only"})
	if err != nil {
		t.Fatal(err)
	}
	a, b := f.create("workbench", ""), f.create("workbench", "")
	scope := "?context=workbench"
	send := common.WorkbenchConversationSend{RequestID: "r1", ClientID: "client-owner", Message: "hold reply", ConfigVersion: config.ConfigVersion, AllowEgress: true, AllowTitleEgress: true}
	f.call(http.MethodPost, "/"+a.ID+"/requests"+scope, send, 200, nil)
	waitConversationFixture(t, reply.started)
	var renewed common.WorkbenchConversationRequest
	f.call(http.MethodPut, "/"+a.ID+"/requests/r1/lease"+scope+"&client_id=client-owner&revision=1", nil, 200, &renewed)
	if renewed.LeaseUntil <= time.Now().UnixMilli() {
		t.Fatal("renewal did not extend the owner lease")
	}
	f.call(http.MethodDelete, "/"+a.ID+"/requests/r1"+scope+"&client_id=other&revision=1", nil, 404, nil)
	f.call(http.MethodDelete, "/"+a.ID+"/requests/r1"+scope+"&client_id=client-owner&revision=1", nil, 200, &renewed)
	if renewed.Status != "cancelled" {
		t.Fatal("cancel did not commit before acknowledgement")
	}
	f.call(http.MethodDelete, "/"+a.ID+scope, nil, 200, nil)
	close(reply.release)
	send.RequestID, send.Message = "r2", "title can run"
	// The old runtime lease is released after the deliberately late transport
	// returns. Admission can briefly report busy, so close/reopen the host.
	f.close()
	f.open()
	f.call(http.MethodGet, "/"+a.ID+scope, nil, 404, nil)
	f.call(http.MethodPost, "/"+b.ID+"/requests"+scope, send, 200, nil)
	waitConversationFixture(t, title.started)
	f.call(http.MethodDelete, "/"+b.ID+scope, nil, 200, nil)
	close(title.release)
	f.close()
	f.open()
	var items workbenchItems[common.WorkbenchConversation]
	f.call(http.MethodGet, scope, nil, 200, &items)
	if len(items.Items) != 0 || calls.Load() != 3 {
		t.Fatalf("late result restored content or retried egress: items=%d calls=%d", len(items.Items), calls.Load())
	}
}

func waitConversationFixture(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("controlled provider request did not arrive")
	}
}

func TestWorkbenchConversationApprovalAndFallback(t *testing.T) {
	var titles atomic.Int32
	titleStarted := make(chan struct{}, 1)
	staleStarted, staleRelease := make(chan struct{}, 1), make(chan struct{})
	provider := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		var payload struct{ Messages []common.AssistantMessage }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		if strings.HasPrefix(payload.Messages[0].Content, "Write one short") {
			titles.Add(1)
			if payload.Messages[1].Content == "timeout title" {
				titleStarted <- struct{}{}
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			if payload.Messages[1].Content == "stale title" {
				staleStarted <- struct{}{}
				<-staleRelease
				return syntheticConversationReply("old provider title"), nil
			}
			return syntheticConversationReply("not\na title"), nil
		}
		return syntheticConversationReply("synthetic assistant reply"), nil
	})
	f := &conversationFixture{t: t, dir: t.TempDir(), transport: provider, timeout: 350 * time.Millisecond}
	f.open()
	defer f.close()
	defer func() {
		select {
		case <-staleRelease:
		default:
			close(staleRelease)
		}
	}()
	config, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{Endpoint: "https://fixture.example/v1", Model: "fixture-model", Credential: "synthetic-only"})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		message string
		allow   bool
	}{{"declined title", false}, {"invalid title", true}, {"timeout title", true}} {
		c := f.create("workbench", "")
		const query = "?context=workbench"
		send := common.WorkbenchConversationSend{RequestID: "id", ClientID: "owner", ConfigVersion: "stale", Message: test.message, AllowEgress: true, AllowTitleEgress: test.allow}
		f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 409, nil)
		send.ConfigVersion = config.ConfigVersion
		send.AllowEgress = false
		f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 403, nil)
		send.AllowEgress = true
		send.Message = strings.Repeat("private-marker", 800)
		raw := f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 422, nil)
		if bytes.Contains(raw, []byte("private-marker")) {
			t.Fatal("validation echoed a conversation message")
		}
		send.Message = test.message
		f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 200, nil)
		if test.message == "timeout title" {
			waitConversationFixture(t, titleStarted)
		}
		f.waitRequest("/"+c.ID+"/requests/id"+query+"&client_id=owner&revision=1", "succeeded")
		until := time.Now().Add(4 * time.Second)
		for {
			var got common.WorkbenchConversationDetail
			f.call(http.MethodGet, "/"+c.ID+query, nil, 200, &got)
			if !got.Conversation.TitlePending {
				if got.Conversation.Title != "" || len(got.Turns) != 1 {
					t.Fatal("fallback changed an already committed exchange")
				}
				break
			}
			if time.Now().After(until) {
				t.Fatal("fallback did not settle")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	stale := f.create("workbench", "")
	const query = "?context=workbench"
	f.call(http.MethodPost, "/"+stale.ID+"/requests"+query, common.WorkbenchConversationSend{
		RequestID: "stale-title", ClientID: "owner", ConfigVersion: config.ConfigVersion,
		Message: "stale title", AllowEgress: true, AllowTitleEgress: true,
	}, 200, nil)
	waitConversationFixture(t, staleStarted)
	if _, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{
		Endpoint: config.Endpoint, Model: "new-model",
	}); err != nil {
		t.Fatal(err)
	}
	close(staleRelease)
	until := time.Now().Add(4 * time.Second)
	for {
		var got common.WorkbenchConversationDetail
		f.call(http.MethodGet, "/"+stale.ID+query, nil, 200, &got)
		if !got.Conversation.TitlePending {
			if got.Conversation.Title != "" || len(got.Turns) != 1 {
				t.Fatal("stale provider title replaced the fallback or affected committed chat")
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("stale title did not settle")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.close()
	f.open()
	if titles.Load() != 3 {
		t.Fatalf("automatic naming called %d times instead of three", titles.Load())
	}
}

func TestWorkbenchConversationShutdownFencesLateReply(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	f := &conversationFixture{t: t, dir: t.TempDir(), transport: byokTestTransport(func(*http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-release
		return syntheticConversationReply("late after host shutdown"), nil
	})}
	f.open()
	defer f.close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	config, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{
		Endpoint: "https://fixture.example/v1", Model: "fixture-model", Credential: "synthetic-309",
	})
	if err != nil {
		t.Fatal(err)
	}
	c := f.create("workbench", "")
	query := "?context=workbench"
	f.call(http.MethodPost, "/"+c.ID+"/requests"+query, common.WorkbenchConversationSend{
		RequestID: "late", ClientID: "owner", Message: "synthetic in flight", ConfigVersion: config.ConfigVersion,
		AllowEgress: true, AllowTitleEgress: true,
	}, 200, nil)
	waitConversationFixture(t, started)
	f.service.StopAdmission()
	close(release)
	f.close()
	f.open()
	var history common.WorkbenchConversationDetail
	f.call(http.MethodGet, "/"+c.ID+query, nil, 200, &history)
	if len(history.Turns) != 0 || history.Conversation.TitlePending {
		t.Fatal("late reply or title survived host shutdown")
	}
	f.waitRequest("/"+c.ID+"/requests/late"+query+"&client_id=owner&revision=1", "interrupted")
}
