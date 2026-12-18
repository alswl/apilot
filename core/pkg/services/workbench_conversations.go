package services

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type workbenchConversationStore interface {
	CreateWorkbenchConversation(context.Context, common.WorkbenchConversationScope, int64) (common.WorkbenchConversation, error)
	ListWorkbenchConversations(context.Context, common.WorkbenchConversationScope, string, int, int) ([]common.WorkbenchConversation, error)
	WorkbenchConversation(context.Context, common.WorkbenchConversationScope, string, int64, int) (common.WorkbenchConversationDetail, error)
	DeleteWorkbenchConversation(context.Context, common.WorkbenchConversationScope, string) (bool, error)
	WorkbenchConversationRequest(context.Context, common.WorkbenchConversationScope, string, string, string, int64) (common.WorkbenchConversationRequest, error)
	AdmitWorkbenchConversationRequest(context.Context, common.WorkbenchConversationScope, string, common.WorkbenchConversationSend, int64, int64) (common.WorkbenchConversationRequest, bool, error)
	RenewWorkbenchConversationRequest(context.Context, common.WorkbenchConversationScope, string, string, string, int64, int64, int64) error
	CancelWorkbenchConversationRequest(context.Context, common.WorkbenchConversationScope, string, string, string, int64) (bool, error)
	FinishWorkbenchConversationRequest(context.Context, common.WorkbenchConversationScope, string, common.WorkbenchConversationRequest, int64, string, string, bool) (bool, error)
	FinishWorkbenchConversationTitle(context.Context, string, string) error
	RecoverWorkbenchConversationRequests() error
}

type conversationJob struct {
	conversation, request string
	revision              int64
}

type workbenchConversationJobs struct {
	mu   sync.Mutex
	jobs map[conversationJob]context.CancelFunc
}

const conversationLease = 15 * time.Second

func conversationNow() int64 { return time.Now().UnixMilli() }

func validConversationRequestID(id string) bool {
	return len(id) > 0 && len(id) <= 128 && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}

func (s *Service) conversationStore() (workbenchConversationStore, error) {
	store, ok := s.store.(workbenchConversationStore)
	if !ok {
		return nil, common.Err("SOURCE_UNAVAILABLE", "Conversation storage is unavailable")
	}
	return store, nil
}

func (s *Service) conversationScope(kind, taskID string) (common.WorkbenchConversationScope, error) {
	var scope common.WorkbenchConversationScope
	switch {
	case kind == "workbench" && taskID == "":
		scope.Context = kind
	case kind == "task" && taskID != "":
		task, err := s.WorkbenchTask(taskID)
		if err != nil {
			return scope, err
		}
		if task.SourceVerificationPending || task.Kind == "" {
			return scope, common.Err("NOT_FOUND", "Task context is unavailable")
		}
		scope = common.WorkbenchConversationScope{Context: kind, TaskID: task.ID, ConnectionID: task.ConnectionID, SourceKind: task.Kind}
	default:
		return scope, common.Err("INVALID_ARGUMENT", "Invalid conversation context")
	}
	return scope, nil
}

func (s *Service) CreateWorkbenchConversation(ctx context.Context, kind, taskID string) (common.WorkbenchConversation, error) {
	store, err := s.conversationStore()
	if err != nil {
		return common.WorkbenchConversation{}, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return common.WorkbenchConversation{}, err
	}
	return store.CreateWorkbenchConversation(ctx, scope, conversationNow())
}

func (s *Service) ListWorkbenchConversations(ctx context.Context, kind, taskID, query string, limit, offset int) ([]common.WorkbenchConversation, error) {
	store, err := s.conversationStore()
	if err != nil {
		return nil, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return nil, err
	}
	if limit == 0 {
		limit = 30
	}
	if limit < 1 || limit > 50 || offset < 0 || len(query) > 512 {
		return nil, common.Err("INVALID_ARGUMENT", "Invalid conversation list bounds")
	}
	return store.ListWorkbenchConversations(ctx, scope, strings.TrimSpace(query), limit, offset)
}

func (s *Service) WorkbenchConversation(ctx context.Context, kind, taskID, id string, before int64, limit int) (common.WorkbenchConversationDetail, error) {
	store, err := s.conversationStore()
	if err != nil {
		return common.WorkbenchConversationDetail{}, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return common.WorkbenchConversationDetail{}, err
	}
	if limit == 0 {
		limit = 30
	}
	if limit < 1 || limit > 50 || before < 0 {
		return common.WorkbenchConversationDetail{}, common.Err("INVALID_ARGUMENT", "Invalid conversation history bounds")
	}
	return store.WorkbenchConversation(ctx, scope, id, before, limit)
}

func (s *Service) DeleteWorkbenchConversation(ctx context.Context, kind, taskID, id string) error {
	store, err := s.conversationStore()
	if err != nil {
		return err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return err
	}
	s.conversations.mu.Lock()
	defer s.conversations.mu.Unlock()
	deleted, err := store.DeleteWorkbenchConversation(ctx, scope, id)
	if err != nil || !deleted {
		return err
	}
	for job, cancel := range s.conversations.jobs {
		if job.conversation == id {
			cancel()
		}
	}
	return nil
}

func (s *Service) WorkbenchConversationRequest(ctx context.Context, kind, taskID, id, request, client string, revision int64) (common.WorkbenchConversationRequest, error) {
	store, err := s.conversationStore()
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	return store.WorkbenchConversationRequest(ctx, scope, id, request, client, revision)
}

func (s *Service) RenewWorkbenchConversationRequest(ctx context.Context, kind, taskID, id, request, client string, revision int64) (common.WorkbenchConversationRequest, error) {
	store, err := s.conversationStore()
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	s.conversations.mu.Lock()
	defer s.conversations.mu.Unlock()
	if s.conversations.jobs[conversationJob{id, request, revision}] == nil {
		return common.WorkbenchConversationRequest{}, common.Err("NOT_FOUND", "Active conversation request not found")
	}
	now := conversationNow()
	if err := store.RenewWorkbenchConversationRequest(ctx, scope, id, request, client, revision, now, now+conversationLease.Milliseconds()); err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	return store.WorkbenchConversationRequest(ctx, scope, id, request, client, revision)
}

func (s *Service) CancelWorkbenchConversationRequest(ctx context.Context, kind, taskID, id, request, client string, revision int64) (common.WorkbenchConversationRequest, error) {
	store, err := s.conversationStore()
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	changed, err := store.CancelWorkbenchConversationRequest(ctx, scope, id, request, client, revision)
	if err != nil {
		return common.WorkbenchConversationRequest{}, err
	}
	result, err := store.WorkbenchConversationRequest(ctx, scope, id, request, client, revision)
	if changed && err == nil {
		s.conversations.mu.Lock()
		if cancel := s.conversations.jobs[conversationJob{id, request, result.Revision}]; cancel != nil {
			cancel()
		}
		s.conversations.mu.Unlock()
	}
	return result, err
}

func conversationMessages(turns []common.WorkbenchConversationTurn, message string) []common.AssistantMessage {
	total, first := len(message), len(turns)
	for first > 0 {
		turn := turns[first-1]
		size := len(turn.Question) + len(turn.Reply)
		if len(turn.Reply) > 8<<10 || total+size > 48<<10 {
			break
		}
		total += size
		first--
	}
	history := make([]common.AssistantMessage, 0, 2*(len(turns)-first)+1)
	for _, turn := range turns[first:] {
		history = append(history, common.AssistantMessage{Role: "user", Content: turn.Question}, common.AssistantMessage{Role: "assistant", Content: turn.Reply})
	}
	return append(history, common.AssistantMessage{Role: "user", Content: message})
}

func (s *Service) SendWorkbenchConversation(ctx context.Context, kind, taskID, id string, in common.WorkbenchConversationSend) (common.WorkbenchConversationRequest, error) {
	var empty common.WorkbenchConversationRequest
	store, err := s.conversationStore()
	if err != nil {
		return empty, err
	}
	scope, err := s.conversationScope(kind, taskID)
	if err != nil {
		return empty, err
	}
	if !in.AllowEgress {
		return empty, common.Err("FORBIDDEN", "Explicit approval is required to send data to the Provider")
	}
	if !validConversationRequestID(in.RequestID) || !validConversationRequestID(in.ClientID) ||
		in.ExpectedRevision < 0 || !utf8.ValidString(in.Message) || strings.TrimSpace(in.Message) == "" || len(in.Message) > 8<<10 ||
		in.ConfigVersion == "" || len(in.ConfigVersion) > 32 || (kind == "task" && in.AllowTaskLookup) {
		return empty, common.Err("INVALID_ARGUMENT", "Invalid conversation message or approval")
	}
	if previous, err := store.WorkbenchConversationRequest(ctx, scope, id, in.RequestID, in.ClientID, in.ExpectedRevision+1); err == nil {
		return previous, nil
	} else if common.ProtocolError(err).Code != "NOT_FOUND" {
		return empty, err
	}
	detail, err := store.WorkbenchConversation(ctx, scope, id, 0, 11)
	if err != nil {
		return empty, err
	}
	if detail.Conversation.Revision != in.ExpectedRevision {
		return empty, common.Err("CONFLICT", "Conversation changed")
	}
	intent, err := s.prepareWorkbenchAssistant(common.WorkbenchBYOKRunInput{
		Purpose: "assistant_chat", ObjectID: scope.TaskID, AllowTaskLookup: in.AllowTaskLookup,
		Messages: conversationMessages(detail.Turns, in.Message),
	})
	if err != nil {
		return empty, err
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil || s.byok.conversationReply {
		if previous, err := store.WorkbenchConversationRequest(ctx, scope, id, in.RequestID, in.ClientID, in.ExpectedRevision+1); err == nil {
			return previous, nil
		}
		return empty, common.Err("CONFLICT", "An inference is already active")
	}
	config, target, credentials, err := s.conversationProvider(in.ConfigVersion)
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return empty, common.Err("CONFLICT", "App is stopping")
	}
	s.conversations.mu.Lock()
	defer s.conversations.mu.Unlock()
	now := conversationNow()
	r, created, err := store.AdmitWorkbenchConversationRequest(ctx, scope, id, in, now, now+conversationLease.Milliseconds())
	if err != nil || !created {
		return r, err
	}
	job := conversationJob{id, r.ID, r.Revision}
	jobCtx, cancel := context.WithCancel(s.ctx)
	if s.conversations.jobs == nil {
		s.conversations.jobs = make(map[conversationJob]context.CancelFunc)
	}
	s.conversations.jobs[job] = cancel
	s.byok.conversationReply = true
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer func() {
			s.conversations.mu.Lock()
			delete(s.conversations.jobs, job)
			s.conversations.mu.Unlock()
		}()
		timeout := byokTimeout
		if in.AllowTaskLookup {
			timeout = assistantBYOKTimeout
		}
		if limit := s.byok.dependencies.Timeout; limit > 0 && limit < timeout {
			timeout = limit
		}
		replyCtx, stopReply := context.WithTimeout(jobCtx, timeout)
		reply, result := s.runConversationReply(replyCtx, stopReply, store, scope, id, in, r, config, target, credentials, intent.assistant)
		stopReply()
		s.byok.mu.Lock()
		s.byok.conversationReply = false
		s.byok.mu.Unlock()
		commitCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		claimed, err := s.finishConversationReply(commitCtx, store, scope, id, result, in, reply)
		stop()
		if err == nil && claimed {
			s.runConversationTitle(jobCtx, store, scope, id, in, target, credentials, config)
		}
	}()
	return r, nil
}

func (s *Service) finishConversationReply(ctx context.Context, store workbenchConversationStore, scope common.WorkbenchConversationScope, id string, result common.WorkbenchConversationRequest, in common.WorkbenchConversationSend, reply string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		result.Status, result.Code = "interrupted", "request_interrupted"
	}
	return store.FinishWorkbenchConversationRequest(ctx, scope, id, result, conversationNow(), in.Message, reply, in.AllowTitleEgress)
}

// conversationProvider is called while the provider lock serializes config
// changes with reply admission.
func (s *Service) conversationProvider(version string) (common.WorkbenchBYOKConfigRecord, integrations.WorkbenchBYOKTarget, integrations.WorkbenchCredentialStore, error) {
	var empty integrations.WorkbenchBYOKTarget
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return common.WorkbenchBYOKConfigRecord{}, empty, nil, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return config, empty, nil, err
	}
	if config.ConfigVersion != version || config.CredentialRef == "" {
		return config, empty, nil, common.Err("STALE_REVISION", "Provider configuration changed. Review it before sending again")
	}
	target, err := parseSavedWorkbenchBYOK(config)
	if err != nil {
		return config, empty, nil, common.Err("FORBIDDEN", "Saved Provider target is outside the approved scope")
	}
	credentials, err := s.workbenchBYOKCredentials()
	return config, target, credentials, err
}

func (s *Service) runConversationReply(ctx context.Context, stop context.CancelFunc, store workbenchConversationStore, scope common.WorkbenchConversationScope, id string, in common.WorkbenchConversationSend, r common.WorkbenchConversationRequest, config common.WorkbenchBYOKConfigRecord, target integrations.WorkbenchBYOKTarget, credentials integrations.WorkbenchCredentialStore, approved integrations.WorkbenchBYOKRequest) (string, common.WorkbenchConversationRequest) {
	active := func(ctx context.Context) bool {
		current, err := store.WorkbenchConversationRequest(ctx, scope, id, in.RequestID, in.ClientID, r.Revision)
		return ctx.Err() == nil && err == nil && current.Status == "running" && current.LeaseUntil > conversationNow()
	}
	sourceCheck := approved.Check
	approved.Check = func(ctx context.Context) bool {
		return active(ctx) && (sourceCheck == nil || sourceCheck(ctx))
	}
	r.Status, r.Code = "interrupted", "request_interrupted"
	if !active(ctx) {
		return "", r
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !active(ctx) {
					stop()
					return
				}
			}
		}
	}()
	defer func() { stop(); <-done }()
	key, err := credentials.Get(ctx, config.CredentialRef)
	if err != nil || key == "" {
		r.Status, r.Code = "failed", "credential_unavailable"
		return "", r
	}
	approved.ReserveUsage = s.reserveWorkbenchUsage("assistant_reply", id)
	reply, err := integrations.RunWorkbenchAssistant(ctx, s.byok.dependencies.Transport, target, key, approved, nil)
	switch {
	case ctx.Err() != nil:
		return "", r
	case err != nil:
		r.Status, r.Code = "failed", "provider_unavailable"
		if code, ok := err.(integrations.WorkbenchBYOKError); ok {
			r.Code = string(code)
		}
		return "", r
	case !utf8.ValidString(reply) || strings.TrimSpace(reply) == "":
		r.Status, r.Code = "failed", "invalid_response"
		return "", r
	default:
		r.Status, r.Code = "succeeded", ""
		return reply, r
	}
}

func (s *Service) conversationProviderStillApproved(version string, idle bool) bool {
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if idle && (s.byok.cancel != nil || s.byok.conversationReply) {
		return false
	}
	_, _, _, err := s.conversationProvider(version)
	return err == nil
}
