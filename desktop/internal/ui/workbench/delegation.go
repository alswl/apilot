package workbench

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo"
)

type delegationCaller interface {
	Call(string, any) (json.RawMessage, error)
}

type delegationWorkspace struct {
	settingsAssistantEntry                               assistantEntry
	settingsLoaded, settingsLoading, settingsReturnFocus bool
	tasks                                                map[string]*taskDelegation
	active, returnFocus                                  string
	focusInput                                           bool
	provider                                             common.WorkbenchBYOKStatus
	providerError                                        string
	settingsBusy, settingsFocus, confirmRemoval          bool
	endpoint, model, providerID, tokenField, password    string
	revision                                             uint64
	refreshing, queued, polling                          bool
}

type taskDelegation struct {
	id, intent, problem string
	busy                bool
	run                 common.WorkbenchBYOKRun
	result              common.WorkbenchAgentControlResult
}

type delegationProposalInput struct {
	Delegation string `json:"delegation"`
	Proposal   string `json:"proposal"`
	Body       any    `json:"body,omitempty"`
}

func (m *mockup) delegationCaller() delegationCaller {
	if m.devDelegation != nil {
		return m.devDelegation
	}
	if m.hosted && m.live != nil {
		return m.live
	}
	return nil
}

func delegationCall[T any](caller delegationCaller, method string, input any) (T, error) {
	var out T
	raw, err := caller.Call(method, input)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func delegationRequest[T any](m *mockup, work func(delegationCaller) (T, error), done func(T, error)) {
	caller := m.delegationCaller()
	if caller == nil {
		return
	}
	if m.devDelegation != nil {
		value, err := work(caller)
		done(value, err)
		m.invalidateLiveWindow()
		return
	}
	go func() {
		value, err := work(caller)
		mygo.RunOnMain(func() {
			done(value, err)
			m.invalidateLiveWindow()
			if m.settingsTab == aiPreferenceTab && m.preferences != nil && !m.preferences.IsDestroyed() {
				m.preferences.Invalidate()
			}
		})
	}()
}

func (m *mockup) canDelegateTask(task sourceObject) bool {
	if m.delegationCaller() == nil || task.Kind != common.WorkbenchObsidianTasks || !m.canToggleSourceTask(task) ||
		task.ID == "" || (task.State != "open" && task.State != "done") || m.liveStale {
		return false
	}
	connection := m.taskConnection(task)
	return connection != nil && !connection.Paused && !connection.PluginDisabled
}

func (m *mockup) showDelegation(task sourceObject) {
	if !m.canDelegateTask(task) && m.delegation.tasks[task.ID] == nil {
		return
	}
	d := &m.delegation
	if d.tasks == nil {
		d.tasks = make(map[string]*taskDelegation)
	}
	if d.tasks[task.ID] == nil {
		d.tasks[task.ID] = &taskDelegation{}
	}
	d.active, d.focusInput = task.ID, true
	m.refreshDelegation()
}

func (m *mockup) hideDelegation() {
	d := &m.delegation
	d.returnFocus, d.active = d.active, ""
}

func inferenceInProgress(run common.WorkbenchBYOKRun) bool {
	return run.Status == "running" || run.Status == "cancelling"
}

func (d *delegationWorkspace) inferenceActive() bool {
	if d.provider.LatestRun != nil && inferenceInProgress(*d.provider.LatestRun) {
		return true
	}
	for _, item := range d.tasks {
		if inferenceInProgress(item.run) {
			return true
		}
	}
	return false
}

func delegationError(err error) string {
	if err == nil {
		return ""
	}
	switch common.ProtocolError(err).Code {
	case "FORBIDDEN", "UNAUTHORIZED":
		return "access"
	case "STALE_REVISION":
		return "stale"
	case "INVALID_ARGUMENT":
		return "input"
	case "CONFLICT":
		return "conflict"
	default:
		return "unavailable"
	}
}

func (m *mockup) startShortIntent(task sourceObject, s *taskDelegation) {
	d := &m.delegation
	if !m.canDelegateTask(task) || s.busy || d.inferenceActive() || strings.TrimSpace(s.intent) == "" ||
		d.provider.State != "configured" || proposalBlocksIntent(s.result) || awaitingProposal(s) {
		return
	}
	intent, id := s.intent, s.id
	approvedTarget := d.provider
	s.busy, s.problem = true, ""
	d.revision++
	type response struct {
		id  string
		run common.WorkbenchBYOKRun
	}
	delegationRequest(m, func(c delegationCaller) (response, error) {
		current, err := delegationCall[common.WorkbenchBYOKStatus](c, "workbench.byok.status", nil)
		if err != nil {
			return response{id: id}, err
		}
		if current.State != "configured" || current.Provider != approvedTarget.Provider || current.Endpoint != approvedTarget.Endpoint ||
			current.Model != approvedTarget.Model || current.TokenLimitField != approvedTarget.TokenLimitField {
			return response{id: id}, common.Err("STALE_REVISION", "Provider configuration changed")
		}
		if id == "" {
			created, err := delegationCall[struct {
				ID string `json:"id"`
			}](c, "workbench.agent.create", map[string][]string{"object_ids": {task.ID}})
			if err != nil {
				return response{}, err
			}
			id = created.ID
		}
		run, err := delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.start", common.WorkbenchBYOKRunInput{
			Purpose: "short_intent", AllowEgress: true, DelegationID: id, ObjectID: task.ID, Intent: intent,
		})
		return response{id, run}, err
	}, func(res response, err error) {
		s.id, s.busy, s.problem = res.id, false, delegationError(err)
		if err == nil {
			s.run, s.result = res.run, common.WorkbenchAgentControlResult{}
		}
		d.revision++
		m.refreshDelegation()
	})
}

func awaitingProposal(s *taskDelegation) bool {
	return s.run.ProposalID != "" && s.result.Proposal.ID == ""
}

func proposalBlocksIntent(result common.WorkbenchAgentControlResult) bool {
	return result.Proposal.Status == "review" || slices.ContainsFunc(result.Outcomes, func(o common.WorkbenchAgentControlOutcome) bool {
		return o.Status == "pending_verification"
	})
}

func (m *mockup) cancelDelegationRun(s *taskDelegation) {
	if s.busy || s.run.Status != "running" {
		return
	}
	s.busy = true
	m.delegation.revision++
	id := s.run.ID
	delegationRequest(m, func(c delegationCaller) (common.WorkbenchBYOKRun, error) {
		return delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.cancel", map[string]string{"id": id})
	}, func(run common.WorkbenchBYOKRun, err error) {
		s.busy, s.problem = false, delegationError(err)
		if err == nil {
			s.run = run
		}
		m.delegation.revision++
		m.refreshDelegation()
	})
}

func (m *mockup) actOnDelegation(s *taskDelegation, method string, body any) {
	if s.busy || s.result.Proposal.ID == "" {
		return
	}
	s.busy, s.problem = true, ""
	m.delegation.revision++
	input := delegationProposalInput{Delegation: s.id, Proposal: s.result.Proposal.ID, Body: body}
	delegationRequest(m, func(c delegationCaller) (common.WorkbenchAgentControlResult, error) {
		return delegationCall[common.WorkbenchAgentControlResult](c, method, input)
	}, func(result common.WorkbenchAgentControlResult, err error) {
		s.busy, s.problem = false, delegationError(err)
		if err == nil {
			m.readDelegationResult(s, result)
			if method == "workbench.agent.recover" {
				s.run.ProposalID = result.Proposal.ID
			}
		}
		m.delegation.revision++
		m.refreshDelegation()

	})
}

func (m *mockup) refreshDelegation() {
	caller := m.delegationCaller()
	if caller == nil {
		return
	}
	d := &m.delegation
	if d.refreshing {
		d.queued = true
		return
	}
	d.refreshing = true
	revision := d.revision
	type target struct {
		task, delegation, run, proposal string
	}
	var targets []target
	for id, s := range d.tasks {
		if !s.busy && s.id != "" && (id == d.active || inferenceInProgress(s.run) || proposalBlocksIntent(s.result) || awaitingProposal(s)) {
			targets = append(targets, target{id, s.id, s.run.ID, s.result.Proposal.ID})
		}
	}
	type snapshot struct {
		config    common.WorkbenchBYOKStatus
		proposals map[string]common.WorkbenchAgentControlResult
		missing   map[string]bool
		runs      map[string]common.WorkbenchBYOKRun
	}
	delegationRequest(m, func(c delegationCaller) (snapshot, error) {
		config, err := delegationCall[common.WorkbenchBYOKStatus](c, "workbench.byok.status", nil)
		snap := snapshot{config: config, proposals: make(map[string]common.WorkbenchAgentControlResult), missing: make(map[string]bool), runs: make(map[string]common.WorkbenchBYOKRun)}
		if err != nil {
			return snap, err
		}
		for _, item := range targets {
			id := item.proposal
			if config.LatestRun != nil && config.LatestRun.ID == item.run {
				snap.runs[item.task] = *config.LatestRun
			} else if item.run != "" {
				run, err := delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.run", map[string]string{"id": item.run})
				if err == nil {
					snap.runs[item.task] = run
				}
			}
			if id == "" {
				id = snap.runs[item.task].ProposalID
			}
			if id == "" {
				continue
			}
			p, err := delegationCall[common.WorkbenchAgentControlResult](c, "workbench.agent.show", delegationProposalInput{Delegation: item.delegation, Proposal: id})
			if err == nil {
				snap.proposals[item.task] = p
			} else {
				snap.missing[item.task] = true
			}
		}
		return snap, nil
	}, func(snap snapshot, err error) {
		d.refreshing = false
		if revision == d.revision {
			if d.settingsLoading {
				d.settingsLoading = false
				d.providerError = delegationError(err)
				if err == nil {
					d.settingsLoaded = true
					d.providerID, d.endpoint, d.model, d.tokenField = snap.config.Provider, snap.config.Endpoint, snap.config.Model, snap.config.TokenLimitField
				}
			}
			if err == nil {
				d.provider = snap.config
				for _, item := range targets {
					s := d.tasks[item.task]
					if run, ok := snap.runs[item.task]; ok {
						s.run = run
					} else if inferenceInProgress(s.run) && (snap.config.LatestRun == nil || snap.config.LatestRun.ID != s.run.ID) {
						s.run.Status = "failed"
						s.problem = "unavailable"
					}
					if proposal, ok := snap.proposals[item.task]; ok {
						m.readDelegationResult(s, proposal)
					}
					if snap.missing[item.task] {
						s.problem = "unavailable"
					}
				}
			}
		}
		if d.queued || revision != d.revision {
			d.queued = false
			m.refreshDelegation()
		}
		m.pollDelegation()
	})
}

func (m *mockup) readDelegationResult(s *taskDelegation, result common.WorkbenchAgentControlResult) {
	changed := s.result.Proposal.ID != result.Proposal.ID || !slices.Equal(s.result.Outcomes, result.Outcomes)
	s.result = result
	if changed && m.devDelegation != nil {
		m.devDelegation.updateTask(m)
	}
	if changed && m.live != nil && len(result.Outcomes) > 0 {
		m.refreshLive()
	}
}

func (m *mockup) pollDelegation() {
	d := &m.delegation
	if d.polling || m.devDelegation != nil {
		return
	}
	waiting := d.inferenceActive()
	for _, s := range d.tasks {
		waiting = waiting || awaitingProposal(s)
	}
	if !waiting {
		return
	}
	d.polling = true
	time.AfterFunc(750*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			d.polling = false
			workbenchOpen := m.win != nil && !m.win.IsDestroyed()
			settingsOpen := m.preferences != nil && !m.preferences.IsDestroyed()
			if workbenchOpen || settingsOpen {
				m.refreshDelegation()
			}
		})
	})
}
