package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

const (
	byokTimeout          = 40 * time.Second
	assistantBYOKTimeout = 90 * time.Second
)

// WorkbenchBYOKDependencies injects test transports and isolated credential
// storage. Normal operation uses private profile files and the fixed HTTPS transport.
type WorkbenchBYOKDependencies struct {
	Credentials       integrations.WorkbenchCredentialStore
	LegacyCredentials integrations.WorkbenchCredentialStore
	Transport         http.RoundTripper
	Timeout           time.Duration
}

type workbenchBYOKState struct {
	mu                sync.Mutex
	dependencies      WorkbenchBYOKDependencies
	run               common.WorkbenchBYOKRun
	cancel            context.CancelFunc
	conversationReply bool
}

type workbenchBYOKStore interface {
	WorkbenchBYOKConfig() (common.WorkbenchBYOKConfigRecord, error)
	SaveWorkbenchBYOKConfig(common.WorkbenchBYOKConfigRecord) error
}

func (s *Service) workbenchBYOKStore() (workbenchBYOKStore, error) {
	store, ok := s.store.(workbenchBYOKStore)
	if !ok {
		return nil, common.Err("SOURCE_UNAVAILABLE", "BYOK configuration storage is unavailable")
	}
	return store, nil
}

func (s *Service) workbenchBYOKCredentials() (integrations.WorkbenchCredentialStore, error) {
	if store := s.byok.dependencies.Credentials; store != nil {
		return store, nil
	}
	return nil, common.Err("SOURCE_UNAVAILABLE", "Provider credential storage is unavailable")
}

func (s *Service) WorkbenchBYOKStatus() (common.WorkbenchBYOKStatus, error) {
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return common.WorkbenchBYOKStatus{}, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return common.WorkbenchBYOKStatus{}, err
	}
	return s.workbenchBYOKStatus(config), nil
}

func parseSavedWorkbenchBYOK(config common.WorkbenchBYOKConfigRecord) (integrations.WorkbenchBYOKTarget, error) {
	return integrations.ParseWorkbenchBYOKTarget(config.Provider, config.Endpoint, config.Model, config.TokenLimitField)
}

func (s *Service) workbenchBYOKStatus(config common.WorkbenchBYOKConfigRecord) common.WorkbenchBYOKStatus {
	out := common.WorkbenchBYOKStatus{State: "unconfigured", Protocol: "openai_chat_completions"}
	if config.CredentialRef != "" && config.ConfigVersion != "" {
		out.State = "configuration_invalid"
		if target, err := parseSavedWorkbenchBYOK(config); err == nil {
			settings := target.Config()
			out.State, out.Provider, out.Endpoint, out.Model = "configured", settings.Provider, settings.Endpoint, settings.Model
			out.TokenLimitField, out.ConfigVersion = settings.TokenLimitField, config.ConfigVersion
		}
	}
	if s.byok.run.ID != "" {
		run := s.byok.run
		out.LatestRun = &run
		if run.Code == string(integrations.BYOKCredentialInvalid) {
			out.State = "credential_invalid"
		}
	}
	return out
}

func (s *Service) SaveWorkbenchBYOK(ctx context.Context, input common.WorkbenchBYOKConfigInput) (common.WorkbenchBYOKStatus, error) {
	var empty common.WorkbenchBYOKStatus
	target, err := integrations.ParseWorkbenchBYOKTarget(input.Provider, input.Endpoint, input.Model, input.TokenLimitField)
	if err != nil {
		return empty, common.Err("INVALID_ARGUMENT", err.Error())
	}
	if len(input.Credential) > 1024 || strings.ContainsFunc(input.Credential, func(c rune) bool { return c <= 32 || c > 126 }) {
		return empty, common.Err("INVALID_ARGUMENT", "Provider credential has invalid characters or length")
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil || s.byok.conversationReply {
		return empty, common.Err("CONFLICT", "Wait for or cancel the active inference before changing configuration")
	}
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return empty, err
	}
	saved, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return empty, err
	}
	config := target.Config()
	if input.Credential == "" {
		if saved.CredentialRef == "" || saved.ConfigVersion == "" {
			return empty, common.Err("INVALID_ARGUMENT", "A Provider credential is required for setup")
		}
		prior, err := parseSavedWorkbenchBYOK(saved)
		if err != nil || prior.Config().Provider != config.Provider || prior.Config().Endpoint != config.Endpoint {
			return empty, common.Err("INVALID_ARGUMENT", "Enter a credential when changing the Provider or base URL")
		}
		if config == prior.Config() {
			return s.workbenchBYOKStatus(saved), nil
		}
		config.CredentialRef, config.ConfigVersion = saved.CredentialRef, common.ID()
		if err := store.SaveWorkbenchBYOKConfig(config); err != nil {
			return empty, err
		}
	} else {
		if saved.CredentialRef != "" && saved.ConfigVersion == "" {
			if err := s.deleteRevokedWorkbenchBYOKCredential(ctx, saved.CredentialRef); err != nil {
				return empty, err
			}
			saved.CredentialRef = ""
		}
		if err := s.saveWorkbenchBYOKCredential(ctx, store, &config, saved.CredentialRef, input.Credential); err != nil {
			return empty, err
		}
	}
	s.byok.run = common.WorkbenchBYOKRun{}
	s.volatileRevision.Add(1)
	return s.workbenchBYOKStatus(config), nil
}

func (s *Service) saveWorkbenchBYOKCredential(ctx context.Context, store workbenchBYOKStore, config *common.WorkbenchBYOKConfigRecord, priorRef, secret string) error {
	credentials, err := s.workbenchBYOKCredentials()
	if err != nil {
		return err
	}
	ref := common.ID()
	if err := credentials.Put(ctx, ref, secret); err != nil {
		return common.Err("SOURCE_UNAVAILABLE", "Could not store the Provider credential")
	}
	cleanup := func(ref string) {
		if ref != "" {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_ = credentials.Delete(cleanupCtx, ref)
		}
	}
	config.CredentialRef, config.ConfigVersion = ref, common.ID()
	if err := store.SaveWorkbenchBYOKConfig(*config); err != nil {
		cleanup(ref)
		return err
	}
	cleanup(priorRef)
	return nil
}

func (s *Service) ClearWorkbenchBYOK(ctx context.Context) (common.WorkbenchBYOKStatus, error) {
	var empty common.WorkbenchBYOKStatus
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil || s.byok.conversationReply {
		return empty, common.Err("CONFLICT", "Wait for or cancel the active inference before clearing configuration")
	}
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return empty, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return empty, err
	}
	if config.CredentialRef != "" {
		// A record holding only the reference is revoked and may only be
		// used for deletion. Persist it before calling the credential store.
		if config.ConfigVersion != "" {
			revoked := common.WorkbenchBYOKConfigRecord{CredentialRef: config.CredentialRef}
			if err := store.SaveWorkbenchBYOKConfig(revoked); err != nil {
				return empty, err
			}
			s.byok.run = common.WorkbenchBYOKRun{}
			s.volatileRevision.Add(1)
		}
		if err := s.deleteRevokedWorkbenchBYOKCredential(ctx, config.CredentialRef); err != nil {
			return empty, err
		}
	}
	if err := store.SaveWorkbenchBYOKConfig(common.WorkbenchBYOKConfigRecord{}); err != nil {
		return empty, err
	}
	s.byok.run = common.WorkbenchBYOKRun{}
	s.volatileRevision.Add(1)
	return s.workbenchBYOKStatus(common.WorkbenchBYOKConfigRecord{}), nil
}

func (s *Service) deleteRevokedWorkbenchBYOKCredential(ctx context.Context, ref string) error {
	credentials, err := s.workbenchBYOKCredentials()
	if err != nil {
		return err
	}
	if err := credentials.Delete(ctx, ref); err != nil && !agentControlMissing(err) {
		return common.Err("SOURCE_UNAVAILABLE", "Could not clear the Provider credential")
	}
	return nil
}

type workbenchBYOKIntent struct {
	input              common.WorkbenchBYOKRunInput
	assistant          integrations.WorkbenchBYOKRequest
	assistantFields    []string
	facts              workbenchBYOKTaskFacts
	question           *common.WorkbenchIntentQuestion
	shortIntentState   string
	shortIntentChinese bool
}

type workbenchBYOKTaskFacts struct {
	common.WorkbenchAgentTaskFacts
	targetVersion     string
	connectionVersion int64
}

func (s *Service) byokTaskFacts(input common.WorkbenchBYOKRunInput) (workbenchBYOKTaskFacts, error) {
	var empty workbenchBYOKTaskFacts
	access, err := s.WorkbenchAgentAccess(input.DelegationID)
	if err != nil {
		return empty, err
	}
	facts, err := access.ReadTask(input.ObjectID)
	if err != nil {
		return empty, err
	}
	connection, err := s.WorkbenchSnapshot(facts.ConnectionID)
	if err != nil {
		return empty, err
	}
	if connection.Kind != common.WorkbenchObsidianTasks || connection.ParentConnectionID != "" ||
		!connection.WriteEnabled || !connection.Capabilities.SetState {
		return empty, common.Err("FORBIDDEN", "Source is outside the approved BYOK disclosure scope")
	}
	if facts.State != "open" && facts.State != "done" {
		return empty, common.Err("STALE_REVISION", "Task state could not be verified for disclosure")
	}
	task, err := s.WorkbenchTask(input.ObjectID)
	if err != nil {
		return empty, err
	}
	if task.TargetVersion == "" || task.ConnectionID != connection.ID || task.ConnectionVersion != connection.Version || task.State != facts.State {
		return empty, common.Err("STALE_REVISION", "Source facts could not be verified for disclosure")
	}
	return workbenchBYOKTaskFacts{WorkbenchAgentTaskFacts: facts, targetVersion: task.TargetVersion, connectionVersion: task.ConnectionVersion}, nil
}

func (s *Service) StartWorkbenchBYOK(input common.WorkbenchBYOKRunInput) (common.WorkbenchBYOKRun, error) {
	var empty common.WorkbenchBYOKRun
	if !input.AllowEgress {
		return empty, common.Err("FORBIDDEN", "Explicit approval is required to send data to the Provider")
	}
	intent := workbenchBYOKIntent{input: input}
	if input.Purpose != "assistant_chat" && (input.Messages != nil || input.AllowTaskLookup) {
		return empty, common.Err("INVALID_ARGUMENT", "Messages and task lookup require assistant_chat")
	}
	switch input.Purpose {
	case "assistant_chat":
		if strings.TrimSpace(input.ConfigVersion) == "" {
			return empty, common.Err("INVALID_ARGUMENT", "Assistant chat requires the approved Provider configuration version")
		}
	case "connection_check":
		if input.DelegationID != "" || input.ObjectID != "" || (input.DesiredState != "" || input.Intent != "") {
			return empty, common.Err("INVALID_ARGUMENT", "Connection checks use a fixed synthetic prompt")
		}
	case "task_state":
		if input.Intent != "" || input.DelegationID == "" || input.ObjectID == "" || (input.DesiredState != "open" && input.DesiredState != "done") {
			return empty, common.Err("INVALID_ARGUMENT", "Provide one delegated object and an explicit desired state")
		}
		facts, err := s.byokTaskFacts(input)
		if err != nil {
			return empty, err
		}
		if facts.State == input.DesiredState {
			return empty, common.Err("CONFLICT", "Task already has the requested state")
		}
		intent.facts = facts
	case "short_intent":
		if input.DesiredState != "" {
			return empty, common.Err("INVALID_ARGUMENT", "Provide a short intent without a predetermined task state")
		}
		var err error
		intent, err = s.prepareWorkbenchShortIntent(input)
		if err != nil {
			return empty, err
		}
	default:
		return empty, common.Err("INVALID_ARGUMENT", "Choose a supported inference purpose")
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if input.Purpose != "assistant_chat" && (s.byok.cancel != nil || s.byok.conversationReply) {
		return empty, common.Err("CONFLICT", "An inference is already active")
	}
	if intent.question != nil {
		run := common.WorkbenchBYOKRun{ID: common.ID()}
		setWorkbenchIntentQuestion(&run, intent.question)
		s.byok.run = run
		s.volatileRevision.Add(1)
		return run, nil
	}
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return empty, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return empty, err
	}
	if input.Purpose == "assistant_chat" {
		if input.ConfigVersion != config.ConfigVersion || config.CredentialRef == "" {
			return empty, common.Err("STALE_REVISION", "Provider configuration changed. Review it before sending again")
		}
		if s.byok.cancel != nil || s.byok.conversationReply {
			return empty, common.Err("CONFLICT", "An inference is already active")
		}
		intent, err = s.prepareWorkbenchAssistant(input)
		if err != nil {
			return empty, err
		}
	}
	if config.CredentialRef == "" || config.ConfigVersion == "" {
		return empty, common.Err("CONFLICT", "Configure the Provider before starting inference")
	}
	target, err := parseSavedWorkbenchBYOK(config)
	if err != nil {
		return empty, common.Err("FORBIDDEN", "Saved Provider target is outside the approved scope")
	}
	credentials, err := s.workbenchBYOKCredentials()
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return empty, common.Err("CONFLICT", "App is stopping")
	}
	timeout := byokTimeout
	if input.AllowTaskLookup {
		timeout = assistantBYOKTimeout
	}
	if limit := s.byok.dependencies.Timeout; limit > 0 && limit < timeout {
		timeout = limit
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	run := common.WorkbenchBYOKRun{ID: common.ID(), Status: "running"}
	if input.Purpose == "short_intent" {
		selected := target.Config()
		run.Audit = &common.WorkbenchIntentAudit{Provider: selected.Provider, Endpoint: selected.Endpoint, Model: selected.Model,
			SourceFields: []string{"state"}, ObservedState: intent.facts.State, ApprovedProviderFields: []string{"intent", "state"}}
	}
	s.byok.run, s.byok.cancel = run, cancel
	s.volatileRevision.Add(1)
	s.wg.Add(1)
	go s.executeWorkbenchBYOK(ctx, cancel, run, credentials, config.CredentialRef, target, intent)
	return run, nil
}

func (s *Service) WorkbenchBYOKRun(id string) (common.WorkbenchBYOKRun, error) {
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	return s.workbenchBYOKRun(id)
}

func (s *Service) workbenchBYOKRun(id string) (common.WorkbenchBYOKRun, error) {
	if id == "" || id != s.byok.run.ID {
		return common.WorkbenchBYOKRun{}, common.Err("NOT_FOUND", "Inference not found")
	}
	return s.byok.run, nil
}

func (s *Service) CancelWorkbenchBYOK(id string) (common.WorkbenchBYOKRun, error) {
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	run, err := s.workbenchBYOKRun(id)
	if err == nil && s.byok.cancel != nil {
		s.byok.cancel()
		s.byok.run.Status = "cancelling"
		s.byok.run.Code = ""
		run = s.byok.run
		s.volatileRevision.Add(1)
	}
	return run, err
}

func (s *Service) executeWorkbenchBYOK(ctx context.Context, cancel context.CancelFunc, run common.WorkbenchBYOKRun, credentials integrations.WorkbenchCredentialStore, ref string, target integrations.WorkbenchBYOKTarget, intent workbenchBYOKIntent) {
	defer s.wg.Done()
	defer cancel()
	key, err := credentials.Get(ctx, ref)
	var output string
	switch {
	case err != nil && common.ProtocolError(err).Code != "NOT_FOUND":
		err = integrations.BYOKCredentialUnavailable
	case err != nil || key == "":
		err = integrations.BYOKCredentialInvalid
	default:
		approved := s.workbenchBYOKPrompt(intent)
		switch intent.input.Purpose {
		case "assistant_chat":
			approved.ReserveUsage = s.reserveWorkbenchUsage("assistant_reply", "")
		case "short_intent", "task_state":
			approved.ReserveUsage = s.reserveWorkbenchUsage(intent.input.Purpose, "")
		}

		approved.Sending = func(active bool) {
			s.byok.mu.Lock()
			defer s.byok.mu.Unlock()
			if s.byok.run.ID != run.ID || s.byok.run.Status != "running" {
				return
			}
			s.byok.run.Code = ""
			if active {
				s.byok.run.Code = "sending"
			}
			s.volatileRevision.Add(1)
		}
		if intent.input.Purpose == "assistant_chat" {
			output, err = integrations.RunWorkbenchAssistant(ctx, s.byok.dependencies.Transport, target, key, approved, func(provider, host string, fields []string) {
				run.AssistantAudit = &common.WorkbenchAssistantAudit{Provider: provider, Host: host, Fields: append(fields, intent.assistantFields...)}
				s.byok.mu.Lock()
				s.byok.run.AssistantAudit = run.AssistantAudit
				s.volatileRevision.Add(1)
				s.byok.mu.Unlock()
			})
		} else {
			output, err = integrations.RunWorkbenchPi(ctx, s.byok.dependencies.Transport, target, key, approved)
		}
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	s.finishWorkbenchBYOK(ctx, &run, output, err, intent)
	s.byok.run, s.byok.cancel = run, nil
	s.volatileRevision.Add(1)
}

func (s *Service) workbenchBYOKPrompt(intent workbenchBYOKIntent) integrations.WorkbenchBYOKRequest {
	if intent.input.Purpose == "assistant_chat" {
		return intent.assistant
	}
	system, user := "Reply with plain text. Do not use tools.", "Briefly acknowledge this connection check."
	var check func(context.Context) bool
	if intent.input.Purpose == "task_state" {
		system = "Propose only one task state. Reply exactly open or done, with no other text and no tool calls."
		user = "Current state: " + intent.facts.State + ". Requested state: " + intent.input.DesiredState + "."
	}
	if intent.input.Purpose == "short_intent" {
		system = "Interpret the user's intent using the task state. Reply with exactly one action: complete, reopen, or clarify. If intent or state is unclear or no state change is needed, reply clarify. Do not use tools."
		user = "Current task state: " + intent.facts.State + "\nUser intent: " + workbenchCanonicalIntent(intent.shortIntentState)
	}
	if intent.input.Purpose == "task_state" || intent.input.Purpose == "short_intent" {
		check = func(ctx context.Context) bool {
			current, err := s.byokTaskFacts(intent.input)
			return ctx.Err() == nil && err == nil && current == intent.facts
		}
	}

	return integrations.WorkbenchBYOKRequest{Messages: []integrations.WorkbenchBYOKMessage{
		{Role: "system", Content: system}, {Role: "user", Content: user},
	}, Check: check}
}

func (s *Service) finishWorkbenchBYOK(ctx context.Context, run *common.WorkbenchBYOKRun, output string, err error, intent workbenchBYOKIntent) {
	run.Status = "failed"
	switch ctx.Err() {
	case context.Canceled:
		run.Status, run.Code = "cancelled", "cancelled"
		return
	case context.DeadlineExceeded:
		run.Status, run.Code = "timed_out", "timed_out"
		return
	}
	if err != nil {
		code, ok := errors.AsType[integrations.WorkbenchBYOKError](err)
		if !ok {
			code = integrations.BYOKRuntimeUnavailable
		}
		run.Code = string(code)
		return
	}
	if intent.input.Purpose == "assistant_chat" {
		run.Status, run.Reply = "succeeded", output
		return
	}
	if intent.input.Purpose == "connection_check" {
		if strings.TrimSpace(output) != "" {
			run.Status, run.Code = "succeeded", "connection_verified"
		} else {
			run.Code = string(integrations.BYOKInvalidResponse)
		}
		return
	}
	if intent.input.Purpose == "short_intent" {
		s.finishWorkbenchShortIntent(ctx, run, output, intent)
		return
	}
	if output != intent.input.DesiredState {
		run.Code = string(integrations.BYOKInvalidResponse)
		return
	}
	current, err := s.byokTaskFacts(intent.input)
	if err != nil || current != intent.facts {
		run.Code = string(integrations.BYOKEgressDenied)
		return
	}
	id := "byok-" + run.ID
	actions := []common.WorkbenchAgentStateAction{{ObjectID: intent.input.ObjectID, State: output}}
	_, err = s.proposeWorkbenchAgentControl(ctx, intent.input.DelegationID, id, actions, "", true, "Inference candidate requires host review", nil)
	if err != nil {
		run.Code = "proposal_rejected"
		return
	}
	run.Status, run.ProposalID = "succeeded", id
}
