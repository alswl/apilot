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

const byokTimeout = 40 * time.Second

// WorkbenchBYOKDependencies injects test transports and isolated credential
// storage. The normal application uses Keychain and the fixed HTTPS transport.
type WorkbenchBYOKDependencies struct {
	Credentials integrations.WorkbenchCredentialStore
	Transport   http.RoundTripper
	Timeout     time.Duration
}

type workbenchBYOKState struct {
	mu           sync.Mutex
	dependencies WorkbenchBYOKDependencies
	run          common.WorkbenchBYOKRun
	cancel       context.CancelFunc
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
	ns, err := integrations.WorkbenchCredentialNamespace(s.dir)
	if err != nil {
		return nil, common.Err("SOURCE_UNAVAILABLE", "Provider credential storage is unavailable")
	}
	return integrations.NewWorkbenchKeychain(strings.Replace(ns, ".github.", ".byok.", 1)), nil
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

func (s *Service) workbenchBYOKStatus(config common.WorkbenchBYOKConfigRecord) common.WorkbenchBYOKStatus {
	out := common.WorkbenchBYOKStatus{State: "unconfigured", Provider: "deepseek", Protocol: "openai_chat_completions"}
	if config.CredentialRef != "" {
		out.State = "configuration_invalid"
		if integrations.WorkbenchBYOKEndpointConfig(config.Endpoint, config.Model) {
			out.State, out.Endpoint, out.Model = "configured", integrations.WorkbenchBYOKEndpoint, integrations.WorkbenchBYOKModel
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
	if !integrations.WorkbenchBYOKEndpointConfig(input.Endpoint, input.Model) {
		return empty, common.Err("INVALID_ARGUMENT", "Use the approved DeepSeek HTTPS endpoint and deepseek-flash model")
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil {
		return empty, common.Err("CONFLICT", "Wait for or cancel the active inference before changing configuration")
	}
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return empty, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return empty, err
	}
	if input.Credential == "" {
		if config.CredentialRef == "" {
			return empty, common.Err("INVALID_ARGUMENT", "A Provider credential is required for setup")
		}
		return s.workbenchBYOKStatus(config), nil
	}
	if len(input.Credential) > 1024 || strings.ContainsFunc(input.Credential, func(c rune) bool { return c <= 32 || c > 126 }) {
		return empty, common.Err("INVALID_ARGUMENT", "Provider credential has invalid characters or length")
	}
	credentials, err := s.workbenchBYOKCredentials()
	if err != nil {
		return empty, err
	}
	if config.CredentialRef != "" {
		if !integrations.WorkbenchBYOKEndpointConfig(config.Endpoint, config.Model) {
			return empty, common.Err("CONFLICT", "Clear the invalid Provider configuration before setup")
		}
		updater, ok := credentials.(integrations.WorkbenchCredentialUpdater)
		if !ok {
			return empty, common.Err("SOURCE_UNAVAILABLE", "Provider credential replacement is unavailable")
		}
		err := updater.Replace(ctx, config.CredentialRef, input.Credential)
		if agentControlMissing(err) {
			err = credentials.Put(ctx, config.CredentialRef, input.Credential)
		}
		if err != nil {
			return empty, common.Err("SOURCE_UNAVAILABLE", "Could not replace the Provider credential")
		}
		s.byok.run = common.WorkbenchBYOKRun{}
		s.volatileRevision.Add(1)
		return s.workbenchBYOKStatus(config), nil
	}
	ref := common.ID()
	if err := credentials.Put(ctx, ref, input.Credential); err != nil {
		return empty, common.Err("SOURCE_UNAVAILABLE", "Could not store the Provider credential")
	}
	config = common.WorkbenchBYOKConfigRecord{Endpoint: integrations.WorkbenchBYOKEndpoint, Model: input.Model, CredentialRef: ref}
	cleanup := func(ref string) {
		if ref != "" {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_ = credentials.Delete(cleanupCtx, ref)
		}
	}
	if err := store.SaveWorkbenchBYOKConfig(config); err != nil {
		cleanup(ref)
		return empty, err
	}
	s.byok.run = common.WorkbenchBYOKRun{}
	s.volatileRevision.Add(1)
	return s.workbenchBYOKStatus(config), nil
}

func (s *Service) ClearWorkbenchBYOK(ctx context.Context) (common.WorkbenchBYOKStatus, error) {
	var empty common.WorkbenchBYOKStatus
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil {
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
		credentials, err := s.workbenchBYOKCredentials()
		if err != nil {
			return empty, err
		}
		if err := credentials.Delete(ctx, config.CredentialRef); err != nil && !agentControlMissing(err) {
			return empty, common.Err("SOURCE_UNAVAILABLE", "Could not clear the Provider credential")
		}
	}
	if err := store.SaveWorkbenchBYOKConfig(common.WorkbenchBYOKConfigRecord{}); err != nil {
		return empty, err
	}
	s.byok.run = common.WorkbenchBYOKRun{}
	s.volatileRevision.Add(1)
	return s.workbenchBYOKStatus(common.WorkbenchBYOKConfigRecord{}), nil
}

type workbenchBYOKIntent struct {
	input common.WorkbenchBYOKRunInput
	facts workbenchBYOKTaskFacts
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
		!connection.WriteEnabled || !connection.Capabilities.SetState || (facts.State != "open" && facts.State != "done") {
		return empty, common.Err("FORBIDDEN", "Source is outside the approved BYOK disclosure scope")
	}
	task, err := s.WorkbenchTask(input.ObjectID)
	if err != nil {
		return empty, err
	}
	if task.TargetVersion == "" || task.ConnectionID != connection.ID || task.ConnectionVersion != connection.Version || task.State != facts.State {
		return empty, common.Err("FORBIDDEN", "Source facts could not be verified for disclosure")
	}
	return workbenchBYOKTaskFacts{WorkbenchAgentTaskFacts: facts, targetVersion: task.TargetVersion, connectionVersion: task.ConnectionVersion}, nil
}

func (s *Service) StartWorkbenchBYOK(input common.WorkbenchBYOKRunInput) (common.WorkbenchBYOKRun, error) {
	var empty common.WorkbenchBYOKRun
	if !input.AllowEgress {
		return empty, common.Err("FORBIDDEN", "Explicit approval is required to send data to the Provider")
	}
	intent := workbenchBYOKIntent{input: input}
	switch input.Purpose {
	case "connection_check":
		if input.DelegationID != "" || input.ObjectID != "" || input.DesiredState != "" {
			return empty, common.Err("INVALID_ARGUMENT", "Connection checks use a fixed synthetic prompt")
		}
	case "task_state":
		if input.DelegationID == "" || input.ObjectID == "" || (input.DesiredState != "open" && input.DesiredState != "done") {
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
	default:
		return empty, common.Err("INVALID_ARGUMENT", "Choose a supported inference purpose")
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	if s.byok.cancel != nil {
		return empty, common.Err("CONFLICT", "An inference is already active")
	}
	store, err := s.workbenchBYOKStore()
	if err != nil {
		return empty, err
	}
	config, err := store.WorkbenchBYOKConfig()
	if err != nil {
		return empty, err
	}
	if config.CredentialRef == "" {
		return empty, common.Err("CONFLICT", "Configure the Provider before starting inference")
	}
	if !integrations.WorkbenchBYOKEndpointConfig(config.Endpoint, config.Model) {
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
	if limit := s.byok.dependencies.Timeout; limit > 0 && limit < timeout {
		timeout = limit
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	run := common.WorkbenchBYOKRun{ID: common.ID(), Status: "running"}
	s.byok.run, s.byok.cancel = run, cancel
	s.volatileRevision.Add(1)
	s.wg.Add(1)
	go s.executeWorkbenchBYOK(ctx, cancel, run, credentials, config.CredentialRef, intent)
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
		run = s.byok.run
		s.volatileRevision.Add(1)
	}
	return run, err
}

func (s *Service) executeWorkbenchBYOK(ctx context.Context, cancel context.CancelFunc, run common.WorkbenchBYOKRun, credentials integrations.WorkbenchCredentialStore, ref string, intent workbenchBYOKIntent) {
	defer s.wg.Done()
	defer cancel()
	key, err := credentials.Get(ctx, ref)
	var output string
	if err != nil || key == "" {
		err = integrations.BYOKCredentialInvalid
	} else {
		output, err = integrations.RunWorkbenchPi(ctx, s.byok.dependencies.Transport, key, s.workbenchBYOKPrompt(intent))
	}
	s.byok.mu.Lock()
	defer s.byok.mu.Unlock()
	s.finishWorkbenchBYOK(ctx, &run, output, err, intent)
	s.byok.run, s.byok.cancel = run, nil
	s.volatileRevision.Add(1)
}

func (s *Service) workbenchBYOKPrompt(intent workbenchBYOKIntent) integrations.WorkbenchBYOKRequest {
	system, user := "Return exactly the requested marker. Do not use tools.", "Return M3_PI_CONNECTION_OK."
	var check func(context.Context) bool
	if intent.input.Purpose == "task_state" {
		system = "Propose only one task state. Reply exactly open or done, with no other text and no tool calls."
		user = "Current state: " + intent.facts.State + ". Requested state: " + intent.input.DesiredState + "."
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
	if intent.input.Purpose == "connection_check" {
		if output == "M3_PI_CONNECTION_OK" {
			run.Status, run.Code = "succeeded", "connection_verified"
		} else {
			run.Code = string(integrations.BYOKInvalidResponse)
		}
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
	_, err = s.proposeWorkbenchAgentControl(ctx, intent.input.DelegationID, id, actions, "", true, "Inference candidate requires host review")
	if err != nil {
		run.Code = "proposal_rejected"
		return
	}
	run.Status, run.ProposalID = "succeeded", id
}
