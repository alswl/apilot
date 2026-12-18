package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func CallWorkbenchHTTP(socket, method string, params any) (json.RawMessage, error) {
	return CallWorkbenchHTTPContext(context.Background(), socket, method, params)
}

func CallWorkbenchHTTPContext(ctx context.Context, socket, method string, params any) (json.RawMessage, error) {
	dialer := &net.Dialer{Timeout: 500 * time.Millisecond}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	timeout := 3 * time.Second
	switch method {
	case "workbench.connection.save", "workbench.connector.connection.save", "workbench.connector.options", "workbench.plugin.import", "workbench.plugin.set",
		"workbench.connector.scope.options", "workbench.connector.scope.preview", "workbench.connector.scope.save":
		timeout = 40 * time.Second
	case "workbench.github.authorization.start":
		timeout = 20 * time.Second
	case "workbench.github.repository.list", "workbench.github.review.list":
		timeout = 35 * time.Second
	case "workbench.agent.decide", "workbench.agent.revise", "workbench.agent.reconcile", "workbench.agent.recover",
		"workbench.operation.reconcile", "workbench.operation.submit", "workbench.task.detail", "workbench.task.edit-metadata", "workbench.scope.edit-metadata", "workbench.scope.fields", "workbench.scope.mapping", "workbench.scope.mapping.preview", "workbench.scope.mapping.save":
		timeout = 35 * time.Second
	case "workbench.task.create", "workbench.task.complete", "workbench.task.reopen":
		timeout = 25 * time.Second
	}
	client, err := NewClient("http://apilot", WithHTTPClient(&http.Client{Transport: transport, Timeout: timeout}),
		WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
			request.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
			return nil
		}))
	if err != nil {
		return nil, err
	}
	response, err := requestWorkbenchHTTP(ctx, client, method, params)
	if err != nil {
		var domain *common.Error
		switch {
		case errors.As(err, &domain):
			return nil, domain
		case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
			return nil, common.Err("APP_NOT_RUNNING", "Start the Apilot local server and retry")
		case errors.Is(err, context.DeadlineExceeded):
			return nil, common.Err("IPC_TIMEOUT", "Apilot HTTP service did not respond in time")
		default:
			return nil, common.Err("IPC_UNAVAILABLE", err.Error())
		}
	}
	defer response.Body.Close()
	const maxResponse = 16 << 20
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, common.Err("IPC_TIMEOUT", "Apilot HTTP service did not respond in time")
		}
		return nil, common.Err("IPC_UNAVAILABLE", "Could not read Apilot HTTP response")
	}
	if len(payload) > maxResponse || !json.Valid(payload) {
		return nil, common.Err("IPC_UNAVAILABLE", "Invalid Apilot HTTP response")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, decodeWorkbenchProblem(response.StatusCode, payload)
	}
	return payload, nil
}

func requestWorkbenchHTTP(ctx context.Context, client *Client, method string, params any) (*http.Response, error) {
	switch method {
	case "workbench.assistant.prompt":
		return client.GetWorkbenchAssistantPrompt(ctx)
	case "workbench.health":
		return client.Health(ctx)
	case "workbench.ready":
		return client.Ready(ctx)
	case "workbench.connector.list":
		return client.ListWorkbenchConnectors(ctx)
	case "workbench.connection.list":
		return client.ListWorkbenchConnections(ctx)
	case "workbench.connector.connection.list":
		return client.ListWorkbenchConnectorConnections(ctx)
	case "workbench.label.list":
		return client.ListWorkbenchLabels(ctx)
	case "workbench.github.authorization.start":
		return client.StartGitHubAuthorization(ctx)
	case "workbench.github.review.list":
		return client.ListGitHubReviewRequests(ctx)
	case "workbench.byok.status":
		return client.GetWorkbenchBYOKConfig(ctx)
	case "workbench.byok.clear":
		return client.ClearWorkbenchBYOKConfig(ctx)
	}
	input, err := json.Marshal(params)
	if err != nil {
		return nil, common.Err("INVALID_ARGUMENT", "Invalid workbench request")
	}
	switch method {
	case "workbench.byok.save":
		return client.SaveWorkbenchBYOKConfigWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.byok.start":
		return client.StartWorkbenchBYOKRunWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.agent.create":
		return client.CreateWorkbenchAgentDelegationWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.agent.show", "workbench.agent.decide", "workbench.agent.revise", "workbench.agent.reconcile", "workbench.agent.recover":
		var in struct {
			Delegation string          `json:"delegation"`
			Proposal   string          `json:"proposal"`
			Body       json.RawMessage `json:"body"`
		}
		if json.Unmarshal(input, &in) != nil || in.Delegation == "" || in.Proposal == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Delegation and proposal IDs are required")
		}
		const contentType = "application/json"
		switch method {
		case "workbench.agent.show":
			return client.GetWorkbenchAgentProposal(ctx, in.Delegation, in.Proposal)
		case "workbench.agent.decide":
			return client.DecideWorkbenchAgentProposalWithBody(ctx, in.Delegation, in.Proposal, contentType, bytes.NewReader(in.Body))
		case "workbench.agent.revise":
			return client.ReviseWorkbenchAgentProposalWithBody(ctx, in.Delegation, in.Proposal, contentType, bytes.NewReader(in.Body))
		case "workbench.agent.recover":
			return client.RecoverWorkbenchAgentItemWithBody(ctx, in.Delegation, in.Proposal, contentType, bytes.NewReader(in.Body))
		default:
			return client.ReconcileWorkbenchAgentProposal(ctx, in.Delegation, in.Proposal)
		}
	case "workbench.connector.login":
		var in StartWorkbenchConnectorAuthorizationJSONRequestBody
		if json.Unmarshal(input, &in) != nil || in.ConnectorId == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Connector ID is required")
		}
		return client.StartWorkbenchConnectorAuthorization(ctx, in)
	case "workbench.connector.connection.save":
		return client.SaveWorkbenchConnectorConnectionWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.connector.options":
		var in struct {
			ID string `json:"id"`
			ListWorkbenchConnectorOptionsParams
		}
		if json.Unmarshal(input, &in) != nil || in.ID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Connector ID is required")
		}
		return client.ListWorkbenchConnectorOptions(ctx, in.ID, &in.ListWorkbenchConnectorOptionsParams)
	case "workbench.connector.scope.show", "workbench.connector.scope.options", "workbench.connector.scope.preview", "workbench.connector.scope.save":
		var in struct {
			ID   string          `json:"id"`
			Body json.RawMessage `json:"body"`
			ListWorkbenchConnectorScopeConfigurationOptionsParams
		}
		if json.Unmarshal(input, &in) != nil || in.ID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Scope ID is required")
		}
		switch method {
		case "workbench.connector.scope.show":
			return client.GetWorkbenchConnectorScopeConfiguration(ctx, in.ID)
		case "workbench.connector.scope.options":
			return client.ListWorkbenchConnectorScopeConfigurationOptions(ctx, in.ID, &in.ListWorkbenchConnectorScopeConfigurationOptionsParams)
		case "workbench.connector.scope.preview":
			return client.PreviewWorkbenchConnectorScopeConfigurationWithBody(ctx, in.ID, "application/json", bytes.NewReader(in.Body))
		default:
			return client.UpdateWorkbenchConnectorScopeConfigurationWithBody(ctx, in.ID, "application/json", bytes.NewReader(in.Body))
		}
	case "workbench.connector.auth-status", "workbench.connector.cancel-login", "workbench.connector.connection.show", "workbench.connector.connection.remove", "workbench.connector.connection.sync":
		var in struct {
			ID string `json:"id"`
			SyncWorkbenchConnectorConnectionParams
		}
		if json.Unmarshal(input, &in) != nil || in.ID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "ID is required")
		}
		switch method {
		case "workbench.connector.auth-status":
			return client.GetWorkbenchConnectorAuthorization(ctx, in.ID)
		case "workbench.connector.cancel-login":
			return client.CancelWorkbenchConnectorAuthorization(ctx, in.ID)
		case "workbench.connector.connection.show":
			return client.GetWorkbenchConnectorConnection(ctx, in.ID)
		case "workbench.connector.connection.remove":
			return client.RemoveWorkbenchConnectorConnection(ctx, in.ID)
		default:
			return client.SyncWorkbenchConnectorConnection(ctx, in.ID, &in.SyncWorkbenchConnectorConnectionParams)
		}
	case "workbench.github.repository.list":
		var in struct {
			AuthorizationID *string `json:"authorization_id"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid GitHub repository request")
		}
		return client.ListGitHubRepositories(ctx, &ListGitHubRepositoriesParams{AuthorizationId: in.AuthorizationID})
	case "workbench.github.authorization.show", "workbench.github.authorization.cancel":
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(input, &in); err != nil || in.ID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "GitHub authorization ID is required")
		}
		if method == "workbench.github.authorization.cancel" {
			return client.CancelGitHubAuthorization(ctx, in.ID)
		}
		return client.GetGitHubAuthorization(ctx, in.ID)
	case "workbench.operation.submit":
		return client.SubmitWorkbenchTaskOperationWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.plugin.import":
		var in ImportWorkbenchConnectorJSONRequestBody
		if json.Unmarshal(input, &in) != nil || in.Path == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Connector package path is required")
		}
		return client.ImportWorkbenchConnector(ctx, in)
	case "workbench.plugin.list":
		return client.ListWorkbenchPlugins(ctx)
	case "workbench.task.query":
		return client.QueryWorkbenchTasksWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.task.list":
		var q common.WorkbenchQuery
		var mapped ListWorkbenchTasksParams
		if json.Unmarshal(input, &q) != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid task query")
		}
		priority := q.Priority
		q.Priority = nil
		raw, _ := json.Marshal(q)
		if json.Unmarshal(raw, &mapped) != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid task query")
		}
		if priority != nil {
			value := strconv.Itoa(*priority)
			mapped.Priority = &value
		}
		if q.Limit == 0 {
			mapped.Limit = nil
		}
		return client.ListWorkbenchTasks(ctx, &mapped)
	case "workbench.task.detail", "workbench.task.edit-metadata", "workbench.scope.edit-metadata", "workbench.scope.fields",
		"workbench.scope.mapping", "workbench.scope.mapping.preview", "workbench.scope.mapping.save", "workbench.sync.inspect":
		var in struct {
			ID   string          `json:"id"`
			Body json.RawMessage `json:"body"`
			GetWorkbenchTaskDetailParams
		}
		if json.Unmarshal(input, &in) != nil || in.ID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "ID is required")
		}
		switch method {
		case "workbench.task.detail":
			return client.GetWorkbenchTaskDetail(ctx, in.ID, &in.GetWorkbenchTaskDetailParams)
		case "workbench.task.edit-metadata":
			return client.GetWorkbenchTaskEditMetadata(ctx, in.ID)
		case "workbench.scope.edit-metadata":
			return client.GetWorkbenchScopeEditMetadata(ctx, in.ID)
		case "workbench.scope.fields":
			return client.GetWorkbenchScopeFields(ctx, in.ID)
		case "workbench.scope.mapping":
			return client.GetWorkbenchScopeMapping(ctx, in.ID)
		case "workbench.scope.mapping.preview":
			return client.PreviewWorkbenchScopeMappingWithBody(ctx, in.ID, "application/json", bytes.NewReader(in.Body))
		case "workbench.scope.mapping.save":
			return client.SaveWorkbenchScopeMappingWithBody(ctx, in.ID, "application/json", bytes.NewReader(in.Body))
		default:
			return client.GetWorkbenchSyncRun(ctx, in.ID)
		}
	case "workbench.sync.list":
		var query ListWorkbenchSyncRunsParams
		if json.Unmarshal(input, &query) != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid sync run query")
		}
		return client.ListWorkbenchSyncRuns(ctx, &query)
	case "workbench.usage":
		var query GetWorkbenchUsageParams
		if json.Unmarshal(input, &query) != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid usage query")
		}
		return client.GetWorkbenchUsage(ctx, &query)
	case "workbench.sync.usage":
		var query ListWorkbenchSyncUsageParams
		if json.Unmarshal(input, &query) != nil {
			return nil, common.Err("INVALID_ARGUMENT", "Invalid sync usage query")
		}
		return client.ListWorkbenchSyncUsage(ctx, &query)

	case "workbench.connection.save":
		return client.SaveWorkbenchConnectionWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.task.create":
		return client.CreateWorkbenchTaskWithBody(ctx, "application/json", bytes.NewReader(input))
	case "workbench.task.complete", "workbench.task.reopen":
		var task common.WorkbenchTaskWrite
		if err := json.Unmarshal(input, &task); err != nil || task.SourceObjectID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Task source object ID is required")
		}
		task.State = "open"
		if method == "workbench.task.complete" {
			task.State = "done"
		}
		body, err := json.Marshal(task)
		if err != nil {
			return nil, err
		}
		return client.SetWorkbenchTaskStateWithBody(ctx, task.SourceObjectID, "application/json", bytes.NewReader(body))
	case "workbench.task.import":
		return client.ImportWorkbenchTasksWithBody(ctx, "application/json", bytes.NewReader(input))
	}
	var p struct {
		ID           string   `json:"id"`
		Version      int64    `json:"version"`
		Paused       bool     `json:"paused"`
		Enabled      bool     `json:"enabled"`
		NotePath     string   `json:"note_path"`
		AttemptID    int64    `json:"attempt_id"`
		AnnotationID string   `json:"annotation_id"`
		Names        []string `json:"names"`
		Body         string   `json:"body"`
	}
	if err := json.Unmarshal(input, &p); err != nil || p.ID == "" {
		return nil, common.Err("INVALID_ARGUMENT", "A workbench ID is required")
	}
	switch method {
	case "workbench.byok.run":
		return client.GetWorkbenchBYOKRun(ctx, p.ID)
	case "workbench.byok.cancel":
		return client.CancelWorkbenchBYOKRun(ctx, p.ID)
	case "workbench.operation.show":
		return client.GetWorkbenchTaskOperation(ctx, p.ID)
	case "workbench.operation.reconcile":
		return client.ReconcileWorkbenchTaskOperation(ctx, p.ID)
	case "workbench.label.set":
		return client.SetWorkbenchLabels(ctx, p.ID, SetWorkbenchLabelsJSONRequestBody{Names: &p.Names})
	case "workbench.annotation.list":
		return client.ListWorkbenchAnnotations(ctx, p.ID)
	case "workbench.annotation.put":
		if p.AnnotationID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Annotation ID is required")
		}
		return client.PutWorkbenchAnnotation(ctx, p.ID, p.AnnotationID, PutWorkbenchAnnotationJSONRequestBody{Body: p.Body})
	case "workbench.annotation.delete":
		if p.AnnotationID == "" {
			return nil, common.Err("INVALID_ARGUMENT", "Annotation ID is required")
		}
		return client.DeleteWorkbenchAnnotation(ctx, p.ID, p.AnnotationID)
	case "workbench.task.show":
		return client.GetWorkbenchTask(ctx, p.ID)
	case "workbench.connection.show":
		return client.GetWorkbenchConnection(ctx, p.ID)
	case "workbench.connection.remove":
		return client.RemoveWorkbenchConnection(ctx, p.ID)
	case "workbench.sync.show":
		return client.GetWorkbenchSync(ctx, p.ID)
	case "workbench.plugin.set":
		return client.SetWorkbenchPluginEnabled(ctx, p.ID, SetWorkbenchPluginEnabledJSONRequestBody{Enabled: p.Enabled})
	case "workbench.connection.notes":
		return client.ListWorkbenchNotes(ctx, p.ID)
	case "workbench.connection.headings":
		return client.ListWorkbenchHeadings(ctx, p.ID, &ListWorkbenchHeadingsParams{NotePath: p.NotePath})
	case "workbench.connection.pause":
		return client.PauseWorkbenchConnection(ctx, p.ID, PauseWorkbenchConnectionJSONRequestBody{Paused: p.Paused, Version: p.Version})
	case "workbench.sync.cancel":
		return client.CancelWorkbenchSync(ctx, p.ID, p.AttemptID)
	case "workbench.sync.run":
		return client.RunWorkbenchSync(ctx, p.ID)
	default:
		return nil, common.Err("INVALID_ARGUMENT", "Unknown workbench method")
	}
}

func decodeWorkbenchProblem(status int, payload []byte) *common.Error {
	var problem ErrorModel
	if err := json.Unmarshal(payload, &problem); err != nil {
		return common.Err("IPC_UNAVAILABLE", "Invalid Apilot HTTP error response")
	}
	code := "INTERNAL"
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		code = "INVALID_ARGUMENT"
	case http.StatusNotFound:
		code = "NOT_FOUND"
	case http.StatusConflict:
		code = "CONFLICT"
	case http.StatusServiceUnavailable:
		code = "IPC_UNAVAILABLE"
	case http.StatusTooManyRequests:
		code = "RATE_LIMITED"
	}
	details := map[string]any{}
	if problem.Errors != nil {
		for _, detail := range *problem.Errors {
			if detail.Location != nil && *detail.Location == "code" && detail.Message != nil {
				code = *detail.Message
			} else if detail.Location != nil && (*detail.Location == "connection_id" || *detail.Location == "retry_after" || *detail.Location == "rate_limit_reset" || *detail.Location == "github_installation_required" || *detail.Location == "line" || *detail.Location == "column") && detail.Value != nil {
				details[*detail.Location] = detail.Value
			}
		}
	}
	message := http.StatusText(status)
	if problem.Detail != nil {
		message = *problem.Detail
	}
	result := common.Err(code, message)
	result.Details = details
	return result
}
