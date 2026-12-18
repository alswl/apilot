package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/danielgtaylor/huma/v2"
)

const workbenchConversationsPath = workbenchPath + "/assistant-conversations"

type WorkbenchConversationQuery struct {
	Context string `query:"context" enum:"workbench,task" required:"true"`
	TaskID  string `query:"task_id" maxLength:"128"`
}
type workbenchConversationCreate struct {
	Context string `json:"context" enum:"workbench,task"`
	TaskID  string `json:"task_id,omitempty" maxLength:"128"`
}
type WorkbenchConversationInput struct {
	WorkbenchConversationQuery
	ID string `path:"id" maxLength:"128"`
}
type WorkbenchConversationRequestInput struct {
	WorkbenchConversationInput
	Request  string `path:"request_id" maxLength:"128"`
	Client   string `query:"client_id" required:"true" maxLength:"128"`
	Revision int64  `query:"revision" required:"true" minimum:"1"`
}

func registerWorkbenchConversations(api huma.API, s *services.Service) {
	const tag = "Assistant conversations"
	registerWorkbench(api, http.MethodGet, workbenchPath+"/assistant-prompt", "getWorkbenchAssistantPrompt",
		"Read the profile's effective assistant prompt before turn-specific context", tag, nil,
		func(_ *struct{}) (common.WorkbenchAssistantPrompt, error) {
			return s.EffectiveWorkbenchAssistantPrompt(), nil
		})
	registerWorkbenchContext(api, http.MethodPost, workbenchConversationsPath, "createWorkbenchConversation",
		"Create a workbench or task conversation", tag, []int{400, 404, 503},
		func(ctx context.Context, in *workbenchBody[workbenchConversationCreate]) (common.WorkbenchConversation, error) {
			return s.CreateWorkbenchConversation(ctx, in.Body.Context, in.Body.TaskID)
		})
	registerWorkbenchContext(api, http.MethodGet, workbenchConversationsPath, "listWorkbenchConversations",
		"List or search conversations in one context", tag, []int{400, 404, 503},
		func(ctx context.Context, in *struct {
			WorkbenchConversationQuery
			Query  string `query:"q" maxLength:"512"`
			Limit  int    `query:"limit" minimum:"0" maximum:"50"`
			Offset int    `query:"offset" minimum:"0"`
		}) (workbenchItems[common.WorkbenchConversation], error) {
			items, err := s.ListWorkbenchConversations(ctx, in.Context, in.TaskID, in.Query, in.Limit, in.Offset)
			return workbenchItems[common.WorkbenchConversation]{Items: items}, err
		})
	registerWorkbenchContext(api, http.MethodGet, workbenchConversationsPath+"/{id}", "getWorkbenchConversation",
		"Read a conversation and a bounded page of committed history", tag, []int{400, 404, 503},
		func(ctx context.Context, in *struct {
			WorkbenchConversationInput
			Before int64 `query:"before" minimum:"0"`
			Limit  int   `query:"limit" minimum:"0" maximum:"50"`
		}) (common.WorkbenchConversationDetail, error) {
			return s.WorkbenchConversation(ctx, in.Context, in.TaskID, in.ID, in.Before, in.Limit)
		})
	registerWorkbenchContext(api, http.MethodDelete, workbenchConversationsPath+"/{id}", "deleteWorkbenchConversation",
		"Delete committed conversation history and fence pending work", tag, []int{400, 404, 503},
		func(ctx context.Context, in *WorkbenchConversationInput) (struct{}, error) {
			return struct{}{}, s.DeleteWorkbenchConversation(ctx, in.Context, in.TaskID, in.ID)
		})
	registerWorkbenchContext(api, http.MethodPost, workbenchConversationsPath+"/{id}/requests", "sendWorkbenchConversationMessage",
		"Start an approved, leased assistant reply", tag, []int{400, 403, 404, 409, 503},
		func(ctx context.Context, in *struct {
			WorkbenchConversationInput
			Body common.WorkbenchConversationSend
		}) (common.WorkbenchConversationRequest, error) {
			return s.SendWorkbenchConversation(ctx, in.Context, in.TaskID, in.ID, in.Body)
		})
	const requestPath = workbenchConversationsPath + "/{id}/requests/{request_id}"
	registerWorkbenchContext(api, http.MethodGet, requestPath, "getWorkbenchConversationRequest",
		"Read the owning client's reply status", tag, []int{400, 404, 503},
		func(ctx context.Context, in *WorkbenchConversationRequestInput) (common.WorkbenchConversationRequest, error) {
			return s.WorkbenchConversationRequest(ctx, in.Context, in.TaskID, in.ID, in.Request, in.Client, in.Revision)
		})
	registerWorkbenchContext(api, http.MethodPut, requestPath+"/lease", "renewWorkbenchConversationRequest",
		"Renew the originating client's reply lease", tag, []int{400, 404, 503},
		func(ctx context.Context, in *WorkbenchConversationRequestInput) (common.WorkbenchConversationRequest, error) {
			return s.RenewWorkbenchConversationRequest(ctx, in.Context, in.TaskID, in.ID, in.Request, in.Client, in.Revision)
		})
	registerWorkbenchContext(api, http.MethodDelete, requestPath, "cancelWorkbenchConversationRequest",
		"Cancel an owned reply and fence later results", tag, []int{400, 404, 503},
		func(ctx context.Context, in *WorkbenchConversationRequestInput) (common.WorkbenchConversationRequest, error) {
			return s.CancelWorkbenchConversationRequest(ctx, in.Context, in.TaskID, in.ID, in.Request, in.Client, in.Revision)
		})
}

// Schema validation can echo rejected values into RFC 9457 details. Keep
// conversation text, search input and client identifiers out of these errors.
func redactWorkbenchConversationErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != workbenchConversationsPath && !strings.HasPrefix(r.URL.Path, workbenchConversationsPath+"/") {
			next.ServeHTTP(w, r)
			return
		}
		buffer := &workbenchBufferedResponse{header: make(http.Header)}
		next.ServeHTTP(buffer, r)
		status := buffer.status
		if status == 0 {
			status = http.StatusOK
		}
		body := buffer.body.Bytes()
		if status >= 400 {
			var problem map[string]any
			if json.Unmarshal(body, &problem) != nil || problem == nil {
				problem = map[string]any{"status": status, "detail": "Conversation request failed"}
			}
			delete(problem, "instance")
			if details, ok := problem["errors"].([]any); ok {
				for _, detail := range details {
					if fields, ok := detail.(map[string]any); ok {
						delete(fields, "value")
					}
				}
			}
			if status == http.StatusUnprocessableEntity || status == http.StatusBadRequest {
				delete(problem, "errors")
				problem["detail"] = "Invalid conversation request"
			}
			body, _ = json.Marshal(problem)
			buffer.header.Del("Content-Length")
		}
		for header, values := range buffer.header {
			w.Header()[header] = values
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	})
}
