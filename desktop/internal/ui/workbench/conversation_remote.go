package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

const conversationPath = "/v1/workbench/assistant-conversations"

type conversationScope struct {
	kind, taskID, connectionID, sourceKind string
}

func taskConversationScope(task *sourceObject) conversationScope {
	return conversationScope{kind: "task", taskID: task.ID, connectionID: task.ConnectionID, sourceKind: task.Kind}
}

var workbenchConversationScope = conversationScope{kind: "workbench"}

type conversationRemote struct{ client *http.Client }

func newConversationRemote(socket string) *conversationRemote {
	dial := net.Dialer{Timeout: 500 * time.Millisecond}
	return &conversationRemote{client: &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial.DialContext(ctx, "unix", socket)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (api *conversationRemote) call(method, path string, scope conversationScope, query url.Values, input, output any) error {
	if query == nil {
		query = make(url.Values)
	}
	query.Set("context", scope.kind)
	if scope.taskID != "" {
		query.Set("task_id", scope.taskID)
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, "http://apilot"+conversationPath+path+"?"+query.Encode(), body)
	if err != nil {
		return err
	}
	req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := api.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if output == nil {
			return nil
		}
		return decoder.Decode(output)
	}
	var problem struct {
		Errors []struct{ Location, Message string }
	}
	if decoder.Decode(&problem) == nil {
		for _, field := range problem.Errors {
			if field.Location == "code" && field.Message != "" {
				return common.Err(field.Message, "Conversation request failed")
			}
		}
	}
	return common.Err("SOURCE_UNAVAILABLE", fmt.Sprintf("Conversation request failed (%d)", res.StatusCode))
}

func (api *conversationRemote) list(scope conversationScope, text string, offset int) ([]common.WorkbenchConversation, error) {
	var page struct {
		Items []common.WorkbenchConversation
	}
	err := api.call(http.MethodGet, "", scope, url.Values{
		"q": {text}, "limit": {strconv.Itoa(conversationPageSize)}, "offset": {strconv.Itoa(offset)},
	}, nil, &page)
	return page.Items, err
}

func (api *conversationRemote) detail(scope conversationScope, id string, before int64) (common.WorkbenchConversationDetail, error) {
	var detail common.WorkbenchConversationDetail
	err := api.call(http.MethodGet, "/"+url.PathEscape(id), scope, url.Values{"before": {strconv.FormatInt(before, 10)}}, nil, &detail)
	return detail, err
}

func runStoredConversation(api *conversationRemote, scope conversationScope, id string, input common.WorkbenchConversationSend, stop <-chan struct{}) (common.WorkbenchConversationRequest, error) {
	var run common.WorkbenchConversationRequest
	path := "/" + url.PathEscape(id) + "/requests"
	statusPath := path + "/" + url.PathEscape(input.RequestID)
	query := url.Values{
		"client_id": {input.ClientID}, "revision": {strconv.FormatInt(input.ExpectedRevision+1, 10)},
	}
	stopped := func() bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}
	if stopped() {
		run.Status = "cancelled"
		return run, nil
	}
	if err := api.call(http.MethodPost, path, scope, nil, input, &run); err != nil {
		// A lost admission response is resolved by the same request identity,
		// never by resending the message.
		if recoverErr := api.call(http.MethodGet, statusPath, scope, query, nil, &run); recoverErr != nil {
			return run, err
		}
	}
	if run.ID != input.RequestID || run.Revision != input.ExpectedRevision+1 {
		return run, errors.New("Unexpected conversation request identity")
	}
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	renew := time.UnixMilli(run.LeaseUntil).Add(-5 * time.Second)
	for run.Status == "running" {
		if stopped() {
			err := api.call(http.MethodDelete, statusPath, scope, query, nil, &run)
			return run, err
		}
		select {
		case <-stop:
			continue
		case <-poll.C:
		}
		method, target := http.MethodGet, statusPath
		if time.Now().After(renew) {
			method, target = http.MethodPut, statusPath+"/lease"
		}
		if stopped() {
			continue
		}
		if err := api.call(method, target, scope, query, nil, &run); err != nil {
			if statusErr := api.call(http.MethodGet, statusPath, scope, query, nil, &run); statusErr != nil || run.Status == "running" {
				_ = api.call(http.MethodDelete, statusPath, scope, query, nil, &run)
				return run, err
			}
		}
		renew = time.UnixMilli(run.LeaseUntil).Add(-5 * time.Second)
	}
	return run, nil
}

func conversationError(err error) string {
	switch common.ProtocolError(err).Code {
	case "NOT_FOUND":
		return "此会话已不可用。"
	case "STALE_REVISION":
		return "提供商配置已变化，请确认后重试。"
	case "CONFLICT":
		return "会话或提供商状态已变化，请刷新后重试。"
	default:
		return "无法更新会话，请重试。"
	}
}

func validConversationMessage(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 8<<10
}
